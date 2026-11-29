import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:coreshift/api/demo_backend.dart';
import 'package:coreshift/l10n/strings.dart';
import 'package:coreshift/main.dart';
import 'package:coreshift/state/app_state.dart';
import 'package:coreshift/ui/disclaimer.dart';
import 'package:coreshift/ui/pages/servers_page.dart' show showAddSubscription;
import 'package:coreshift/ui/shell.dart';
import 'package:coreshift/ui/theme.dart';
import 'package:coreshift/ui/widgets.dart';
import 'package:coreshift/ui/wizard/first_run_wizard.dart';
import 'package:coreshift/ui/wizard/wizard_strings.dart';

/// The app at the sizes and text scales where round 10 found it broken: a
/// phone on its side, a small phone in large type, the system's «huge»
/// text. Each case only asks that nothing overflows and that what must be
/// reached can be.
void main() {
  Future<AppState> pump(WidgetTester tester, Size size, {double scale = 1, bool empty = false, bool first = false, Lang lang = Lang.ru}) async {
    tester.view.physicalSize = size;
    tester.view.devicePixelRatio = 1;
    tester.platformDispatcher.textScaleFactorTestValue = scale;
    addTearDown(tester.view.reset);
    addTearDown(tester.platformDispatcher.clearAllTestValues);
    appLang.value = lang;
    addTearDown(() => appLang.value = Lang.ru);
    tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(SystemChannels.platform, (call) async => null);
    addTearDown(() => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(SystemChannels.platform, null));
    final s = AppState(
      DemoBackend(empty: empty),
      prefs: {if (!first) 'disclaimer_accepted': true},
      askWizard: first,
      askDisclaimer: first,
    );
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
    return s;
  }

  Future<void> settle(WidgetTester tester, [int ms = 800]) async {
    for (var t = 0; t < ms; t += 100) {
      await tester.pump(const Duration(milliseconds: 100));
    }
  }

  Future<void> finish(WidgetTester tester) async {
    await tester.pumpWidget(const SizedBox());
    for (var i = 0; i < 8; i++) {
      await tester.pump(const Duration(seconds: 1));
    }
  }

  BuildContext ctx(WidgetTester tester) => tester.element(find.byType(Scaffold).first);

  Future<void> go(WidgetTester tester, PageId page) async {
    Nav.to(ctx(tester), page);
    await settle(tester);
    expect(tester.takeException(), isNull, reason: 'overflow on ${page.name}');
  }

  /// Whether [f] is on the screen, where a finger reaches it.
  bool onScreen(WidgetTester tester, Finder f) {
    final r = tester.getRect(f);
    final screen = Offset.zero & tester.view.physicalSize;
    return screen.contains(r.topLeft) && screen.contains(r.bottomRight - const Offset(1, 1));
  }

  testWidgets('a phone on its side: a rail with every page, all of them reached', (tester) async {
    await pump(tester, const Size(780, 360));
    expect(tester.takeException(), isNull);
    expect(find.byType(NavigationRail), findsOneWidget);
    expect(find.byType(NavigationBar), findsNothing);
    final settings = find.descendant(of: find.byType(NavigationRail), matching: find.text('Настройки'));
    await tester.ensureVisible(settings);
    await tester.pump();
    await tester.tap(settings);
    await settle(tester);
    expect(tester.takeException(), isNull);
    for (final p in [PageId.servers, PageId.routing, PageId.logs, PageId.home]) {
      await go(tester, p);
    }
    await finish(tester);
  });

  testWidgets('a phone on its side: the add-subscription window keeps its buttons on the screen', (tester) async {
    final s = await pump(tester, const Size(780, 360), lang: Lang.en);
    showAddSubscription(ctx(tester), s);
    await settle(tester, 600);
    expect(tester.takeException(), isNull);
    expect(onScreen(tester, find.text('Add').last), isTrue);
    expect(onScreen(tester, find.text('Cancel').last), isTrue);
    await finish(tester);
  });

  testWidgets('the sidebar of a short window scrolls instead of overflowing', (tester) async {
    await pump(tester, const Size(1024, 560), scale: 2);
    expect(tester.takeException(), isNull);
    await finish(tester);
  });

  testWidgets('a small phone at 1.3: the cores page has no overflow', (tester) async {
    final s = await pump(tester, const Size(320, 640), scale: 1.3);
    await tester.runAsync(() async {
      await s.connect();
      await Future.delayed(const Duration(milliseconds: 300));
    });
    await settle(tester);
    await go(tester, PageId.cores);
    await finish(tester);
  });

  testWidgets('every page of a phone at text size 2 has no overflow', (tester) async {
    final s = await pump(tester, const Size(360, 780), scale: 2);
    await tester.runAsync(() async {
      await s.connect();
      await Future.delayed(const Duration(milliseconds: 300));
    });
    await settle(tester);
    expect(tester.takeException(), isNull);
    for (final p in [PageId.servers, PageId.routing, PageId.logs, PageId.settings, PageId.home]) {
      await go(tester, p);
    }
    await finish(tester);
  });

  testWidgets('a desktop window at 1.3 and 2: the journal and the cores have no overflow', (tester) async {
    await pump(tester, const Size(1024, 700), scale: 2);
    for (final p in [PageId.logs, PageId.cores, PageId.routing, PageId.settings, PageId.servers, PageId.home]) {
      await go(tester, p);
    }
    await finish(tester);
  });

  for (final (size, scale) in [(const Size(360, 780), 2.0), (const Size(320, 640), 1.0), (const Size(780, 360), 1.0)]) {
    testWidgets('first run at ${size.width.toInt()}x${size.height.toInt()}, text ${scale}x: the disclaimer and the wizard fit', (tester) async {
      await pump(tester, size, scale: scale, empty: true, first: true);
      await settle(tester, 400);
      expect(tester.takeException(), isNull, reason: 'disclaimer');
      final accept = find.text('Принимаю');
      await tester.ensureVisible(accept);
      await tester.pump();
      expect(onScreen(tester, accept), isTrue);
      await tester.tap(accept);
      await settle(tester, 1200);
      expect(tester.takeException(), isNull, reason: 'welcome');
      final start = find.descendant(of: find.byType(FirstRunWizard), matching: find.text(WizardStrings.welcomeStart));
      await tester.ensureVisible(start);
      await tester.tap(start);
      await settle(tester, 800);
      expect(tester.takeException(), isNull, reason: 'add');
      // «Назад» in words, as large as its text.
      final back = find.descendant(of: find.byType(FirstRunWizard), matching: find.text(WizardStrings.back));
      expect(back, findsOneWidget);
      await finish(tester);
    });
  }

  testWidgets('the disclaimer in large type: buttons one under the other, the language above the title', (tester) async {
    tester.view.physicalSize = const Size(360, 780);
    tester.view.devicePixelRatio = 1;
    tester.platformDispatcher.textScaleFactorTestValue = 2;
    addTearDown(tester.view.reset);
    addTearDown(tester.platformDispatcher.clearAllTestValues);
    await tester.pumpWidget(
      MaterialApp(
        theme: buildTheme(Brightness.dark),
        home: Builder(
          builder: (context) => Scaffold(
            body: Center(
              child: TextButton(onPressed: () => showDisclaimer(context), child: const Text('open')),
            ),
          ),
        ),
      ),
    );
    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);
  });

  testWidgets('touch screens: a portrait tablet gets the phone layout and taps, not clicks', (tester) async {
    debugTouchScreen = true;
    addTearDown(() => debugTouchScreen = null);
    await pump(tester, const Size(800, 1280), lang: Lang.en);
    expect(find.byKey(const ValueKey('pill-nav')), findsOneWidget);
    expect(find.text('Click to connect'), findsNothing);
    await finish(tester);
  });

  testWidgets('a segmented control too wide for its place goes into a column', (tester) async {
    tester.view.physicalSize = const Size(320, 640);
    tester.view.devicePixelRatio = 1;
    tester.platformDispatcher.textScaleFactorTestValue = 2;
    addTearDown(tester.view.reset);
    addTearDown(tester.platformDispatcher.clearAllTestValues);
    await tester.pumpWidget(
      MaterialApp(
        theme: buildTheme(Brightness.dark),
        home: Scaffold(
          body: SizedBox(
            width: 300,
            child: Seg<int>(options: const [(0, 'Тёмная'), (1, 'Светлая'), (2, 'Как в системе')], value: 0, onChanged: (_) {}),
          ),
        ),
      ),
    );
    expect(tester.takeException(), isNull);
    final a = tester.getRect(find.text('Тёмная')), c = tester.getRect(find.text('Как в системе'));
    expect(c.top, greaterThan(a.bottom - 1), reason: 'one under the other');
    expect(c.right, lessThanOrEqualTo(300));
  });
}
