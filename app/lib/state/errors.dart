import '../api/backend.dart';
import '../l10n/engine_strings.dart';
import '../l10n/strings.dart';
import '../l10n/ui_en.dart';
import '../l10n/ui_ru.dart';
import '../platform/platform.dart' as platform;

/// An engine's error for a toast, a dialog or the status: its [code], worded
/// in the app's language, as a sentence; [humanError] of its [raw] text when
/// it has no code the app knows.
String humanCodedError(String code, Map<String, dynamic> args, String raw) {
  final t = code.isEmpty ? null : engineMessage(code, args);
  return t == null ? humanError(raw) : sentence(t);
}

/// [humanCodedError] of a failed request: the service's answer with its
/// code, or any other error by its text.
String humanApiError(Object e) => e is ApiError ? humanCodedError(e.code, e.args, e.message) : humanError('$e');

/// [journalCodedError] of a failed request.
String journalApiError(Object e) => e is ApiError ? journalCodedError(e.code, e.args, e.message) : journalError('$e');

/// [humanCodedError] for the journal: as the engine says it, else
/// [journalError].
String journalCodedError(String code, Map<String, dynamic> args, String raw) {
  final t = code.isEmpty ? null : engineMessage(code, args);
  return t ?? journalError(raw);
}

/// [s] with a capital and a full stop.
String sentence(String s) => s.isEmpty ? s : '${s[0].toUpperCase()}${s.substring(1)}${s.endsWith('.') ? '' : '.'}';

/// Said when a subscription with a plain http:// link is added.
String get insecureLinkWarning => tr('err.insecureLink');

/// A failed speed test. The service names the phase first, "download: …",
/// which [humanError] would take for a core update that could not download.
/// The test goes to speedtest.net, or to Cloudflare when speedtest.net
/// cannot be reached; an error that names neither phase means both failed.
String speedTestError(String raw) {
  final e = raw.trim();
  final m = RegExp(r'^(download|upload): (.*)$', dotAll: true).firstMatch(e);
  if (m == null) {
    final low = e.toLowerCase();
    if (low.contains('speed test server unreachable')) return tr('err.speed.unreachable');
    if (low.contains('context canceled')) return tr('err.speed.canceled');
    return humanError(e);
  }
  final what = m[1] == 'download' ? tr('err.speed.what.download') : tr('err.speed.what.upload');
  final why = m[2]!.toLowerCase();
  if (why.contains('context canceled')) return tr('err.speed.canceled');
  final reason = why.contains('403') || why.contains('429')
      ? tr('err.speed.reason.limited')
      : why.contains('timeout') || why.contains('deadline') || why.contains('nothing went through')
      ? tr('err.speed.reason.timeout')
      : tr('err.speed.reason.broken');
  return tr('err.speed.failed', {'what': what, 'reason': reason});
}

/// Turns the daemon's English errors into the app's language a user can act
/// on. The journal keeps the original text ([journalError]); this is for
/// toasts, dialogs and status. A text it does not know is not shown in
/// English to a Russian reader: «Что-то пошло не так», and the journal has
/// it as it came.
String humanError(String raw) {
  final e = raw.trim();
  if (e.isEmpty) return e;
  final known = _human(e);
  if (known != null) return known.text;
  // Said in Russian by the service, as a line of its journal: a sentence here.
  if (_cyrillic.hasMatch(e)) return _russianLine.hasMatch(e) ? sentence(e) : e;
  return lang == Lang.ru ? tr('err.unknown') : e;
}

/// Whether [humanError] knows [raw]: false where it says «Что-то пошло не
/// так» or passes the text on as it came.
bool knownError(String raw) => _human(raw.trim()) != null;

/// A known error's words, and whether the journal should keep the
/// original beside them: what each core answered, the system's own error.
typedef _Known = ({String text, bool details});

_Known _say(String text, {bool details = false}) => (text: text, details: details);

_Known? _human(String e) {
  if (e.isEmpty) return null;
  final low = e.toLowerCase();
  bool has(String s) => low.contains(s);

  final settings = _settingsErrors(e);
  if (settings != null) return _say(settings);

  final panelMsg = RegExp(r'the panel sent a message instead of servers: (.+)$', caseSensitive: false).firstMatch(e);
  if (panelMsg != null) return _say(tr('err.panelMessage', {'msg': panelMsg.group(1)}));

  // Encrypted links and subscriptions (engine/internal/linkkey).
  if (has('cannot open encrypted links') || has('key built into coreshift is damaged')) return _say(tr('err.crypt.noKey'));
  if (has('encrypted with a key that this build')) return _say(tr('err.crypt.wrongKey'));
  if (has('encrypted data is damaged') || has('encrypted subscription could not be read') || has('decrypted data is larger')) {
    return _say(tr('err.crypt.damaged'));
  }
  if (has("keeps this subscription's settings hidden")) return _say(tr('err.locked'));

  final status = RegExp(r'server returned (\d{3})').firstMatch(e);
  if (status != null) {
    final code = int.parse(status.group(1)!);
    return _say(switch (code) {
      401 || 403 => tr('err.panel.denied', {'code': code}),
      404 => tr('err.panel.notFound'),
      429 => tr('err.panel.tooMany'),
      >= 500 => tr('err.panel.down', {'code': code}),
      _ => tr('err.panel.other', {'code': code}),
    });
  }

  if (has('fetch subscription')) {
    if (has('no such host')) return _say(tr('err.fetch.noHost'));
    if (has('timeout') || has('deadline exceeded')) return _say(tr('err.fetch.timeout'));
    if (has('certificate') || has('x509') || has('tls')) return _say(tr('err.fetch.tls'));
    if (has('larger than')) return _say(tr('err.fetch.tooLarge'));
    return _say(tr('err.fetch.noLink'), details: true);
  }

  if (has('servers are already added')) return _say(tr('err.serversAlready'));
  if (has('already added')) return _say(tr('err.subAlready'));
  if (has('invalid subscription url') || has('subscription url starts with') || has('url cannot contain spaces')) {
    return _say(tr('err.badSubUrl'));
  }
  if (has('subscription is empty')) return _say(tr('err.subEmpty'));
  if (has('the subscription could not be read')) return _say(tr('err.subBroken'), details: true);
  if (has('no usable nodes') || has('unrecognized subscription format')) {
    return _say(tr('err.noUsableNodes'), details: true);
  }
  // What the panel sent (subscription/xray.go, parse.go).
  if (has('remnawave template')) return _say(tr('err.subTemplate'));
  // A server's link pasted or opened (subscription/links.go, node.go):
  // the scheme said first, "vless: missing uuid".
  if (has('not a node link')) return _say(tr('err.link.isSub'));
  if (low == 'not a share link') return _say(tr('err.link.notLink'));
  final scheme = RegExp(r'^unsupported scheme "([^"]*)"$').firstMatch(e);
  if (scheme != null) return _say(tr('err.link.scheme', {'scheme': scheme[1]}));
  if (RegExp(
    r'^(?:[a-z0-9]+: )?(?:missing (?:server|port|or invalid port|uuid|password|cipher|private key)|invalid port|salamander obfuscation without|could not be read \(malformed entry\)|reality: missing public key|unsupported (?:transport|security)|malformed ipv6|payload is neither|invalid json payload|legacy payload|userinfo is not base64|invalid address|invalid reserved|unknown protocol)',
  ).hasMatch(low)) {
    return _say(tr('err.link.broken'), details: true);
  }
  if (low.startsWith('invalid json') || low.startsWith('invalid clash yaml')) return _say(tr('err.subBroken'), details: true);
  // The store's own refusals (store/fetch.go, edit.go, hidden.go).
  if (has('a pasted list has nothing to refresh')) return _say(tr('err.sub.pastedRefresh'));
  if (has('a pasted list has no url')) return _say(tr('err.sub.pastedNoUrl'));
  if (has('come from its panel')) return _say(tr('err.sub.fromPanel'));
  if (has('too many hidden servers')) return _say(tr('err.sub.tooManyHidden'));
  if (low == 'no such subscription') return _say(tr('err.sub.gone'));
  if (has('subscription has no node')) return _say(tr('err.nodeGone'));
  // The service without its data, or the window it does not let in.
  if (has('runs without a store') || low == 'no store' || low.startsWith('store: ')) return _say(tr('err.noStore'), details: true);
  if (low == 'missing or wrong token' || low == 'forbidden host') return _say(tr('err.apiAccess'), details: true);

  if (has('no node selected')) return _say(tr('err.noNodeSelected'));
  if (has('is no longer in its subscription')) return _say(tr('err.nodeGone'));
  if (has('nothing to reconnect')) return _say(tr('err.nothingToReconnect'));
  // The core's local port: taken by another program, or reserved by
  // Windows for Hyper-V, WSL or Docker (netsh int ipv4 show
  // excludedportrange protocol=tcp), which changes after a reboot.
  // "another program holds it": a core's port answered, but not from it
  // (supervisor/launch.go).
  if (_portTaken(low)) {
    final port = RegExp(r'127\.0\.0\.1:(\d+)').firstMatch(e)?.group(1) ?? '17890';
    final text = platform.isAndroid
        ? tr('err.port.android', {'port': port})
        : platform.isLinux
        ? tr('err.port.linux', {'port': port})
        : tr('err.port.windows', {'port': port});
    return _say(text, details: true);
  }
  // Android's VpnService (engine/mobile).
  if (has('android turned the vpn off')) return _say(tr('err.android.off'));
  if (has('vpn permission is not granted')) return _say(tr('err.android.noPermission'));
  if (has('the vpn service did not start')) return _say(tr('err.android.notStarted'));
  if (has('the network reported no dns servers')) return _say(tr('err.android.noDns'));
  // No core takes the server: one switched on alone and missing, or none
  // of those installed knows its protocol or transport.
  final manual = RegExp(r'no installed core supports this node: "([^"]+)" is not installed').firstMatch(e);
  if (manual != null) return _say(tr('err.noCoreManual', {'core': manual[1]}), details: true);
  final enabled = RegExp(r'no installed core supports this node: none of the switched-on cores \(([^)]*)\) is installed').firstMatch(e);
  if (enabled != null) return _say(tr('err.noCoreEnabled', {'cores': enabled[1]}), details: true);
  if (has('no installed core supports this node')) return _say(tr('err.noCore'), details: true);
  // Every core tried: the server did not answer, or answered and turned
  // the connection down (a REALITY key that is not the server's).
  if (has('every compatible core failed')) {
    if (_rejected.any(has)) return _say(tr('err.serverRejects'), details: true);
    return _say(tr('err.coresFailed'), details: true);
  }
  if (has('tun mode needs the sing-box')) return _say(tr('err.tunNeedsSingbox'));
  if (has('tun layer stopped')) return _say(tr('err.tunStopped'), details: true);
  if (has('start tun layer')) return _say(tr(platform.isLinux ? 'err.tunStart.linux' : 'err.tunStart'), details: true);
  if (has('redirect system dns')) {
    return _say(tr('err.dnsRedirect', {'os': platform.isLinux ? tr('err.os.system') : 'Windows'}), details: true);
  }
  // Services before 0.7.2; later ones say it in Russian themselves.
  if (has('resolve server')) {
    if (has('no such host')) return _say(tr('err.resolve.noHost'));
    return _say(tr('err.resolve.noAnswer'), details: true);
  }
  // A connection that took its two minutes (service/api.go), or that the
  // user stopped (service/connect.go).
  if (low == 'context deadline exceeded') return _say(tr('err.timeout'));
  if (low == 'context canceled') return _say(tr('err.canceled'));
  if (low == 'disconnected while connecting') return _say(tr('err.connectCanceled'));

  // Cores: returning to the primary, updates.
  if (has('already on the primary')) return _say(tr('err.core.alreadyPrimary'));
  if (has('not connected')) return _say(tr('err.core.notConnected'));
  if (has('switching right now')) return _say(tr('err.core.switching'));
  if (has('another core is being updated')) return _say(tr('err.core.otherUpdating'));
  if (has('checksum mismatch')) return _say(tr('err.core.checksum'));
  if (has('does not start, kept the old one')) return _say(tr('err.core.notStarted'), details: true);
  final unknownCore = RegExp(r'unknown core "([^"]*)"').firstMatch(e);
  if (unknownCore != null) return _say(tr('err.core.unknown', {'core': unknownCore[1]}));
  // Updates of CoreShift itself.
  if (has('no token for the private releases')) return _say(tr('err.update.noToken'));
  if (has('releases token is invalid or expired')) return _say(tr('err.update.tokenExpired'));
  if (has('no release found, or the token has no access')) return _say(tr('err.update.noRelease'));
  // GitHub out of reach, and its mirror on GitLab too (appupdate.go).
  if (has('; gitlab: ')) return _say(tr('err.update.noGithubGitlab'), details: true);
  if (has('github rate limit')) return _say(tr('err.update.githubRateLater'));
  if (has('update signature')) return _say(tr('err.update.signature'));
  if (has('did not install')) return _say(tr('err.update.notInstalled'), details: true);
  if (has('downloaded update changed or is gone')) return _say(tr('err.update.changed'));
  if (has('start the installer')) return _say(tr('err.update.installer'), details: true);
  if (has('self-update is off')) {
    return _say(tr(platform.isAndroid ? 'settings.update.off.android' : (platform.isLinux ? 'settings.update.off.linux' : 'settings.update.off')));
  }
  if (has('no update is ready to install')) return _say(tr('err.update.notReady'));
  if (low.startsWith('update manifest')) return _say(tr('err.update.manifest'), details: true);
  if (low.startsWith('download update: got ')) return _say(tr('err.update.incomplete'));
  if (low.startsWith('download update:')) return _say(tr('err.update.downloadFailed'), details: true);
  if (has('check for updates')) {
    if (has('no release has')) return _say(tr('err.update.noneForSystem'));
    final gitlab = RegExp(r'GitLab returned (\d{3})').firstMatch(e);
    if (gitlab != null) return _say(tr('err.update.gitlabStatus', {'code': gitlab[1]}));
    if (has('403') || has('429')) return _say(tr('err.update.githubRateHour'));
    return _say(tr('err.update.noGithub'), details: true);
  }
  // A core's download names the core first, "xray: download: …"
  // (coreupdate.go); a speed test's names only its phase.
  final coreDownload = RegExp(r'^[a-z0-9-]+: download: (.*)$', dotAll: true).firstMatch(low);
  if (coreDownload != null) {
    final why = coreDownload[1]!;
    if (why.startsWith('got ')) return _say(tr('err.update.coreIncomplete'));
    final code = RegExp(r'^(\d{3}) ').firstMatch(why);
    if (code != null) return _say(tr('err.update.coreStatus', {'code': code[1]}));
    if (why.contains('eof') || why.contains('connection reset')) return _say(tr('err.update.coreDownloadBroken'), details: true);
    return _say(tr('err.update.coreDownload'), details: true);
  }
  if (RegExp(r'^(download|upload): ').hasMatch(low)) return _say(speedTestError(e), details: true);
  if (has('speed test server unreachable')) return _say(tr('err.speed.unreachable'), details: true);
  if (has('speed test is already running')) return _say(tr('err.speed.running'));
  if (low == 'no servers to test') return _say(tr('err.speed.noServers'));
  if (has('no release build for')) return _say(tr('err.update.noCoreBuild'));
  return null;
}

/// A core's port is someone else's (supervisor/launch.go, connect.go).
bool _portTaken(String low) =>
    low.contains('already in use') ||
    low.contains('forbidden by its access permissions') ||
    low.contains('only one usage of each socket address') ||
    low.contains('another program holds it') ||
    low.contains('open the socks port');

/// What a core logs when the server answered and turned it down, and what
/// the service adds when the cores passed nothing though the server takes a
/// handshake (connect.go, serverAnswersNote): a VLESS server closes on a
/// wrong UUID without a word.
const _rejected = ['reality: processed invalid connection', 'invalid user', 'authentication failed', 'the server takes a handshake from here'];

/// What sort of trouble a failed connection is: the home page's banner
/// says what helps against it and offers its buttons.
enum FailKind {
  /// Another server or a later try may help: the server does not answer,
  /// or nothing more is known.
  server,

  /// The server answered and turned the connection down.
  rejected,

  /// The system: no rights for all apps through the VPN, or no core for it.
  rights,

  /// The VPN's network adapter would not come up, or stopped.
  adapter,

  /// Another program holds the local port.
  port,

  /// No installed core can run this server.
  noCore,
}

/// [FailKind] of a failed connection's [code] (engine/internal/msg) and
/// [raw] text.
FailKind failKind(String code, String raw) {
  if (code.startsWith('tun.unavailable.')) return FailKind.rights;
  if (code.isNotEmpty) return FailKind.server;
  final low = raw.toLowerCase();
  if (_portTaken(low)) return FailKind.port;
  if (low.contains('no installed core supports this node')) return FailKind.noCore;
  if (low.contains('tun mode needs')) return FailKind.rights;
  if (low.contains('start tun layer') || low.contains('tun layer stopped')) return FailKind.adapter;
  if (low.contains('every compatible core failed') && _rejected.any(low.contains)) return FailKind.rejected;
  return FailKind.server;
}

/// [text], a sentence of [humanError], to follow a colon in a longer one:
/// «Не удалось обновить «X»: панель отказала…». A first word that is a name
/// keeps its capital: GitHub, DNS, Android, CoreShift.
String errorClause(String text) {
  if (text.length < 2) return text;
  final first = text.split(RegExp(r'[\s:,.]')).first;
  if (RegExp(r'[A-ZА-ЯЁ]').hasMatch(first.substring(1)) || _names.contains(first)) return text;
  return text[0].toLowerCase() + text.substring(1);
}

const _names = {'Android', 'Windows', 'Linux', 'CoreShift', 'Cloudflare', 'Wi-Fi'};

final _russianLine = RegExp('^[а-яёА-ЯЁ«]');
final _cyrillic = RegExp('[а-яёА-ЯЁ]');

/// Android refused CoreShift the VPN (VpnService.prepare, MainActivity.kt).
/// [unasked]: at once, without its request on the screen. Android does so
/// while another app is the "always-on" VPN («Постоянная VPN»): it gives the
/// VPN to no one else and shows nothing, so pressing «Подключить» again did
/// nothing either. The toast, the home page's notice ([title], [text]) and
/// the journal's line, which says how to fix it.
({String toast, String title, String text, String journal}) vpnRefusedText({required bool unasked}) => unasked
    ? (
        toast: tr('err.vpnRefused.unasked.toast'),
        title: tr('err.vpnRefused.unasked.title'),
        text: tr('err.vpnRefused.unasked.text'),
        journal: tr('err.vpnRefused.unasked.journal'),
      )
    : (
        toast: tr('err.vpnRefused.asked.toast'),
        title: tr('err.vpnRefused.asked.title'),
        text: tr('err.vpnRefused.asked.text'),
        journal: tr('err.vpnRefused.asked.journal'),
      );

/// What the home page says when Android turned the VPN off itself
/// ("android turned the vpn off", engine/mobile): another app took it.
({String title, String text}) get vpnRevokedText => (title: tr('err.vpnRevoked.title'), text: tr('err.vpnRevoked.text'));

/// A service's error as the journal shows it: in the app's language where
/// [humanError] knows it, the service's own Russian as it is, and an error
/// it does not know as it came. Where the cause is more than the
/// translation says (what each core answered, the system's own error), the
/// original follows it.
String journalError(String raw) {
  final e = raw.trim();
  final known = _human(e);
  if (known == null) return e;
  if (!known.details || known.text == e) return known.text;
  final more = ' ${tr('err.moreInJournal')}';
  final text = known.text.endsWith(more) ? known.text.substring(0, known.text.length - more.length) : known.text;
  return '$text ${tr('err.details', {'raw': e})}';
}

/// Where the original text begins in a journal line that [journalError]
/// ended with it, or -1: the page keeps that tail folded, it is the
/// service's English among the app's words. A line keeps the language it
/// was written in, so both are looked for.
int journalDetailsAt(String message) {
  for (final words in [uiRu, uiEn]) {
    final mark = ' ${(words['err.details'] ?? '').replaceAll('{raw}', '')}';
    if (mark.length < 3) continue;
    final at = message.indexOf(mark);
    if (at > 0) return at;
  }
  return -1;
}

/// Whether a core's update check failed for a reason that passes: no
/// network, GitHub not answering or limiting checks, the service not
/// reachable. Not: the release itself, such as no build for this system.
bool coreCheckTemporary(String raw) {
  final low = raw.toLowerCase();
  // Reaching GitHub, or what it answered (coreupdate.Latest).
  if (low.contains('check for updates')) return true;
  const release = ['no release build for', 'release has no', 'not a version', 'not where the project publishes', 'gives no sha-256', 'unknown core'];
  return !release.any(low.contains);
}

/// Why a core's update check failed, to end a sentence of the journal that
/// already says what failed: "нет связи с GitHub", not "Не удалось
/// проверить обновления: нет связи с GitHub.".
String coreCheckReason(String raw) {
  final low = raw.toLowerCase();
  if (low.contains('403') || low.contains('429') || low.contains('rate limit')) return tr('err.coreCheck.limited');
  if (low.contains('check for updates')) {
    if (low.contains('timeout') || low.contains('deadline exceeded')) return tr('err.coreCheck.timeout');
    return tr('err.coreCheck.noLink');
  }
  if (low.contains('no release build for')) return tr('err.coreCheck.noBuild');
  final text = humanError(raw);
  if (text.isEmpty) return text;
  // A sentence of its own: lower-case and without the full stop. A first
  // word with a capital inside (GitHub, CoreShift, DNS) is a name: kept.
  final s = text.endsWith('.') ? text.substring(0, text.length - 1) : text;
  if (RegExp(r'[A-Z]').hasMatch(s.split(' ').first.substring(1))) return s;
  return s[0].toLowerCase() + s.substring(1);
}

/// The one journal line for automatic checks of the cores that keep
/// failing: [failed] maps each core to the service's error, '' meaning
/// the service could not be asked at all.
String coreCheckFailedText(Map<String, String> failed, int times, {required bool retryInHour}) {
  final cores = failed.keys.where((k) => k.isNotEmpty).toList();
  final reasons = failed.values.map(coreCheckReason).toSet().join('; ');
  return tr('err.coreCheck.failed', {
    'cores': cores.isEmpty ? '' : ' (${cores.join(', ')})',
    'times': times,
    'reasons': reasons,
    'when': retryInHour ? tr('err.coreCheck.inHour') : tr('err.coreCheck.tomorrow'),
  });
}

/// The store reports every invalid setting on its own line, e.g.
/// `routing.direct_domains: "bad domain" is not a domain`. Returns null
/// when no line is about a list the user typed.
String? _settingsErrors(String e) {
  final rules = <(RegExp, String Function(Match))>[
    (RegExp(r'"(.*)": write internationalized names in punycode'), (m) => tr('err.set.punycode', {'v': m[1]})),
    // The DNS fields: the engine's words, which the app checks before sending.
    (
      RegExp(r'dns\.\w+: (?:tunlayer: )?DNS server "(.*)": unsupported scheme "?([^"]*)"?'),
      (m) => m[2]!.isEmpty ? tr('err.dns.bad', {'v': m[1]}) : tr('err.dns.scheme', {'scheme': m[2]}),
    ),
    (RegExp(r'dns\.\w+: (?:tunlayer: )?DNS server "(.*)":'), (m) => tr('err.dns.bad', {'v': m[1]})),
    (RegExp(r'dns\.\w+: (?:tunlayer: )?empty DNS server'), (m) => tr('err.dns.empty')),
    (RegExp(r'"(.*)" is not a domain'), (m) => tr('err.notDomain', {'v': m[1]})),
    (RegExp(r'"(.*)" is too long'), (m) => tr('err.set.tooLong', {'v': m[1]})),
    (RegExp(r'"(.*)" is not an address or subnet'), (m) => tr('err.notAddress', {'v': m[1]})),
    (RegExp('"(.*)" overlaps the tunnel\'s own addresses'), (m) => tr('err.set.overlap', {'v': m[1]})),
    (RegExp(r'"(.*)" is not a program name'), (m) => tr('err.set.notProgram', {'v': m[1]})),
    (RegExp(r'at most (\d+) (apps|entries)'), (m) => tr('err.set.atMostEntries', {'n': m[1]})),
    // The user's rules and where their categories come from.
    (RegExp(r'"(.*)": (category name may have only|category name has|empty category or attribute)'), (m) => tr('err.set.categoryChars', {'v': m[1]})),
    (RegExp(r'"(.*)": no category name'), (m) => tr('err.set.noCategory', {'v': m[1]})),
    (RegExp(r'"(.*)": category name is longer than (\d+)'), (m) => tr('err.set.categoryLong', {'v': m[1], 'n': m[2]})),
    (RegExp(r'"(.*)": geoip categories have no attributes'), (m) => tr('err.set.geoipAttrs', {'v': m[1]})),
    (RegExp(r'"(.*)": "(.*)" is not an action'), (m) => tr('err.set.badAction', {'v': m[1], 'action': m[2]})),
    (RegExp(r'at most (\d+) categories'), (m) => tr('err.set.atMostCategories', {'n': m[1]})),
    (RegExp(r'routing\.geo\.\w+: link must start with https'), (m) => tr('err.set.linkHttps')),
    // "{name}" is the placeholder of the link, said as it is.
    (RegExp(r'routing\.geo\.\w+: link has \{name\} more than once'), (m) => tr('err.set.linkNameOnce', {'name': '{name}'})),
    (RegExp(r'routing\.geo\.\w+: link must not have a user name'), (m) => tr('err.set.linkUser')),
    (RegExp(r'routing\.geo\.\w+: link (has spaces|is longer)'), (m) => tr('err.set.linkBad')),
    // The login and password of the proxy without VPN (store/proxy.go).
    (RegExp(r'^proxy: user and pass go together'), (m) => tr('err.proxy.pair')),
    (RegExp(r'^proxy: user and pass are at most'), (m) => tr('err.proxy.long')),
    (RegExp(r'^proxy\.user: no colon'), (m) => tr('err.proxy.colon')),
    (RegExp(r'^proxy: user and pass must be printable'), (m) => tr('err.proxy.printable')),
    // Said in Russian already (the demo).
    (RegExp(r'^routing\.[a-z_.]+: ([А-Яа-яЁё«{].*)$'), (m) => m[1]!),
  ];
  var matched = false;
  final lines = [
    for (final line in e.split('\n'))
      if (line.trim().isNotEmpty)
        () {
          for (final (re, text) in rules) {
            final m = re.firstMatch(line);
            if (m != null) {
              matched = true;
              return text(m);
            }
          }
          return line;
        }(),
  ];
  return matched ? lines.toSet().join('\n') : null;
}
