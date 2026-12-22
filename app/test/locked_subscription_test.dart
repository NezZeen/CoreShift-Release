import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:coreshift/api/demo_backend.dart';
import 'package:coreshift/api/models.dart';
import 'package:coreshift/main.dart';
import 'package:coreshift/state/app_state.dart';
import 'package:coreshift/state/errors.dart';
import 'package:coreshift/state/import_link.dart';

/// Subscriptions the provider keeps hidden (an encrypted link or body,
/// hide-settings): the lock and its caption, no buttons for what the service
/// refuses, and the links that make them.
void main() {
  const crypt = 'coreshift://crypt/AGUgYWdlLWVuY3J5cHRpb24ub3JnL3YxCi0-IFgyNTUxOSB0ZXN0';

  test('a coreshift://crypt/ link is taken whole, to the service', () {
    final l = parseImportLink(crypt)!;
    expect(l.error, isEmpty);
    expect(l.url, crypt);
    expect(l.sealed, isTrue);
    expect(l.content, isEmpty);
    expect(parseImportLink('$crypt#Мой%20VPN')!.name, 'Мой VPN');
    expect(parseImportLink('$crypt#Мой%20VPN')!.url, crypt);
    // From the clipboard and in a line of text too.
    expect(parseImportLink(' $crypt \n', strict: true)!.sealed, isTrue);
    expect(parseImportLink('COREshift://CRYPT/AbC-_9')!.sealed, isTrue);
    for (final s in ['coreshift://crypt/', 'coreshift://crypt/a b', 'coreshift://crypt/%%%']) {
      expect(parseImportLink(s)?.sealed ?? false, isFalse, reason: s);
    }
    // An ordinary link is not one.
    expect(parseImportLink('coreshift://add/https://sub.example.com/x')!.sealed, isFalse);
  });

  test('a Happ encrypted link says plainly that CoreShift does not open it', () {
    for (final s in ['happ://crypt5/AbCdEf0123', 'happ://crypt3/AbCdEf', 'HAPP://crypt/xyz']) {
      final l = parseImportLink(s)!;
      expect(l.url, isEmpty, reason: s);
      expect(l.error, contains('Happ'), reason: s);
      expect(l.error, contains('не расшифровывает'), reason: s);
      expect(l.error, contains('coreshift://crypt/'), reason: s);
    }
  });

  test('a locked subscription is read from the service and is not a pasted list', () {
    final sub = Subscription.fromJson({
      'id': 'a1',
      'name': '',
      'display_name': 'Panel',
      'url': '',
      'locked': true,
      'info': <String, dynamic>{},
      'format': 'plain',
      'nodes': [
        {
          'fingerprint': 'f1',
          'name': 'Paris',
          'protocol': 'vless',
          'transport': '',
          'security': '',
          'server': '',
          'port': 0,
          'cores': ['xray'],
          'latency_ms': 40,
        },
      ],
    });
    expect(sub.locked, isTrue);
    expect(sub.isLocal, isFalse, reason: 'it is refreshed by its provider, not pasted');
    expect(Subscription.fromJson({'id': 'b', 'url': '', 'nodes': <dynamic>[]}).isLocal, isTrue);
    expect(sub.nodes.single.server, isEmpty);
  });

  test('what the service refuses is worded for the user', () {
    expect(
      humanError("the provider keeps this subscription's settings hidden: its link and servers cannot be shown, copied, exported or edited"),
      contains('скрыл настройки'),
    );
    expect(humanError('the subscription is encrypted with a key that this build of CoreShift does not have'), isNot(contains('Что-то')));
    expect(humanError('this build of CoreShift cannot open encrypted links and subscriptions: it has no key for them'), contains('нет нужного ключа'));
    expect(humanError('the encrypted data is damaged or is not made for CoreShift'), contains('повреждена'));
  });

  Future<AppState> pumpApp(WidgetTester tester) async {
    tester.view.physicalSize = const Size(360, 780);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final state = AppState(DemoBackend(), prefs: {'server_hint': true});
    await tester.runAsync(() async {
      state.start();
      bool ready() => state.loaded && state.logs.any((l) => l.message.contains('502'));
      for (var i = 0; i < 750 && !ready(); i++) {
        await Future.delayed(const Duration(milliseconds: 20));
      }
    });
    state.latencyAutoTested = true;
    await tester.pumpWidget(CoreShiftApp(state: state));
    await tester.pump();
    return state;
  }

  testWidgets('a locked subscription shows the lock and caption, and has no QR code or address', (tester) async {
    final state = await pumpApp(tester);
    final err = await tester.runAsync(() => state.addSubscription(source: crypt, name: 'Protected'));
    expect(err, isNull);
    final sub = state.subscriptions.last;
    expect(sub.locked, isTrue);
    expect(sub.url, isEmpty);
    expect(sub.nodes.every((n) => n.server.isEmpty && n.port == 0), isTrue, reason: 'the service sends no server parameters');

    await tester.tap(find.byTooltip('Серверы'));
    await tester.pumpAndSettle();
    // Under the subscription and, as a tooltip, on its servers.
    expect(find.text('Настройки скрыты провайдером'), findsWidgets);
    expect(find.byIcon(Icons.lock_outline), findsWidgets);
    // Its menu: rename, refresh and delete; no QR code.
    final card = find.ancestor(of: find.text('Protected').first, matching: find.byWidgetPredicate((w) => w.runtimeType.toString() == '_SubCard'));
    await tester.ensureVisible(card);
    await tester.pumpAndSettle();
    await tester.tap(find.descendant(of: card, matching: find.byIcon(Icons.more_vert)));
    await tester.pumpAndSettle();
    expect(find.text('Переименовать'), findsOneWidget);
    expect(find.text('Обновить'), findsWidgets);
    expect(find.text('Удалить'), findsOneWidget);
    expect(find.text('QR-код для телефона'), findsNothing);
    expect(find.text('Показать QR-код'), findsNothing);
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 10));
  });

  testWidgets('the engine says 403 to the link of a locked subscription', (tester) async {
    final state = await pumpApp(tester);
    await tester.runAsync(() => state.addSubscription(source: crypt));
    final sub = state.subscriptions.last;
    final url = await tester.runAsync(() => state.subscriptionUrl(sub.id));
    expect(url, isNull);
    expect(state.toasts.last.message, contains('скрыл настройки'));
    await tester.pump(const Duration(seconds: 10));
  });
}
