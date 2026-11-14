import 'package:flutter_test/flutter_test.dart';

import 'package:coreshift/api/demo_backend.dart';
import 'package:coreshift/api/models.dart';
import 'package:coreshift/state/app_state.dart';

/// «Другой сервер» on the banner of a server that does not answer offered
/// that very server as «Самый быстрый»: its ping was from before it went
/// down.
void main() {
  test('the fastest server is another one while the connected one is down', () async {
    final state = AppState(DemoBackend());
    state.start();
    // Loaded, and the event stream open (the demo replays an earlier
    // session into it, ending with the error): what the service says
    // before that is lost, and a slow machine fails the test.
    bool ready() => state.loaded && (state.backend is! DemoBackend || state.logs.any((l) => l.message.contains('502')));
    for (var i = 0; i < 750 && !ready(); i++) {
      await Future.delayed(const Duration(milliseconds: 20));
    }
    await state.testLatency();
    for (var i = 0; i < 100 && state.fastestNode() == null; i++) {
      await Future.delayed(const Duration(milliseconds: 50));
    }
    final fastest = state.fastestNode();
    expect(fastest, isNotNull);
    await state.connect(subscription: fastest!.$1.id, fingerprint: fastest.$2.fingerprint, name: fastest.$2.name);
    for (var i = 0; i < 100 && state.status.state != ConnState.connected; i++) {
      await Future.delayed(const Duration(milliseconds: 50));
    }
    expect(state.status.state, ConnState.connected);
    expect(state.fastestNode()?.$2.fingerprint, fastest.$2.fingerprint, reason: 'answering: it may stay the fastest');

    state.injectEvent(Event(time: DateTime.now(), kind: 'server', reason: 'server-down', from: state.status.node));
    expect(state.serverUnresponsive, isTrue);
    final other = state.fastestNode();
    expect(other, isNotNull);
    expect(other!.$2.fingerprint, isNot(fastest.$2.fingerprint));
    // The list no longer shows its ping from before.
    final key = '${fastest.$1.id}/${fastest.$2.fingerprint}';
    final before = state.latency[key];
    expect(state.latencyOf(fastest.$1.id, fastest.$2.fingerprint)?.ok, isFalse);

    state.injectEvent(Event(time: DateTime.now(), kind: 'server', reason: 'ok', from: state.status.node));
    expect(state.fastestNode()?.$2.fingerprint, fastest.$2.fingerprint);
    expect(state.latency[key]?.ok, isTrue, reason: 'back: its ping shows again');
    expect(state.latency[key]?.ms, before?.ms);
    await state.disconnect();
  });

  group('the fastest server', fastestRules);
}

Future<AppState> _loaded() async {
  final state = AppState(DemoBackend());
  state.start();
  // Loaded, and the event stream open (the demo replays an earlier
  // session into it, ending with the error): what the service says
  // before that is lost, and a slow machine fails the test.
  bool ready() => state.loaded && (state.backend is! DemoBackend || state.logs.any((l) => l.message.contains('502')));
  for (var i = 0; i < 750 && !ready(); i++) {
    await Future.delayed(const Duration(milliseconds: 20));
  }
  return state;
}

/// «Самый быстрый» and the latency test, round 7 of the QA: what a port that
/// answers is worth, results that grew old, a test stopped midway.
void fastestRules() {
  late AppState state;
  late List<(Subscription, NodeView)> usable;
  setUp(() async {
    state = await _loaded();
    usable = [
      for (final sub in state.subscriptions)
        for (final n in sub.nodes)
          if (n.cores.isNotEmpty) (sub, n),
    ];
    state.latency.clear();
  });
  String key((Subscription, NodeView) r) => '${r.$1.id}/${r.$2.fingerprint}';

  test('a server tested through itself beats a port that answers faster', () {
    final now = DateTime.now();
    state.latency[key(usable[0])] = Latency(ms: 15, method: 'tcp', at: now);
    state.latency[key(usable[1])] = Latency(ms: 140, method: 'proxy', at: now);
    expect(state.fastestNode()?.$2.fingerprint, usable[1].$2.fingerprint);
    // With none tested through itself, the port's is what there is.
    state.latency.remove(key(usable[1]));
    expect(state.fastestNode()?.$2.fingerprint, usable[0].$2.fingerprint);
  });

  test('an old result, or one from another network, is not the fastest', () {
    final now = DateTime.now();
    state.latency[key(usable[0])] = Latency(ms: 20, method: 'proxy', at: now.subtract(const Duration(hours: 2)));
    state.latency[key(usable[1])] = Latency(ms: 300, method: 'proxy', at: now);
    expect(state.fastestNode()?.$2.fingerprint, usable[1].$2.fingerprint);
    state.injectEvent(Event(time: now.add(const Duration(seconds: 1)), kind: 'netinfo', reason: 'changed', line: 'Wi-Fi'));
    expect(state.fastestNode(), isNull, reason: 'measured on the network before');
    expect(state.latencyStale(usable[1].$1.id, usable[1].$2.fingerprint), isTrue);
  });

  test('a stopped test leaves the count where it got, and the list order held', () {
    final r = usable[0];
    state.latency[key(r)] = Latency(ms: 99, method: 'proxy', at: DateTime.now());
    state.injectEvent(Event(time: DateTime.now(), kind: 'latency', reason: 'started', total: 10));
    expect(state.latencyTotal, 10);
    expect(state.latencyFrozen?[key(r)]?.ms, 99);
    state.injectEvent(Event(time: DateTime.now(), kind: 'latency', subscription: r.$1.id, fingerprint: r.$2.fingerprint, latencyMs: 40, method: 'proxy'));
    // Told twice (the error, then why): counted once.
    state.injectEvent(Event(time: DateTime.now(), kind: 'latency', subscription: r.$1.id, fingerprint: r.$2.fingerprint, latencyMs: 41, method: 'proxy'));
    expect(state.latencyDone, 1);
    expect(state.latencyFrozen?[key(r)]?.ms, 99, reason: 'the order the list keeps while the test runs');
    expect(state.latencyOf(r.$1.id, r.$2.fingerprint)?.ms, 41);
    state.injectEvent(Event(time: DateTime.now(), kind: 'latency', reason: 'finished', line: 'stopped'));
    expect(state.latencyDone, 1);
    expect(state.latencyFrozen, isNull);
    expect(state.testingLatency, isFalse);
  });

  test('the selected server a few milliseconds behind stays the fastest', () async {
    final now = DateTime.now();
    final (sub, n) = usable[1];
    await state.selectNode(sub.id, n.fingerprint, n.name);
    state.latency[key(usable[0])] = Latency(ms: 100, method: 'proxy', at: now);
    state.latency[key(usable[1])] = Latency(ms: 105, method: 'proxy', at: now);
    expect(state.fastestNode()?.$2.fingerprint, n.fingerprint, reason: '5 ms are not worth a reconnect');
    state.latency[key(usable[1])] = Latency(ms: 160, method: 'proxy', at: now);
    expect(state.fastestNode()?.$2.fingerprint, usable[0].$2.fingerprint);
  });

  test('a failure carries its kind, said in the app\'s language', () {
    final r = usable[0];
    state.injectEvent(
      Event(
        time: DateTime.now(),
        kind: 'latency',
        subscription: r.$1.id,
        fingerprint: r.$2.fingerprint,
        method: 'proxy',
        error: 'proxy: …',
        code: 'latency.port_open',
      ),
    );
    final l = state.latencyOf(r.$1.id, r.$2.fingerprint)!;
    expect(l.ok, isFalse);
    expect(l.errorCode, 'latency.port_open');
    expect(l.errorLabel, isNot(contains('proxy')));
  });
}
