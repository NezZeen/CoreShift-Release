import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:coreshift/api/demo_backend.dart';
import 'package:coreshift/l10n/strings.dart';
import 'package:coreshift/main.dart';
import 'package:coreshift/state/app_state.dart';

/// A service that announces a newer version to install from its page, as
/// on Linux, where the system's packages install CoreShift.
class _Announcing extends DemoBackend {
  final String url;
  _Announcing(this.url);

  @override
  Future<dynamic> call(String method, String path, [Object? body]) async {
    if (method == 'GET' && path == '/v1/app-update') {
      return {'state': 'available', 'version': '9.9.9', 'build': 99, 'manual': true, 'url': url, 'notes': 'Что нового'};
    }
    return super.call(method, path, body);
  }
}

void main() {
  Future<(AppState, List<String>)> pump(WidgetTester tester, String url) async {
    tester.view.physicalSize = const Size(1000, 700);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(SystemChannels.platform, (call) async => null);
    addTearDown(() => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(SystemChannels.platform, null));
    final opened = <String>[];
    final s = AppState(
      _Announcing(url),
      prefs: {'disclaimer_accepted': true, 'wizard_done': true},
      linkOpener: (u) async {
        opened.add(u);
        return true;
      },
    );
    await tester.runAsync(() async {
      s.start();
      for (var i = 0; i < 100 && s.appUpdate.state != 'available'; i++) {
        await Future.delayed(const Duration(milliseconds: 20));
      }
    });
    await tester.pumpWidget(CoreShiftApp(state: s));
    for (var i = 0; i < 6; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    return (s, opened);
  }

  Future<void> finish(WidgetTester tester) async {
    await tester.pumpWidget(const SizedBox());
    for (var i = 0; i < 8; i++) {
      await tester.pump(const Duration(seconds: 1));
    }
  }

  testWidgets('a version announced on Linux is offered, and «Скачать» opens its release page', (tester) async {
    const page = 'https://github.com/NezZeen/CoreShift-Release/releases/tag/v9.9.9';
    final (s, opened) = await pump(tester, page);
    expect(s.appUpdate.state, 'available');
    expect(find.text(tr('update.new_version', {'version': s.appUpdate.label})), findsOneWidget);
    expect(find.text('Что нового'), findsOneWidget);
    await tester.tap(find.text(tr('update.download')));
    await tester.runAsync(() => Future.delayed(const Duration(milliseconds: 50)));
    for (var i = 0; i < 5; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    expect(opened, [page]);
    expect(find.text(tr('update.new_version', {'version': s.appUpdate.label})), findsNothing);
    await finish(tester);
  });

  testWidgets('a page that is not a release page is not opened', (tester) async {
    final (s, opened) = await pump(tester, 'https://evil.example/releases/v9.9.9');
    await tester.tap(find.text(tr('update.download')));
    await tester.runAsync(() => Future.delayed(const Duration(milliseconds: 50)));
    await tester.pump(const Duration(milliseconds: 400));
    expect(opened, isEmpty);
    expect(s.appUpdate.state, 'available');
    await finish(tester);
  });
}
