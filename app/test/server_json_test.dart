import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:coreshift/api/demo_backend.dart';
import 'package:coreshift/main.dart';
import 'package:coreshift/state/app_state.dart';
import 'package:coreshift/state/json_check.dart';
import 'package:coreshift/ui/json_editor.dart';
import 'package:coreshift/ui/theme.dart';
import 'package:coreshift/ui/widgets.dart';

/// The JSON of a server (Xray and sing-box): the colouring and the checks of
/// the editor, the page from the server's menu, saving, the mark in the
/// list, the conflict with the panel and a server the panel dropped.
void main() {
  const phone = Size(390, 844);
  const desktop = Size(1400, 900);

  test('the colouring covers the text exactly and tells keys from values', () {
    const text = '{\n  "tag": "proxy",\n  "port": 443, "tls": true, "x": null,\n  "list": [1.5e3, "a\\"b"]\n}';
    final tokens = tokenizeJson(text);
    expect(tokens.map((t) => text.substring(t.start, t.end)).join(), text);
    String of(JsonTokenKind k) => tokens.where((t) => t.kind == k).map((t) => text.substring(t.start, t.end)).join(' ');
    expect(of(JsonTokenKind.key), '"tag" "port" "tls" "x" "list"');
    expect(of(JsonTokenKind.string), '"proxy" "a\\"b"');
    expect(of(JsonTokenKind.number), '443 1.5e3');
    expect(of(JsonTokenKind.literal), 'true null');
    // A half-typed text is coloured too, without failing.
    for (final broken in ['{"a": "unclosed', '{"a": tru', '}{,,::', '"', '']) {
      final ts = tokenizeJson(broken);
      expect(ts.map((t) => broken.substring(t.start, t.end)).join(), broken);
    }
  });

  testWidgets('the controller keeps the text as it is and marks the line with the error', (tester) async {
    final c = JsonEditingController(text: '{\n  "a": 1,\n  "b": ,\n}')..errorLine = 3;
    late TextSpan span;
    await tester.pumpWidget(
      MaterialApp(
        theme: ThemeData(extensions: const [Palette.dark]),
        home: Builder(
          builder: (context) {
            span = c.buildTextSpan(context: context, withComposing: false);
            return const SizedBox();
          },
        ),
      ),
    );
    expect(span.toPlainText(), c.text);
    final marked = [
      for (final s in span.children!.cast<TextSpan>())
        if (s.style?.backgroundColor != null) s.text!,
    ].join();
    expect(marked, contains('"b"'));
    expect(marked, isNot(contains('"a"')));
  });

  test('the check names the line of the error', () {
    expect(checkOutboundText('{\n  "tag": "proxy",\n  "a": ,\n}')!.line, 3);
    expect(checkOutboundText('{\n  "tag": "proxy",\n  "a": 1')!.line, 3);
    expect(checkOutboundText('{\n  "tag": "proxy",\n  "a": 1')!.message, contains('оборван'));
    expect(checkOutboundText('   ')!.line, 1);
    expect(checkOutboundText('[1]')!.message, contains('объект'));
    expect(checkOutboundText('{\n"protocol": "vless",\n"tag": "other"\n}')!.line, 3);
    expect(checkOutboundText('{"tag": "proxy"}'), isNull);
  });

  Future<(AppState, DemoBackend)> pumpApp(WidgetTester tester, {Size size = desktop}) async {
    tester.view.physicalSize = size;
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final backend = DemoBackend();
    final state = AppState(backend, prefs: {'server_hint': true});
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
    return (state, backend);
  }

  Future<void> openServers(WidgetTester tester, {required bool phone}) async {
    await tester.tap(phone ? find.byTooltip('Серверы') : find.text('Серверы').first);
    await tester.pump();
    await tester.pump(const Duration(seconds: 30));
  }

  /// Lets the demo daemon answer: its replies take a moment of the fake clock.
  Future<void> settle(WidgetTester tester) async {
    for (var i = 0; i < 6; i++) {
      await tester.pump(const Duration(milliseconds: 150));
    }
  }

  Future<void> openJson(WidgetTester tester, String server) async {
    // A row marked as edited is rich text: the name is not all of it.
    await tester.ensureVisible(find.textContaining(server, skipOffstage: false).first);
    await tester.pump();
    await tester.tap(find.textContaining(server).first, buttons: kSecondaryButton);
    await tester.pumpAndSettle();
    await tester.tap(find.text('JSON-конфиг'));
    await tester.pumpAndSettle();
    await settle(tester);
  }

  Finder editor() => find.byKey(const ValueKey('json-editor/xray'));
  JsonEditingController controller(WidgetTester tester) =>
      tester.widget<TextField>(find.descendant(of: editor(), matching: find.byType(TextField))).controller! as JsonEditingController;

  testWidgets('desktop: the page shows the subscription\'s JSON, the checks stop a bad one, a good one is saved and marked', (tester) async {
    final (state, _) = await pumpApp(tester);
    await openServers(tester, phone: false);
    await openJson(tester, 'Falkenstein');

    expect(find.text('JSON-конфиг сервера'), findsOneWidget);
    expect(find.text('Xray-core'), findsWidgets);
    expect(find.text('sing-box'), findsWidgets);
    final c = controller(tester);
    expect(c.text, contains('"tag": "proxy"'));

    // A syntax error: the line, and nothing to save.
    final bad = c.text.replaceFirst('"tag": "proxy",', '"tag": "proxy",,');
    await tester.enterText(find.descendant(of: editor(), matching: find.byType(TextField)), bad);
    await tester.pump();
    expect(find.byKey(const ValueKey('json-error')), findsOneWidget);
    expect(tester.widget<Text>(find.byKey(const ValueKey('json-error'))).data, contains('Строка 2'));
    expect(c.errorLine, 2);
    expect(tester.widget<Btn>(find.widgetWithText(Btn, 'Сохранить')).onPressed, isNull);
    expect(tester.widget<Btn>(find.widgetWithText(Btn, 'Проверить ядром')).onPressed, isNull);

    // Fixed, and edited: the core checks it, then it is saved.
    final good = bad.replaceFirst(',,', ',').replaceFirst('"tag": "proxy",', '"tag": "proxy",\n  "mux": {"enabled": true},');
    await tester.enterText(find.descendant(of: editor(), matching: find.byType(TextField)), good);
    await tester.pump();
    expect(find.byKey(const ValueKey('json-error')), findsNothing);
    await tester.tap(find.widgetWithText(Btn, 'Проверить ядром'));
    await settle(tester);
    expect(find.byKey(const ValueKey('json-ok')), findsOneWidget);
    expect(state.subscriptions.expand((s) => s.nodes).where((n) => n.edited.isNotEmpty), isEmpty, reason: 'checking saves nothing');

    await tester.tap(find.widgetWithText(Btn, 'Сохранить'));
    await settle(tester);
    final tokyo = state.subscriptions.expand((s) => s.nodes).firstWhere((n) => n.name.contains('Falkenstein'));
    expect(tokyo.edited, ['xray']);
    expect(tokyo.cores, ['xray'], reason: 'the server runs on the core it was edited for');
    expect(find.byKey(const ValueKey('json-pinned')), findsOneWidget);
    expect(state.toasts.any((t) => t.message.contains('JSON сохранён')), isTrue);

    // The full config: read only, the key of the inbound hidden.
    await tester.tap(find.text('Полный конфиг ядра (только чтение)'));
    await tester.pumpAndSettle();
    final full = tester.widget<TextField>(find.descendant(of: find.byKey(const ValueKey('json-full/xray')), matching: find.byType(TextField)));
    expect(full.readOnly, isTrue);
    expect(full.controller!.text, contains('********'));
    expect(full.controller!.text, contains('"mux"'));
    expect(find.text('Копировать'), findsOneWidget);

    // Closed, the list says it was changed by hand.
    await tester.tap(find.byTooltip('Закрыть'));
    await tester.pumpAndSettle();
    await tester.ensureVisible(find.textContaining('Falkenstein', skipOffstage: false).first);
    await tester.pump();
    expect(find.byKey(const ValueKey('edited-tag')), findsOneWidget);
    expect(find.text('изменён вручную'), findsOneWidget);

    // Back to the subscription's.
    await openJson(tester, 'Falkenstein');
    await tester.tap(find.widgetWithText(Btn, 'Сбросить к подписке'));
    await settle(tester);
    expect(state.subscriptions.expand((s) => s.nodes).every((n) => n.edited.isEmpty), isTrue);
    expect(controller(tester).text, isNot(contains('"mux"')));
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 10));
  });

  testWidgets('what the core refuses is said and nothing is saved', (tester) async {
    final (state, _) = await pumpApp(tester);
    await openServers(tester, phone: false);
    await openJson(tester, 'Falkenstein');
    final field = find.descendant(of: editor(), matching: find.byType(TextField));
    await tester.enterText(field, '{"tag": "proxy", "protocol": "no-such-protocol"}');
    await tester.pump();
    await tester.tap(find.widgetWithText(Btn, 'Сохранить'));
    await settle(tester);
    final shown = tester.widget<Text>(find.byKey(const ValueKey('json-error'))).data!;
    expect(shown, contains('Ядро не приняло конфиг'));
    expect(shown, contains('no-such-protocol'));
    expect(state.subscriptions.expand((s) => s.nodes).every((n) => n.edited.isEmpty), isTrue);
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 10));
  });

  testWidgets('the panel changes an edited server: the plaque, and a choice for each side', (tester) async {
    final (state, backend) = await pumpApp(tester);
    final sub = state.subscriptions.first;
    final tokyo = sub.nodes.firstWhere((n) => n.name.contains('Falkenstein'));
    final text = (await tester.runAsync(() => state.loadServerConfig(sub, tokyo, 'xray')))!.outbound
        .replaceFirst('"tag": "proxy",', '"tag": "proxy",\n  "mux": {"enabled": true},');
    final (verdict, _) = (await tester.runAsync(() => state.saveServerJson(sub, tokyo, 'xray', text)))!;
    expect(verdict.ok, isTrue);

    backend.panelChangesServer(sub.id, tokyo.name);
    await tester.runAsync(() => state.refreshSubscription(sub.id));
    final changed = state.subscriptions.first.nodes.firstWhere((n) => n.name.contains('Falkenstein'));
    expect(changed.conflict, isTrue);
    expect(changed.edited, ['xray']);

    await openServers(tester, phone: false);
    expect(find.text('подписка изменилась'), findsOneWidget);
    await openJson(tester, 'Falkenstein');
    expect(find.byKey(const ValueKey('json-conflict')), findsOneWidget);
    expect(find.text('Оставить мою версию'), findsOneWidget);
    expect(find.text('Взять из подписки'), findsOneWidget);
    expect(controller(tester).text, contains('"mux"'), reason: 'the edit still works');

    await tester.tap(find.text('Оставить мою версию'));
    await settle(tester);
    expect(find.byKey(const ValueKey('json-conflict')), findsNothing);
    expect(state.subscriptions.first.nodes.firstWhere((n) => n.name.contains('Falkenstein')).conflict, isFalse);
    expect(state.subscriptions.first.nodes.firstWhere((n) => n.name.contains('Falkenstein')).edited, ['xray']);

    // Changed again: this time the subscription's version is taken.
    backend.panelChangesServer(sub.id, tokyo.name);
    await tester.runAsync(() => state.refreshSubscription(sub.id));
    await tester.tap(find.byTooltip('Закрыть'));
    await tester.pumpAndSettle();
    await openJson(tester, 'Falkenstein');
    expect(find.byKey(const ValueKey('json-conflict')), findsOneWidget);
    await tester.tap(find.text('Взять из подписки'));
    await settle(tester);
    expect(find.byKey(const ValueKey('json-conflict')), findsNothing);
    expect(state.subscriptions.first.nodes.firstWhere((n) => n.name.contains('Falkenstein')).edited, isEmpty);
    expect(controller(tester).text, isNot(contains('"mux"')));
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 10));
  });

  testWidgets('a server the panel stopped sending: the edit is kept, said on the card, and can be deleted', (tester) async {
    final (state, backend) = await pumpApp(tester);
    final sub = state.subscriptions.first;
    final tokyo = sub.nodes.firstWhere((n) => n.name.contains('Falkenstein'));
    final text = (await tester.runAsync(() => state.loadServerConfig(sub, tokyo, 'sing-box')))!.outbound
        .replaceFirst('"tag": "proxy",', '"tag": "proxy",\n  "tcp_fast_open": true,');
    await tester.runAsync(() => state.saveServerJson(sub, tokyo, 'sing-box', text));

    backend.panelDropsServer(sub.id, tokyo.name);
    await tester.runAsync(() => state.refreshSubscription(sub.id));
    final left = state.subscriptions.first;
    expect(left.nodes.any((n) => n.name == tokyo.name), isFalse);
    expect(left.lostEdits.single.name, tokyo.name);

    await openServers(tester, phone: false);
    await tester.ensureVisible(find.textContaining('больше нет в подписке', skipOffstage: false));
    await tester.pump();
    expect(find.textContaining('больше нет в подписке'), findsOneWidget);
    await tester.tap(find.text('Удалить правку'));
    await settle(tester);
    expect(state.subscriptions.first.lostEdits, isEmpty);
    expect(find.textContaining('больше нет в подписке'), findsNothing);
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 10));
  });

  testWidgets('a locked subscription\'s server has no JSON: no menu item, and the engine says 403', (tester) async {
    final (state, _) = await pumpApp(tester);
    await tester.runAsync(() => state.addSubscription(source: 'coreshift://crypt/AGUgYWdlLWVuY3J5cHRpb24ub3JnL3YxCi0-IFgyNTUxOSB0ZXN0'));
    final sub = state.subscriptions.last;
    expect(sub.locked, isTrue);
    final cfg = await tester.runAsync(() => state.loadServerConfig(sub, sub.nodes.first, 'xray'));
    expect(cfg, isNull);
    expect(state.toasts.last.message, contains('скрыл настройки'));
    await tester.pump(const Duration(seconds: 10));
  });

  testWidgets('phone: hold a server, then «JSON»; the page takes the whole screen', (tester) async {
    final (state, _) = await pumpApp(tester, size: phone);
    await openServers(tester, phone: true);
    await tester.ensureVisible(find.textContaining('Falkenstein', skipOffstage: false).first);
    await tester.pump();
    await tester.longPress(find.text('Falkenstein'));
    await tester.pump();
    expect(find.text('Выбрано: 1', skipOffstage: false), findsOneWidget);
    await tester.ensureVisible(find.byTooltip('JSON-конфиг одного выбранного сервера', skipOffstage: false));
    await tester.pump();
    await tester.tap(find.byTooltip('JSON-конфиг одного выбранного сервера'));
    await tester.pumpAndSettle();
    await settle(tester);
    expect(find.text('JSON-конфиг сервера'), findsOneWidget);
    expect(tester.getSize(find.byType(Dialog)).width, phone.width);
    final c = controller(tester);
    await tester.enterText(find.descendant(of: editor(), matching: find.byType(TextField)), '{"tag": "proxy",\n"a": }');
    await tester.pump();
    expect(tester.widget<Text>(find.byKey(const ValueKey('json-error'))).data, contains('Строка 2'));
    expect(c.errorLine, 2);
    expect(find.widgetWithText(Btn, 'Сохранить'), findsOneWidget);
    expect(state.subscriptions.expand((s) => s.nodes).every((n) => n.edited.isEmpty), isTrue);
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 10));
  });
}
