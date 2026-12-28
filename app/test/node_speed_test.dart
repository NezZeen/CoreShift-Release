import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:coreshift/api/demo_backend.dart';
import 'package:coreshift/api/models.dart';
import 'package:coreshift/main.dart';
import 'package:coreshift/state/app_state.dart';
import 'package:coreshift/ui/pages/servers_page.dart';
import 'package:coreshift/ui/theme.dart';
import 'package:coreshift/ui/widgets.dart';

/// The speed test of the servers in the list: the button and its progress,
/// the figure in each row, the order by speed, the row's menu, the phone's
/// question about the traffic and the volume in the settings; on the
/// desktop (1400x900) and on a phone (390x844).
void main() {
  const phone = Size(390, 844);
  const desktop = Size(1400, 900);

  /// The app on [backend]; its speed test the quick way unless [speedMode]
  /// says otherwise (most tests here are of the quick way, older than the
  /// full one).
  Future<AppState> pumpApp(WidgetTester tester, {Size size = desktop, DemoBackend? backend, String speedMode = 'quick'}) async {
    tester.view.physicalSize = size;
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final state = AppState(backend ?? DemoBackend());
    await tester.runAsync(() async {
      state.start();
      // Loaded, and the event stream open: the demo replays an earlier
      // session into it, whose last line is the error. A test that goes on
      // before it is open loses the service's events (a new selection, a
      // result) and fails on a slow machine. The wait is for real time and
      // ends at once when the condition holds.
      bool ready() => state.loaded && state.logs.any((l) => l.message.contains('502'));
      for (var i = 0; i < 750 && !ready(); i++) {
        await Future.delayed(const Duration(milliseconds: 20));
      }
      if (state.speedMode != speedMode) await state.updateSettings((s) => s['cores']['speed_mode'] = speedMode);
    });
    await tester.pumpWidget(CoreShiftApp(state: state));
    await tester.pump();
    return state;
  }

  /// Opens the servers and waits out the first ping test.
  Future<void> openServers(WidgetTester tester, {required bool phone}) async {
    await tester.tap(phone ? find.byTooltip('Серверы') : find.text('Серверы').first);
    await tester.pump();
    await tester.pump(const Duration(seconds: 30));
  }

  List<String> onScreen(WidgetTester tester, List<String> names) {
    final ys = {for (final n in names) n: tester.getTopLeft(find.text(n, skipOffstage: false).first).dy};
    return [...names]..sort((a, b) => ys[a]!.compareTo(ys[b]!));
  }

  Finder rowOf(String name) => find
      .ancestor(of: find.text(name, skipOffstage: false), matching: find.byWidgetPredicate((w) => w.runtimeType.toString() == '_NodeRow', skipOffstage: false))
      .first;

  /// The toolbar's button: «Скорость» on the desktop.
  Finder speedButton({required bool phone}) => find.widgetWithText(Btn, 'Скорость', skipOffstage: false);

  /// Starts the speed test: the desktop's «Скорость», a phone's «Проверить»
  /// and then «Скорость» in its menu.
  Future<void> tapSpeed(WidgetTester tester, {required bool phone}) async {
    if (!phone) return tester.tap(speedButton(phone: false));
    await tester.tap(find.byTooltip('Проверить пинг или скорость'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Скорость').last);
  }

  /// A phone's row has the delay, the protocol and the speed in one line of rich text.
  Finder richText(String part) => find.byWidgetPredicate((w) => w is RichText && w.text.toPlainText().contains(part));

  int usable(AppState s) => s.subscriptions.fold(0, (n, sub) => n + sub.nodes.where((x) => x.cores.isNotEmpty).length);

  /// Lets the demo daemon test for [seconds]. Its events reach the app on
  /// the real event loop, so every quarter second of the fake clock the
  /// real one gets a moment too.
  Future<void> run(WidgetTester tester, int seconds) async {
    for (var i = 0; i < seconds * 4; i++) {
      await tester.pump(const Duration(milliseconds: 250));
      await tester.runAsync(() => Future.delayed(const Duration(milliseconds: 1)));
    }
    await tester.runAsync(() => Future.delayed(const Duration(milliseconds: 30)));
    await tester.pump();
  }

  group('sortServers by speed', () {
    const sub = Subscription(id: 's', name: '', displayName: 's', url: '', userAgent: '', info: SubInfo(), format: '', nodes: [], skipped: []);
    NodeView n(String name, {bool usable = true}) => NodeView(
      fingerprint: name,
      name: name,
      protocol: 'vless',
      transport: 'tcp',
      security: 'tls',
      server: 'x',
      port: 443,
      cores: usable ? const ['xray'] : const [],
    );
    final rows = [
      for (final name in ['A', 'B', 'C', 'D', 'E']) (sub, n(name)),
    ];
    const speeds = {'A': NodeSpeed(mbps: 12.5), 'B': NodeSpeed(mbps: 80), 'C': NodeSpeed(error: 'nothing', mbps: 0), 'E': NodeSpeed(mbps: 12.5)};

    test('the fastest first, then the untested, the failed last, ties as listed', () {
      final out = sortServers(rows, 'speed', (_, _) => null, speedOf: (_, x) => speeds[x.name]);
      expect([for (final r in out) r.$2.name], ['B', 'A', 'E', 'D', 'C']);
    });

    test('a server no core runs counts as failed', () {
      final r = [(sub, n('Off', usable: false)), (sub, n('On'))];
      final out = sortServers(r, 'speed', (_, _) => null, speedOf: (_, _) => const NodeSpeed(mbps: 50));
      expect([for (final x in out) x.$2.name], ['On', 'Off']);
    });

    test('the colours follow the thresholds', () {
      expect(speedColor(48), okColor);
      expect(speedColor(30), okColor);
      expect(speedColor(29.9), warnColor);
      expect(speedColor(10), warnColor);
      expect(speedColor(9.9), errColor);
      expect(formatMbps(48.4), '48 Мбит/с');
      expect(formatMbps(4.84), '4.8 Мбит/с');
    });
  });

  testWidgets('the desktop tests every server at once: a button, progress, a figure in each row, no question', (tester) async {
    final state = await pumpApp(tester);
    await openServers(tester, phone: false);
    expect(state.speedSupported, isTrue);
    expect(find.text('Скорость'), findsNWidgets(2), reason: 'the column heading and the button');
    expect(find.widgetWithText(Btn, 'Проверить пинг'), findsOneWidget);
    expect(state.nodeSpeeds, isEmpty);

    await tester.tap(speedButton(phone: false));
    await tester.pump(const Duration(milliseconds: 600));
    // No dialog: only a phone asks.
    expect(find.text('Проверить скорость?'), findsNothing);
    expect(state.testingSpeed, isTrue);
    expect(find.textContaining('Скорость: '), findsOneWidget);
    expect(find.text('Остановить'), findsNWidgets(2), reason: 'the button turned into the stop, and the bar has one');
    expect(find.widgetWithText(Btn, 'Проверить пинг').evaluate().single.widget, isA<Btn>());
    final ping = tester.widget<Btn>(find.widgetWithText(Btn, 'Проверить пинг'));
    expect(ping.onPressed, isNull, reason: 'the latency test waits while the speed test downloads');

    await run(tester, 2);
    expect(state.speedDone, greaterThan(0));
    expect(find.textContaining('Скорость: ${state.speedDone} из ${state.speedTotal}'), findsOneWidget);

    await run(tester, 30);
    expect(state.testingSpeed, isFalse);
    expect(state.speedTotal, usable(state));
    expect(state.speedDone, usable(state));
    expect(find.textContaining('Скорость: '), findsNothing);
    // The toast names the traffic used.
    expect(find.textContaining('Скорость проверена:'), findsOneWidget);
    expect(state.speedBytes, greaterThan(0));
    // Figures in the rows, coloured by the thresholds.
    expect(find.text('94 Мбит/с'), findsOneWidget);
    expect(find.text('8.6 Мбит/с'), findsOneWidget);
    Color colorOf(String text) => tester.widget<Text>(find.text(text)).style!.color!;
    expect(colorOf('94 Мбит/с'), isNot(colorOf('8.6 Мбит/с')));
    expect(find.text('сбой'), findsWidgets, reason: 'a server through which nothing downloaded');
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 10));
  });

  testWidgets('sorted by speed, the fastest is first, the order is the speed\'s, not the ping\'s (desktop)', (tester) async {
    final state = await pumpApp(tester);
    await openServers(tester, phone: false);
    await tester.tap(speedButton(phone: false));
    await run(tester, 40);
    expect(state.testingSpeed, isFalse);

    await tester.tap(find.text('По пингу'));
    await tester.pump();
    expect(onScreen(tester, ['Amsterdam', 'Rotterdam', 'Warsaw', 'Frankfurt']), ['Amsterdam', 'Rotterdam', 'Warsaw', 'Frankfurt']);
    await tester.tap(find.text('По скорости'));
    await tester.pump();
    expect(state.serverSort, 'speed');
    expect(state.prefs['server_sort'], 'speed');
    // Frankfurt is faster than Warsaw although it answers later.
    expect(onScreen(tester, ['Amsterdam', 'Rotterdam', 'Warsaw', 'Frankfurt', 'Tokyo']), ['Amsterdam', 'Rotterdam', 'Frankfurt', 'Warsaw', 'Tokyo']);
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 10));
  });

  testWidgets('the right-click menu tests one server', (tester) async {
    final state = await pumpApp(tester);
    await openServers(tester, phone: false);
    // The rows are 44 px: Tokyo is below the window's edge until scrolled to.
    await tester.ensureVisible(find.text('Tokyo', skipOffstage: false));
    await tester.pump();
    await tester.tap(find.text('Tokyo'), buttons: kSecondaryButton);
    await tester.pumpAndSettle();
    expect(find.text('Проверить скорость'), findsOneWidget);
    await tester.tap(find.text('Проверить скорость'));
    await tester.pump(const Duration(milliseconds: 200));
    expect(state.testingSpeed, isTrue);
    expect(state.speedTotal, 1);
    expect(find.textContaining('Скорость: 0 из 1'), findsOneWidget);
    await run(tester, 3);
    expect(state.testingSpeed, isFalse);
    expect(state.nodeSpeeds.length, 1);
    expect(find.descendant(of: rowOf('Tokyo'), matching: find.text('12 Мбит/с')), findsOneWidget);

    // Not while a test is on. The toolbar scrolls with the list: back to it.
    await tester.ensureVisible(speedButton(phone: false));
    await tester.pump();
    await tester.tap(speedButton(phone: false));
    await tester.pump(const Duration(milliseconds: 600));
    await tester.ensureVisible(find.text('Tokyo', skipOffstage: false));
    await tester.pump();
    await tester.tap(find.text('Tokyo'), buttons: kSecondaryButton);
    await tester.pumpAndSettle();
    expect(find.text('Уже идёт проверка скорости'), findsOneWidget);
    await tester.tapAt(const Offset(5, 5));
    await tester.pumpAndSettle();
    await run(tester, 40);
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 10));
  });

  testWidgets('stopping ends the test and keeps the figures so far', (tester) async {
    final state = await pumpApp(tester);
    await openServers(tester, phone: false);
    await tester.tap(speedButton(phone: false));
    await run(tester, 3);
    final before = state.speedDone;
    expect(before, greaterThan(0));
    await tester.tap(find.widgetWithText(Btn, 'Остановить').first);
    await run(tester, 2);
    expect(state.testingSpeed, isFalse);
    expect(state.nodeSpeeds.length, inInclusiveRange(before, usable(state) - 1));
    expect(find.textContaining('Проверка скорости остановлена'), findsOneWidget);
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 10));
  });

  testWidgets('a phone asks first: servers x megabytes = traffic, and says when it is mobile data', (tester) async {
    final backend = DemoBackend();
    final state = await pumpApp(tester, size: phone, backend: backend);
    await openServers(tester, phone: true);
    final n = usable(state);
    final cost = SpeedPlan(servers: n, megabytesEach: 10).estimate;
    expect(cost, '$n серверов × 10 МБ ≈ ${n * 10} МБ трафика');

    await tapSpeed(tester, phone: true);
    await tester.pumpAndSettle();
    expect(find.text('$cost. Продолжить?'), findsOneWidget);
    expect(find.text('Вы на мобильной сети'), findsNothing);
    await tester.tap(find.text('Отмена'));
    await tester.pumpAndSettle();
    expect(state.testingSpeed, isFalse);
    expect(find.textContaining('Скорость: '), findsNothing);

    backend.mobileData = true;
    await tapSpeed(tester, phone: true);
    await tester.pumpAndSettle();
    expect(find.text('$cost. Продолжить?'), findsOneWidget);
    expect(find.text('Вы на мобильной сети'), findsOneWidget);
    await tester.tap(find.text('Продолжить'));
    await tester.pump(const Duration(milliseconds: 800));
    expect(state.testingSpeed, isTrue);
    expect(find.textContaining('Скорость: '), findsOneWidget);
    expect(find.text('Остановить'), findsOneWidget, reason: 'the bar\'s: the toolbar has an icon');

    await run(tester, 40);
    expect(state.testingSpeed, isFalse);
    expect(richText('94 Мбит/с'), findsOneWidget);
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 10));
  });

  testWidgets('a phone tests the servers it picked: hold a row, then the speed', (tester) async {
    final state = await pumpApp(tester, size: phone);
    await openServers(tester, phone: true);
    await tester.ensureVisible(rowOf('Helsinki'));
    await tester.pump();
    await tester.longPress(rowOf('Helsinki'));
    await tester.pump();
    // The bar in the toolbar's place, above the list scrolled down.
    expect(find.text('Выбрано: 1', skipOffstage: false), findsOneWidget);
    await tester.ensureVisible(find.byTooltip('Проверить скорость скачивания выбранных серверов', skipOffstage: false));
    await tester.pump();
    await tester.tap(find.byTooltip('Проверить скорость скачивания выбранных серверов'));
    await tester.pumpAndSettle();
    expect(find.text('1 сервер × 10 МБ ≈ 10 МБ трафика. Продолжить?'), findsOneWidget);
    await tester.tap(find.text('Продолжить'));
    await tester.pump(const Duration(milliseconds: 800));
    expect(find.textContaining('Выбрано'), findsNothing, reason: 'the picking ends');
    expect(state.speedTotal, 1);
    await run(tester, 3);
    expect(find.descendant(of: rowOf('Helsinki'), matching: richText('33 Мбит/с')), findsOneWidget);
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 10));
  });

  testWidgets('a phone orders by speed from the chip, and the row has room for the latency and the speed', (tester) async {
    final state = await pumpApp(tester, size: phone);
    await openServers(tester, phone: true);
    await tester.tap(find.byTooltip('Порядок серверов'));
    await tester.pumpAndSettle();
    expect(find.widgetWithText(CheckedPopupMenuItem<String>, 'По скорости'), findsOneWidget);
    await tester.tapAt(const Offset(5, 5));
    await tester.pumpAndSettle();

    await tapSpeed(tester, phone: true);
    await tester.pumpAndSettle();
    await tester.tap(find.text('Продолжить'));
    await run(tester, 40);
    expect(state.testingSpeed, isFalse);
    await tester.tap(find.byTooltip('Порядок серверов'));
    await tester.pumpAndSettle();
    await tester.tap(find.widgetWithText(CheckedPopupMenuItem<String>, 'По скорости'));
    await tester.pumpAndSettle();
    expect(state.serverSort, 'speed');
    expect(onScreen(tester, ['Amsterdam', 'Rotterdam', 'Frankfurt', 'Warsaw']), ['Amsterdam', 'Rotterdam', 'Frankfurt', 'Warsaw']);
    // The new phone row has the latency, the protocol and the speed in one
    // line under the name, in that order.
    final row = rowOf('Amsterdam');
    final line = find.descendant(of: row, matching: richText('94 Мбит/с'));
    expect(line, findsOneWidget);
    expect(tester.widget<RichText>(line).text.toPlainText(), matches(RegExp(r'\d+ мс.*94 Мбит/с')));
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 10));
  });

  for (final size in [desktop, phone]) {
    testWidgets('the latency and the speed fit the row (${size.width.round()})', (tester) async {
      // A phone's default test is a TCP ping: a wide row labels it beside the
      // number, a narrow one shows the number alone.
      final state = await pumpApp(tester, size: size, backend: DemoBackend(android: true));
      final isPhone = size.width < 600;
      await openServers(tester, phone: isPhone);
      await tapSpeed(tester, phone: isPhone);
      await tester.pumpAndSettle();
      if (isPhone) await tester.tap(find.text('Продолжить'));
      await run(tester, 40);
      expect(state.testingSpeed, isFalse);
      final row = rowOf('Amsterdam');
      expect(find.descendant(of: row, matching: find.textContaining('TCP', findRichText: true)), findsOneWidget);
      expect(find.descendant(of: row, matching: isPhone ? richText('94 Мбит/с') : find.text('94 Мбит/с')), findsOneWidget);
      expect(tester.takeException(), isNull);
      await tester.pump(const Duration(seconds: 10));
    });
  }

  testWidgets('the figures come with the servers when the app starts again', (tester) async {
    final backend = DemoBackend();
    final first = await pumpApp(tester, backend: backend);
    await openServers(tester, phone: false);
    await tester.tap(speedButton(phone: false));
    await run(tester, 40);
    expect(first.nodeSpeeds, isNotEmpty);
    final kept = first.nodeSpeeds.length;
    await tester.pumpWidget(const SizedBox());

    // A new app, the same service: the figures are in the list at once.
    final second = await pumpApp(tester, backend: backend);
    expect(second.nodeSpeeds.length, kept);
    expect(second.testingSpeed, isFalse);
    await openServers(tester, phone: false);
    expect(find.text('94 Мбит/с'), findsOneWidget);
    final amsterdam = second.subscriptions.expand((s) => s.nodes).firstWhere((x) => x.name.endsWith('Amsterdam'));
    expect(amsterdam.speed!.mbps, 94.3);
    expect(amsterdam.speed!.at, isNotNull);
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 10));
  });

  for (final size in [desktop, phone]) {
    testWidgets('the volume per server is in the settings: 5, 10 or 25 MB, and the question follows it (${size.width.round()})', (tester) async {
      final state = await pumpApp(tester, size: size);
      final isPhone = size.width < 600;
      Finder nav(String p) => isPhone ? find.byTooltip(p) : find.text(p).first;
      await tester.tap(nav('Настройки'));
      await tester.pump();
      // A phone's settings are rows that open pages: the speed check is in «Подключение».
      if (isPhone) {
        await tester.tap(find.text('Подключение'));
        await tester.pumpAndSettle();
      }
      expect(find.text('Объём быстрой проверки'), findsOneWidget);
      await tester.ensureVisible(find.text('Объём быстрой проверки', skipOffstage: false));
      await tester.pump();
      expect(state.speedVolumeMB, 10);
      expect(find.text('5 МБ'), findsOneWidget);
      expect(find.text('10 МБ'), findsOneWidget);
      expect(find.text('25 МБ'), findsOneWidget);
      // Beside the switch of the latency test.
      expect(tester.getTopLeft(find.text('Проверка задержки')).dy, lessThan(tester.getTopLeft(find.text('Объём быстрой проверки')).dy));
      await tester.runAsync(() async {
        await tester.tap(find.text('25 МБ'));
        await Future.delayed(const Duration(milliseconds: 300));
      });
      await tester.pump();
      expect(state.speedVolumeMB, 25);
      expect(state.setting('cores.speed_mb', 0), 25);
      expect(tester.takeException(), isNull);

      if (isPhone) {
        // Back from the settings sub-page (a pushed route), then to the servers.
        await tester.binding.handlePopRoute();
        await tester.pumpAndSettle();
        await tester.tap(find.byTooltip('Серверы'));
        await tester.pump();
        await tester.pump(const Duration(seconds: 30));
        await tapSpeed(tester, phone: true);
        await tester.pumpAndSettle();
        final n = usable(state);
        expect(find.textContaining('× 25 МБ ≈ ${n * 25} МБ трафика'), findsOneWidget);
        await tester.tap(find.text('Отмена'));
        await tester.pumpAndSettle();
      }
      await tester.pump(const Duration(seconds: 10));
    });
  }

  group('the full test', () {
    test('its traffic is guessed from the servers\' last speeds, or 100 and 50 Mbit/s', () {
      final state = AppState(DemoBackend());
      state.nodeSpeeds['s/a'] = const NodeSpeed(mbps: 80, upMbps: 40);
      expect(state.speedMegabytesOf('s/a', 'full', 5), 80 * 5 / 8 + 40 * 5 / 8);
      expect(state.speedMegabytesOf('s/a', 'download', 5), 80 * 5 / 8);
      expect(state.speedMegabytesOf('s/a', 'upload', 10), 40 * 10 / 8);
      expect(state.speedMegabytesOf('s/new', 'full', 5), 100 * 5 / 8 + 50 * 5 / 8);
      const plan = SpeedPlan(servers: 3, megabytesEach: 94, mode: 'full');
      expect(plan.estimate, '3 сервера × ~94 МБ ≈ 282 МБ трафика (примерно: зависит от скорости)');
    });

    test('a result shows both ways, or the upload alone', () {
      expect(speedLabel(const NodeSpeed(mbps: 94.3, upMbps: 37.7)), '↓ 94 · ↑ 38 Мбит/с');
      expect(speedLabel(const NodeSpeed(upMbps: 8.2)), '↑ 8.2 Мбит/с');
      expect(speedLabel(const NodeSpeed(mbps: 48)), '48 Мбит/с');
      expect(const NodeSpeed(upMbps: 8.2).ok, isTrue);
    });

    testWidgets('the desktop warns of the traffic until told not to, then measures both ways', (tester) async {
      final state = await pumpApp(tester, speedMode: 'full');
      await openServers(tester, phone: false);
      expect(state.speedMode, 'full');
      await tester.tap(speedButton(phone: false));
      await tester.pumpAndSettle();
      expect(find.textContaining('Этот способ расходует много трафика (примерно'), findsOneWidget);
      expect(find.textContaining('(примерно: зависит от скорости). Продолжить?'), findsOneWidget);
      expect(find.text('Открыть настройки проверки'), findsOneWidget);
      expect(find.text('Вы на мобильной сети'), findsNothing);
      await tester.tap(find.text('Больше не показывать'));
      await tester.pump();
      await tester.runAsync(() async {
        await tester.tap(find.text('Продолжить'));
        await Future.delayed(const Duration(milliseconds: 300));
      });
      await tester.pump(const Duration(milliseconds: 800));
      expect(state.testingSpeed, isTrue);
      expect(state.speedNoAsk, isTrue);
      await run(tester, 40);
      expect(state.testingSpeed, isFalse);
      expect(find.descendant(of: rowOf('Amsterdam'), matching: find.text('↓ 94 · ↑ 38 Мбит/с')), findsOneWidget);
      final amsterdam = state.subscriptions.expand((s) => s.nodes).firstWhere((x) => x.name.endsWith('Amsterdam'));
      expect(state.speedOf(state.subscriptions.first.id, amsterdam.fingerprint)?.server, 'Demo Speedtest (Frankfurt)');

      // Told not to: the next test starts at once.
      await tester.runAsync(() async {
        await tester.tap(speedButton(phone: false));
        await Future.delayed(const Duration(milliseconds: 300));
      });
      await tester.pump();
      expect(find.text('Проверить скорость?'), findsNothing);
      expect(state.testingSpeed, isTrue);
      await run(tester, 40);
      expect(tester.takeException(), isNull);
      await tester.pump(const Duration(seconds: 10));
    });

    testWidgets('mobile data is always warned of, sternly, with no way to silence it', (tester) async {
      final backend = DemoBackend()..mobileData = true;
      final state = await pumpApp(tester, size: phone, backend: backend, speedMode: 'full');
      await tester.runAsync(() => state.updateSettings((s) => s['cores']['speed_no_ask'] = true));
      await openServers(tester, phone: true);
      await tapSpeed(tester, phone: true);
      await tester.pumpAndSettle();
      expect(find.textContaining('Этот способ расходует много трафика'), findsOneWidget);
      expect(find.textContaining('Вы на мобильной сети: такая проверка'), findsOneWidget);
      expect(find.text('Больше не показывать'), findsNothing);
      await tester.tap(find.text('Отмена'));
      await tester.pumpAndSettle();
      expect(state.testingSpeed, isFalse);
      await tester.pump(const Duration(seconds: 10));
    });

    testWidgets('the warning leads to the settings, where the way and the duration are chosen', (tester) async {
      final state = await pumpApp(tester, speedMode: 'full');
      await openServers(tester, phone: false);
      await tester.tap(speedButton(phone: false));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Открыть настройки проверки'));
      await tester.pumpAndSettle();
      expect(state.testingSpeed, isFalse);
      expect(find.text('Проверка скорости серверов'), findsOneWidget);
      await tester.ensureVisible(find.text('Проверка скорости серверов'));
      await tester.pump();
      for (final label in ['Полный', 'Приём', 'Отдача', 'Быстрый', '3 с', '5 с', '10 с']) {
        expect(find.text(label), findsOneWidget, reason: label);
      }
      expect(find.text('Предупреждать о расходе трафика'), findsOneWidget);
      expect(find.text('Объём быстрой проверки'), findsNothing);
      await tester.runAsync(() async {
        await tester.tap(find.text('10 с'));
        await Future.delayed(const Duration(milliseconds: 300));
      });
      await tester.pump();
      expect(state.speedSeconds, 10);
      await tester.runAsync(() async {
        await tester.tap(find.text('Быстрый'));
        await Future.delayed(const Duration(milliseconds: 300));
      });
      await tester.pump();
      expect(state.speedMode, 'quick');
      // The quick way has a volume and no warning of its own on the desktop.
      expect(find.text('Объём быстрой проверки'), findsOneWidget);
      expect(find.text('Предупреждать о расходе трафика'), findsNothing);
      expect(tester.takeException(), isNull);
      await tester.pump(const Duration(seconds: 10));
    });
  });
}
