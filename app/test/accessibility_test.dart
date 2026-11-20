import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:coreshift/api/demo_backend.dart';
import 'package:coreshift/l10n/strings.dart';
import 'package:coreshift/main.dart';
import 'package:coreshift/state/app_state.dart';
import 'package:coreshift/ui/shell.dart';

/// What a screen reader needs on every page, on a desktop and on a phone,
/// in both themes: everything that can be pressed says what it is (a
/// switch named by its line, the arrows of the cores' order, the «i» of an
/// explanation, a server's row on a phone).
void main() {
  for (final (size, theme) in const [(Size(1400, 900), 'dark'), (Size(1400, 900), 'light'), (Size(390, 844), 'dark'), (Size(390, 844), 'light')]) {
    testWidgets('${size.width.toInt()} wide, $theme: everything pressed on every page says what it is', (tester) async {
      final semantics = tester.ensureSemantics();
      tester.view.physicalSize = size;
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      appLang.value = Lang.ru;
      tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(SystemChannels.platform, (call) async => null);
      addTearDown(() => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(SystemChannels.platform, null));
      final s = AppState(DemoBackend(), prefs: {'disclaimer_accepted': true, 'wizard_done': true, 'theme': theme});
      await tester.runAsync(() async {
        s.start();
        for (var i = 0; i < 150 && !s.loaded; i++) {
          await Future.delayed(const Duration(milliseconds: 20));
        }
      });
      await tester.pumpWidget(CoreShiftApp(state: s));
      Future<void> settle() async {
        for (var i = 0; i < 10; i++) {
          await tester.pump(const Duration(milliseconds: 100));
        }
      }

      await settle();
      for (final page in PageId.values) {
        Nav.to(tester.element(find.byType(Scaffold).first), page);
        await settle();
        await expectLater(tester, meetsGuideline(labeledTapTargetGuideline), reason: page.name);
      }
      await tester.pumpWidget(const SizedBox());
      for (var i = 0; i < 8; i++) {
        await tester.pump(const Duration(seconds: 1));
      }
      semantics.dispose();
    });
  }
}
