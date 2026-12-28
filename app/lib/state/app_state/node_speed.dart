part of '../app_state.dart';

/// From this many megabits per second a server is fast, from the lower one
/// it is fair; slower is slow. The list colours the figures by them.
const speedGoodMbps = 30.0;
const speedFairMbps = 10.0;

/// The ways the list measures speed (cores.speed_mode): the full test of
/// the home page (download, then upload, against the nearest speedtest.net
/// server, over several connections), one of its two phases, or the quick
/// one download from Cloudflare.
const speedModes = ['full', 'download', 'upload', 'quick'];

/// How long each phase of the full test lasts (cores.speed_seconds).
const speedDurations = [3, 5, 10];

/// What a server is taken to manage, in Mbit/s, for the estimate of a
/// full test, when it was never measured.
const speedGuessDownMbps = 100.0;
const speedGuessUpMbps = 50.0;

/// What a speed test of some servers would cost, for the question asked
/// before it.
class SpeedPlan {
  final int servers;

  /// About how much one server uses, in megabytes: the cap of a quick
  /// test, an estimate from the servers' last speeds for the others.
  final int megabytesEach;
  final String mode;
  final int seconds;

  /// The device is on mobile data, where traffic costs money.
  final bool mobile;
  const SpeedPlan({required this.servers, required this.megabytesEach, this.mode = 'quick', this.seconds = 5, this.mobile = false});

  bool get quick => mode == 'quick';
  int get megabytes => servers * megabytesEach;

  /// «30 серверов × 10 МБ ≈ 300 МБ трафика» (from a gigabyte on, in
  /// gigabytes); for a full test «примерно», since its traffic follows the
  /// line's speed.
  String get estimate {
    final total = megabytes >= 1000 ? tr('servers.unit.gb', {'n': (megabytes / 1000).toStringAsFixed(1)}) : tr('servers.unit.mb', {'n': megabytes});
    return tr(quick ? 'servers.speed.estimate' : 'servers.speed.estimate.about', {'servers': servers, 'each': megabytesEach, 'total': total});
  }
}

/// The speed test of the servers in the list: the service downloads through
/// each server in turn (POST /v1/speedtest/nodes), and its "nodespeed"
/// events bring the figures as they come. Auto-select and failover go by
/// latency alone and never read these figures.
extension AppStateNodeSpeed on AppState {
  /// Whether the service has the test: its settings have the volume.
  bool get speedSupported => hasSetting('cores.speed_mb');

  /// How much one server may download, in megabytes (5, 10 or 25).
  int get speedVolumeMB => setting<num>('cores.speed_mb', 10).toInt();

  /// How the list measures speed: one of [speedModes]; an engine before the
  /// setting only has the quick test.
  String get speedMode => hasSetting('cores.speed_mode') ? setting<String>('cores.speed_mode', 'full') : 'quick';

  /// How long a phase of the full test lasts, in seconds.
  int get speedSeconds => setting<num>('cores.speed_seconds', 5).toInt();

  /// The user asked not to be warned of a full test's traffic again.
  bool get speedNoAsk => setting<bool>('cores.speed_no_ask', false);

  /// About how many megabytes testing the server [key] («sub/fingerprint»)
  /// costs the way [mode] measures: its last speeds over the phases, or
  /// a guess of [speedGuessDownMbps] and [speedGuessUpMbps].
  double speedMegabytesOf(String key, String mode, int seconds) {
    if (mode == 'quick') return speedVolumeMB.toDouble();
    final last = nodeSpeeds[key];
    final down = last != null && last.mbps > 0 ? last.mbps : speedGuessDownMbps;
    final up = last != null && last.upMbps > 0 ? last.upMbps : speedGuessUpMbps;
    var mb = 0.0;
    if (mode != 'upload') mb += down * seconds / 8;
    if (mode != 'download') mb += up * seconds / 8;
    return mb;
  }

  NodeSpeed? speedOf(String subscription, String fingerprint) => nodeSpeeds['$subscription/$fingerprint'];

  /// What testing the servers [keys] («sub/fingerprint») would cost.
  Future<SpeedPlan> speedPlan(List<String> keys) async {
    var mobile = false;
    try {
      mobile = ((await backend.call('GET', '/v1/speedtest/nodes')) as Json)['mobile'] == true;
    } catch (_) {}
    final mode = speedMode, secs = speedSeconds;
    final total = keys.fold(0.0, (sum, k) => sum + speedMegabytesOf(k, mode, secs));
    final each = keys.isEmpty ? 0 : (total / keys.length).ceil();
    return SpeedPlan(servers: keys.length, megabytesEach: each, mode: mode, seconds: secs, mobile: mobile);
  }

  /// Tests [servers], the list the page shows: all of them in the
  /// subscription [subscription], or whatever [fingerprints] names.
  /// Progress and results arrive as events.
  Future<void> testNodeSpeed({required int servers, String? subscription, List<String>? fingerprints}) async {
    if (testingSpeed || testingLatency || servers == 0) return;
    testingSpeed = true;
    speedDone = 0;
    speedTotal = servers;
    speedBytes = 0;
    speedCurrent = null;
    speedLiveMbps = 0;
    _notify();
    final mode = speedMode;
    _logAction(
      mode == 'quick'
          ? tr('servers.speed.log.start', {'servers': servers, 'mb': speedVolumeMB})
          : tr('servers.speed.log.start.full', {'servers': servers, 'mode': tr('settings.speed.mode.$mode'), 's': speedSeconds}),
    );
    final ok = await _act(() async {
      await backend.call('POST', '/v1/speedtest/nodes', {'subscription': ?subscription, 'nodes': ?fingerprints, 'bytes': speedVolumeMB << 20});
    });
    if (!ok) {
      testingSpeed = false;
      _notify();
    }
  }

  /// Ends the running test; the figures so far stay.
  Future<void> stopNodeSpeed() async {
    await _act(() async {
      await backend.call('DELETE', '/v1/speedtest/nodes');
    });
  }

  /// Takes up a test that is already running, as when the app was closed
  /// and opened again meanwhile.
  Future<void> syncNodeSpeed() async {
    if (!speedSupported) return;
    try {
      final st = (await backend.call('GET', '/v1/speedtest/nodes')) as Json;
      testingSpeed = st['running'] == true;
      speedDone = (st['done'] as num?)?.toInt() ?? 0;
      speedTotal = (st['total'] as num?)?.toInt() ?? 0;
      speedBytes = (st['bytes'] as num?)?.toInt() ?? 0;
      if (!testingSpeed) speedCurrent = null;
      _notify();
    } catch (_) {}
  }

  void _onNodeSpeedEvent(Event e) {
    final key = '${e.subscription}/${e.fingerprint}';
    switch (e.reason) {
      case 'started':
        testingSpeed = true;
        speedDone = 0;
        speedBytes = 0;
        speedTotal = e.total;
        speedCurrent = null;
      case 'testing':
        speedCurrent = key;
        speedLiveMbps = 0;
      case 'rate':
        // The running speed of the server being measured, bytes per second.
        if (speedCurrent != key) break;
        speedLiveUp = e.upRate > 0;
        speedLiveMbps = (speedLiveUp ? e.upRate : e.downRate) * 8 / 1e6;
      case 'node':
        nodeSpeeds[key] = NodeSpeed(
          mbps: e.mbps,
          upMbps: e.upMbps,
          latencyMs: e.latencyMs,
          server: e.testServer,
          country: e.testCountry,
          bytes: e.bytes,
          source: e.source,
          error: e.error,
          errorCode: e.code,
          errorArgs: e.args,
          at: e.time,
        );
        speedLiveMbps = 0;
        if (speedDone < speedTotal) speedDone++;
        speedBytes += e.bytes;
        if (speedCurrent == key) speedCurrent = null;
      case 'done' || 'stopped':
        testingSpeed = false;
        speedCurrent = null;
        speedBytes = e.bytes;
        final done = e.reason == 'done';
        final traffic = _traffic(e.bytes);
        final text = tr(done ? 'servers.speed.log.done' : 'servers.speed.log.stopped', {'done': speedDone, 'total': speedTotal, 'traffic': traffic});
        _log(e.time, tr('state.src.speed'), text, LogLevel.ok);
        if (!e.time.isBefore(_liveSince)) {
          toast(tr(done ? 'servers.speed.toast.done' : 'servers.speed.toast.stopped', {'traffic': traffic}), ToastKind.info);
        }
    }
    _notify();
  }

  static String _traffic(int bytes) => bytes >= 1e9
      ? tr('servers.unit.gb', {'n': (bytes / 1e9).toStringAsFixed(1)})
      : tr('servers.unit.mb', {'n': (bytes / 1e6).toStringAsFixed(bytes >= 1e7 ? 0 : 1)});
}
