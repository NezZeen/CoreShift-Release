import '../l10n/strings.dart';

/// The kinds of DNS server the engine takes (tunlayer/upstream.go).
const _schemes = {'udp', 'tcp', 'tls', 'dot', 'https', 'doh', 'h3', 'quic', 'doq'};

/// A host name in ASCII: "dns.google", "dns.adguard-dns.com".
final _hostName = RegExp(r'^[a-z0-9_]([a-z0-9_-]*[a-z0-9_])?(\.[a-z0-9_]([a-z0-9_-]*[a-z0-9_])?)*\.?$', caseSensitive: false);

bool _ipv4(String s) {
  try {
    Uri.parseIPv4Address(s);
    return true;
  } on FormatException {
    return false;
  }
}

bool _ipv6(String s) {
  try {
    Uri.parseIPv6Address(s);
    return true;
  } on FormatException {
    return false;
  }
}

bool _port(String s) {
  final n = int.tryParse(s);
  return n != null && n > 0 && n < 65536;
}

bool _host(String s) => _ipv4(s) || _ipv6(s) || (_hostName.hasMatch(s) && s.contains(RegExp('[a-z]', caseSensitive: false)));

/// "1.1.1.1", "1.1.1.1:5353", "2606:4700::1111", "[2606:4700::1111]:53",
/// "dns.example": the forms without a scheme.
bool _bare(String s) {
  if (_ipv4(s) || _ipv6(s)) return true;
  if (s.startsWith('[')) {
    final end = s.indexOf(']');
    if (end < 0 || !_ipv6(s.substring(1, end))) return false;
    final rest = s.substring(end + 1);
    return rest.isEmpty || (rest.startsWith(':') && _port(rest.substring(1)));
  }
  final i = s.lastIndexOf(':');
  if (i < 0) return _host(s);
  return s.indexOf(':') == i && _host(s.substring(0, i)) && _port(s.substring(i + 1));
}

/// Why [raw] is no DNS server address the engine would take and use, in
/// words, or null when it is one. Empty is allowed only with [allowEmpty]
/// (the direct DNS: the system's). Stricter than the engine, which takes
/// any text without "://" for a host name and fails only when connecting.
String? dnsAddressError(String raw, {bool allowEmpty = false}) {
  final v = raw.trim();
  if (v.isEmpty) return allowEmpty ? null : tr('err.dns.empty');
  if (v.contains(RegExp(r'\s'))) return tr('err.dns.bad', {'v': v});
  final sep = v.indexOf('://');
  if (sep < 0) return _bare(v) ? null : tr('err.dns.bad', {'v': v});
  final scheme = v.substring(0, sep).toLowerCase();
  if (!_schemes.contains(scheme)) return tr('err.dns.scheme', {'scheme': scheme});
  final u = Uri.tryParse(v);
  if (u == null || u.host.isEmpty || !_host(u.host)) return tr('err.dns.bad', {'v': v});
  final auth = v.substring(sep + 3).split('/').first;
  final colon = auth.lastIndexOf(':');
  if (colon > auth.lastIndexOf(']') && !_port(auth.substring(colon + 1))) return tr('err.dns.bad', {'v': v});
  return null;
}
