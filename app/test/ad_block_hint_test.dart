import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:coreshift/api/demo_backend.dart';
import 'package:coreshift/main.dart';
import 'package:coreshift/state/app_state.dart';

void main() {
  Future<AppState> pumpRules(WidgetTester tester, Size size) async {
    tester.view.physicalSize = size;
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final state = AppState(DemoBackend());
    await tester.runAsync(() async {
      state.start();
      // Loaded, and the event stream open (the demo replays an earlier
      // session into it, ending with the error): what the service says
      // before that is lost, and a slow machine fails the test.
      bool ready() => state.loaded && (state.backend is! DemoBackend || state.logs.any((l) => l.message.contains('502')));
      for (var i = 0; i < 750 && !ready(); i++) {
        await Future.delayed(const Duration(milliseconds: 20));
      }
    });
    await tester.pumpWidget(CoreShiftApp(state: state));
    await tester.pump();
    final phone = find.byKey(const ValueKey('pill-nav')).evaluate().isNotEmpty;
    await tester.tap(phone ? find.byTooltip('Правила') : find.text('Правила').first);
    await tester.pump();
    return state;
  }

  // The ad block has no switch for now: it is on. The rules page says so
  // in either mode, with the way to let a broken site through, but offers
  // nothing to turn it off.
  for (final (name, size) in [('phone', Size(390, 844)), ('desktop', Size(1400, 900))]) {
    testWidgets('the ad block has no switch, and it is on and said ($name)', (tester) async {
      final state = await pumpRules(tester, size);
      expect(state.setting('routing.block_ads', false), isTrue);
      expect(find.text('Блокировать рекламу'), findsNothing);
      expect(find.textContaining('Рекламу внутри YouTube'), findsNothing);
      // «Готовые наборы» are on the rules page on a computer; a phone keeps
      // them in the settings, under «Подключение».
      Future<void> openPresets() async {
        if (name != 'phone') return;
        expect(find.text('Российские сайты напрямую'), findsNothing, reason: 'not on the rules page of a phone');
        await tester.tap(find.byTooltip('Настройки'));
        await tester.pump(const Duration(milliseconds: 500));
        await tester.tap(find.text('Подключение'));
        await tester.pump();
        await tester.pump(const Duration(milliseconds: 500));
        await tester.scrollUntilVisible(find.text('Российские сайты напрямую'), 300, scrollable: find.byType(Scrollable).last);
      }

      await openPresets();
      expect(find.text('Российские сайты напрямую'), findsOneWidget);
      await tester.runAsync(() => state.updateSettings((s) => s['routing']['mode'] = 'selected'));
      await tester.pump(const Duration(seconds: 1));
      expect(find.byKey(const ValueKey('ads-row')), findsOneWidget, reason: 'it blocks in this mode too');
      expect(find.text('Российские сайты напрямую'), findsNothing);
      // Turned off by an older app or by hand: no row, and no empty panel.
      await tester.runAsync(() => state.updateSettings((s) => s['routing']['block_ads'] = false));
      await tester.pump(const Duration(seconds: 1));
      expect(find.byKey(const ValueKey('ads-row')), findsNothing);
      expect(find.text('Готовые наборы'), findsNothing, reason: 'no empty panel in the «only selected» mode');
      expect(tester.takeException(), isNull, reason: 'no overflow at $size');
      await tester.pump(const Duration(seconds: 6));
    });
  }
}
