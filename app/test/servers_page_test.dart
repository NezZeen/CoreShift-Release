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
  bool failAll = false;

  @override
  Future<dynamic> call(String method, String path, [Object? body]) async {
    if (method == 'POST' && (failAll && path.endsWith('/refresh') || failing && staleId != null && path.endsWith('/$staleId/refresh'))) {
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

/// The servers page, mostly on a phone: what stands above the servers, the
/// toolbar's buttons, the subscriptions' cards, the search and the filter.
void main() {
  const phone = Size(360, 780);

  Future<AppState> pumpApp(WidgetTester tester, {Map<String, dynamic>? prefs, Backend? backend, Size size = phone}) async {
    tester.view.physicalSize = size;
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final state = AppState(backend ?? DemoBackend(), prefs: prefs);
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

  testWidgets('the ping and the speed are named, in the menu of «Проверить»', (tester) async {
    final state = await pumpApp(tester, prefs: {'server_hint': true});
    await go(tester, 'Серверы');
    expect(find.widgetWithText(Btn, 'Проверить'), findsOneWidget);
    expect(tester.getSize(find.byType(TextField).first).width, greaterThan(140), reason: 'room to type beside it');
    await tester.tap(find.widgetWithText(Btn, 'Проверить'));
    await tester.pumpAndSettle();
    expect(find.text('Пинг'), findsOneWidget);
    expect(find.text('Скорость'), findsOneWidget);
    await tester.tap(find.text('Пинг'));
    await tester.pump();
    expect(state.testingLatency, isTrue);
    await tester.runAsync(() => Future.delayed(const Duration(milliseconds: 1500)));
    await tester.pump(const Duration(seconds: 2));
    expect(tester.takeException(), isNull);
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
    expect(find.byTooltip('Повторить'), findsOneWidget);
    // In view: the first of the cards swiped through.
    final name = find.text(stale.displayName).first;
    expect(tester.getTopLeft(name).dx, lessThan(100));
    // A dot for each subscription.
    final dots = find.byWidgetPredicate((w) => w.key is ValueKey<String> && (w.key as ValueKey<String>).value.startsWith('sub-dot/'));
    expect(dots, findsNWidgets(state.subscriptions.length));
    // The others say when they were refreshed.
    expect(find.textContaining('обновлено'), findsWidgets);

    // «Повторить» that fails again names the subscription.
    await tester.tap(find.byTooltip('Повторить'));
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
    expect(messages, contains(startsWith('Не удалось обновить «${stale.displayName}»: не удалось найти адрес панели')));
    expect(messages, contains(startsWith('Обновлено: $others ')));

    state.toasts.clear();
    backend.failing = false;
    await tester.runAsync(() => state.refreshAll());
    expect(state.toasts.map((t) => t.message).where((m) => m.startsWith('Не удалось')), isEmpty);
    expect(state.toasts.where((t) => t.kind == ToastKind.ok).map((t) => t.message), [startsWith('Обновлено: ')]);

    // No internet: one message for all of them, not one per subscription.
    state.toasts.clear();
    backend.failAll = true;
    await tester.runAsync(() => state.refreshAll());
    expect(state.toasts.map((t) => t.message), [startsWith('Не удалось обновить ни одну из ')]);
    await tester.pump(const Duration(seconds: 10));
  });

  testWidgets('the search has a cross, and «Ничего не найдено» a way back', (tester) async {
    await pumpApp(tester, prefs: {'server_hint': true});
    await go(tester, 'Серверы');
    final search = find.byType(TextField).first;
    expect(find.byTooltip('Очистить поиск'), findsNothing);
    await tester.enterText(search, 'марс');
    await tester.pump();
    expect(find.text('Ничего не найдено'), findsOneWidget);
    await tester.tap(find.widgetWithText(Btn, 'Сбросить поиск'));
    await tester.pump();
    expect(find.text('Ничего не найдено'), findsNothing);
    expect(tester.widget<TextField>(search).controller!.text, isEmpty);

    await tester.enterText(search, 'tokyo');
    await tester.pump();
    expect(find.byTooltip('Очистить поиск'), findsOneWidget);
    expect(tester.getCenter(find.byTooltip('Очистить поиск')).dx, greaterThan(tester.getCenter(search).dx), reason: 'the cross at the end');
    await tester.tap(find.descendant(of: find.byType(TextField).first, matching: find.byIcon(Icons.close)));
    await tester.pump();
    expect(tester.widget<TextField>(search).controller!.text, isEmpty);
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 10));
  });

  testWidgets('with no subscriptions there is one «Добавить», the page’s own', (tester) async {
    await pumpApp(tester, backend: DemoBackend(empty: true));
    await go(tester, 'Серверы');
    expect(find.text('Подписок пока нет'), findsOneWidget);
    expect(find.byIcon(Icons.add), findsOneWidget);
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 10));
  });

  testWidgets('a long subscription name in the filter is cut, with the cross after it', (tester) async {
    final state = await pumpApp(tester, size: const Size(1280, 800));
    await tester.tap(find.text('Серверы').first);
    await tester.pumpAndSettle();
    final sub = state.subscriptions.first;
    await tester.runAsync(() => state.renameSubscription(sub.id, 'Супер Быстрый VPN Премиум Безлимит для всей семьи (тариф «Максимальный»)'));
    await tester.pump();
    await tester.tap(find.text(state.subscriptionById(sub.id)!.displayName).first);
    await tester.pump();
    final chipW = find.byWidgetPredicate((w) => w.runtimeType.toString() == '_Chip' && (w as dynamic).clear == true);
    expect(chipW, findsOneWidget);
    final chip = tester.getRect(find.descendant(of: chipW, matching: find.byType(Text)));
    expect(chip.width, lessThanOrEqualTo(200));
    expect(chip.right, lessThan(1280));
    final cross = find.descendant(of: chipW, matching: find.byIcon(Icons.close));
    expect(tester.getCenter(cross).dx, greaterThan(chip.right), reason: 'the cross comes after the name');
    await tester.tap(cross);
    await tester.pump();
    expect(chipW, findsNothing, reason: 'the filter is off');
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 10));
  });

  testWidgets('deleting the subscription of the selected server says so, and «Отменить» brings it back', (tester) async {
    final state = await pumpApp(tester, prefs: {'server_hint': true});
    await go(tester, 'Серверы');
    final sub = state.subscriptionById(state.selection.subscription)!;
    final count = state.subscriptions.length;
    final chosen = sub.nodes.firstWhere((n) => state.isSelected(sub, n));

    Future<void> delete() async {
      final card = find.ancestor(of: find.text(sub.displayName).first, matching: find.byWidgetPredicate((w) => w.runtimeType.toString() == '_SubCard'));
      await tester.tap(find.descendant(of: card, matching: find.byIcon(Icons.more_vert)));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Удалить').last);
      await tester.pumpAndSettle();
    }

    await delete();
    expect(find.textContaining('В ней ваш выбранный сервер'), findsOneWidget);
    expect(find.textContaining(chosen.name.split(' ').last), findsWidgets);
    await tester.tap(find.widgetWithText(Btn, 'Удалить'));
    await tester.pump();
    expect(state.subscriptionById(sub.id), isNull, reason: 'gone from the list at once');
    final toast = state.toasts.lastWhere((t) => t.message == 'Подписка «${sub.displayName}» удалена');
    expect(toast.action!.$1, 'Отменить');
    toast.action!.$2();
    await tester.pump();
    expect(state.subscriptions.length, count);
    expect(state.subscriptions.map((s) => s.id), contains(sub.id));
    // The time runs out: nothing more is removed.
    await tester.pump(const Duration(seconds: 9));
    await tester.runAsync(() => Future.delayed(const Duration(milliseconds: 300)));
    await tester.pump();
    expect(state.subscriptionById(sub.id), isNotNull);

    // Not undone: the service removes it when the time is up.
    state.toasts.clear();
    await tester.pump(const Duration(seconds: 1));
    await delete();
    await tester.tap(find.widgetWithText(Btn, 'Удалить'));
    await tester.pump();
    for (var i = 0; i < 10; i++) {
      await tester.pump(const Duration(seconds: 1));
      await tester.runAsync(() => Future.delayed(const Duration(milliseconds: 50)));
    }
    await tester.pump();
    expect(state.subscriptionById(sub.id), isNull);
    expect(state.subscriptions.length, count - 1);
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 10));
  });
}
