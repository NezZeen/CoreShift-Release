import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:coreshift/api/demo_backend.dart';
import 'package:coreshift/main.dart';
import 'package:coreshift/state/app_state.dart';
import 'package:coreshift/ui/shell.dart';
import 'package:coreshift/ui/zoom.dart';

/// The size of the interface: a big monitor's wide window shows the pages
/// larger, the settings fix it, a phone keeps its own.
void main() {
  test('auto grows only a wide window, in steps, up to a quarter', () {
    expect(uiZoomFor('auto', 1280), 1);
    expect(uiZoomFor('auto', 1600), 1);
    expect(uiZoomFor('auto', 1920), 1.05);
    expect(uiZoomFor('auto', 2560), 1.25);
    expect(uiZoomFor('auto', 3840), 1.25);
    expect(uiZoomFor('130', 900), 1.3);
    expect(uiZoomFor('100', 2560), 1);
    expect(uiZoomFor('130', 2560, desktop: false), 1);
  });

  testWidgets('a wide window: the page larger, laid out in the width it has, and kept when the size changes', (tester) async {
    tester.view.physicalSize = const Size(2560, 1400);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(SystemChannels.platform, (call) async => null);
    addTearDown(() => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(SystemChannels.platform, null));
    final s = AppState(DemoBackend(), prefs: {'disclaimer_accepted': true});
    await tester.runAsync(() async {
      s.start();
      for (var i = 0; i < 50 && !s.loaded; i++) {
        await Future.delayed(const Duration(milliseconds: 20));
      }
    });
    await tester.pumpWidget(CoreShiftApp(state: s));
    for (var i = 0; i < 6; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    expect(tester.takeException(), isNull);

    // The pages see a window a quarter narrower, and are drawn a quarter larger.
    final shell = find.byType(Shell);
    expect(MediaQuery.sizeOf(tester.element(shell)).width, 2048);
    final title = find.text('Серверы').first;
    final drawn = tester.getRect(title).height;

    s.setPref('ui_scale', '100');
    await tester.pump();
    expect(MediaQuery.sizeOf(tester.element(shell)).width, 2560);
    expect(tester.getRect(title).height, closeTo(drawn / 1.25, .5));
    // The same page, not one built anew.
    expect(find.byType(Shell), findsOneWidget);

    s.setPref('ui_scale', '130');
    await tester.pump();
    expect(tester.getRect(title).height, closeTo(drawn / 1.25 * 1.3, .5));
    // A tap lands where the larger page is drawn.
    await tester.tap(title);
    await tester.pump(const Duration(milliseconds: 500));
    expect(tester.takeException(), isNull);
    expect(find.text('Добавить подписку'), findsWidgets);

    await tester.pumpWidget(const SizedBox());
    for (var i = 0; i < 8; i++) {
      await tester.pump(const Duration(seconds: 1));
    }
  });
}
