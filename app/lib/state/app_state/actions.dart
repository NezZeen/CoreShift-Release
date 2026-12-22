part of '../app_state.dart';

/// What the cores printed this long before a failure, and after it, goes
/// into the copied journal whatever its level.
const _nearFailureBefore = Duration(seconds: 10);
const _nearFailureAfter = Duration(seconds: 2);

/// A warning or an error in the formats of Xray ("[Warning]", "[Error]"),
/// sing-box ("WARN", "ERROR", "FATAL") and mihomo ("level=warning"); the
/// Go runtime's "panic:" too.
final _outputWarnRe = RegExp(r'\[(warning|error)\]|\b(warn|warning|error|fatal|panic)\b|level=(warn|warning|error|fatal)', caseSensitive: false);
bool _outputWarns(String line) => _outputWarnRe.hasMatch(line);

/// What a core prints every time it starts: its banner, the config it
/// reads, that it started. Xray says the last as a warning.
final _startupRes = [
  RegExp(r'^Xray \S+ \(Xray, Penetrates Everything\.\)'),
  RegExp(r'^A unified platform for anti-censorship\.?$'),
  RegExp(r'infra/conf/serial: Reading config:'),
  RegExp(r'core: Xray \S+ started'),
  RegExp(r'sing-box started \('),
  RegExp(r'Start initial configuration in progress|Initial configuration complete'),
];
bool _startupLine(String line) => _startupRes.any((re) => re.hasMatch(line));

/// The level of a line a core or the TUN layer printed. The service spells
/// it as sing-box does at the start of the line, "ERROR …", "WARN …", for
/// every core; an older service passed Xray's "[Warning]" and
/// mihomo's "level=warning" on as printed. Start-up lines are no news, even
/// the one Xray prints as a warning.
final _outputErrRe = RegExp(r'^(ERROR|FATAL|PANIC)\b|^panic:|\[Error\]|level=(error|fatal|panic)\b');
final _outputWarnLevelRe = RegExp(r'^WARN\b|\[Warning\]|level=warn(ing)?\b');
LogLevel _outputLevel(String line) {
  if (_outputErrRe.hasMatch(line)) return LogLevel.err;
  if (_outputWarnLevelRe.hasMatch(line)) return _startupLine(line) ? LogLevel.info : LogLevel.warn;
  return LogLevel.info;
}

String _two(int n) => n.toString().padLeft(2, '0');
String _clock(DateTime t) => '${_two(t.hour)}:${_two(t.minute)}:${_two(t.second)}';
String _date(DateTime t) => '${t.year}-${_two(t.month)}-${_two(t.day)}';
String _dateTime(DateTime t) => '${_date(t)} ${_clock(t)}';

/// The zone of [t] as UTC+3, UTC+5:30, UTC−4 or UTC.
String _zone(DateTime t) {
  final o = t.timeZoneOffset;
  if (o == Duration.zero) return 'UTC';
  final m = o.inMinutes.abs();
  return 'UTC${o.isNegative ? '−' : '+'}${m ~/ 60}${m % 60 == 0 ? '' : ':${_two(m % 60)}'}';
}

/// What the app does on the user's behalf: connecting, subscriptions, settings,
/// cores, the leak test. Kept apart from the state it works on.
extension AppStateActions on AppState {
  // ---------------------------------------------------------------- actions

  Future<void> toggleConnect() => status.active ? disconnect() : connect();

  /// The first lines of a copied journal: which versions, which system and
  /// how CoreShift is set up. No servers' addresses or subscription links.
  List<String> diagnosticsHeader() {
    String on(String path) => tr(setting(path, false) ? 'app.diag.yes' : 'app.diag.no');
    final cores = setting('cores.mode', 'auto') == 'manual'
        ? tr('app.diag.manual', {'core': setting('cores.manual', '')})
        : tr('app.diag.autoSwap', {'priority': (settings['cores']?['priority'] as List?)?.join(' → ') ?? ''});
    return [
      tr('app.diag.app', {
        'app': version.label,
        'appCommit': version.commit.isEmpty ? '—' : version.commit,
        'service': info.buildVersion.label,
        'serviceCommit': info.commit.isEmpty ? '—' : info.commit,
      }),
      tr('app.diag.system', {'os': platform.osDescription}),
      tr('app.diag.mode', {
        'mode': setting('tun', false) ? tr('app.diag.modeAll') : _proxyModeName,
        'cores': cores,
        'routes': tr(setting('routing.mode', 'all') == 'selected' ? 'app.diag.routesSelected' : 'app.session.routeAll'),
        'russia': on('routing.russia_direct'),
        'ipv6': on('ipv6'),
        'fakeIp': on('dns.fake_ip'),
      }),
      tr('app.diag.now', {'state': AppState._stateText(status.state.name)}) +
          (status.core.isEmpty ? '' : ' ${tr('app.diag.via', {'core': status.core})}') +
          (selection.name.isEmpty ? '' : ', ${tr('app.diag.server', {'name': selection.name})}'),
      tr('app.diag.time', {'time': _dateTime(DateTime.now()), 'zone': _zone(DateTime.now())}),
      '',
    ];
  }

  /// The journal for support, on the clipboard and as a file to send: a
  /// desktop saves it to Downloads, Android hands it to «Отправить»
  /// from its private cache, saving nothing in shared storage.
  /// Returns where the file is, null when none was saved.
  /// [before] goes first, a checkup's report; [kind] names the file.
  /// [hideSites]: the names of the sites in the cores' and the TUN layer's
  /// lines become `<site>`, the server's stays ([journalNamesSites]).
  Future<String?> copyJournal({List<String> before = const [], String kind = 'log', bool hideSites = false}) async {
    final text = [...before, ...journalForSupport(hideSites: hideSites)].join('\n');
    // Not waited for: the file need not wait on the clipboard.
    unawaited(Clipboard.setData(ClipboardData(text: text)));
    final save = journalSaver;
    if (save == null) return null;
    final t = DateTime.now();
    String two(int n) => n.toString().padLeft(2, '0');
    final name = 'CoreShift-${version.version}-$kind-${t.year}-${two(t.month)}-${two(t.day)}_${two(t.hour)}-${two(t.minute)}.txt';
    try {
      return await save(name, '$text\n');
    } catch (e) {
      toast(tr('app.journal.fileFailed', {'error': humanApiError(e)}), ToastKind.err);
      return null;
    }
  }

  /// The journal as «Копировать» puts it on the clipboard for support: the
  /// header, every event, and of what the cores and the TUN layer print
  /// themselves only warnings and errors, plus everything they printed
  /// around a failure. Their start-up lines are left out: the banner, the
  /// config's path, "started"; the header has the versions. A line with the
  /// date and the zone starts each day. [hideSites]: see [copyJournal].
  List<String> journalForSupport({bool hideSites = false}) {
    final keep = _serverHosts();
    String? day;
    return [
      ...diagnosticsHeader(),
      for (final l in _supportLines()) ...[
        if (_date(l.time) != day) '— ${day = _date(l.time)} (${_zone(l.time)}) —',
        '${_clock(l.time)}  ${l.source}  ${_supportText(l, hideSites ? keep : null)}',
      ],
    ];
  }

  /// Whether the journal copied for support names sites the user opened: the
  /// cores' and the TUN layer's lines do, «Подробно» most of all. The app
  /// asks before copying them.
  bool journalNamesSites() {
    final keep = _serverHosts();
    return _supportLines().any((l) => l.output && namesSite(redactForSupport(l.message), keep));
  }

  String _supportText(LogLine l, List<String>? hideSitesBut) {
    final text = redactForSupport(l.message);
    return hideSitesBut != null && l.output ? hideSites(text, hideSitesBut) : text;
  }

  /// The hosts of the selected server and of the subscriptions' panels:
  /// they stay where the sites are hidden, they explain a failure.
  List<String> _serverHosts() => [
    for (final sub in subscriptions) ...[
      if (Uri.tryParse(sub.url)?.host case final h? when h.isNotEmpty) h,
      if (sub.id == selection.subscription)
        for (final n in sub.nodes)
          if (n.fingerprint == selection.fingerprint && n.server.isNotEmpty) n.server,
    ],
  ];

  /// The lines [journalForSupport] keeps.
  Iterable<LogLine> _supportLines() {
    final failures = [
      for (final l in logs)
        if (!l.output && (l.level == LogLevel.err || l.level == LogLevel.swap)) l.time,
    ];
    // The journal is in time order: the failures are looked at from the
    // first that has not ended its window yet, not from the start each time.
    var next = 0;
    bool nearFailure(DateTime t) {
      while (next < failures.length && t.isAfter(failures[next].add(_nearFailureAfter))) {
        next++;
      }
      return next < failures.length && !t.isBefore(failures[next].subtract(_nearFailureBefore));
    }

    return [
      for (final l in logs)
        if (!l.output || (!_startupLine(l.message) && (_outputWarns(l.message) || nearFailure(l.time)))) l,
    ];
  }

  /// Notes what the user did, so a journal copied from another computer
  /// says why the connection changed.
  void _logAction(String text) => _log(DateTime.now(), tr('app.src.action'), text, LogLevel.info);

  /// Android asks the user once before the app may run a VPN. A refusal goes
  /// into the journal with what to do, and the home page offers Android's VPN
  /// settings ([vpnBlocked]): with another app as the "always-on" VPN,
  /// Android refuses at once without asking, and each press of «Подключить»
  /// used to leave only "действие подключить" in the journal.
  Future<bool> _vpnAllowed() async {
    if (!setting('tun', false)) return true;
    final ask = vpnConsent ?? (backend is DemoBackend ? null : platform.prepareVpn);
    if (ask == null) return true;
    final consent = await ask();
    if (consent == platform.VpnConsent.granted) {
      vpnRefusal = null;
      return true;
    }
    final text = vpnRefusedText(unasked: consent == platform.VpnConsent.unasked);
    _log(DateTime.now(), 'VPN', text.journal, LogLevel.err);
    vpnRefusal = consent;
    toast(text.toast, ToastKind.err);
    return false;
  }

  /// Opens Android's VPN settings, where another app's "always-on" VPN is
  /// turned off.
  Future<void> openVpnSettings() async {
    if (await (vpnSettingsOpener ?? platform.openVpnSettings)()) return;
    toast(tr('app.vpnSettings.failed'), ToastKind.err);
  }

  /// Puts away the home page's notice of a refused VPN.
  void dismissVpnRefusal() {
    vpnRefusal = null;
    _notify();
  }

  /// [_act] for connecting: a connection that failed (502) is said by the
  /// service's state event too, which comes with its code and with the
  /// home page's state; the answer's toast waits a moment for it, to show
  /// one toast in the app's language rather than two.
  Future<void> _connectAct(Future<void> Function() f) async {
    try {
      await f();
    } catch (e) {
      _failed(e, delay: e is ApiError && e.status == 502 ? const Duration(milliseconds: 1500) : Duration.zero);
      if (e is DaemonOffline) _lost(e);
    }
  }

  /// [from] says where the user asked, when not in the window: "трей".
  Future<void> connect({String? subscription, String? fingerprint, String? name, String from = ''}) async {
    noteRecent(subscription ?? selection.subscription, fingerprint ?? selection.fingerprint);
    busy = true;
    final where = from.isEmpty ? '' : ' ($from)';
    final target = name != null && name.isNotEmpty ? name : selection.name;
    _connectAsked = target;
    _connectAskedRef = subscription != null && fingerprint != null ? (subscription, fingerprint, selection.fingerprint) : null;
    _logAction((target.isEmpty ? tr('app.action.connect') : tr('app.action.connectTo', {'name': target})) + where);
    _notify();
    if (!await _vpnAllowed()) {
      busy = false;
      _connectAsked = null;
      _connectAskedRef = null;
      _notify();
      return;
    }
    _upSinceConnect = false;
    await _connectAct(() async {
      final body = subscription != null ? {'subscription': subscription, 'fingerprint': fingerprint, 'name': ?name} : null;
      status = Status.fromJson(await backend.call('POST', '/v1/connect', body) as Json);
    });
    busy = false;
    _connectAsked = null;
    // Connected, the server asked for is kept for the journal until the
    // selection follows it: the service's events may come after its answer.
    if (!status.active) _connectAskedRef = null;
    _notify();
  }

  Future<void> reconnect() async {
    busy = true;
    _logAction(tr(status.settingsPending ? 'app.action.reconnectApply' : 'app.action.reconnect'));
    _notify();
    if (!await _vpnAllowed()) {
      busy = false;
      _notify();
      return;
    }
    await _connectAct(() async => status = Status.fromJson(await backend.call('POST', '/v1/reconnect') as Json));
    busy = false;
    _notify();
  }

  /// [from] says where the user asked, when not in the window: "трей",
  /// "выход из приложения".
  Future<void> disconnect({String from = ''}) async {
    busy = true;
    _logAction(from.isEmpty ? tr('app.action.disconnect') : '${tr('app.action.disconnect')} ($from)');
    _notify();
    await _act(() async => status = Status.fromJson(await backend.call('POST', '/v1/disconnect') as Json));
    if (!status.active) speed.clear();
    busy = false;
    _notify();
  }

  /// Selects a node; while connected, switches the connection to it.
  Future<void> selectNode(String subscription, String fingerprint, [String name = '']) async {
    if (status.active) {
      await connect(subscription: subscription, fingerprint: fingerprint, name: name);
      return;
    }
    await _act(() async {
      selection = Selection.fromJson(
        await backend.call('PUT', '/v1/selection', {'subscription': subscription, 'fingerprint': fingerprint, 'name': name}) as Json,
      );
      _notify();
    });
  }

  /// Adds a subscription URL or a pasted list; returns the error, if any,
  /// for the dialog to show.
  Future<String?> addSubscription({required String source, String name = ''}) async {
    // A link of another app that only that app opens (happ://crypt…): said
    // here, with what to do, rather than as a failure of the service.
    final parsed = source.trim().contains('\n') ? null : parseImportLink(source);
    if (parsed != null && parsed.error.isNotEmpty) return parsed.error;
    // A coreshift://crypt/ link goes to the service as it is: only it can
    // read the address inside, and the interface never gets it.
    final isUrl = RegExp(r'^https?://\S+$').hasMatch(source.trim()) || isSealedLink(source);
    try {
      final sub = Subscription.fromJson(
        await backend.call('POST', '/v1/subscriptions', {'name': name.trim(), if (isUrl) 'url': source.trim() else 'content': source}) as Json,
      );
      // Servers pasted without a name join the list pasted before.
      final old = subscriptions.where((s) => s.id == sub.id).firstOrNull;
      subscriptions = old == null ? [...subscriptions, sub] : [for (final s in subscriptions) s.id == sub.id ? sub : s];
      toast(tr('app.sub.added', {'name': sub.displayName, 'n': sub.nodes.length - (old?.nodes.length ?? 0)}), ToastKind.ok);
      if (sub.insecure) toast(insecureLinkWarning, ToastKind.err);
      _notify();
      // Nothing chosen yet: the first server that some core can run, so
      // the home page's button works straight away.
      if (selection.isEmpty) {
        final first = sub.nodes.where((n) => n.cores.isNotEmpty).firstOrNull;
        if (first != null) await selectNode(sub.id, first.fingerprint, first.name);
      }
      return null;
    } catch (e) {
      _noteUnknown(e);
      return humanApiError(e);
    }
  }

  /// Refreshes subscription [id]; a failure names the subscription.
  Future<void> refreshSubscription(String id) async {
    final name = subscriptionById(id)?.displayName ?? '';
    final err = await _refreshOne(id);
    if (err != null) toast(tr('app.sub.refresh_failed', {'name': _shortName(name), 'error': errorClause(err)}), ToastKind.err);
  }

  /// Refreshes every subscription with a link, then says how it went: each
  /// one that failed by its name (one message for all of them hid which
  /// link to check), or that all were refreshed and how many servers came.
  Future<void> refreshAll() async {
    var done = 0, added = 0;
    final failed = <(String, String)>[];
    for (final s in subscriptions.where((s) => !s.isLocal).toList()) {
      final before = {for (final n in s.nodes) n.fingerprint};
      final err = await _refreshOne(s.id);
      if (err != null) {
        failed.add((s.displayName, err));
        continue;
      }
      done++;
      added += (subscriptionById(s.id)?.nodes ?? const []).where((n) => !before.contains(n.fingerprint)).length;
    }
    // One reason for all, such as no internet: one message.
    if (failed.length > 1 && failed.every((f) => f.$2 == failed.first.$2)) {
      toast(tr('app.sub.refresh_failed_all', {'n': failed.length, 'error': errorClause(failed.first.$2)}), ToastKind.err);
    } else {
      for (final (name, err) in failed) {
        toast(tr('app.sub.refresh_failed', {'name': _shortName(name), 'error': errorClause(err)}), ToastKind.err);
      }
    }
    if (done > 0) {
      toast(
        added > 0 ? tr('app.sub.refreshed_new', {'n': done, 'added': added}) : tr('app.sub.refreshed', {'n': done}),
        failed.isEmpty ? ToastKind.ok : ToastKind.info,
      );
    }
  }

  /// A subscription's name for a message: a long one cut.
  static String _shortName(String name) => name.length <= 40 ? name : '${name.substring(0, 39).trimRight()}…';

  /// Refreshes subscription [id]; returns the error as the user reads it,
  /// null when it went through.
  Future<String?> _refreshOne(String id) async {
    refreshing.add(id);
    _notify();
    String? err;
    try {
      final sub = Subscription.fromJson(await backend.call('POST', '/v1/subscriptions/$id/refresh') as Json);
      subscriptions = [for (final s in subscriptions) s.id == id ? sub : s];
    } catch (e) {
      err = humanApiError(e);
      if (e is DaemonOffline) _lost(e);
    }
    refreshing.remove(id);
    _notify();
    return err;
  }

  /// Tests the latency of the nodes of [subscription], or of all nodes.
  /// Results arrive as events while the test runs.
  ///
  /// The method is the setting «Проверка задержки» (`cores.latency_test`):
  /// a request through the server itself, or a TCP or ICMP ping that is
  /// quicker and cheaper. The engine picks the default by platform.
  ///
  /// Not while the servers' speed test runs: the two would spoil each
  /// other's figures (the engine refuses it too).
  Future<void> testLatency([String? subscription]) async {
    if (testingSpeed || testingLatency) return;
    testingLatency = true;
    _notify();
    await _act(() => backend.call('POST', '/v1/latency', {'subscription': ?subscription}));
    testingLatency = false;
    latencyFrozen = null;
    _notify();
  }

  /// Stops the running latency test: the servers tested so far keep their
  /// new results, the rest their earlier ones.
  Future<void> stopLatencyTest() => _act(() => backend.call('DELETE', '/v1/latency'));

  /// The whole link of subscription [id], which lists show without its
  /// token; null when the daemon cannot say.
  Future<String?> subscriptionUrl(String id) async {
    try {
      final url = ((await backend.call('GET', '/v1/subscriptions/$id/url')) as Json)['url'] as String?;
      return url == null || url.isEmpty ? null : url;
    } catch (e) {
      toast(humanApiError(e), ToastKind.err);
      return null;
    }
  }

  /// Turns the routing the panel of subscription [id] sent on or off: with
  /// it off the connection goes by CoreShift's own rules. Takes effect at the
  /// next connection, which the daemon tells as pending.
  Future<void> setProviderRouting(String id, bool on) => _act(() async {
    final sub = Subscription.fromJson(await backend.call('PATCH', '/v1/subscriptions/$id', {'provider_routing': on}) as Json);
    subscriptions = [for (final s in subscriptions) s.id == id ? sub : s];
    _notify();
  });

  Future<void> renameSubscription(String id, String name) => _act(() async {
    final sub = Subscription.fromJson(await backend.call('PATCH', '/v1/subscriptions/$id', {'name': name}) as Json);
    subscriptions = [for (final s in subscriptions) s.id == id ? sub : s];
    _notify();
  });

  /// Removes subscription [id] from the list at once and from the service
  /// after [grace], while the toast offers «Отменить»: a subscription
  /// removed by mistake took its link, its favourites and the selected
  /// server with it.
  void removeSubscriptionLater(String id, {Duration grace = const Duration(seconds: 8)}) {
    final at = subscriptions.indexWhere((s) => s.id == id);
    if (at < 0) return;
    final sub = subscriptions[at];
    _removingSubs.add(id);
    subscriptions = [...subscriptions]..removeAt(at);
    _notify();
    // Whichever comes first, the undo or the time, takes the id out.
    toast(tr('app.sub.removed', {'name': sub.displayName}), ToastKind.info, (
      tr('servers.undo'),
      () {
        if (!_removingSubs.remove(id)) return;
        subscriptions = [...subscriptions]..insert(min(at, subscriptions.length), sub);
        _notify();
      },
    ));
    Timer(grace, () {
      if (_removingSubs.remove(id)) removeSubscription(id);
    });
  }

  /// Removes at once the subscriptions [removeSubscriptionLater] still
  /// waits on: the app quitting within the wait would otherwise bring them
  /// back at the next start.
  Future<void> removeSubscriptionsNow() async {
    final ids = _removingSubs.toList();
    _removingSubs.clear();
    for (final id in ids) {
      await removeSubscription(id);
    }
  }

  Future<void> removeSubscription(String id) => _act(() async {
    await backend.call('DELETE', '/v1/subscriptions/$id');
    subscriptions = subscriptions.where((s) => s.id != id).toList();
    _notify();
  });

  /// Changes settings: [edit] receives a copy to modify, which is saved as
  /// a whole. Returns the daemon's error, if any.
  Future<String?> updateSettings(void Function(Json s) edit) async {
    final draft = jsonDecode(jsonEncode(settings)) as Json;
    edit(draft);
    try {
      final before = settings;
      settings = await backend.call('PUT', '/v1/settings', draft) as Json;
      _syncAutostart();
      // A source of categories chosen or a rule added starts a download: show it.
      if (_geoWatchers > 0) _geoPoll();
      final changes = settingsChanges(before, settings);
      if (changes.isNotEmpty) _log(DateTime.now(), tr('app.src.settings'), changes.join('; '), LogLevel.info);
      _notify();
      return null;
    } catch (e) {
      final msg = humanApiError(e);
      toast(msg, ToastKind.err);
      _notify(); // redraw controls with the unchanged value
      return msg;
    }
  }

  /// The parts of the settings «Вернуть настройки по умолчанию» puts back
  /// as on a fresh install: the connection, DNS, the cores and the
  /// subscriptions' updates. The rules, the subscriptions and the app's own
  /// preferences stay.
  static const resetParts = ['tun', 'ipv6', 'dns', 'cores', 'updates'];

  /// «Вернуть настройки по умолчанию»: [resetParts] and the system proxy as
  /// the service has them on a fresh install (GET /v1/settings/defaults).
  /// Returns the error said to the user, if any.
  Future<String?> resetSettings() async {
    Json defaults;
    try {
      defaults = await backend.call('GET', '/v1/settings/defaults') as Json;
    } catch (e) {
      // A service before 0.11.2 does not know the defaults' address.
      final msg = e is ApiError && e.status == 404 ? tr('app.reset.old') : humanApiError(e);
      toast(msg, ToastKind.err);
      return msg;
    }
    final err = await updateSettings((s) {
      for (final k in resetParts) {
        if (defaults.containsKey(k) && s.containsKey(k)) s[k] = defaults[k];
      }
      final proxy = s['proxy'], fresh = defaults['proxy'];
      if (proxy is Map && fresh is Map && fresh.containsKey('system')) proxy['system'] = fresh['system'];
    });
    if (err == null) toast(tr('app.reset.done'), ToastKind.ok);
    return err;
  }

  Future<void> _reloadInfo() async {
    try {
      info = DaemonInfo.fromJson(await backend.call('GET', '/v1/info') as Json);
      _notify();
    } catch (_) {}
  }

  /// Moves back to the primary core now, when a backup is serving.
  Future<void> returnToPrimary() async {
    returning = true;
    _notify();
    try {
      status = Status.fromJson(await backend.call('POST', '/v1/cores/return') as Json);
    } catch (e) {
      final msg = '$e';
      final known = msg.contains('already on the primary') || msg.contains('not connected') || msg.contains('switching');
      toast(known ? humanError(msg) : tr('app.cores.returnFailed', {'error': humanError(msg)}), ToastKind.err);
      if (e is DaemonOffline) _lost(e);
    }
    returning = false;
    _notify();
  }

  /// Asks the daemon for the latest release of each core. Nothing is told:
  /// what is found is installed by [installCoreUpdates]. Returns the
  /// service's error for each core whose check failed, often only for want
  /// of a network, or for '' when the service could not be asked; the
  /// automatic check decides whether the journal hears of it.
  Future<Map<String, String>> checkCoreUpdates() async {
    checkingUpdates = true;
    _notify();
    try {
      final found = [for (final u in await backend.call('GET', '/v1/cores/updates') as List) CoreUpdate.fromJson((u as Map).cast())];
      // A core updated meanwhile keeps what its update said.
      if (updatingCore.isEmpty) coreUpdates = found;
      final line = coreCheckText(found);
      if (line != null) _log(DateTime.now(), tr('app.src.cores'), line, LogLevel.info);
      return {for (final u in found.where((u) => u.error.isNotEmpty)) u.kind: u.error};
    } catch (e) {
      if (e is DaemonOffline) _lost(e);
      return {'': '$e'};
    } finally {
      checkingUpdates = false;
      _notify();
    }
  }

  /// What a check of the cores found, for the journal: the newer versions,
  /// or that every core is the latest, with their versions. null when no
  /// core could be checked: failures are told apart (coreCheckFailedText).
  static String? coreCheckText(List<CoreUpdate> found) {
    final checked = found.where((u) => u.error.isEmpty).toList();
    if (checked.isEmpty) return null;
    String v(CoreUpdate u, String version) => '${AppState.coreName(u.kind)} $version';
    final newer = checked.where((u) => u.available).toList();
    if (newer.isNotEmpty) {
      return tr('app.cores.foundNew', {
        'list': newer.map((u) => tr('app.cores.newItem', {'what': v(u, u.latest), 'current': u.current})).join(', '),
      });
    }
    return tr('app.cores.noNew', {'list': checked.map((u) => v(u, u.current)).join(', ')});
  }

  CoreUpdate? updateOf(String kind) => coreUpdates.where((u) => u.kind == kind).firstOrNull;

  /// The cores with a newer version found and not installed yet.
  List<String> get coreUpdatesWaiting => [
    for (final u in coreUpdates)
      if (u.available && u.error.isEmpty && info.installed(u.kind)) u.kind,
  ];

  /// Installs every newer core found, one after another, without asking,
  /// with the VPN off or on: a VPN that is always on would otherwise never
  /// get one. A running core keeps its version until the service moves the
  /// connection to the new one, once it is quiet, without disconnecting.
  /// Not while a connection comes up, goes down or waits for the network.
  /// The service checks each download as it always does; the journal tells
  /// what was installed, and when it was applied.
  Future<void> installCoreUpdates() async {
    for (final kind in coreUpdatesWaiting) {
      if (!online || !_coreInstallTime || busy || updatingCore.isNotEmpty) return;
      await updateCore(kind);
    }
  }

  bool get _coreInstallTime => status.state == ConnState.idle || status.state == ConnState.failed || status.state == ConnState.connected;

  /// Installs the latest release of [kind]. Only a failure is told; the
  /// service's event puts the new version in the journal.
  Future<void> updateCore(String kind) async {
    updatingCore = kind;
    _notify();
    try {
      final r = await backend.call('POST', '/v1/cores/$kind/update') as Json;
      final v = r['version'] as String? ?? '';
      coreUpdates = [for (final u in coreUpdates) u.kind == kind ? CoreUpdate(kind: kind, current: v, latest: v) : u];
      await _reloadInfo();
    } catch (e) {
      final msg = tr('app.cores.updateFailed', {'core': AppState.coreName(kind), 'error': errorClause(humanApiError(e))});
      // The journal with the cause as it came, where the words say less.
      _log(DateTime.now(), kind, tr('app.cores.updateFailed', {'core': AppState.coreName(kind), 'error': errorClause(journalApiError(e))}), LogLevel.err);
      toast(msg, ToastKind.err);
      // Not tried again until the next check.
      coreUpdates = [for (final u in coreUpdates) u.kind == kind ? CoreUpdate(kind: kind, current: u.current, latest: u.latest, error: '$e') : u];
      if (e is DaemonOffline) _lost(e);
    }
    updatingCore = '';
    _notify();
  }

  /// The programs running now, for picking which bypass the tunnel.
  Future<List<RunningApp>> runningApps() async {
    final list = await backend.call('GET', '/v1/apps') as List;
    return [for (final a in list) RunningApp.fromJson((a as Map).cast())];
  }

  /// Checks whether DNS queries escape the tunnel; the result lands in
  /// [leakReport] or [leakError]. The engine runs the test, through the
  /// tunnel: on Android the app itself is outside the VPN.
  Future<void> runLeakTest() async {
    leakTesting = true;
    leakError = '';
    _notify();
    try {
      final runner = leakTestRunner ?? () async => await backend.call('POST', '/v1/leaktest') as Json;
      leakReport = LeakReport.fromJson(await runner());
    } catch (e) {
      leakReport = null;
      leakError = e is ApiError && e.status == 409
          ? tr('app.leak.connectFirst')
          : e is DaemonOffline
          ? e.message
          : tr('app.leak.unreachable');
    }
    leakTesting = false;
    _notify();
  }

  bool get systemNotifications => prefs['notifications'] != false;
}
