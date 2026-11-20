import 'package:flutter_test/flutter_test.dart';

import 'package:coreshift/api/demo_backend.dart';
import 'package:coreshift/api/models.dart';
import 'package:coreshift/state/app_state.dart';

void main() {
  test('the journal\'s own lines come back at the next run, the cores\' output does not', () async {
    String? file;
    final first = AppState(DemoBackend(), journalKeeper: (text) async => file = text);
    final t = DateTime.now().subtract(const Duration(minutes: 5));
    first.injectEvent(Event(time: t, kind: 'error', error: 'no route to host'));
    first.injectEvent(Event(time: t.add(const Duration(seconds: 1)), kind: 'log', source: 'xray', line: 'INFO opened my-bank.example'));
    first.logAppError(StateError('a widget broke'), StackTrace.current);
    // An error of the app is written at once: the app may not live longer.
    expect(file, contains('a widget broke'));
    first.dispose();
    expect(file, contains('no route to host'));
    expect(file, isNot(contains('my-bank.example')));

    final second = AppState(DemoBackend(), keptJournal: file);
    addTearDown(second.dispose);
    expect(second.logs.where((l) => l.message.contains('a widget broke')), hasLength(1));
    final kept = second.logs.where((l) => l.message.contains('no route to host')).toList();
    expect(kept, hasLength(1));
    expect(kept.single.level, LogLevel.err);
    expect(kept.single.time, t);
    // The service replays the same event: the line is there once.
    second.injectEvent(Event(time: t, kind: 'error', error: 'no route to host'));
    expect(second.logs.where((l) => l.message.contains('no route to host')), hasLength(1));
  });

  test('the kept journal has no secrets: the file is an ordinary one', () {
    String? file;
    final state = AppState(DemoBackend(), journalKeeper: (text) async => file = text);
    state.logAppError(StateError('could not add https://panel.example.com/api/sub/a1b2c3d4e5f6a7b8c9d0 password=hunter22'), null);
    state.dispose();
    expect(file, contains('panel.example.com'));
    expect(file, isNot(contains('a1b2c3d4e5f6a7b8c9d0')));
    expect(file, isNot(contains('hunter22')));
  });

  test('a kept journal that does not read, and lines of over a week ago, are left out', () {
    final old = DateTime.now().subtract(const Duration(days: 8)).microsecondsSinceEpoch;
    final now = DateTime.now().microsecondsSinceEpoch;
    final state = AppState(
      DemoBackend(),
      keptJournal: '{"t":$old,"s":"служба","m":"old line","l":"info"}\nnot json\n{"t":$now,"s":"служба","m":"new line","l":"warn"}\n{"t":"x"}',
    );
    addTearDown(state.dispose);
    expect(state.logs.map((l) => l.message), ['new line']);
    expect(state.logs.single.level, LogLevel.warn);
  });

  test('no more than the latest lines are kept', () {
    String? file;
    final state = AppState(DemoBackend(), journalKeeper: (text) async => file = text);
    final t = DateTime.now().subtract(const Duration(hours: 1));
    for (var i = 0; i < AppState.journalKeepLines + 50; i++) {
      state.injectEvent(
        Event(
          time: t.add(Duration(seconds: i)),
          kind: 'error',
          error: 'failure number $i.',
        ),
      );
    }
    state.dispose();
    final rows = file!.split('\n');
    expect(rows, hasLength(AppState.journalKeepLines));
    expect(rows.last, contains('failure number ${AppState.journalKeepLines + 49}.'));
    expect(file, isNot(contains('failure number 49.')));
  });
}
