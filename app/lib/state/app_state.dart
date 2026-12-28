import 'dart:async';
import 'dart:convert';
import 'dart:math';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

import '../api/backend.dart';
import '../api/demo_backend.dart';
import '../api/geo.dart';
import '../api/models.dart';
import '../l10n/engine_strings.dart';
import '../l10n/strings.dart';
import '../platform/platform.dart' as platform;
import 'errors.dart';
import 'import_link.dart';
import 'json_check.dart';
import 'leak.dart';
import 'redact.dart';
import 'system_proxy_sync.dart';
import '../version.dart';

export 'import_link.dart' show ImportLink;
export 'plural.dart';

part 'app_state/models.dart';
part 'app_state/actions.dart';
part 'app_state/settings_diff.dart';
part 'app_state/servers.dart';
part 'app_state/server_json.dart';
part 'app_state/traffic.dart';
part 'app_state/speed_test.dart';
part 'app_state/node_speed.dart';
part 'app_state/imports.dart';
part 'app_state/sub_alerts.dart';
part 'app_state/direct_hint.dart';
part 'app_state/dns_check.dart';
part 'app_state/session_log.dart';
part 'app_state/checkup.dart';
part 'app_state/events.dart';
part 'app_state/journal.dart';
part 'app_state/connection.dart';
part 'app_state/core_updates.dart';
part 'app_state/app_update.dart';
part 'app_state/geo.dart';
part 'app_state/feedback.dart';
part 'app_state/address.dart';
part 'app_state/view.dart';
part 'app_state/selection.dart';
part 'app_state/system_proxy.dart';
part 'app_state/routing.dart';

/// Everything the UI shows, kept in sync with the daemon through its event
/// stream. Widgets listen to it and call its actions.
class AppState extends ChangeNotifier {
  final Backend backend;

  /// UI preferences kept per user (theme, notifications); [savePrefs]
  /// stores them. Tests leave it out and so never touch the real file.
  final Json prefs;
  final Future<void> Function(Json prefs)? savePrefs;

  /// Runs the DNS leak test and returns the engine's result; by default
  /// the engine's (POST /v1/leaktest).
  final Future<Json> Function()? leakTestRunner;

  /// Opens links; by default in the browser, not at all on demo data.
  final Future<bool> Function(String url)? linkOpener;

  /// Asks Android for the VPN; by default [platform.prepareVpn], not at all
  /// on demo data.
  final Future<platform.VpnConsent> Function()? vpnConsent;

  /// Opens Android's VPN settings; by default [platform.openVpnSettings].
  final Future<bool> Function()? vpnSettingsOpener;

  /// How Android last refused the VPN, for the home page's way out: null
  /// once it allowed it, or the notice was put away.
  platform.VpnConsent? vpnRefusal;

  /// Android will not let CoreShift run its VPN: it refused, or turned the
  /// VPN off for another app. The home page offers its VPN settings.
  bool get vpnBlocked =>
      !status.active && (vpnRefusal != null || (status.state == ConnState.failed && status.error.toLowerCase().contains('android turned the vpn off')));

  /// Cores whose health checks fail right now, to log only the change.
  final _healthFailing = <String>{};

  /// How many checks in a row each core has failed; the first failure is
  /// often a blip, so the page speaks up from the second.
  final _healthStreak = <String, int>{};

  /// The connection is up, but the server does not answer: the check through
  /// the core in use keeps failing (when others did no better, the engine
  /// leaves the connection as it is, see the "no-better" event), or the
  /// engine found the server or the network at fault ([serverProblem]).
  bool get serverUnresponsive => status.state == ConnState.connected && ((_healthStreak[status.core] ?? 0) >= 2 || serverProblem.isNotEmpty);

  /// Who is at fault while nothing gets through, as the engine found it
  /// (see [Status.problem]); from its "server" event, or from the status
  /// when the app opens later. Empty otherwise.
  String get serverProblem => status.state == ConnState.connected ? (_serverProblem ?? status.problem) : '';
  String? _serverProblem;

  /// The engine's "direct" event came for this connection (see [directHint]);
  /// _directDismissed: the user put the hint off for this run of the app.
  bool _directBlocked = false;
  bool _directDismissed = false;

  /// How the DNS fields of the settings checked out, by field ("direct",
  /// "remote"), and whether the service has no such check ([AppStateDnsCheck]).
  final Map<String, DnsCheck> dnsChecks = {};
  bool dnsCheckUnsupported = false;

  /// The engine's "dns-direct" event came for this connection: the address
  /// of «DNS напрямую» out of reach and why (see [dnsFallbackHint]); put off
  /// by the user for this run of the app; the settings page is asked to open
  /// the DNS fields.
  String _dnsDown = '';
  String _dnsDownWhy = '';
  bool _dnsDownDismissed = false;
  bool dnsSettingsRequested = false;

  /// «Настроить по отдельности» under «Защита от утечек DNS»: the settings
  /// page is asked to open the guards one by one.
  bool guardSettingsRequested = false;

  /// Feeds an event as if the service had sent it, for tests.
  @visibleForTesting
  void injectEvent(Event e) => _onEvent(e);

  AppState(
    this.backend, {
    Json? prefs,
    this.savePrefs,
    this.leakTestRunner,
    this.linkOpener,
    this.vpnConsent,
    this.vpnSettingsOpener,
    this.daemonStarter,
    this.autostartSetter,
    this.version = BuildVersion.app,
    this.askDisclaimer = false,
    this.askWizard = false,
    this.journalSaver,
    String? keptJournal,
    this.journalKeeper,
  }) : prefs = prefs ?? {} {
    if (keptJournal != null) _restoreJournal(keptJournal);
  }

  /// Writes the app's own lines of the journal to a file kept between runs
  /// (platform.keepJournal); null in tests and the demo, which keep nothing.
  /// The service replays only its last events, and what the app itself said
  /// (its errors, the checks, the changes of settings) was gone with it.
  final Future<void> Function(String text)? journalKeeper;
  Timer? _keepTimer;

  /// Saves the journal as a file to send (platform.saveJournal) and says
  /// where; null in tests, which save nothing.
  final Future<String?> Function(String name, String text)? journalSaver;

  /// Whether the window asks the user to accept the disclaimer until they
  /// do (ui/disclaimer.dart): the app does, a test's state does not.
  final bool askDisclaimer;

  /// Whether the shell offers the first-run wizard to a user without
  /// subscriptions (ui/wizard/): the app does, most tests' states do not.
  final bool askWizard;

  /// Starts a stopped daemon, where the app may (the Windows service);
  /// returns whether it runs or is starting.
  final bool Function()? daemonStarter;
  DateTime? _daemonStarted;

  /// The app started the service and waits for it to come up, which takes
  /// a second or two: meanwhile the app says so rather than that it is off.
  bool daemonStarting = false;

  /// Windows did not let the app start the service, as with services
  /// installed before 0.4: it takes administrator rights.
  bool daemonStartRefused = false;

  /// Makes the system start the app at sign-in, or stops it; follows the
  /// "Автозапуск" setting. Returns whether that worked.
  final bool Function(bool on)? autostartSetter;
  bool? _autostart;

  void _syncAutostart() {
    final on = settings['auto_connect'] == true;
    if (autostartSetter == null || on == _autostart) return;
    if (autostartSetter!(on)) _autostart = on;
  }

  /// This app's version; tests pass their own.
  final BuildVersion version;

  /// What changed since the app last ran, e.g. "0.1.0 → 0.2.0";
  /// empty when nothing did.
  String updateNotice = '';

  /// The service runs different code than the app: one of them was
  /// updated without the other.
  bool get versionMismatch => version.known && info.version.isNotEmpty && !version.same(info.buildVersion);

  /// The service's version for [versionMismatch]: two builds of one version
  /// would read «0.7.1» against «0.7.1», and the build number is not shown.
  String get serviceVersionLabel => info.version == version.version ? tr('app.version.otherBuild') : info.buildVersion.label;

  /// What to do about [versionMismatch]. A service newer than the window is
  /// the usual case after an update with the window left open (a Linux
  /// package restarts only the service): restarting the window is enough.
  String get versionMismatchAdvice => info.buildVersion.compareTo(version) > 0 ? tr('app.version.adviceRestart') : tr('app.version.adviceReinstall');

  bool online = false;
  bool loaded = false;
  String offlineReason = '';

  /// The service answered, but with an error ([offlineReason]): it runs,
  /// so «Запустить службу» is not what helps.
  bool offlineServiceRuns = false;

  Status status = const Status();
  DaemonInfo info = const DaemonInfo();
  Json settings = {};
  List<Subscription> subscriptions = [];

  /// Subscriptions removed in the window but not yet in the service: the
  /// toast's «Отменить» still brings them back (see removeSubscriptionLater).
  final Set<String> _removingSubs = {};
  Selection selection = const Selection();

  /// The journal, oldest first.
  final List<LogLine> logs = [];

  /// Changes whenever [logs] does: the journal page filters it again only then.
  int logsRevision = 0;

  /// The last error of the app in the journal and when (logAppError).
  (String, DateTime)? _lastAppError;

  /// Ticks when the journal shows something new, at most a few times a
  /// second: the journal page listens to it. The cores' output (hundreds of
  /// lines a second in a verbose journal) must not rebuild the page the user
  /// is on, which does not show it.
  final logTick = ValueNotifier<int>(0);
  Timer? _logTimer;
  bool _logPending = false;
  final List<int> latencies = []; // recent health checks, oldest first
  int swaps = 0;

  /// Bytes per second through the node, (up, down) per second, oldest first.
  final List<(int, int)> speed = [];
  int sessionUp = 0;
  int sessionDown = 0;
  static const speedKeep = 120;

  /// Notifies with every traffic sample, apart from the rest of the state:
  /// one a second while connected would otherwise redraw whatever page is
  /// open. What shows [speed] or the bytes moved listens to it. While the
  /// window is not [shown] it waits, and catches up once it is.
  Listenable get traffic => _traffic;
  final _traffic = ValueNotifier<int>(0);
  bool _trafficMissed = false;
  bool _sampleHidden = false;

  /// Notifies with every traffic sample, the window shown or not: the
  /// tray's tooltip, which is all there is to see of a hidden window.
  Listenable get speedNow => _speedNow;
  final _speedNow = ValueNotifier<int>(0);

  /// Whether the window is on screen ([setShown]). A desktop window hidden
  /// in the tray or minimized draws nothing: its animations stop
  /// ([TickerMode]), the speed and the graph wait, and the service samples
  /// the traffic every few seconds rather than every second.
  ValueListenable<bool> get shown => _shown;
  final _shown = ValueNotifier<bool>(true);

  /// The latest release of each core, once checked.
  List<CoreUpdate> coreUpdates = [];

  /// Updates of CoreShift itself; off with a service that cannot update.
  AppUpdateInfo appUpdate = const AppUpdateInfo();

  /// Базы категорий и правила, которые их ждут (см. app_state/geo.dart).
  GeoStatus geo = const GeoStatus();
  bool _geoKnown = true;
  int _geoWatchers = 0;
  bool _geoBusy = false;
  bool _geoAgain = false;
  Timer? _geoTimer;
  bool checkingUpdates = false;
  String updatingCore = '';

  /// Set while moving back to the primary core.
  bool returning = false;

  LeakReport? leakReport;
  String leakError = '';
  bool leakTesting = false;

  /// The last speed test, or the one running (speed_test.dart).
  SpeedTestState speedTest = const SpeedTestState();

  /// The service is older than the speed test.
  bool speedUnsupported = false;

  /// «Проверить всё»: the last checkup, or the one running (checkup.dart).
  CheckupState checkup = const CheckupState();

  /// A subscription to add that came from outside the add dialog, waiting
  /// for the user to agree (imports.dart).
  ImportLink? pendingImport;
  ImportFrom importFrom = ImportFrom.link;

  /// Looks at the subscriptions' terms now and then (sub_alerts.dart).
  Timer? _subTimer;

  final _alerts = StreamController<Alert>.broadcast();

  /// Core swaps and dropped connections, for system notifications.
  Stream<Alert> get alerts => _alerts.stream;

  /// Events older than this were replayed on connecting to the daemon:
  /// they fill the log but are not news worth a toast.
  DateTime _liveSince = DateTime.now();

  final List<Toast> toasts = [];
  int _toastSeq = 0;

  /// The connection failed after it had been up: the VPN dropped, and the
  /// traffic goes without it, rather than a connection that did not come up.
  bool droppedAfterUp = false;

  /// The connection asked for last came up ([droppedAfterUp]).
  bool _upSinceConnect = false;

  /// What the toasts of the last seconds reported ([AppStateFeedback.toast]'s
  /// key), and when.
  final Map<String, DateTime> _toastKeys = {};

  /// Last latency test per node, by subscription + '/' + fingerprint.
  final Map<String, Latency> latency = {};

  /// Set while the daemon tests node latency.
  bool testingLatency = false;

  /// How far the running test is: nodes answered of nodes asked.
  int latencyDone = 0;
  int latencyTotal = 0;

  /// The servers that have their result in the running test, to count each
  /// once: a server may be told twice (the error, then why).
  final Set<String> _latencySeen = {};

  /// The results as they were when the running test began: the list sorted
  /// by ping keeps that order until the test ends, so that the rows do not
  /// move under the finger with every result. Null when no test runs.
  Map<String, Latency>? latencyFrozen;

  /// When the network last changed: results from before are faded and left
  /// out of «Самый быстрый», as they were measured on another network.
  DateTime? latencyNetworkSince;

  /// The results of a test come a few dozen a second, and every one used to
  /// redraw the whole server list: they notify at a pace the list can keep
  /// (see events.dart, [_latencyChanged]).
  Timer? _latencyTimer;
  bool _latencyPending = false;

  /// Last speed test per node, by subscription + '/' + fingerprint.
  final Map<String, NodeSpeed> nodeSpeeds = {};

  /// Set while the service tests the servers' download speed.
  bool testingSpeed = false;

  /// How far the running speed test is: servers through of servers asked,
  /// the bytes downloaded so far, and the server measured now (as the
  /// keys of [nodeSpeeds]).
  int speedDone = 0;
  int speedTotal = 0;
  int speedBytes = 0;
  String? speedCurrent;

  /// The running speed of [speedCurrent] in a full test, Mbit/s, upload
  /// when [speedLiveUp]; 0 when none came yet.
  double speedLiveMbps = 0;
  bool speedLiveUp = false;

  /// Whether the servers page has already tested latency on its own this
  /// session, so opening it again does not start another test.
  bool latencyAutoTested = false;

  /// Set while a connect or disconnect request is in flight.
  bool busy = false;

  /// The server [connect] was asked for, while the request is in flight;
  /// null otherwise. Until the service says it is connecting (Android's
  /// VPN permission, the service's first event), [shownStatus] says so.
  String? _connectAsked;

  /// The subscription and the fingerprint of the server [connect] was last
  /// given, and the fingerprint selected at that moment: until the service
  /// tells of the new selection, the journal names the server the
  /// connection is to, not the one selected before it (session_log.dart).
  (String, String, String)? _connectAskedRef;

  /// [status] as the pages show it: «Подключение…» from the moment
  /// «Подключить» is pressed, not only once the service reports it. Only
  /// what is shown: the buttons act on [status].
  Status get shownStatus {
    final asked = _connectAsked;
    if (asked == null || status.active || status.state == ConnState.disconnecting) return status;
    return Status(state: ConnState.connecting, node: asked, tun: setting('tun', false) == true);
  }

  final Set<String> refreshing = {};

  bool _disposed = false;
  StreamSubscription<Event>? _events;
  Timer? _retry;
  Timer? _statusDebounce;

  // ---------------------------------------------------------------- sync

  void start() {
    _noteUpdate();
    _connectDaemon();
    // A subscription runs out while the app runs, not only on a refresh.
    _subTimer = Timer.periodic(const Duration(hours: 1), (_) => checkSubscriptions());
  }

  /// The cores' new versions are looked for by the app itself: first when
  /// it reaches the service, then once a day, and an hour after a check
  /// that failed for want of a network.
  Timer? _coreTimer;
  bool _coresChecked = false;

  /// When the connection last changed state, by the service's events: a
  /// check waits for it to settle.
  DateTime? _stateChangedAt;

  /// The connection the journal sums up when it ends (session_log.dart).
  final _session = _Session();

  /// The last state of the app's update the service told, to tell a check
  /// that found nothing.
  String _appUpdateWas = '';

  /// Automatic checks failed in a row; the journal hears of it from
  /// [_coreCheckFailuresToLog] on, as one failure is usually a network that
  /// is not there yet.
  int _coreCheckFailures = 0;

  static const _coreCheckEvery = Duration(hours: 24);
  static const _coreCheckRetry = Duration(hours: 1);
  static const _coreCheckSettle = Duration(seconds: 30);
  static const _coreCheckFailuresToLog = 3;

  /// When the next automatic check of the cores runs, from when it was set.
  @visibleForTesting
  Duration? coreCheckScheduled;

  /// The user went to allow installing apps for an update.
  bool _installWhenAllowed = false;

  /// The downloaded update is offered in a window once per version while
  /// the app runs: "Позже" means until the next start.
  String _updateOffered = '';

  /// The error of the last failed state, so the same failure sent again as
  /// an "error" event (older services) is not told twice.
  String _failedWith = '';

  /// The heading and the advice for a [Status.problem] of server [name].
  static (String, String) serverProblemText(String problem, String name) {
    final server = name.isEmpty ? tr('app.problem.server') : tr('app.problem.serverNamed', {'name': name});
    return switch (problem) {
      'server-down' => (tr('app.problem.down.title', {'server': server}), tr('app.problem.down.body')),
      'offline' => (tr('app.problem.offline.title'), tr('app.problem.offline.body')),
      'server-up' => (name.isEmpty ? tr('app.problem.up.title') : tr('app.problem.up.titleNamed', {'name': name}), tr('app.problem.up.body')),
      'unknown' => (name.isEmpty ? tr('app.problem.unknown.title') : tr('app.problem.unknown.titleNamed', {'name': name}), tr('app.problem.unknown.body')),
      // Checks fail, and the engine has not looked why yet.
      _ => (tr('app.problem.down.title', {'server': server}), tr('app.problem.other.body')),
    };
  }

  /// How many lines the journal keeps.
  static const logsKeep = 2000;

  /// What of it is kept between runs: so many of the latest lines that are
  /// not the cores' output, no older than this.
  static const journalKeepLines = 800;
  static const journalKeepFor = Duration(days: 7);

  /// How many of them may be the cores' plain output ([_chatter]).
  static const chatterKeep = 600;
  int _chatterLines = 0;

  /// The cores' and the TUN layer's output that is neither a warning nor an
  /// error: what a verbose journal adds, and the page shows only when
  /// searched for.
  static bool _chatter(LogLine l) => l.output && l.level == LogLevel.info;

  static String _stateText(String s) => switch (s) {
    'connecting' => tr('app.state.connecting'),
    'no-network' || 'noNetwork' => tr('app.state.noNetwork'),
    'connected' => tr('app.state.connected'),
    'disconnecting' => tr('app.state.disconnecting'),
    'failed' => tr('app.state.failed'),
    'blocked' => tr('app.state.blocked'),
    _ => tr('app.state.idle'),
  };

  static String _coreStateText(String s) => switch (s) {
    'starting' => tr('app.coreState.starting'),
    'connected' => tr('app.coreState.connected'),
    'connecting' => tr('app.coreState.connecting'),
    'swapping' => tr('app.coreState.swapping'),
    'failed' => tr('app.coreState.failed'),
    'idle' => tr('app.coreState.idle'),
    _ => s,
  };

  static String reasonText(String r) => _reasonText(r);

  static String _reasonText(String r) => switch (r) {
    'start-failed' => tr('app.reason.startFailed'),
    'exited' => tr('app.reason.exited'),
    'hung' => tr('app.reason.hung'),
    'health-check' || 'health' => tr('app.reason.health'),
    'latency' => tr('app.reason.latency'),
    'return-to-primary' || 'return' => tr('app.reason.return'),
    _ => r,
  };

  static String coreName(String k) => switch (k) {
    'xray' => 'Xray-core',
    _ => k,
  };

  static String _layerText(String kind, String reason) => switch ((kind, reason)) {
    ('tun', 'up') => tr('app.layer.tunUp'),
    ('tun', 'down') => tr('app.layer.tunDown'),
    ('dns', 'applied') => tr('app.layer.dnsApplied'),
    ('dns', 'reverted') => tr('app.layer.dnsReverted'),
    ('dns', 'network-changed') => tr('app.layer.dnsNetworkChanged'),
    _ => reason,
  };

  // ---------------------------------------------------------------- address

  /// The address sites see, once looked up; null before, or when the
  /// daemon is older than the lookup.
  IpInfo? publicIp;
  bool ipLoading = false;
  String ipError = '';
  bool ipUnsupported = false;
  String _ipKey = '';
  Timer? _ipTimer;

  // ---------------------------------------------------------------- traffic

  /// Traffic per day, oldest first, once loaded (see traffic.dart).
  List<TrafficDay> stats = [];
  bool statsLoaded = false;
  bool statsUnsupported = false;
  String _statsKey = '';
  int _statsBaseUp = 0;
  int _statsBaseDown = 0;
  Timer? _statsTimer;

  /// Shows the address as "203.0.•.•" in the app, for screenshots.
  bool get hideIp => prefs['hide_ip'] == true;

  void setPref(String key, Object value) {
    prefs[key] = value;
    savePrefs?.call(prefs);
    _notify();
  }

  /// The size of the whole window's content chosen in the settings: "auto"
  /// (larger in a wide window, see ui/zoom.dart), or "100", "115", "130"
  /// per cent.
  String get uiScale => switch (prefs['ui_scale']) {
    '100' => '100',
    '115' => '115',
    '130' => '130',
    _ => 'auto',
  };

  /// The language chosen in the settings: "system", "ru" or "en".
  String get languagePref => switch (prefs[langPref]) {
    'ru' => 'ru',
    'en' => 'en',
    _ => 'system',
  };

  /// Shows the app in the language of the settings ([languagePref]), the
  /// system's by default, and notes it for the engine ([langUsedPref]):
  /// Android's notifications about subscriptions follow it. [systemLanguage]
  /// stands in for the system's, for tests.
  void applyLanguage({String? systemLanguage}) {
    appLang.value = langFor(prefs[langPref], systemLanguage: systemLanguage);
    if (prefs[langUsedPref] != appLang.value.name) {
      prefs[langUsedPref] = appLang.value.name;
      savePrefs?.call(prefs);
    }
  }

  /// «Язык» in the settings: "system", "ru" or "en".
  void setLanguage(String pref) {
    prefs[langPref] = pref;
    applyLanguage();
    savePrefs?.call(prefs);
    _notify();
  }

  // ---------------------------------------------------------------- helpers

  /// Whether the daemon knows setting [path]. An older daemon rejects the
  /// whole save when the UI sends a field it does not know, so controls for
  /// newer settings are hidden instead.
  bool hasSetting(String path) {
    dynamic v = settings;
    for (final k in path.split('.')) {
      if (v is! Map || !v.containsKey(k)) return false;
      v = v[k];
    }
    return true;
  }

  T setting<T>(String path, T fallback) {
    dynamic v = settings;
    for (final k in path.split('.')) {
      if (v is! Map) return fallback;
      v = v[k];
    }
    return v is T ? v : fallback;
  }

  void _notify() {
    if (!_disposed) notifyListeners();
    _syncSystemProxy();
  }

  @override
  void dispose() {
    _disposed = true;
    _ipTimer?.cancel();
    _alerts.close();
    _events?.cancel();
    _retry?.cancel();
    _statusDebounce?.cancel();
    _statsTimer?.cancel();
    _subTimer?.cancel();
    _coreTimer?.cancel();
    _logTimer?.cancel();
    if (_keepTimer != null) _keepJournalNow();
    _latencyTimer?.cancel();
    logTick.dispose();
    _geoTimer?.cancel();
    _traffic.dispose();
    _speedNow.dispose();
    _shown.dispose();
    super.dispose();
  }
}
