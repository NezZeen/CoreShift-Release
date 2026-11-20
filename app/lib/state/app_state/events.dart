part of '../app_state.dart';

/// The ping cell's tooltip for the connected server the engine found silent.
String get _serverDownLatency => tr('app.server.latencyDown');

/// Что служба присылает событиями (Event.kind) и что из этого идёт в журнал, в тосты и уведомления.
extension AppStateEvents on AppState {
  void _onEvent(Event e) {
    final live = !e.time.isBefore(_liveSince);
    switch (e.kind) {
      case 'state':
        _stateChangedAt = e.time;
        if (e.state == 'connecting') {
          _healthFailing.clear();
          _healthStreak.clear();
          _directBlocked = false;
          _dnsDown = _dnsDownWhy = '';
          _dnsDownDismissed = false;
        }
        if (e.state != 'connected') _serverProblem = null;
        // A connection that ends is summed up, before the line that says
        // what comes next.
        // A replayed end is summed up once, whatever the traffic replayed.
        final ended = _sessionEnd(e);
        if (ended != null && !logs.any((l) => l.time.isAtSameMomentAs(e.time) && l.message.startsWith('${tr('app.session.label')}:'))) {
          _log(e.time, tr('app.src.service'), ended, LogLevel.info);
        }
        // Without a network the "network" event beside it says what goes on.
        if (e.state != 'no-network') {
          _log(
            e.time,
            tr('app.src.service'),
            _sessionStateText(e) + (e.error.isNotEmpty ? ': ${journalCodedError(e.code, e.args, e.error)}' : ''),
            e.state == 'failed' ? LogLevel.err : (e.state == 'connected' ? LogLevel.ok : LogLevel.info),
          );
        }
        _failedWith = e.state == 'failed' ? e.error : '';
        if (e.state == 'connecting') {
          latencies.clear();
          swaps = 0;
          speed.clear();
          sessionUp = sessionDown = 0;
          _statsBaseUp = _statsBaseDown = 0;
        }
        if (e.state == 'idle' || e.state == 'failed') speed.clear();
        if (e.state == 'idle') _statsSoon();
        // A core update found while a connection came up or went down
        // waits for it to settle.
        if ((e.state == 'idle' || e.state == 'connected') && live && coreUpdatesWaiting.isNotEmpty) Timer(const Duration(seconds: 2), installCoreUpdates);
        // Whether the VPN was up before it failed: it dropped, rather than
        // did not come up.
        if (e.state == 'connected') _upSinceConnect = true;
        if (e.state == 'idle') _upSinceConnect = false;
        if (e.state == 'failed') droppedAfterUp = _upSinceConnect;
        if (e.state == 'failed' && live) {
          final why = humanCodedError(e.code, e.args, e.error);
          toast(why, ToastKind.err, null, e.error.trim());
          _alerts.add(Alert(tr('app.alert.vpnDown'), why));
        }
        _statusSoon();
      case 'core-state':
        // Stopping reports no core: the whole chain is stopped.
        if (!e.probe) _log(e.time, e.core.isEmpty ? tr('app.src.cores') : e.core, AppState._coreStateText(e.reason), LogLevel.info);
        _statusSoon();
      case 'swap':
        swaps++;
        _log(e.time, tr('app.src.swap'), '${AppState.coreName(e.from)} → ${AppState.coreName(e.core)} (${AppState._reasonText(e.reason)})', LogLevel.swap);
        if (live) {
          final back = e.reason == 'return-to-primary';
          toast(
            back
                ? tr('app.swap.toastBack', {'core': AppState.coreName(e.core)})
                : tr('app.swap.toast', {'from': AppState.coreName(e.from), 'core': AppState.coreName(e.core)}),
            ToastKind.swap,
          );
          _alerts.add(
            back
                ? Alert(tr('app.swap.alertBack'), AppState.coreName(e.core))
                : Alert(
                    tr('app.swap.alertTitle'),
                    tr('app.swap.alertBody', {'from': AppState.coreName(e.from), 'reason': AppState._reasonText(e.reason), 'core': AppState.coreName(e.core)}),
                  ),
          );
        }
        _statusSoon();
      case 'no-better':
        // The engine now looks whether the server or the network is at
        // fault, and its "server" event says which.
        _log(e.time, e.core, tr('app.noBetter'), LogLevel.warn);
      case 'server':
        _onServerEvent(e, live);
      case 'direct':
        _onDirectEvent(e);
      case 'dns-direct':
        _onDnsDirectEvent(e);
      case 'failover':
        if (e.error.isNotEmpty) {
          _log(e.time, tr('app.src.failover'), tr('app.failover.none'), LogLevel.err);
          if (live) toast(tr('app.failover.noneToast'), ToastKind.err);
        } else {
          _log(e.time, tr('app.src.failover'), tr('app.failover.log', {'from': e.from, 'to': e.line}), LogLevel.swap);
          if (live) {
            toast(tr('app.failover.toast', {'from': e.from, 'to': e.line}), ToastKind.swap);
            _alerts.add(Alert(tr('app.failover.alertTitle'), tr('app.failover.alertBody', {'from': e.from, 'to': e.line})));
          }
        }
        _statusSoon();
      case 'core-failed':
        _log(e.time, e.core, tr('app.core.failed', {'reason': AppState._reasonText(e.reason), 'error': e.errorText}), LogLevel.err);
        _statusSoon();
      case 'core-restart':
        _log(e.time, e.core, tr(e.reason == 'exited' ? 'app.core.restartedExited' : 'app.core.restarted', {'error': e.errorText}), LogLevel.swap);
        _statusSoon();
      case 'health':
        if (e.probe) break;
        // While it fails the check repeats every few seconds: the log says
        // when it starts failing and when it works again.
        if (e.error.isNotEmpty) {
          if (_healthFailing.add(e.core)) _log(e.time, e.core, tr('app.health.failed', {'error': e.errorText}), LogLevel.warn);
          final streak = _healthStreak[e.core] = (_healthStreak[e.core] ?? 0) + 1;
          if (streak == 2) _notify();
        } else {
          if (_healthFailing.remove(e.core)) _log(e.time, e.core, tr('app.health.ok'), LogLevel.ok);
          _healthStreak.remove(e.core);
          latencies.add(e.latencyMs);
          if (latencies.length > 60) latencies.removeAt(0);
          _notify();
        }
      case 'log':
        // The TUN layer's output and its events are one source, «TUN».
        _log(e.time, e.source == 'tun' ? 'TUN' : e.source, e.lineText, _outputLevel(e.line), output: true);
      case 'app-update':
        _onAppUpdate(e, live);
      case 'tun' when e.reason == 'retry':
        // The failed attempt's own FATAL line is in the journal just above:
        // this one says the next attempt follows.
        _log(e.time, 'TUN', tr('app.tun.retry', {'delay': e.line, 'error': e.error}), LogLevel.warn);
      case 'tun' when e.reason == 'updated':
        // The desktop's TUN layer is a sing-box of its own: after the core,
        // it moves to an updated sing-box too, restarting the interface.
        _log(e.time, 'TUN', tr('app.tun.updated', {'version': e.line}), LogLevel.ok);
      case 'dns' when e.reason == 'network-changed':
        // The reconnect that follows says why it happens.
        _log(e.time, tr('app.src.network'), e.line.isNotEmpty ? e.lineText : AppState._layerText(e.kind, e.reason), LogLevel.swap);
        if (live) toast(tr('app.dns.networkChangedToast'));
      case 'dns' when e.reason == 'local-names':
        _log(e.time, 'DNS', e.lineText, LogLevel.info);
      case 'tun':
      case 'dns':
        _log(
          e.time,
          e.kind.toUpperCase(),
          e.error.isNotEmpty ? e.errorText : AppState._layerText(e.kind, e.reason),
          e.error.isNotEmpty ? LogLevel.warn : LogLevel.info,
        );
      case 'proxy':
        _log(e.time, tr('app.src.proxy'), e.error.isNotEmpty ? e.errorText : e.lineText, e.error.isNotEmpty ? LogLevel.warn : LogLevel.info);
      case 'action':
        // Why the connection changes, when not by the window's buttons:
        // Android's tile and notification, "Автозапуск", the service itself.
        // The service names its sources in Russian: the journal says them
        // in the app's language.
        final source = switch (e.source) {
          '' => tr('app.src.action'),
          'служба' => tr('app.src.service'),
          // "обновления": the mirror's line of services up to this one.
          'обновление' || 'обновления' => tr('state.src.update'),
          'подписка' => tr('app.src.subs'),
          _ => e.source,
        };
        _log(e.time, source, e.lineText, LogLevel.info);
      case 'error':
        // Services before 0.7.2 sent a failure twice: in the state and here.
        if (e.error == _failedWith) break;
        _log(e.time, tr('app.src.service'), journalError(e.error), LogLevel.err);
        if (live) toast(humanError(e.error), ToastKind.err, null, e.error.trim());
      case 'network':
        _onNetworkEvent(e, live);
      case 'netinfo':
        // Which network the connection runs over, and a move to another.
        _log(e.time, tr('app.src.network'), e.lineText, e.reason == 'changed' ? LogLevel.swap : LogLevel.info);
        // Pings measured on the other network say little about this one.
        if (e.reason == 'changed') latencyNetworkSince = e.time;
      case 'traffic':
        // Hidden, the samples come every few seconds: the graph, a sample a
        // second, keeps only the latest of them rather than squeezing
        // minutes into its two.
        if (!_shown.value && _sampleHidden && speed.isNotEmpty) speed.removeLast();
        _sampleHidden = !_shown.value;
        speed.add((e.upRate, e.downRate));
        if (speed.length > AppState.speedKeep) speed.removeRange(0, speed.length - AppState.speedKeep);
        sessionUp = e.up;
        sessionDown = e.down;
        if (_disposed) break;
        _speedNow.value++;
        if (_shown.value) {
          _traffic.value++;
        } else {
          _trafficMissed = true;
        }
      case 'cores' when e.reason == 'applied':
        _log(e.time, e.core, tr('app.cores.applied', {'version': e.line}), LogLevel.ok);
      case 'cores':
        _log(e.time, e.core, tr('app.cores.updated', {'version': e.line}), LogLevel.ok);
        _reloadInfo();
      case 'store':
        // Which subscription, by the name the user sees, and why in words;
        // the cause as it came where the words say less.
        if (e.error.isNotEmpty) {
          final name = subscriptionById(e.subscription)?.displayName ?? '';
          final why = errorClause(journalError(e.error));
          _log(
            e.time,
            tr('app.src.subs'),
            name.isEmpty ? tr('app.store.failed', {'error': why}) : tr('app.store.failedNamed', {'name': name, 'error': why}),
            LogLevel.warn,
          );
        }
        _reloadStore(e.reason);
      case 'options':
        _statusSoon();
      case 'latency':
        if (e.reason == 'started') {
          testingLatency = true;
          latencyDone = 0;
          _latencySeen.clear();
          latencyFrozen = Map.of(latency);
          // The engine counts the servers it tests (hidden ones are not);
          // an older one does not say.
          latencyTotal = e.total > 0
              ? e.total
              : subscriptions.where((s) => e.subscription.isEmpty || s.id == e.subscription).fold(0, (n, s) => n + s.nodes.length);
          _latencyNow();
        } else if (e.reason == 'finished') {
          testingLatency = false;
          latencyFrozen = null;
          // Stopped, the count stays where it got: the rest kept their
          // earlier results.
          if (e.line != 'stopped') latencyDone = latencyTotal;
          _latencyNow();
        } else if (e.fingerprint.isNotEmpty) {
          final key = '${e.subscription}/${e.fingerprint}';
          latency[key] = Latency(ms: e.latencyMs, error: e.error, core: e.core, method: e.method, errorCode: e.code, at: e.time);
          if (_latencySeen.add(key) && latencyDone < latencyTotal) latencyDone++;
          _latencyChanged();
        } else {
          _latencyNow();
        }
      case 'speedtest':
        _onSpeedEvent(e);
      case 'nodespeed':
        _onNodeSpeedEvent(e);
      case 'checkup':
        _onCheckupEvent(e);
      case 'rules':
        if (e.line == 'resolved') {
          // The name of a rule taken for a category of the base by its spelling.
          _log(e.time, tr('app.src.rules'), e.errorText, LogLevel.info);
        } else if (e.error.isNotEmpty) {
          _log(e.time, tr('app.src.rules'), e.errorText, LogLevel.warn);
          // Only the direct sets of the Russian preset failing changes much
          // at once. A set that was not updated ("kept"), damaged on disk or
          // not had from the chosen source (the copy built into CoreShift
          // takes its place) still works; without geosite-google the
          // built-in list keeps Google in the tunnel.
          const quiet = {'kept', 'damaged', 'fallback', 'pending'};
          if (live && e.line == 'skipped') {
            final why = switch (e.code) {
              'rules.skipped.missing' => tr('app.rules.why.missing'),
              'rules.skipped.ambiguous' => tr('app.rules.why.ambiguous'),
              'rules.skipped.empty' => tr('app.rules.why.empty'),
              _ => tr('app.rules.why.failed'),
            };
            final yet = e.code == 'rules.skipped.failed' || e.code == 'rules.skipped.pending' || e.code.isEmpty;
            toast(tr(yet ? 'app.rules.skippedYet' : 'app.rules.skipped', {'rule': e.reason, 'why': why}), ToastKind.err);
          } else if (live && !quiet.contains(e.line) && (e.reason == 'geosite-category-ru' || e.reason == 'geoip-ru')) {
            toast(tr('app.rules.geoFailed'), ToastKind.err);
          }
        } else {
          final line = tr(
            switch (e.line) {
              'updated' => 'app.rules.updated',
              'builtin' => 'app.rules.builtin',
              _ => 'app.rules.loaded',
            },
            {'rule': e.reason},
          );
          _log(e.time, tr('app.src.rules'), line, LogLevel.info);
        }
    }
  }

  /// A result of the latency test came in. The list redraws every row for
  /// it, and a test brings a result per server in a few seconds: the first
  /// result notifies at once, the rest within one pause, whose length grows
  /// with the list (a redraw of a thousand servers costs more than of ten).
  void _latencyChanged() {
    if (_disposed) return;
    if (_latencyTimer != null) {
      _latencyPending = true;
      return;
    }
    _notify();
    final pause = Duration(milliseconds: (150 + nodeCount).clamp(150, 1500));
    _latencyTimer = Timer(pause, () {
      _latencyTimer = null;
      if (_latencyPending && !_disposed) {
        _latencyPending = false;
        _latencyChanged();
      }
    });
  }

  /// The test starts or ends: the screen says so at once, with the results
  /// held back so far.
  void _latencyNow() {
    _latencyPending = false;
    _notify();
  }

  /// The device lost its network or got it back (engine/internal/service/
  /// netwatch.go): the journal says so in words, a toast too as it happens.
  void _onNetworkEvent(Event e, bool live) {
    final (text, level, note) = switch (e.reason) {
      'waiting' => (tr('app.net.waiting'), LogLevel.warn, tr('app.net.waitingToast')),
      'lost' => (tr('app.net.lost'), LogLevel.warn, tr('app.net.lostToast')),
      'back' => (tr('app.net.back'), LogLevel.ok, tr('app.net.backToast')),
      'reconnect' => (tr('app.net.reconnect'), LogLevel.swap, ''),
      _ => (e.line.isNotEmpty ? e.lineText : e.reason, LogLevel.info, ''),
    };
    _log(e.time, tr('app.src.network'), text, level);
    if (live && note.isNotEmpty) toast(note, level == LogLevel.ok ? ToastKind.ok : ToastKind.info);
    _statusSoon();
  }

  /// What the engine found when nothing got through: who is at fault
  /// (reason, see [Status.problem]), or that the server answers again.
  void _onServerEvent(Event e, bool live) {
    final sel = selection;
    final key = '${sel.subscription}/${sel.fingerprint}';
    final ours = sel.fingerprint.isNotEmpty && sel.name == e.from;
    if (e.reason == 'ok') {
      _serverProblem = null;
      // The mark below is taken back: the ping from before shows again.
      final l = latency[key];
      if (ours && l != null && l.error == _serverDownLatency) {
        if (l.ms > 0) {
          latency[key] = Latency(ms: l.ms, core: l.core, method: l.method, at: l.at);
        } else {
          latency.remove(key);
        }
      }
      _log(e.time, tr('app.src.server'), tr('app.server.ok', {'name': e.from}), LogLevel.ok);
      _notify();
      return;
    }
    // The list showed the server's ping from before it went silent: it says
    // what is known now instead.
    // The number is kept in it for the server's return.
    if (ours && e.reason == 'server-down') {
      final l = latency[key];
      latency[key] = Latency(ms: l?.ms ?? 0, error: _serverDownLatency, core: l?.core ?? '', method: l?.method ?? '', at: e.time);
    }
    _serverProblem = e.reason;
    final (title, body) = AppState.serverProblemText(e.reason, e.from);
    _log(e.time, tr('app.src.server'), '$title${e.line.isEmpty ? '' : ' (${e.lineText})'}', LogLevel.err);
    if (live) {
      toast(title, ToastKind.err);
      // Out of the window's sight: the desktop's tray, the phone's
      // notification, which opens the app where the banner offers the way out.
      _alerts.add(Alert(title, body));
      platform.notify(title, body);
    }
    _notify();
  }
}
