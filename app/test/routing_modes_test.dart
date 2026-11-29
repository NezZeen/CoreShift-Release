import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:coreshift/api/demo_backend.dart';
import 'package:coreshift/main.dart';
import 'package:coreshift/state/app_state.dart';
import 'package:coreshift/ui/pages/rule_lists.dart';
import 'package:coreshift/ui/widgets.dart';

// The switches that send traffic around the VPN: «Только выбранное» with
// nothing chosen, and «Все приложения через VPN» off.
void main() {
  Future<AppState> pumpApp(WidgetTester tester, Size size) async {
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
    return state;
  }

  Future<void> go(WidgetTester tester, String page) async {
    final phone = find.byKey(const ValueKey('pill-nav')).evaluate().isNotEmpty;
    await tester.tap(phone ? find.byTooltip(page) : find.text(page).first);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 300));
  }

  Future<void> wait(WidgetTester tester) async {
    await tester.pump(const Duration(milliseconds: 400));
    await tester.pump();
  }

  test('a list takes the site of a link, and says what is no address', () {
    final r = readListEntries(
      'https://www.sberbank.ru/ru/person, вконтакте, госуслуги, vk.com, 10.8.0.0/16, http://192.0.2.7:8080/x, *.bank.example, сайт.рф, рф, -bad-.com',
    );
    expect(r.names, ['sberbank.ru', 'vk.com', 'bank.example', 'сайт.рф', 'рф']);
    expect(r.ips, ['10.8.0.0/16', '192.0.2.7']);
    expect(r.taken, ['sberbank.ru', '192.0.2.7']);
    expect(r.bad, ['вконтакте', 'госуслуги', '-bad-.com']);
    expect(r.errors[0], '«вконтакте» — это не адрес сайта. Введите адрес, например vk.com или gosuslugi.ru.');
    expect(r.errors[2], contains('не похоже на адрес сайта'));
    // Without an address list, an address is a name like any other.
    expect(readListEntries('gosuslugi.ru', withIps: false).names, ['gosuslugi.ru']);
  });

  for (final (name, size) in [('desktop', Size(1400, 900)), ('phone', Size(390, 844))]) {
    testWidgets('«Только выбранное» with nothing chosen asks first and warns ($name)', (tester) async {
      final state = await pumpApp(tester, size);
      await go(tester, 'Правила');
      expect(state.setting('routing.mode', ''), 'all');
      expect(find.byKey(const ValueKey('selected-nothing')), findsNothing);

      // Asked; «Отмена» leaves the mode as it was.
      await tester.tap(find.text('Только выбранное').first);
      await tester.pump();
      expect(find.text('Только выбранное через VPN?'), findsOneWidget);
      await tester.tap(find.text('Отмена'));
      await wait(tester);
      expect(state.setting('routing.mode', ''), 'all');

      // «Переключить»: the mode changes, and the page says nothing goes
      // through the VPN, with the lists of the other mode kept.
      await tester.tap(find.text('Только выбранное').first);
      await tester.pump();
      await tester.tap(find.text('Переключить'));
      await wait(tester);
      expect(state.setting('routing.mode', ''), 'selected');
      expect(state.selectedNothing, isTrue);
      expect(find.byKey(const ValueKey('selected-nothing')), findsOneWidget);
      expect(find.textContaining('Через VPN сейчас ничего не идёт'), findsWidgets);

      // The home page says it too, and «Подключено» does not read as safe.
      await go(tester, 'Главная');
      expect(find.byKey(const ValueKey('home-selected-nothing')), findsOneWidget);
      // A computer says it on the card of the device too; a phone has none.
      if (name == 'desktop') expect(find.textContaining('в VPN сейчас ничего не идёт'), findsOneWidget);

      // A service chosen: the warnings are gone.
      await tester.runAsync(() => state.updateSettings((x) => x['routing']['proxy_domains'] = ['youtube.com']));
      await wait(tester);
      expect(state.selectedNothing, isFalse);
      expect(find.byKey(const ValueKey('home-selected-nothing')), findsNothing);
      await go(tester, 'Правила');
      expect(find.byKey(const ValueKey('selected-nothing')), findsNothing);

      // Back to «Всё через VPN» without a question.
      await tester.ensureVisible(find.text('Всё через VPN').first);
      await tester.tap(find.text('Всё через VPN').first);
      await wait(tester);
      expect(state.setting('routing.mode', ''), 'all');
      expect(tester.takeException(), isNull);
      await tester.pump(const Duration(seconds: 6));
    });
  }

  for (final (name, size) in [('desktop', Size(1400, 900)), ('phone', Size(390, 844))]) {
    testWidgets('a link pasted into «без VPN» adds its site, the rest is said one by one ($name)', (tester) async {
      final state = await pumpApp(tester, size);
      await go(tester, 'Правила');
      final field = find.byType(TextField).first;
      await tester.ensureVisible(field);
      await tester.enterText(field, 'https://www.sberbank.ru/ru/person, вконтакте, госуслуги');
      await tester.testTextInput.receiveAction(TextInputAction.done);
      await wait(tester);
      expect(state.setting<List>('routing.direct_domains', const []), contains('sberbank.ru'));
      expect(find.byKey(const ValueKey('list-taken')), findsOneWidget);
      expect(find.text('Из ссылки взят адрес сайта: sberbank.ru'), findsOneWidget);
      final error = tester.widget<Text>(find.byKey(const ValueKey('list-error'))).data!;
      expect(error, contains('«вконтакте» — это не адрес сайта'));
      expect(error, contains('«госуслуги» — это не адрес сайта'));
      // The words stay in the field, to be put right.
      expect(tester.widget<TextField>(field).controller!.text, 'вконтакте, госуслуги');
      expect(tester.takeException(), isNull);
      await tester.pump(const Duration(seconds: 6));
    });
  }

  testWidgets('the rules page: services in «Всегда через VPN», lists kept for the other mode', (tester) async {
    final state = await pumpApp(tester, const Size(1400, 900));
    await go(tester, 'Правила');
    // «Российские сайты напрямую» is on in the demo: no «everything through the VPN».
    expect(find.text('Своих исключений пока нет'), findsOneWidget);
    expect(find.textContaining('всё идёт через VPN'), findsNothing);

    // The popular services, folded under «Всегда через VPN».
    await tester.ensureVisible(find.text('Всегда через VPN'));
    await tester.tap(find.text('Всегда через VPN'));
    await tester.pump();
    await tester.ensureVisible(find.text('YouTube'));
    await tester.tap(find.text('YouTube'));
    await wait(tester);
    expect(state.setting<List>('routing.proxy_domains', const []), contains('youtube.com'));

    // «Только выбранное»: the «без VPN» lists are said to be kept.
    await tester.runAsync(() => state.updateSettings((x) => x['routing']['direct_apps'] = ['qbittorrent.exe']));
    await tester.ensureVisible(find.text('Только выбранное').first);
    await tester.tap(find.text('Только выбранное').first);
    await wait(tester);
    expect(state.setting('routing.mode', ''), 'selected', reason: 'YouTube is chosen: nothing to ask');
    expect(find.textContaining('Ваши сайты и программы без VPN (1) сохранены'), findsOneWidget);
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 6));
  });

  for (final (name, size) in [('desktop', Size(1400, 900)), ('phone', Size(390, 844))]) {
    testWidgets('the leak guard says why it is off and leads to the guards one by one; ($name)', (tester) async {
      final state = await pumpApp(tester, size);
      // Every guard off, as on a fresh install (the demo has dns.strict on,
      // a guard on Windows only).
      await tester.runAsync(() => state.updateSettings((x) => x['dns']['strict'] = false));
      await go(tester, 'Настройки');
      if (name == 'phone') {
        // A phone keeps the guard under «Подключение».
        await tester.tap(find.text('Подключение'));
        await tester.pump();
        await tester.pump(const Duration(milliseconds: 500));
        await tester.scrollUntilVisible(find.textContaining('Выключена по умолчанию'), 300, scrollable: find.byType(Scrollable).last);
      }
      expect(state.setting('dns.block_dot', true), isFalse);
      expect(find.textContaining('Выключена по умолчанию'), findsOneWidget);
      expect(find.text('Защита от утечек DNS по отдельности'), findsNothing, reason: 'folded away');
      await tester.ensureVisible(find.byKey(const ValueKey('guard-parts-link')));
      await tester.tap(find.byKey(const ValueKey('guard-parts-link')));
      // A phone opens the DNS page over the section: a frame, then the push.
      for (var i = 0; i < 6; i++) {
        await tester.pump(const Duration(milliseconds: 200));
      }
      expect(find.text('Защита от утечек DNS по отдельности'), findsOneWidget);
      expect(find.text('Блокировать DNS-over-TLS (порт 853)'), findsOneWidget);
      expect(tester.takeException(), isNull);
      await tester.pump(const Duration(seconds: 6));
    });
  }

  testWidgets('the cores\' advanced numbers say their defaults and go back to them', (tester) async {
    final state = await pumpApp(tester, const Size(1400, 900));
    await go(tester, 'Настройки');
    await tester.ensureVisible(find.text('Ядра').last);
    await tester.tap(find.text('Ядра').last);
    await wait(tester);
    await tester.ensureVisible(find.text('Дополнительно').last);
    await tester.tap(find.text('Дополнительно').last);
    await tester.pump();
    expect(find.byKey(const ValueKey('cores-defaults')), findsOneWidget);
    Btn reset() => tester.widget<Btn>(find.byKey(const ValueKey('cores-reset')));
    expect(reset().onPressed, isNull, reason: 'nothing to go back to');
    await tester.runAsync(
      () => state.updateSettings((x) => (x['cores'] as Map).addAll(<String, Object>{'health_failures': 7, 'health_url': 'https://example.org/204'})),
    );
    await wait(tester);
    expect(reset().onPressed, isNotNull);
    await tester.ensureVisible(find.byKey(const ValueKey('cores-reset')));
    await tester.tap(find.byKey(const ValueKey('cores-reset')));
    await wait(tester);
    expect(state.setting('cores.health_failures', 0), 3);
    expect(state.setting('cores.health_url', ''), 'http://cp.cloudflare.com/generate_204');
    expect(reset().onPressed, isNull);
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 6));
  });

  testWidgets('«Вернуть настройки по умолчанию» asks, and leaves the rules and the subscriptions', (tester) async {
    final state = await pumpApp(tester, const Size(1400, 900));
    await tester.runAsync(
      () => state.updateSettings((x) {
        x['dns']['remote'] = '9.9.9.9';
        (x['cores'] as Map)['health_failures'] = 9;
        x['routing']['direct_domains'] = ['bank.example'];
      }),
    );
    await go(tester, 'Настройки');
    final row = find.byKey(const ValueKey('settings-reset'));
    await tester.ensureVisible(row);
    await tester.tap(find.descendant(of: row, matching: find.text('Вернуть')));
    await tester.pump();
    expect(find.text('Вернуть настройки по умолчанию?'), findsOneWidget);
    await tester.tap(find.text('Отмена'));
    await wait(tester);
    expect(state.setting('dns.remote', ''), '9.9.9.9');

    await tester.tap(find.descendant(of: row, matching: find.text('Вернуть')));
    await tester.pump();
    await tester.tap(find.descendant(of: find.byType(Dialog), matching: find.text('Вернуть')));
    await wait(tester);
    await wait(tester);
    expect(state.setting('dns.remote', ''), 'https://1.1.1.1/dns-query');
    expect(state.setting('cores.health_failures', 0), 3);
    expect(state.setting<List>('routing.direct_domains', const []), ['bank.example'], reason: 'the rules stay');
    expect(state.subscriptions, isNotEmpty);
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 6));
  });

  testWidgets('«Все приложения через VPN» off asks, offering the system proxy', (tester) async {
    final state = await pumpApp(tester, const Size(1400, 900));
    await go(tester, 'Настройки');
    final row = find.ancestor(of: find.text('Все приложения через VPN'), matching: find.byType(Row)).first;
    final sw = find.descendant(of: row, matching: find.byType(Switch));
    expect(find.byKey(const ValueKey('tun-off-notice')), findsNothing);

    await tester.tap(sw);
    await tester.pump();
    expect(find.text('Выключить «Все приложения через VPN»?'), findsOneWidget);
    await tester.tap(find.text('Отмена'));
    await wait(tester);
    expect(state.setting('tun', false), isTrue);

    await tester.tap(sw);
    await tester.pump();
    await tester.tap(find.text('Включить системный прокси'));
    await wait(tester);
    expect(state.setting('tun', true), isFalse);
    expect(state.setting('proxy.system', false), isTrue);
    // The settings say what goes through the VPN now, as the rules page does.
    expect(find.byKey(const ValueKey('tun-off-notice')), findsOneWidget);
    expect(find.textContaining('берут системный прокси'), findsOneWidget);

    // Back on, with the button of the notice.
    await tester.tap(find.text('Вернуть все приложения'));
    await wait(tester);
    expect(state.setting('tun', false), isTrue);
    expect(find.byKey(const ValueKey('tun-off-notice')), findsNothing);

    // Off without the proxy: the notice names the manual proxy.
    await tester.runAsync(() => state.updateSettings((x) => (x['proxy'] as Map)['system'] = false));
    await tester.tap(sw);
    await tester.pump();
    await tester.tap(find.text('Выключить без прокси'));
    await wait(tester);
    expect(state.setting('tun', true), isFalse);
    expect(state.setting('proxy.system', true), isFalse);
    expect(find.textContaining('настроен вручную'), findsOneWidget);
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 6));
  });
}
