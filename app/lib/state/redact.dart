/// What the journal copied for support hides: the user pastes it into chats.
///
/// The same rules as the engine's (engine/internal/redact), which hides the
/// secrets before a line reaches the app; both are tested against
/// engine/internal/redact/testdata/probes.tsv. Here they cover what the
/// app writes itself and what an older service sends.
///
/// The copy keeps what explains a failure: the error, the server's host and
/// port, the sites and addresses a connection went to. It drops:
///
/// - a link's user part, path, query and fragment: «vless://…@host:443»,
///   «https://panel.example.com/…»; a link whose host is not readable
///   (`vmess://<base64>`) keeps only its scheme;
/// - the path after a host without a scheme when it carries a token
///   (`panel.example.com/api/sub/<token>`).
/// - UUIDs, with dashes or without: `<uuid>`;
/// - the values of password=, auth=, obfs-password=, private_key, psk,
///   token, uuid, id, pbk, sid and their kin, as key=value, key: value and
///   "key": "value"; «public key X», «short id X» in words;
/// - WireGuard keys standing alone; e-mail addresses.
///
/// [hideSites] hides the names of the sites besides, when the user asks.
String redactForSupport(String line) {
  if (line.length < 8) return line;
  var s = line.replaceAllMapped(_urlRe, (m) => _link(m[0]!));
  s = s.replaceAllMapped(_pathTokenRe, (m) => _schemelessPath(m[0]!));
  s = s.replaceAllMapped(_jsonKeyRe, (m) => '"${m[1]}"${m[2]}"$_hidden"');
  s = s.replaceAllMapped(_kvRe, (m) => '${m[1]}${m[2]}$_hidden');
  s = s.replaceAllMapped(_yamlKeyRe, (m) => '${m[1]}${m[2]}$_hidden');
  s = s.replaceAllMapped(_proseKeyRe, (m) => _prose(m[0]!));
  s = s.replaceAll(_uuidRe, '<uuid>');
  s = s.replaceAllMapped(_hex32Re, (m) => '${m[1]}<uuid>');
  s = s.replaceAllMapped(_wgKeyRe, (m) => '${m[1]}<key>');
  return s.replaceAll(_emailRe, '<email>');
}

const _hidden = '<hidden>';

const _keys =
    r'password|passwd|pass|pwd|auth|auth[_-]str|obfs[_-]password|private[_-]?key|pre[_-]?shared[_-]?key|psk|token|access[_-]token|secret|uuid|id|pbk|public[_-]?key|sid|short[_-]?id';

final _urlRe = RegExp(r'''\b[a-zA-Z][a-zA-Z0-9+.-]{1,15}://[^\s"'<>)]+''');
final _hostPortRe = RegExp(
  r'^(?:[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?)*\.[A-Za-z]{2,}|localhost|\d{1,3}(?:\.\d{1,3}){3}|\[[0-9A-Fa-f:.]+\])(?::\d{1,5})?$',
);
final _pathTokenRe = RegExp(r'''\b(?:[A-Za-z0-9-]+\.)+[A-Za-z]{2,}(?::\d{1,5})?(?:/[^\s"'<>)\]/]*)+''');
final _jsonKeyRe = RegExp('"($_keys)"(\\s*:\\s*)"[^"]*"', caseSensitive: false);
final _kvRe = RegExp('(\\b(?:$_keys))(\\s*=\\s*)(?:"[^"]*"|\'[^\']*\'|[^\\s&,;"\')\\]]+)', caseSensitive: false);
final _yamlKeyRe = RegExp(
  r'''(\b(?:password|passwd|private[_-]key|pre[_-]shared[_-]key|auth[_-]str|obfs[_-]password|psk|public[_-]key|short[_-]id))(:\s+)[^\s,;"'}]+''',
  caseSensitive: false,
);
final _proseKeyRe = RegExp(r'''\b(public key|private key|short id|pre-shared key|preshared key)\s+[^\s,;"']+''', caseSensitive: false);
final _uuidRe = RegExp(r'\b[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}\b');
final _hex32Re = RegExp(r'(^|[^0-9A-Za-z_])[0-9a-fA-F]{32}\b');
final _wgKeyRe = RegExp(r'(^|[^A-Za-z0-9+/])[A-Za-z0-9+/]{43}=');
final _emailRe = RegExp(r'\b[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}\b');

String _prose(String m) {
  final i = m.lastIndexOf(RegExp(r'[ \t]'));
  final v = m.substring(i + 1);
  if (v.length < 16 && !v.contains(RegExp(r'[0-9]'))) return m;
  return '${m.substring(0, i)} $_hidden';
}

String _link(String whole) {
  // A sentence's stop after a link is not part of it.
  final u = whole.replaceFirst(RegExp(r'[.,:;!?]+$'), '');
  final stop = whole.substring(u.length);
  final i = u.indexOf('://');
  final scheme = u.substring(0, i);
  var auth = u.substring(i + 3);
  var tail = '';
  final j = auth.indexOf(RegExp(r'[/?#]'));
  if (j >= 0) {
    tail = auth.substring(j);
    auth = auth.substring(0, j);
  }
  var user = false;
  final at = auth.lastIndexOf('@');
  if (at >= 0) {
    auth = auth.substring(at + 1);
    user = true;
  }
  if (!_hostPortRe.hasMatch(auth)) return '$scheme://…$stop';
  return '$scheme://${user ? '…@' : ''}$auth${tail.isNotEmpty && tail != '/' ? '/…' : ''}$stop';
}

String _schemelessPath(String m) {
  final i = m.indexOf('/');
  final host = m.substring(0, i);
  if (_isFileName(host)) return m;
  final parts = m.substring(i).replaceAll(RegExp(r'^/+|/+$'), '').split('/');
  for (var k = 0; k < parts.length; k++) {
    if (_tokenLike(parts[k])) return '$host/…';
    if (_subWords.contains(parts[k].toLowerCase()) && k < parts.length - 1) return '$host/…';
  }
  return m;
}

const _subWords = {'sub', 'subs', 'subscribe', 'subscription', 'subscriptions', 'token', 'link', 's'};

bool _tokenLike(String p) {
  if (p.runes.length < 16) return false;
  var letters = false, digits = false;
  for (final r in p.runes) {
    final c = String.fromCharCode(r);
    if (r >= 0x30 && r <= 0x39) {
      digits = true;
    } else if (!'-_.=~%'.contains(c)) {
      letters = true;
    }
  }
  return letters && digits;
}

const _fileExt = {
  'go', 'json', 'dat', 'db', 'exe', 'yaml', 'yml', 'txt', 'log', 'srs', 'mmdb', 'dll', 'so', 'toml', //
  'conf', 'sh', 'js', 'html', 'tmp', 'bak', 'zip', 'gz', 'tar', 'lock', 'pid', 'sock', 'dart', 'msi',
};

bool _isFileName(String host) {
  final c = host.indexOf(':');
  if (c >= 0) host = host.substring(0, c);
  final j = host.lastIndexOf('.');
  return j >= 0 && _fileExt.contains(host.substring(j + 1).toLowerCase());
}

/// What [hideSites] puts for a site's name.
const siteMark = '<site>';

final _siteRe = RegExp(r'\b(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,24}\b');

/// [line] without the names of the sites in it, but those in [keep] (the
/// server's) and file names. Addresses stay: they say less of what the user
/// opened, and the server's is one of them.
String hideSites(String line, [Iterable<String> keep = const []]) => line.replaceAllMapped(_siteRe, (m) {
  final name = m[0]!;
  if (_isFileName(name)) return name;
  for (final k in keep) {
    if (k.isNotEmpty && k.toLowerCase() == name) return name;
  }
  return siteMark;
});

/// Whether [line] names a site, as [hideSites] would hide it.
bool namesSite(String line, [Iterable<String> keep = const []]) => hideSites(line, keep) != line;
