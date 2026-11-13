import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:coreshift/api/backend.dart';
import 'package:coreshift/api/demo_backend.dart';
import 'package:coreshift/main.dart';
import 'package:coreshift/state/app_state.dart';
import 'package:coreshift/ui/widgets.dart';

/// The demo, with its last subscription's panel gone for nine days.
class _Stale extends DemoBackend {
  String? staleId;
  bool failing = true;

  @override
  Future<dynamic> call(String method, String path, [Object? body]) async {
    if (method == 'POST' && failing && staleId != null && path.endsWith('/$staleId/refresh')) {
      await Future.delayed(const Duration(milliseconds: 100));
      throw const ApiError(502, 'fetch subscription: Get "https://dead.example.test/sub": dial tcp: lookup dead.example.test: no such host');
    }
    final r = await super.call(method, path, body);
    if (method == 'GET' && path.split('?').first.endsWith('/subscriptions') && r is List && r.length > 1) {
      final last = (r.last as Map).cast<String, dynamic>();
      staleId = last['id'] as String;
      return [
        ...r.take(r.length - 1),
        {...last, 'last_error': 'fetch subscription: no such host', 'updated_at': DateTime.now().subtract(const Duration(days: 9)).toUtc().toIso8601String()},
      ];
    }
    return r;
  }
}

/// The servers page on a phone: what stands above the servers, and the
/// toolbar's buttons.
void main() {
  const phone = Size(360, 780);

  Future<AppState> pumpApp(WidgetTester tester, {Map<String, dynamic>? prefs, Backend? backend}) async {
    tester.view.physicalSize = phone;
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final state = AppState(backend ?? DemoBackend(), prefs: prefs);
    await tester.runAsync(() async {
      state.start();
      for (var i = 0; i < 50 && !state.loaded; i++) {
        await Future.delayed(const Duration(milliseconds: 20));
      }
    });
    state.latencyAutoTested = true;
    await tester.pumpWidget(CoreShiftApp(state: state));
    await tester.pump();
    return state;
  }

  Finder nav(String label) => find.descendant(of: find.byType(NavigationBar), matching: find.text(label));

  Future<void> go(WidgetTester tester, String label) async {
    await tester.tap(nav(label));
    await tester.pumpAndSettle();
  }

  testWidgets('the swipe hint shows on the first visit only', (tester) async {
    final state = await pumpApp(tester);
    await go(tester, 'Серверы');
    expect(find.textContaining('Смахните сервер'), findsOneWidget);
    expect(state.prefs['server_hint'], 'seen');
    await go(tester, 'Главная');
    await go(tester, 'Серверы');
    expect(find.textContaining('Смахните сервер'), findsNothing, reason: 'read once, it no longer pushes the servers down');
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 10));
  });

  testWidgets('the ping and the speed are named, not icons alone', (tester) async {
    await pumpApp(tester, prefs: {'server_hint': true});
    await go(tester, 'Серверы');
    expect(find.widgetWithText(Btn, 'Пинг'), findsOneWidget);
    expect(find.widgetWithText(Btn, 'Скорость'), findsOneWidget);
    expect(tester.takeException(), isNull, reason: 'they fit beside the search at 360');
    await tester.pump(const Duration(seconds: 10));
  });

  testWidgets('a subscription that stopped refreshing says so on its card, first and with a dot of its own', (tester) async {
    final backend = _Stale();
    final state = await pumpApp(tester, prefs: {'server_hint': true}, backend: backend);
    await go(tester, 'Серверы');
    final stale = state.subscriptionById(backend.staleId!)!;
    expect(state.subscriptions.length, greaterThan(1));
    // On the card, in words, not in a tooltip a phone cannot open.
    expect(find.textContaining('Не обновляется 9 дней:'), findsOneWidget);
    expect(find.widgetWithText(Btn, 'Повторить'), findsOneWidget);
    // In view: the first of the cards swiped through.
    final name = find.text(stale.displayName).first;
    expect(tester.getTopLeft(name).dx, lessThan(100));
    // A dot for each subscription.
    final dots = find.byWidgetPredicate((w) => w.key is ValueKey<String> && (w.key as ValueKey<String>).value.startsWith('sub-dot/'));
    expect(dots, findsNWidgets(state.subscriptions.length));
    // The others say when they were refreshed.
    expect(find.textContaining('обновлено'), findsWidgets);

    // «Повторить» that fails again names the subscription.
    await tester.tap(find.widgetWithText(Btn, 'Повторить'));
    for (var i = 0; i < 8; i++) {
      await tester.runAsync(() => Future.delayed(const Duration(milliseconds: 50)));
      await tester.pump(const Duration(milliseconds: 200));
    }
    expect(state.toasts.map((t) => t.message), contains(startsWith('Не удалось обновить «${stale.displayName}»: ')));
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 10));
  });

  testWidgets('«Обновить все» names the subscription that failed, and says when all went through', (tester) async {
    final backend = _Stale();
    final state = await pumpApp(tester, prefs: {'server_hint': true}, backend: backend);
    await tester.runAsync(() => state.refreshAll());
    final stale = state.subscriptionById(backend.staleId!)!;
    final others = state.subscriptions.where((s) => !s.isLocal && s.id != stale.id).length;
    final messages = state.toasts.map((t) => t.message).toList();
    expect(messages, contains(startsWith('Не удалось обновить «${stale.displayName}»: Не удалось найти адрес панели')));
    expect(messages, contains(startsWith('Обновлено: $others ')));

    state.toasts.clear();
    backend.failing = false;
    await tester.runAsync(() => state.refreshAll());
    expect(state.toasts.map((t) => t.message).where((m) => m.startsWith('Не удалось')), isEmpty);
    expect(state.toasts.where((t) => t.kind == ToastKind.ok).map((t) => t.message), [startsWith('Обновлено: ')]);
    await tester.pump(const Duration(seconds: 10));
  });
}
