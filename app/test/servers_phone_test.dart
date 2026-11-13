import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:coreshift/api/demo_backend.dart';
import 'package:coreshift/main.dart';
import 'package:coreshift/state/app_state.dart';
import 'package:coreshift/ui/widgets.dart';

/// The servers page on a phone: what stands above the servers, and the
/// toolbar's buttons.
void main() {
  const phone = Size(360, 780);

  Future<AppState> pumpApp(WidgetTester tester, {Map<String, dynamic>? prefs}) async {
    tester.view.physicalSize = phone;
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final state = AppState(DemoBackend(), prefs: prefs);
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
}
