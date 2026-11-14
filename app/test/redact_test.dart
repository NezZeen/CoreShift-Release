import 'dart:io';

import 'package:flutter_test/flutter_test.dart';

import 'package:coreshift/api/demo_backend.dart';
import 'package:coreshift/api/models.dart';
import 'package:coreshift/state/app_state.dart';
import 'package:coreshift/state/redact.dart';

void main() {
  // The engine's table (engine/internal/redact): the copy and the service
  // hide the same.
  final probes = [
    for (final line in File('../engine/internal/redact/testdata/probes.tsv').readAsLinesSync())
      if (line.isNotEmpty && !line.startsWith('#')) line.split('\t'),
  ];

  test('the engine\'s probes: secrets hidden, what explains a failure kept', () {
    expect(probes.length, greaterThan(20));
    for (final p in probes) {
      final want = p[1] == '=' ? p[0] : p[1];
      expect(redactForSupport(p[0]), want, reason: p[0]);
      expect(redactForSupport(want), want, reason: 'twice: $want');
    }
  });

  test('sites are hidden on request, the server and file names stay', () {
    expect(
      hideSites('open connection to my-bank.example.ru:443 via vpn.example.net:443 (conn.go:12)', ['vpn.example.net']),
      'open connection to <site>:443 via vpn.example.net:443 (conn.go:12)',
    );
    expect(namesSite('dial tcp 203.0.113.9:443: i/o timeout'), isFalse);
    expect(namesSite('inbound connection to private-clinic.example:443'), isTrue);
  });

  test('the copied journal is redacted, the page is not', () {
    final state = AppState(DemoBackend());
    addTearDown(state.dispose);
    final t0 = DateTime(2026, 10, 5, 10);
    state.injectEvent(Event(time: t0, kind: 'state', state: 'connected', core: 'xray'));
    state.injectEvent(Event(time: t0, kind: 'log', source: 'tun', line: 'ERROR fetch https://panel.example/sub/SecretToken42: refused'));
    final copy = state.journalForSupport().join('\n');
    expect(copy, contains('https://panel.example/…'));
    expect(copy, isNot(contains('SecretToken42')));
    expect(state.logs.any((l) => l.message.contains('SecretToken42')), isTrue);
  });
}
