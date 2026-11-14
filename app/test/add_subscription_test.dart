import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:coreshift/api/demo_backend.dart';
import 'package:coreshift/main.dart';
import 'package:coreshift/state/app_state.dart';
import 'package:coreshift/ui/pages/servers_page.dart';

/// The add dialog: what it says of the text in its field before it is sent,
/// and what the service says after.
void main() {
  test('the field tells a link from server links, content and other text', () {
    expect(addSourceKind(''), AddSource.empty);
    expect(addSourceKind('  https://sub.example.com/abc  '), AddSource.link);
    expect(addSourceKind('vless://uuid@a.example:443#A\ntrojan://p@b.example:443#B'), AddSource.servers);
    expect(serverLinkCount('vless://uuid@a.example:443#A\nhy2://p@b.example:443#B\nftp://c'), 2);
    expect(addSourceKind('proxies:\n  - name: a'), AddSource.content);
    expect(addSourceKind('{"outbounds": []}'), AddSource.content);
    expect(addSourceKind('dmxlc3M6Ly91dWlkQGEuZXhhbXBsZS5jb206NDQz'), AddSource.content);
    // A bot's message copied whole, a scheme the service does not read.
    expect(addSourceKind('привет это не ссылка'), AddSource.unknown);
    expect(addSourceKind('Ваша подписка: смотрите в личном кабинете'), AddSource.unknown);
    expect(addSourceKind('ftp://example.test/sub'), AddSource.unknown);
  });

  Future<AppState> pumpApp(WidgetTester tester) async {
    tester.view.physicalSize = const Size(390, 844);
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
    state.latencyAutoTested = true;
    await tester.pumpWidget(CoreShiftApp(state: state));
    await tester.pump();
    await tester.tap(find.descendant(of: find.byType(NavigationBar), matching: find.text('Серверы')));
    await tester.pumpAndSettle();
    await tester.tap(find.byIcon(Icons.add).first);
    await tester.pumpAndSettle();
    return state;
  }

  Finder field() => find.descendant(of: find.byType(Dialog), matching: find.byType(TextField)).first;

  Future<void> submit(WidgetTester tester) async {
    await tester.tap(find.descendant(of: find.byType(Dialog), matching: find.text('Добавить')).last);
    for (var i = 0; i < 10; i++) {
      await tester.runAsync(() => Future.delayed(const Duration(milliseconds: 100)));
      await tester.pump(const Duration(milliseconds: 100));
    }
  }

  testWidgets('text that is not a link is said so at once, and the service’s answer is in Russian', (tester) async {
    await pumpApp(tester);
    expect(find.text('Вставьте ссылку, чтобы добавить'), findsOneWidget, reason: 'why «Добавить» cannot be pressed');

    await tester.enterText(field(), 'привет это не ссылка');
    await tester.pump();
    expect(find.textContaining('Это не похоже на ссылку'), findsOneWidget);
    expect(find.textContaining('содержимое подписки'), findsNothing);

    await submit(tester);
    expect(find.text('В подписке нет серверов, которые понимает CoreShift.'), findsOneWidget);
    expect(find.textContaining('no nodes'), findsNothing);

    await tester.enterText(field(), 'ftp://example.test/sub');
    await tester.pump();
    expect(find.textContaining('Это не похоже на ссылку'), findsOneWidget);
    await submit(tester);
    expect(find.text('В подписке нет серверов, которые понимает CoreShift.'), findsOneWidget, reason: 'ftp:// is no server');
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 10));
  });

  testWidgets('a pasted server is counted as a person would say it', (tester) async {
    final state = await pumpApp(tester);
    await tester.enterText(field(), 'vless://uuid@a.example:443#Мой');
    await tester.pump();
    expect(find.textContaining('Серверов в тексте: 1'), findsOneWidget);
    await tester.tap(find.text('Отмена'));
    await tester.pumpAndSettle();
    String? err;
    await tester.runAsync(() async => err = await state.addSubscription(source: 'vless://uuid@a.example:443#Мой\ntrojan://p@b.example:443#Ещё'));
    expect(err, isNull);
    expect(state.toasts.map((t) => t.message), contains(matches(RegExp(r'^Добавлено 2 сервера в «'))));
    expect(tester.takeException(), isNull);
    await tester.pump(const Duration(seconds: 10));
  });
}
