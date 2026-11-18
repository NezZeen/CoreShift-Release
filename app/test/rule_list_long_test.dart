import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:coreshift/api/demo_backend.dart';
import 'package:coreshift/main.dart';
import 'package:coreshift/state/app_state.dart';

/// A list of sites pasted from elsewhere, thousands long: two thousand chips
/// took seven seconds to open and two at every notification of the app. The
/// first 150 are shown, more on request, and the chips are built again only
/// when the list changes.
void main() {
  testWidgets('two thousand sites: 150 shown, more on request, each removable', (tester) async {
    tester.view.physicalSize = const Size(1400, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final state = AppState(DemoBackend());
    await tester.runAsync(() async {
      state.start();
      for (var i = 0; i < 100 && !state.loaded; i++) {
        await Future.delayed(const Duration(milliseconds: 20));
      }
      await state.updateSettings((x) => x['routing']['direct_domains'] = [for (var i = 0; i < 2000; i++) 'site$i.example.com']);
    });
    await tester.pumpWidget(CoreShiftApp(state: state));
    await tester.pump();
    await tester.tap(find.text('Правила').first);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 300));

    Finder site(int i) => find.text('site$i.example.com', skipOffstage: false);
    expect(site(0), findsOneWidget);
    expect(site(149), findsOneWidget);
    expect(site(150), findsNothing);
    final more = find.byKey(const ValueKey('list-more'), skipOffstage: false);
    expect(find.descendant(of: more, matching: find.text('Показать ещё 500 (скрыто 1850)')), findsOneWidget);

    // A notification of the app leaves the chips as they were built.
    final chip = tester.element(site(3));
    state.toast('ping');
    await tester.pump();
    expect(tester.element(site(3)), same(chip));

    await tester.ensureVisible(more);
    await tester.pump();
    await tester.tap(more);
    await tester.pump();
    expect(site(649), findsOneWidget);
    expect(site(650), findsNothing);

    // The cross on a chip removes that site, the others stay.
    final close = find.descendant(
      of: find.ancestor(of: site(5), matching: find.byType(Container)).first,
      matching: find.byIcon(Icons.close),
    );
    await tester.ensureVisible(close);
    await tester.pump();
    await tester.runAsync(() async {
      await tester.tap(close);
      await Future.delayed(const Duration(milliseconds: 200));
    });
    await tester.pump();
    final left = state.setting<List>('routing.direct_domains', const []);
    expect(left.length, 1999);
    expect(left, isNot(contains('site5.example.com')));
    expect(site(5), findsNothing);
    expect(site(6), findsOneWidget);
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 8));
  });
}
