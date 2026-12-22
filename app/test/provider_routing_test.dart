import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:coreshift/api/demo_backend.dart';
import 'package:coreshift/main.dart';
import 'package:coreshift/state/app_state.dart';

// The routing a panel sent with its servers: its switch on the rules page,
// what is in effect, and the rules by what they do.
void main() {
  Future<AppState> pumpApp(WidgetTester tester, Size size) async {
    tester.view.physicalSize = size;
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final state = AppState(DemoBackend());
    await tester.runAsync(() async {
      state.start();
      bool ready() => state.loaded && (state.backend is! DemoBackend || state.logs.any((l) => l.message.contains('502')));
      for (var i = 0; i < 750 && !ready(); i++) {
        await Future.delayed(const Duration(milliseconds: 20));
      }
    });
    await tester.pumpWidget(CoreShiftApp(state: state));
    await tester.pump();
    return state;
  }

  Future<void> goToRules(WidgetTester tester) async {
    final phone = find.byKey(const ValueKey('pill-nav')).evaluate().isNotEmpty;
    await tester.tap(phone ? find.byTooltip('Правила') : find.text('Правила').first);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 300));
  }

  Future<void> settle(WidgetTester tester) async {
    await tester.pump(const Duration(milliseconds: 400));
    await tester.pump();
  }

  for (final (name, size) in [('desktop', Size(1400, 900)), ('phone', Size(390, 844))]) {
    testWidgets('the provider routing is on, shows what it holds, and the user can turn it off ($name)', (tester) async {
      final state = await pumpApp(tester, size);
      expect(state.subscriptions.first.provider?.enabled, isTrue);
      await goToRules(tester);

      expect(find.byKey(const ValueKey('provider-routing')), findsOneWidget);
      expect(find.byKey(const ValueKey('provider-status-active')), findsOneWidget);
      expect(find.text('Напрямую 2'), findsOneWidget);
      expect(find.text('Через VPN 2'), findsOneWidget);
      expect(find.text('Блок 2'), findsOneWidget);
      // What was left out is told, not hidden.
      expect(find.text('Пропущено 3'), findsOneWidget);
      expect(find.byKey(const ValueKey('provider-skipped')), findsOneWidget);

      // The rules, by what they do, behind the fold.
      await tester.ensureVisible(find.byKey(const ValueKey('provider-rules-fold')));
      await tester.tap(find.text('Правила провайдера'));
      await settle(tester);
      expect(find.text('Напрямую · 2'), findsOneWidget);
      expect(find.textContaining('geosite:category-ru'), findsWidgets);
      expect(find.text('bittorrent'), findsOneWidget);

      // Off: the user's own routing, the rules kept.
      await tester.ensureVisible(find.byKey(const ValueKey('provider-switch')));
      await tester.tap(find.byKey(const ValueKey('provider-switch')));
      await tester.runAsync(() => Future.delayed(const Duration(milliseconds: 100)));
      await settle(tester);
      expect(state.subscriptions.first.provider?.enabled, isFalse);
      expect(state.subscriptions.first.provider?.rules, 6);
      expect(find.byKey(const ValueKey('provider-status-off')), findsOneWidget);
      expect(find.byKey(const ValueKey('provider-status-active')), findsNothing);
    });

    testWidgets('«Только выбранное» and the proxy mode say the rules are not applied ($name)', (tester) async {
      final state = await pumpApp(tester, size);
      await goToRules(tester);
      await tester.runAsync(() => state.updateSettings((x) => x['routing']['mode'] = 'selected'));
      await settle(tester);
      expect(find.byKey(const ValueKey('provider-status-selected')), findsOneWidget);
      await tester.runAsync(
        () => state.updateSettings((x) {
          x['routing']['mode'] = 'all';
          x['tun'] = false;
        }),
      );
      await settle(tester);
      expect(find.byKey(const ValueKey('provider-status-proxy')), findsOneWidget);
    });
  }

  testWidgets('a subscription without a provider routing shows no panel', (tester) async {
    final state = await pumpApp(tester, const Size(1400, 900));
    final other = state.subscriptions[1];
    await tester.runAsync(() => state.selectNode(other.id, other.nodes.first.fingerprint));
    await goToRules(tester);
    expect(state.subscriptions[1].provider, isNull);
    expect(find.byKey(const ValueKey('provider-routing')), findsNothing);
    await tester.pump(const Duration(seconds: 30));
  });
}
