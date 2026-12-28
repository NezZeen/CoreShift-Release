import 'dart:async';
import 'dart:convert';
import 'dart:math';

import '../l10n/engine_strings.dart';
import '../l10n/strings.dart';
import 'backend.dart';
import 'models.dart';
import 'punycode.dart';
import 'rules.dart';
import 'demo_geo.dart';
import 'geo.dart';
import '../version.dart';

/// A simulated daemon for previewing the UI (`--dart-define=DEMO=true`, and
/// always on the web). It answers the same endpoints as the real one.
/// A panel's gigabyte (see formatQuota).
const double _gib = 1024.0 * 1024 * 1024;

/// The schemes of the server links the service reads.
const _demoSchemes = {'vless', 'vmess', 'trojan', 'ss', 'hy2', 'hysteria2', 'tuic', 'anytls', 'wireguard', 'wg'};

/// A link's name after its '#', unescaped; typed as it is, Cyrillic too.
String _demoName(String s) {
  try {
    return Uri.decodeComponent(s);
  } on ArgumentError {
    return s;
  }
}

class DemoBackend implements Backend {
  final _events = StreamController<Event>.broadcast();
  final _rand = Random(7);
  final _recent = <Event>[];
  Timer? _health;
  Timer? _crash;
  Timer? _traffic;
  Timer? _dnsDown;
  int _up = 0, _down = 0;

  /// The speed test of the servers: running, asked to stop, how far it is
  /// and what it has downloaded.
  bool _speedRunning = false, _speedStop = false;
  bool _latencyRunning = false, _latencyStop = false;
  int _speedDone = 0, _speedTotal = 0, _speedBytes = 0, _speedEach = 0;

  /// Whether the device is on mobile data, which the speed test's question
  /// on a phone says; a test sets it.
  bool mobileData = false;
  final Map<String, String> _versions = {'xray': '26.3.27', 'sing-box': '1.14.2', 'mihomo': '1.19.31'};

  /// The settings it started with: its fresh install (GET /v1/settings/defaults).
  late final Json _defaults;

  Json _settings = {
    'tun': true,
    'ipv6': true,
    'kill_switch': false,
    'auto_connect': false,
    'cores': {
      'priority': ['xray', 'sing-box', 'mihomo'],
      'mode': 'auto',
      'health_url': 'http://cp.cloudflare.com/generate_204',
      'health_interval_s': 15,
      'health_failures': 3,
      'max_latency_ms': 0,
      'return_after_min': 10,
      'latency_test': 'proxy', // ping on Android, set by the constructor
      'latency_version': 1,
      'speed_mb': 10,
      'speed_mode': 'full',
      'speed_seconds': 5,
      'speed_no_ask': false,
      'fragment': false,
      'switch_server': true,
    },
    'dns': {'remote': 'https://1.1.1.1/dns-query', 'direct': '', 'fake_ip': true, 'block_browser_doh': false, 'block_dot': false, 'strict': true},
    'routing': {
      'mode': 'all',
      'russia_direct': true,
      'direct_domains': <String>[],
      'direct_apps': ['qbittorrent.exe'],
      'direct_ips': <String>[],
      'proxy_domains': <String>[],
      'proxy_ips': <String>[],
      'proxy_apps': <String>[],
      'app_filter': 'all',
      'filter_apps': <String>[],
      'block_domains': <String>[],
      'block_ads': true,
      'russia_abroad': false,
      'rules': <Map<String, dynamic>>[],
      'geo': {'source': 'sagernet', 'geosite_url': '', 'geoip_url': '', 'presets': false},
    },
    'updates': {'auto': true, 'interval_hours': 12, 'user_agent': ''},
    'app_update': {'auto': true, 'source': ''},
    'log': {'verbose': false, 'version': 1},
    // The proxy without TUN: the system proxy on a computer, the
    // credentials of «Прокси без VPN» on a phone (made up for the demo).
    'proxy': {'system': false, 'user': 'csdemo7', 'pass': 'Demo7Passw0rdNotReal', 'open_http': false},
  };

  Json _appUpdate = {'state': 'idle', 'checked_at': DateTime.now().toUtc().toIso8601String()};

  /// A release appears on checking; it waits while the demo is connected.
  Future<void> _demoAppUpdate() async {
    _appUpdate = {..._appUpdate, 'state': 'checking'};
    _emit({'kind': 'app-update', 'reason': 'checking'});
    await Future.delayed(const Duration(milliseconds: 800));
    _appUpdate = {
      'state': 'ready',
      'version': '0.3.0',
      'build': 9,
      'checked_at': DateTime.now().toUtc().toIso8601String(),
      'waiting': _status['state'] == 'connected',
    };
    _emit({'kind': 'app-update', 'reason': 'ready', 'line': '0.3.0'});
  }

  static const _features = {
    'xray': ['vless', 'vmess', 'trojan', 'shadowsocks', 'hysteria2', 'wireguard', 'ws', 'grpc', 'httpupgrade', 'xhttp', 'reality'],
    'sing-box': ['vless', 'vmess', 'trojan', 'shadowsocks', 'hysteria2', 'tuic', 'anytls', 'wireguard', 'ws', 'grpc', 'http', 'httpupgrade', 'reality'],
    'mihomo': ['vless', 'vmess', 'trojan', 'shadowsocks', 'hysteria2', 'tuic', 'anytls', 'wireguard', 'ws', 'grpc', 'http', 'httpupgrade', 'reality'],
  };

  final List<Json> _subs = [];
  Json? _selection;
  Json _status = {'state': 'idle', 'tun': true};
  Json? _lastNode;
  bool _pending = false;

  /// The settings the connection uses, as the service compares them: not
  /// auto-connect, nor the updates.
  String _connSettings = '';
  String _connPart(Json s) {
    final part = jsonDecode(jsonEncode(s)) as Json..removeWhere((k, _) => const {'auto_connect', 'updates', 'app_update'}.contains(k));
    // The app sets the system proxy at once: no reason to reconnect.
    (part['proxy'] as Map?)?.remove('system');
    return jsonEncode(part);
  }

  /// Traffic per day, oldest first, ending with today (GET /v1/stats).
  final List<List<int>> _history = [];
  int _todayUp = 0, _todayDown = 0;

  List<List<int>> _makeHistory() {
    final r = Random(11);
    final days = <List<int>>[];
    for (var i = 29; i >= 1; i--) {
      final weekend = DateTime.now().subtract(Duration(days: i)).weekday >= 6;
      // A few days the VPN was off, the rest browsing and the odd big download.
      final down = i % 9 == 4 ? 0 : ((weekend ? 3.2e9 : 1.1e9) * (.3 + r.nextDouble() * 1.7)).round();
      days.add([(down * (.06 + r.nextDouble() * .09)).round(), down]);
    }
    _todayUp = 82000000;
    _todayDown = 1240000000;
    return days;
  }

  String _date(int daysAgo) {
    final d = DateTime.now().subtract(Duration(days: daysAgo));
    return '${d.year}-${d.month.toString().padLeft(2, '0')}-${d.day.toString().padLeft(2, '0')}';
  }

  Json _stats(int n) {
    final all = [
      for (var i = 0; i < _history.length; i++) {'date': _date(_history.length - i), 'up': _history[i][0], 'down': _history[i][1]},
      {'date': _date(0), 'up': _todayUp, 'down': _todayDown},
    ];
    return {'days': all.sublist(all.length - n.clamp(1, all.length))};
  }

  /// [empty] starts as a fresh install, without subscriptions, a chosen
  /// server, traffic or a journal, for the first-run wizard (`--dart-define=DEMO_EMPTY=true`).
  ///
  /// [android] starts with the phone's way to test latency, a TCP ping; the
  /// desktop's goes through the server, as the engine's defaults do.
  bool get android => _android;
  bool _android = false;

  DemoBackend({bool empty = false, bool android = false}) {
    _android = android;
    if (android) _settings['cores']['latency_test'] = 'ping';
    _defaults = jsonDecode(jsonEncode(_settings)) as Json;
    // A fresh install has nothing behind it, as the engine's: no traffic
    // counted, no earlier session in the journal.
    if (empty) return;
    _history.addAll(_makeHistory());
    _seedJournal();
    _subs.add(
      _makeSub(
        'a1b2c3',
        'NorthLink Premium',
        'https://sub.northlink.example/api/v1/client/TOKEN',
        [
          // Named as panels name them: a flag, then the place.
          ['\u{1F1F3}\u{1F1F1} Amsterdam', 'vless', 'tcp +vision', 'reality', 'nl1.northlink.example'],
          ['\u{1F1F3}\u{1F1F1} Rotterdam', 'vless', 'grpc', 'reality', 'nl2.northlink.example'],
          ['\u{1F1E9}\u{1F1EA} Frankfurt', 'vless', 'xhttp/auto', 'reality', 'de1.northlink.example'],
          ['\u{1F1E9}\u{1F1EA} Falkenstein', 'trojan', 'tcp', 'tls', 'de2.northlink.example'],
          ['\u{1F1E9}\u{1F1EA} Nuremberg', 'vmess', 'ws', 'tls', 'de3.northlink.example'],
          ['\u{1F1EB}\u{1F1EE} Helsinki', 'hysteria2', 'quic', 'tls', 'fi1.northlink.example'],
          ['\u{1F1F8}\u{1F1EA} Stockholm', 'tuic', 'quic', 'tls', 'se1.northlink.example'],
          ['\u{1F1FA}\u{1F1F8} New York', 'trojan', 'grpc', 'tls', 'us1.northlink.example'],
          ['\u{1F1FA}\u{1F1F8} Los Angeles', 'vless', 'ws', 'tls', 'us2.northlink.example'],
          ['\u{1F1F9}\u{1F1F7} Istanbul', 'vmess', 'ws', 'tls', 'tr1.northlink.example'],
          ['\u{1F1F0}\u{1F1FF} Almaty', 'shadowsocks', 'tcp', 'none', 'kz1.northlink.example'],
          ['\u{1F1EF}\u{1F1F5} Tokyo', 'anytls', 'tcp', 'tls', 'jp1.northlink.example'],
          ['\u{1F1EC}\u{1F1E7} London', 'vless', 'tcp +vision', 'reality', 'uk1.northlink.example'],
          ['\u{1F1F8}\u{1F1EC} Singapore', 'trojan', 'ws', 'tls', 'sg1.northlink.example'],
        ],
        used: 142 * _gib,
        total: 500 * _gib,
        expireDays: 47,
        announce: 'В пятницу с 02:00 до 04:00 по Москве обновляем серверы в Германии. Соединение может прерваться на пару минут: переподключитесь.',
        provider: {
          // What the panel's Xray template says, in the daemon's words.
          'enabled': true,
          'strategy': 'ipifnonmatch',
          'rules': 6,
          'proxy': 2,
          'direct': 2,
          'block': 2,
          'dns': 2,
          'skipped': 1,
          'skipped_items': 2,
          'skipped_dns': 0,
          'samples': [
            {
              'action': 'direct',
              'rules': ['geosite:category-ru, domain:site.example, full:www.full.example, keyword:bank', 'geoip:ru, geoip:private, 192.0.2.0/24'],
            },
            {
              'action': 'proxy',
              'rules': ['geosite:google, geosite:youtube', 'regexp:^cdn[0-9]+\\.media\\.example\$'],
            },
            {
              'action': 'block',
              'rules': ['bittorrent', 'port 25; tcp'],
            },
          ],
        },
      ),
    );
    _subs.add(
      _makeSub(
        'd4e5f6',
        '',
        'https://panel.backup.example/sub/TOKEN',
        [
          ['Warsaw', 'vless', 'grpc', 'reality', '203.0.113.21'],
          ['Riga', 'wireguard', 'udp', 'none', '203.0.113.22'],
        ],
        title: 'Резерв',
        used: 18 * _gib,
        total: 100 * _gib,
        expireDays: 7,
      ),
    );
    final first = (_subs[0]['nodes'] as List).first as Json;
    _selection = {'subscription': 'a1b2c3', 'fingerprint': first['fingerprint'], 'name': first['name']};
  }

  @override
  String get description => 'демо-режим';

  @override
  String get view => '';

  List<String> _chain(String protocol, String transport) {
    final net = transport.split(RegExp(r'[ /]')).first;
    final prio = _settings['cores']['mode'] == 'manual'
        ? [_settings['cores']['manual'] as String? ?? 'xray']
        : List<String>.from(_settings['cores']['priority'] as List);
    return prio.where((k) {
      final f = _features[k]!;
      return f.contains(protocol) && (const ['tcp', 'quic', 'udp'].contains(net) || f.contains(net));
    }).toList();
  }

  Json _node(List<String> n) => {
    'fingerprint': base64Url.encode(utf8.encode(n[0] + n[1])).replaceAll('=', ''),
    'name': n[0],
    'protocol': n[1],
    'transport': n[2],
    'security': n[3],
    'server': n[4],
    'port': 443,
    'cores': _chain(n[1], n[2]),
  };

  Json _makeSub(
    String id,
    String name,
    String url,
    List<List<String>> nodes, {
    String title = '',
    double used = 0,
    double total = 0,
    int expireDays = 0,
    String announce = '',
    Json? provider,
  }) {
    final now = DateTime.now();
    return {
      'id': id,
      'name': name,
      'display_name': name.isNotEmpty ? name : (title.isNotEmpty ? title : 'Subscription'),
      'url': url,
      if (url.startsWith('http://')) 'insecure': true,
      'info': {
        'title': title,
        'upload': (used * .1).round(),
        'download': (used * .9).round(),
        'total': total.round(),
        if (expireDays > 0) 'expire': now.add(Duration(days: expireDays)).toUtc().toIso8601String(),
        'update_interval_hours': 12,
        // Both kinds of support chats, to show their buttons.
        if (url.isNotEmpty) 'support_url': url.contains('backup') ? 'https://vk.me/example_support' : 'https://t.me/example_support',
        if (url.isNotEmpty && !url.contains('backup')) 'web_page_url': 'https://northlink.example/account',
        // The provider's announcement and its link.
        if (announce.isNotEmpty) ...{'announce': announce, 'announce_url': 'https://northlink.example/news/maintenance'},
      },
      'format': provider != null ? 'xray-json' : 'base64',
      'provider': ?provider,
      'nodes': nodes.map(_node).toList(),
      'added_at': now.subtract(const Duration(days: 20)).toUtc().toIso8601String(),
      'updated_at': now.subtract(const Duration(minutes: 12)).toUtc().toIso8601String(),
      'checked_at': now.subtract(const Duration(minutes: 12)).toUtc().toIso8601String(),
      'next_update': now.add(const Duration(hours: 11, minutes: 48)).toUtc().toIso8601String(),
    };
  }

  /// An earlier session for the journal to show: a connection, a core that
  /// crashed and the switch to the next, an error, and the end. Replayed,
  /// so it fills the journal without toasts.
  void _seedJournal() {
    final start = DateTime.now().subtract(const Duration(hours: 3));
    var t = start;
    void at(int seconds, Json j) {
      t = t.add(Duration(seconds: seconds));
      _recent.add(Event.fromJson({'time': t.toUtc().toIso8601String(), ...j}));
    }

    at(0, {'kind': 'state', 'state': 'connecting'});
    at(1, {'kind': 'core-state', 'core': 'xray', 'reason': 'starting'});
    at(0, {'kind': 'log', 'source': 'xray', 'line': 'Xray 26.3.27 started'});
    at(1, {'kind': 'tun', 'reason': 'up'});
    at(0, {'kind': 'dns', 'reason': 'applied'});
    at(0, {'kind': 'core-state', 'core': 'xray', 'reason': 'connected'});
    at(0, {'kind': 'state', 'state': 'connected', 'core': 'xray'});
    at(0, _netinfo());
    at(1500, {'kind': 'health', 'core': 'xray', 'error': 'нет ответа', 'code': 'net.timeout'});
    at(15, {'kind': 'health', 'core': 'xray', 'error': 'нет ответа', 'code': 'net.timeout'});
    at(2, {
      'kind': 'core-failed',
      'core': 'xray',
      'reason': 'health-check',
      'error': 'проверка связи не прошла 3 раза подряд: нет ответа',
      'code': 'core.health_failed',
      'args': {
        'n': 3,
        'err': {'code': 'net.timeout'},
      },
    });
    at(1, {'kind': 'swap', 'core': 'sing-box', 'from': 'xray', 'reason': 'health-check'});
    at(0, {'kind': 'core-state', 'core': 'sing-box', 'reason': 'connected'});
    at(0, {'kind': 'health', 'core': 'sing-box', 'latency_ms': 212});
    at(600, {'kind': 'swap', 'core': 'xray', 'from': 'sing-box', 'reason': 'return-to-primary'});
    at(1, {'kind': 'health', 'core': 'xray', 'latency_ms': 168});
    at(1800, {'kind': 'error', 'error': 'subscription panel.backup.example: server returned 502 Bad Gateway'});
    at(900, {'kind': 'state', 'state': 'disconnecting'});
    at(1, {'kind': 'dns', 'reason': 'reverted'});
    at(0, {'kind': 'tun', 'reason': 'down'});
    at(0, {'kind': 'state', 'state': 'idle'});
  }

  void _emit(Json j) {
    final e = Event.fromJson({'time': DateTime.now().toUtc().toIso8601String(), ...j});
    _recent.add(e);
    if (_recent.length > 300) _recent.removeAt(0);
    _events.add(e);
  }

  Json _statusJson() => {..._status, if (_pending && _status['state'] == 'connected') 'settings_pending': true};

  Json? _findNode(String sub, String fp) {
    for (final s in _subs) {
      if (s['id'] != sub) continue;
      for (final n in s['nodes'] as List) {
        if (n['fingerprint'] == fp) return n as Json;
      }
    }
    return null;
  }

  Json _selectionJson() {
    final sel = _selection;
    if (sel == null) return {'subscription': '', 'fingerprint': '', 'name': '', 'available': false};
    final n = _findNode(sel['subscription'], sel['fingerprint']);
    return {...sel, 'available': n != null, 'node': ?n};
  }

  Future<void> _connect(Json node) async {
    _stop(silent: true);
    _lastNode = node;
    _pending = false;
    _connSettings = _connPart(_settings);
    final chain = _chain(node['protocol'], node['transport']);
    if (chain.isEmpty) throw const ApiError(502, 'no installed core supports this node');
    final tun = _settings['tun'] == true;
    _status = {'state': 'connecting', 'node': node['name'], 'protocol': node['protocol'], 'chain': chain, 'tun': tun};
    _emit({'kind': 'state', 'state': 'connecting'});
    await Future.delayed(const Duration(milliseconds: 900));
    _emit({'kind': 'core-state', 'core': chain.first, 'reason': 'starting'});
    await Future.delayed(const Duration(milliseconds: 500));
    _emit({'kind': 'health', 'core': chain.first, 'latency_ms': 180 + _rand.nextInt(80)});
    if (tun) {
      _emit({'kind': 'tun', 'reason': 'up'});
      _emit({'kind': 'dns', 'reason': 'applied'});
    } else {
      final system = (_settings['proxy'] as Map?)?['system'] == true;
      _emit({
        'kind': 'proxy',
        'reason': 'up',
        'line': system
            ? 'прокси SOCKS5 и HTTP на 127.0.0.1:17890 открыт; системный прокси настроит приложение'
            : 'прокси SOCKS5 и HTTP на 127.0.0.1:17890 открыт для программ, настроенных на него',
        'code': system ? 'proxy.up.system' : 'proxy.up.manual',
        'args': {'addr': '127.0.0.1:17890'},
      });
    }
    _status = {..._status, 'state': 'connected', 'core': chain.first, 'failed': <String, String>{}, 'since': DateTime.now().toUtc().toIso8601String()};
    _emit({'kind': 'core-state', 'core': chain.first, 'reason': 'connected'});
    _emit({'kind': 'state', 'state': 'connected', 'core': chain.first});
    _emit(_netinfo());
    _startTimers(chain);
    _startDnsFallback(tun);
  }

  /// A DNS of the user's own for direct sites that this pretend network
  /// blocks (AdGuard's addresses, as a white list does): a while after
  /// connecting the demo says the network's DNS answers instead, as the
  /// engine does when lookups fail.
  void _startDnsFallback(bool tun) {
    final direct = '${(_settings['dns'] as Map)['direct'] ?? ''}'.trim();
    final kind = tun ? _demoDnsBlock(direct) : null;
    if (kind == null) return;
    final addr = RegExp(r'(\d+\.\d+\.\d+\.\d+)').firstMatch(direct)?[1] ?? direct;
    _dnsDown = Timer(const Duration(seconds: 2), () {
      final why = {'code': 'dns.why.$kind'};
      _status = {..._status, 'direct_dns': addr, 'direct_dns_why': why};
      final reason = kind == 'refused' ? 'соединение отклонено' : 'нет ответа';
      _emit({
        'kind': 'dns-direct',
        'reason': 'down',
        'line': 'DNS напрямую ($addr) недоступен в этой сети ($reason) — использую DNS сети',
        'code': 'dns.direct_down',
        'args': {'addr': addr, 'why': why},
      });
    });
  }

  /// How the demo network treats a DNS server: "refused" for the addresses
  /// of AdGuard, "timeout" for 10.255.x.x, null for the rest.
  static String? _demoDnsBlock(String server) {
    if (server.contains('94.140.')) return 'refused';
    if (server.contains('10.255.')) return 'timeout';
    return null;
  }

  Json _dnsItem(String status, String code, String line, {Map<String, dynamic>? args, int ms = 0, String kind = ''}) => {
    'status': status,
    'code': code,
    'line': line,
    'args': ?args,
    if (ms > 0) 'ms': ms,
    if (kind.isNotEmpty) 'kind': kind,
  };

  /// POST /v1/dnscheck: the direct server from the physical network, the
  /// one in the tunnel through it, once connected.
  Json _dnsCheck(Json b) {
    final out = <String, dynamic>{};
    final scheme = RegExp(r'^(https?|tls|udp|tcp|quic|h3)://|^\d|^\[');
    for (final which in ['direct', 'remote']) {
      final v = '${b[which] ?? ''}'.trim();
      if (v.isEmpty) continue;
      if (!scheme.hasMatch(v)) throw ApiError(400, 'not a DNS server address: $which: DNS server "$v": unsupported scheme');
      if (v.startsWith('quic://') || v.startsWith('h3://')) {
        out[which] = _dnsItem('skipped', 'dnscheck.skip.unsupported', 'этот вид DNS (QUIC, HTTP/3) не проверяется', kind: 'unsupported');
      } else if (which == 'direct') {
        final kind = _demoDnsBlock(v);
        const words = {'refused': 'соединение отклонено', 'timeout': 'нет ответа'};
        out[which] = kind == null
            ? _dnsItem('ok', 'dnscheck.ok', 'отвечает (35 мс)', args: {'ms': 35}, ms: 35)
            : _dnsItem(
                'fail',
                'dnscheck.blocked',
                'не отвечает в этой сети: ${words[kind]} — провайдер, похоже, блокирует этот DNS',
                args: {
                  'why': {'code': 'dns.why.$kind'},
                },
                kind: kind,
              );
      } else if (_status['state'] != 'connected') {
        out[which] = _dnsItem('skipped', 'dnscheck.skip.not_connected', 'через VPN проверю, когда он подключён', kind: 'not_connected');
      } else if (v.contains('203.0.113.')) {
        out[which] = _dnsItem(
          'fail',
          'dnscheck.remote_fail',
          'не отвечает через VPN: нет ответа',
          args: {
            'why': {'code': 'dns.why.timeout'},
          },
          kind: 'timeout',
        );
      } else {
        out[which] = _dnsItem('ok', 'dnscheck.ok', 'отвечает (48 мс)', args: {'ms': 48}, ms: 48);
      }
    }
    return out;
  }

  /// Health checks, traffic and the pretend crash of a connected demo.
  void _startTimers(List<String> chain) {
    _health = Timer.periodic(const Duration(seconds: 3), (_) {
      _emit({'kind': 'health', 'core': _status['core'], 'latency_ms': 140 + _rand.nextInt(120)});
    });
    _up = _down = 0;
    var tick = 0;
    _traffic = Timer.periodic(const Duration(seconds: 1), (_) {
      tick++;
      // Browsing: a steady trickle with the odd download burst.
      final down = (tick % 17 < 4 ? 3500000 : 120000) + _rand.nextInt(250000);
      final up = down ~/ 12 + _rand.nextInt(20000);
      _up += up;
      _down += down;
      _todayUp += up;
      _todayDown += down;
      _events.add(
        Event.fromJson({'time': DateTime.now().toUtc().toIso8601String(), 'kind': 'traffic', 'up': _up, 'down': _down, 'up_rate': up, 'down_rate': down}),
      );
    });
    // Show off auto-swap: the first core "crashes" after a while.
    if (chain.length > 1) {
      _crash = Timer(const Duration(seconds: 25), () {
        final from = _status['core'] as String;
        final to = chain[1];
        _emit({'kind': 'core-failed', 'core': from, 'reason': 'exited', 'error': 'exit status 1: simulated crash'});
        _status = {
          ..._status,
          'core': to,
          'failed': {from: 'exited: exit status 1: simulated crash'},
        };
        _emit({'kind': 'swap', 'core': to, 'from': from, 'reason': 'exited'});
        _emit({'kind': 'core-state', 'core': to, 'reason': 'connected'});
      });
    }
  }

  /// Stops the connected demo's health checks, traffic and pretend crash,
  /// the connection itself staying up: a test that watches what an idle
  /// window does gets no events it did not send.
  void quiet() {
    _health?.cancel();
    _crash?.cancel();
    _traffic?.cancel();
    _dnsDown?.cancel();
  }

  void _stop({bool silent = false}) {
    _health?.cancel();
    _crash?.cancel();
    _traffic?.cancel();
    _dnsDown?.cancel();
    if (_status['state'] == 'idle') return;
    if (!silent) _emit({'kind': 'state', 'state': 'disconnecting'});
    if (_status['tun'] == true) {
      _emit({'kind': 'dns', 'reason': 'reverted'});
      _emit({'kind': 'tun', 'reason': 'down'});
    } else {
      _emit({'kind': 'proxy', 'reason': 'down', 'line': 'прокси закрыт'});
    }
    _status = {'state': 'idle', 'tun': _settings['tun']};
    if (!silent) _emit({'kind': 'state', 'state': 'idle'});
  }

  /// A speed test that ramps up as a real one does, a little slower
  /// through the "VPN", against the speedtest.net server nearest to the
  /// address sites see.
  Future<Json> _speedTest() async {
    final vpn = _status['state'] == 'connected';
    final scale = vpn ? .7 : 1.0;
    final (city, sponsor, country) = vpn ? ('Amsterdam', 'Leaseweb', 'Netherlands') : ('Moscow', 'Rostelecom', 'Russia');
    _emit({'kind': 'speedtest', 'reason': 'latency', 'latency_ms': vpn ? 48 : 12});
    var down = 0, up = 0;
    for (var i = 1; i <= 8; i++) {
      await Future.delayed(const Duration(milliseconds: 250));
      down = (11.5e6 * scale * (1 - 1 / (i + 1))).round();
      _emit({'kind': 'speedtest', 'reason': 'download', 'down_rate': down});
    }
    for (var i = 1; i <= 6; i++) {
      await Future.delayed(const Duration(milliseconds: 250));
      up = (5.2e6 * scale * (1 - 1 / (i + 1))).round();
      _emit({'kind': 'speedtest', 'reason': 'upload', 'up_rate': up});
    }
    final res = {
      'download_bps': down,
      'upload_bps': up,
      'latency_ms': vpn ? 48 : 12,
      'vpn': vpn,
      if (vpn) 'server': _status['node'],
      'test_server': sponsor,
      'test_city': city,
      'test_country': country,
    };
    _emit({'kind': 'speedtest', 'reason': 'done', 'down_rate': down, 'up_rate': up});
    return res;
  }

  /// The network the connection runs over, as the engine tells the journal:
  /// a code, its arguments and the Russian beside them.
  Json _netinfo() {
    final args = {
      'net': {
        'sep': ' · ',
        'items': [
          {
            'code': 'net.label',
            'args': {
              'kind': {'code': 'net.kind.wifi'},
              'name': 'wlan0',
            },
          },
          {'code': 'net.ipv6.no'},
          {
            'code': 'net.dns_count',
            'args': {'n': 2},
          },
        ],
      },
    };
    return {'kind': 'netinfo', 'code': 'net.info', 'args': args, 'line': engineMessage('net.info', args, Lang.ru)};
  }

  /// «Проверить всё» as the service runs it: the steps finish one by one,
  /// each told as an event, then the verdict. Everything works here: the
  /// demo's network is fine, and its server answers.
  Future<Json> _checkup(bool speed) async {
    final connected = _status['state'] == 'connected';
    final server = connected ? '${_status['node']}' : '${_selectionJson()['node']?['name'] ?? ''}';
    // As the engine sends them: codes and their arguments, beside the
    // Russian for older apps (l10n/engine_strings.dart).
    const ids = ['network', 'internet', 'dns', 'server', 'tunnel', 'tunnel-dns', 'leak', 'speed', 'direct'];
    Json raw(String text) => {
      'code': 'raw',
      'args': {'text': text},
    };
    Json msg(String code, [Json args = const {}]) => {'code': code, if (args.isNotEmpty) 'args': args};
    final who = msg('checkup.who', {'name': server});
    const notConnected = ('checkup.not_connected', <String, dynamic>{});
    final plan = <(String, String, (String, Json), int)>[
      (
        'network',
        'ok',
        (
          'checkup.network.ok_named',
          {
            'net': msg('net.label', {'kind': msg('net.kind.wifi'), 'name': 'wlan0'}),
          },
        ),
        0,
      ),
      ('dns', 'ok', ('checkup.dns.ok', {'ms': 18}), 18),
      (
        'internet',
        'ok',
        (
          'checkup.internet.ok',
          {
            'hosts': {
              'sep': ', ',
              'items': [raw('Cloudflare'), raw('Google'), msg('checkup.host.yandex')],
            },
            'ms': 21,
          },
        ),
        21,
      ),
      server.isEmpty
          ? ('server', 'skipped', ('checkup.server.none', <String, dynamic>{}), 0)
          : ('server', 'ok', ('checkup.server.ok', {'who': who, 'what': msg('checkup.server.port_ok'), 'ms': 46}), 46),
      connected ? ('tunnel', 'ok', ('checkup.tunnel.ok', {'ms': 168}), 168) : ('tunnel', 'skipped', notConnected, 0),
      connected ? ('tunnel-dns', 'ok', ('checkup.tunnel_dns.fakeip', <String, dynamic>{}), 2) : ('tunnel-dns', 'skipped', notConnected, 0),
      if (speed) ('speed', 'ok', ('checkup.speed.ok', {'mbit': connected ? '64.2' : '92.0'}), 0),
      ('direct', 'ok', ('checkup.direct.ok', <String, dynamic>{}), 0),
      connected ? ('leak', 'ok', ('checkup.leak.own', <String, dynamic>{'provider': 'AdGuard'}), 0) : ('leak', 'skipped', notConnected, 0),
    ];
    _emit({'kind': 'checkup', 'reason': 'started', 'line': ids.where((k) => speed || k != 'speed').join(',')});
    final done = <String, Json>{};
    for (final (id, status, (code, args), ms) in plan) {
      await Future.delayed(Duration(milliseconds: 150 + _rand.nextInt(150)));
      final detail = engineMessage(code, args, Lang.ru) ?? code;
      done[id] = {
        'id': id,
        'title': engineMessage('checkup.step.$id', null, Lang.ru) ?? id,
        'status': status,
        'detail': detail,
        'code': code,
        if (args.isNotEmpty) 'args': args,
        if (ms > 0) 'latency_ms': ms,
        if (id == 'speed') 'download_bps': connected ? 8025000 : 11500000,
      };
      _emit({
        'kind': 'checkup',
        'reason': 'step',
        'step': id,
        'status': status,
        'line': detail,
        'code': code,
        if (args.isNotEmpty) 'args': args,
        if (ms > 0) 'latency_ms': ms,
      });
    }
    final (cause, vstatus, vcode, actions) = connected
        ? ('ok', 'ok', 'ok', const <String>[])
        : server.isEmpty
        ? ('no-server', 'warn', 'no_server', const ['servers'])
        : ('ready', 'ok', 'ready', const ['connect']);
    final vargs = {
      'srv': server.isEmpty ? msg('checkup.srv_none') : msg('checkup.srv', {'name': server}),
      'advice': msg('direct.advice.none'),
    };
    final verdict = {
      'cause': cause,
      'status': vstatus,
      'code': 'checkup.verdict.$vcode',
      'args': vargs,
      'title': engineMessage('checkup.verdict.$vcode.title', vargs, Lang.ru),
      'advice': engineMessage('checkup.verdict.$vcode.advice', vargs, Lang.ru),
      if (actions.isNotEmpty) 'actions': actions,
    };
    _emit({'kind': 'checkup', 'reason': 'done', 'status': vstatus, 'line': verdict['title'], 'code': 'checkup.verdict.$vcode.title', 'args': vargs});
    return {
      'state': _status['state'],
      if (server.isNotEmpty) 'server': server,
      'steps': [
        for (final id in ids)
          if (done[id] != null) done[id],
      ],
      'verdict': verdict,
      'duration_ms': 2400,
    };
  }

  // ------------------------------------------------- the JSON of a server

  /// The user's own JSON of servers' outbounds, by subscription: kept apart
  /// from the nodes, as the daemon keeps them (store.Override). An edit has
  /// the server's [name], its [core], the user's text and the base text the
  /// edit was made against. Whether it conflicts with the panel, or lost its
  /// server, is worked out from the nodes every time, as the daemon does.
  final Map<String, List<Json>> _edits = {};

  static const _jsonCores = ['xray', 'sing-box'];

  Json? _nodeNamed(Json sub, String name) => (sub['nodes'] as List).cast<Json>().where((n) => n['name'] == name).firstOrNull;

  /// What the core makes of a node: its outbound, as text.
  String _outboundText(String core, Json n) {
    final tr = (n['transport'] as String).split(RegExp(r'[ /]')).first;
    final out = core == 'xray'
        ? {
            'tag': 'proxy',
            'protocol': n['protocol'],
            'settings': {
              'vnext': [
                {
                  'address': n['server'],
                  'port': n['port'],
                  'users': [
                    {'id': '00000000-0000-4000-8000-000000000000', 'encryption': 'none'},
                  ],
                },
              ],
            },
            'streamSettings': {'network': tr == 'tcp' ? 'raw' : tr, 'security': n['security'] == '' ? 'none' : n['security']},
          }
        : {
            'tag': 'proxy',
            'type': n['protocol'],
            'server': n['server'],
            'server_port': n['port'],
            'uuid': '00000000-0000-4000-8000-000000000000',
            'tls': {'enabled': n['security'] != '', 'server_name': n['server']},
          };
    return const JsonEncoder.withIndent('  ').convert(out);
  }

  /// The whole config of the core, as GET .../config shows it: the engine's
  /// inbound with its key hidden.
  String _fullText(String core, String outbound) {
    final out = jsonDecode(outbound);
    final cfg = core == 'xray'
        ? {
            'inbounds': [
              {
                'listen': '127.0.0.1',
                'port': 17890,
                'protocol': 'shadowsocks',
                'settings': {'method': '2022-blake3-aes-256-gcm', 'network': 'tcp,udp', 'password': '********'},
                'tag': 'ss-in',
              },
            ],
            'log': {'access': 'none', 'loglevel': 'warning'},
            'outbounds': [
              out,
              {'protocol': 'freedom', 'tag': 'direct'},
            ],
          }
        : {
            'inbounds': [
              {'listen': '127.0.0.1', 'listen_port': 17890, 'method': '2022-blake3-aes-256-gcm', 'password': '********', 'tag': 'ss-in', 'type': 'shadowsocks'},
            ],
            'log': {'level': 'warn', 'timestamp': true},
            'outbounds': [
              out,
              {'tag': 'direct', 'type': 'direct'},
            ],
            'route': {'final': 'proxy'},
          };
    return const JsonEncoder.withIndent('  ').convert(cfg);
  }

  ApiError _jsonProblem(int line, String text, {String kind = 'syntax'}) => ApiError(400, text, body: {'error': text, 'line': line, 'kind': kind});

  /// The checks of PUT and POST .../check: syntax and object, the tag, then
  /// what a core would say of the protocol. Returns the parsed outbound.
  Json _checkOutbound(String core, Object? raw) {
    final text = raw is String ? raw : jsonEncode(raw);
    Object? v;
    try {
      v = jsonDecode(text);
    } on FormatException catch (e) {
      final at = (e.offset ?? text.length).clamp(0, text.length);
      throw _jsonProblem(1 + '\n'.allMatches(text.substring(0, at)).length, 'invalid JSON');
    }
    if (v is! Map) throw _jsonProblem(1, 'the outbound must be one JSON object in braces');
    if (v['tag'] != 'proxy') throw _jsonProblem(1, '"tag" must stay "proxy"');
    final kind = core == 'xray' ? v['protocol'] : v['type'];
    const known = ['vless', 'vmess', 'trojan', 'shadowsocks', 'hysteria', 'hysteria2', 'tuic', 'anytls', 'wireguard', 'direct'];
    if (!known.contains(kind)) throw _jsonProblem(0, '$core: unknown protocol "$kind"', kind: 'core');
    return v.cast<String, dynamic>();
  }

  /// The edit of [name] for [core] in subscription [sub], if any.
  Json? _edit(String sub, String name, String core) => (_edits[sub] ?? const []).where((e) => e['name'] == name && e['core'] == core).firstOrNull;

  Json _serverConfig(String subId, Json node, String core) {
    final base = _outboundText(core, node);
    final e = _edit(subId, node['name'], core);
    final mine = e == null ? base : const JsonEncoder.withIndent('  ').convert(jsonDecode(e['outbound'] as String));
    return {
      'core': core,
      'outbound': mine,
      'subscription_outbound': base,
      'full': _fullText(core, mine),
      'edited': e != null,
      'conflict': e != null && e['base'] != base,
      'installed': true,
      'pinned': e != null,
    };
  }

  Future<dynamic> _serverJson(String method, List<String> seg, Map<String, String> q, Json b) async {
    final subId = seg[2];
    final sub = _subBy(subId);
    if (sub['locked'] == true) throw const ApiError(403, _lockedText);
    final fp = seg[3];
    final name = (b['name'] ?? q['name'] ?? '') as String;
    final node = (sub['nodes'] as List).cast<Json>().where((n) => n['fingerprint'] == fp && (name.isEmpty || n['name'] == name)).firstOrNull;
    if (node == null) throw const ApiError(404, 'no such server in this subscription');
    final core = (b['core'] ?? q['core'] ?? '') as String;
    if (!_jsonCores.contains(core)) throw const ApiError(400, 'only the servers of Xray and sing-box can be edited as JSON');
    final tail = seg.length > 5 ? seg[5] : '';
    final edits = _edits[subId] ??= [];
    if (method == 'GET') {
      if (!(node['cores'] as List).contains(core) && _edit(subId, node['name'], core) == null) {
        return {'core': core, 'unsupported': '$core: this server is not supported', 'installed': true};
      }
      return _serverConfig(subId, node, core);
    }
    if (method == 'POST' && tail == 'check') {
      _checkOutbound(core, b['outbound']);
      return {'ok': true};
    }
    if (method == 'POST' && tail == 'resolve') {
      final e = _edit(subId, node['name'], core);
      if (e == null) throw const ApiError(404, 'this server has no changes of its own for that core');
      if (b['action'] == 'keep') {
        e['base'] = _outboundText(core, node);
      } else if (b['action'] == 'subscription') {
        edits.remove(e);
      } else {
        throw const ApiError(400, '"action" is "keep" or "subscription"');
      }
    } else if (method == 'PUT') {
      final v = _checkOutbound(core, b['outbound']);
      final base = _outboundText(core, node);
      edits.removeWhere((e) => e['name'] == node['name'] && e['core'] == core);
      final same = jsonEncode(jsonDecode(base)) == jsonEncode(v);
      if (!same) edits.add({'name': node['name'], 'core': core, 'outbound': jsonEncode(v), 'base': base});
    } else if (method == 'DELETE') {
      final e = _edit(subId, node['name'], core);
      if (e == null) throw const ApiError(404, 'this server has no changes of its own for that core');
      edits.remove(e);
    } else {
      throw ApiError(404, 'no route $method');
    }
    _emit({'kind': 'store', 'reason': 'subscription-updated', 'subscription': subId});
    return _serverConfig(subId, node, core);
  }

  /// A test's way to make the panel change a server: its address is another
  /// now, so the edits made against the old one conflict.
  void panelChangesServer(String subId, String name) {
    final n = _nodeNamed(_subBy(subId), name)!;
    n['server'] = '${n['server']}.moved';
  }

  /// A test's way to make the panel stop sending a server.
  void panelDropsServer(String subId, String name) {
    final s = _subBy(subId);
    (s['nodes'] as List).removeWhere((n) => n['name'] == name);
  }

  Json _subBy(String id) => _subs.firstWhere((s) => s['id'] == id, orElse: () => throw const ApiError(404, 'no such subscription'));

  /// The servers removed from the list, by subscription: kept apart from
  /// the nodes, as the daemon keeps them, so a refresh leaves them hidden.
  final Map<String, Set<String>> _hidden = {};

  bool _isHidden(String sub, Json n) => _hidden[sub]?.contains(n['fingerprint']) ?? false;

  /// A subscription as the daemon answers it: each node says whether it was
  /// removed from the list.
  Json _view(Json s) => {
    ...s,
    // The edits whose server the panel no longer sends.
    if (s['locked'] != true)
      'lost_edits': [
        for (final e in _edits[s['id']] ?? const <Json>[])
          if (_nodeNamed(s, e['name']) == null) {'name': e['name'], 'fingerprint': '', 'core': e['core']},
      ],
    // As the service answers for a locked subscription: no link, and no
    // address, port or transport of a server.
    if (s['locked'] == true) ...{'url': '', 'insecure': false, 'user_agent': ''},
    'nodes': [
      for (final n in (s['nodes'] as List).cast<Json>())
        {
          ...n,
          if (s['locked'] == true) ...{'server': '', 'port': 0, 'transport': '', 'security': ''},
          if (_isHidden(s['id'], n)) 'hidden': true,
          if (s['locked'] != true) ..._editedOf(s['id'], n),
        },
    ],
  };

  /// What a node says of the edits of its JSON: the cores, and whether the
  /// panel changed it since. The server runs only on the cores edited.
  Json _editedOf(String sub, Json n) {
    final mine = [
      for (final e in _edits[sub] ?? const <Json>[])
        if (e['name'] == n['name']) e,
    ];
    if (mine.isEmpty) return const {};
    return {
      'edited': [for (final e in mine) e['core']],
      'cores': [
        for (final k in n['cores'] as List)
          if (mine.any((e) => e['core'] == k)) k,
      ],
      if (mine.any((e) => e['base'] != _outboundText(e['core'], n))) 'conflict': true,
    };
  }

  static const _lockedText = "the provider keeps this subscription's settings hidden: its link and servers cannot be shown, copied, exported or edited";

  /// The demo's download speeds in Mbit/s: the nearer, the faster.
  static const _speeds = {
    'Amsterdam': 94.3,
    'Rotterdam': 88.0,
    'Warsaw': 62.0,
    'Frankfurt': 71.0,
    'Nuremberg': 57.0,
    'Falkenstein': 44.0,
    'Riga': 38.0,
    'Helsinki': 33.0,
    'London': 27.0,
    'Stockholm': 21.0,
    'New York': 15.4,
    'Los Angeles': 8.6,
    'Singapore': 6.2,
    'Almaty': 3.1,
    'Tokyo': 12.0,
  };

  /// The speed test of the servers, one after another as the engine's is.
  Future<void> _runNodeSpeed(List<(Json, Json)> targets, int each) async {
    for (final (s, n) in targets) {
      if (_speedStop) break;
      _emit({'kind': 'nodespeed', 'reason': 'testing', 'subscription': s['id'], 'fingerprint': n['fingerprint']});
      await Future.delayed(const Duration(milliseconds: 250));
      if (_speedStop) break;
      final name = n['name'] as String;
      final core = (n['cores'] as List).isEmpty ? '' : (n['cores'] as List).first as String;
      var mbps = 0.0;
      for (final e in _speeds.entries) {
        if (name.endsWith(e.key)) mbps = e.value;
      }
      if (mbps == 0 && !name.endsWith('Istanbul') && name.length % 3 != 0) mbps = 5.0 + (name.length * 7 % 60);
      final bad = mbps == 0 || core.isEmpty;
      final cores = _settings['cores'] as Json;
      final mode = cores['speed_mode'] as String? ?? 'quick';
      final secs = (cores['speed_seconds'] as num?)?.toInt() ?? 5;
      final quick = mode == 'quick';
      // A full test measures the upload too, at about two fifths of the
      // download, against the speedtest.net server near the exit.
      final down = mode == 'upload' ? 0.0 : mbps;
      final up = quick || mode == 'download' ? 0.0 : (mbps * 0.4 * 10).roundToDouble() / 10;
      // At the speed it measured: a quick test five seconds of download,
      // never over the cap; the others each phase for its seconds.
      final bytes = bad ? 0 : (quick ? min(each, (mbps * 1e6 / 8 * 5).round()) : ((down + up) * 1e6 / 8 * secs).round());
      final test = quick ? null : {'server': 'Demo Speedtest (Frankfurt)', 'country': 'Germany', 'ms': 20 + name.length};
      final at = DateTime.now().toUtc().toIso8601String();
      final err = {
        'code': 'raw',
        'args': {'text': 'cloudflare: 204 No Content'},
      };
      final args = {'err': err};
      n
        ..remove('speed_mbps')
        ..remove('speed_up_mbps')
        ..remove('speed_latency_ms')
        ..remove('speed_server')
        ..remove('speed_country')
        ..remove('speed_error')
        ..remove('speed_error_code')
        ..remove('speed_error_args');
      if (bad) {
        n['speed_error'] = engineMessage('speed.nodata', args, Lang.ru);
        n['speed_error_code'] = 'speed.nodata';
        n['speed_error_args'] = args;
      } else {
        if (down > 0) n['speed_mbps'] = down;
        if (up > 0) n['speed_up_mbps'] = up;
        n['speed_bytes'] = bytes;
        n['speed_source'] = quick ? 'cloudflare' : 'speedtest.net';
        if (test != null) {
          n['speed_server'] = test['server'];
          n['speed_country'] = test['country'];
          n['speed_latency_ms'] = test['ms'];
        }
      }
      n['speed_at'] = at;
      _speedDone++;
      _speedBytes += bytes;
      _emit({
        'kind': 'nodespeed',
        'reason': 'node',
        'subscription': s['id'],
        'fingerprint': n['fingerprint'],
        'core': core,
        if (bad) ...{
          'error': n['speed_error'],
          'code': 'speed.nodata',
          'args': args,
        } else ...{
          'mbps': down,
          'up_mbps': up,
          'bytes': bytes,
          'source': n['speed_source'],
          if (test != null) ...{'test_server': test['server'], 'test_country': test['country'], 'latency_ms': test['ms']},
        },
      });
    }
    final stopped = _speedStop;
    _speedRunning = false;
    _speedStop = false;
    _emit({'kind': 'nodespeed', 'reason': stopped ? 'stopped' : 'done', 'bytes': _speedBytes, 'total': _speedTotal});
  }

  /// The demo's pings: steady, so the order by ping is the same each time,
  /// and one server that never answers.
  static const _pings = {
    'Amsterdam': 38,
    'Rotterdam': 45,
    'Warsaw': 51,
    'Frankfurt': 57,
    'Nuremberg': 64,
    'Falkenstein': 71,
    'Riga': 78,
    'Helsinki': 86,
    'London': 93,
    'Stockholm': 104,
    'New York': 142,
    'Los Angeles': 196,
    'Singapore': 228,
    'Almaty': 268,
    'Tokyo': 312,
  };

  int? _pingOf(String name) {
    for (final e in _pings.entries) {
      if (name.endsWith(e.key)) return e.value + _rand.nextInt(5);
    }
    // Istanbul, and whatever the user adds: one in three does not answer.
    return name.endsWith('Istanbul') || name.length % 3 == 0 ? null : 120 + _rand.nextInt(200);
  }

  // The bases of categories: per kind its source, state and how far a
  // download is. The demo's SagerNet is there from the start; any other source
  // loads in four polls, and a link with "fail" in it fails the first time.
  final Map<String, Json> _geoBase = {};

  ({String origin, bool listed, String key}) _geoLink(String kind) {
    final g = ((_settings['routing'] as Map?)?['geo'] as Map?) ?? const {};
    final src = '${g['source'] ?? 'sagernet'}';
    final url = '${g['${kind}_url'] ?? ''}'.trim();
    if (src == 'runetfreedom' && kind == 'geosite') return (origin: 'runetfreedom', listed: true, key: 'runetfreedom');
    if (src == 'custom' && url.isNotEmpty) return (origin: 'custom', listed: !url.contains('{name}'), key: url);
    return (origin: 'sagernet', listed: true, key: 'sagernet');
  }

  Json _geoOf(String kind) {
    final link = _geoLink(kind);
    final base = _geoBase.putIfAbsent(kind, () => {});
    if (base['key'] != link.key) {
      base
        ..clear()
        ..['key'] = link.key
        ..['state'] = !link.listed ? baseNone : (link.origin == 'sagernet' ? baseLoaded : baseIdle)
        ..['at'] = DateTime.now().subtract(const Duration(hours: 2));
    }
    return base;
  }

  /// Settings changed: a base that is not there starts downloading.
  void _geoPrefetch() {
    for (final kind in ['geosite', 'geoip']) {
      final base = _geoOf(kind);
      if (base['state'] == baseIdle) {
        base['state'] = baseLoading;
        base['step'] = 0;
      }
    }
  }

  Json _geoStatus() {
    final bases = <Json>[];
    final names = <String, List<String>?>{};
    for (final kind in ['geosite', 'geoip']) {
      final link = _geoLink(kind);
      final base = _geoOf(kind);
      if (base['state'] == baseLoading) {
        final step = (base['step'] as int? ?? 0) + 1;
        base['step'] = step;
        if (step >= 4) {
          final fails = link.key.contains('fail') && (base['retries'] as int? ?? 0) == 0;
          base['state'] = fails ? baseError : baseLoaded;
          base['at'] = DateTime.now();
          base['error'] = fails
              ? 'through the proxy: dial tcp: lookup lists.example: no such host; directly: dial tcp: lookup lists.example: no such host'
              : '';
        }
      }
      final state = '${base['state']}';
      final all = demoCategories(kind, link.origin);
      names[kind] = state == baseLoaded ? all : null;
      final step = base['step'] as int? ?? 0;
      final total = link.origin == 'runetfreedom' ? 77594624 : 0;
      bases.add({
        'kind': kind,
        'origin': link.origin,
        'state': state,
        if (state == baseLoading) 'percent': link.origin == 'custom' ? -1 : step * 25,
        if (state == baseLoading && total > 0) ...{'bytes': total * step ~/ 4, 'total': total},
        if (state == baseLoaded) ...{'loaded_at': (base['at'] as DateTime).toUtc().toIso8601String(), 'count': all.length},
        if (state == baseError) 'error': base['error'],
      });
    }
    final rules = <Json>[];
    for (final r in ((_settings['routing'] as Map?)?['rules'] as List? ?? const [])) {
      final match = '${(r as Map)['match']}';
      final kind = match.startsWith('geosite:') ? 'geosite' : (match.startsWith('geoip:') ? 'geoip' : '');
      if (kind.isEmpty) continue;
      final base = bases.firstWhere((b) => b['kind'] == kind);
      final state = base['state'];
      if (state == baseNone) continue;
      if (state == baseLoaded) {
        final s = demoRuleState(match, names[kind]!);
        rules.add({
          'match': match,
          'state': s.state,
          if (s.name.isNotEmpty) 'name': s.name,
          if (s.candidates.isNotEmpty) 'candidates': s.candidates,
          if (s.suggestions.isNotEmpty) 'suggestions': s.suggestions,
        });
      } else {
        rules.add({'match': match, 'state': state == baseError ? ruleError : ruleWaiting});
      }
    }
    return {'bases': bases, 'rules': rules};
  }

  Json _geoCategories(Map<String, String> q) {
    final kind = q['kind'] ?? '';
    if (kind != 'geosite' && kind != 'geoip') throw ApiError(400, 'kind is geosite or geoip, not "$kind"');
    final name = q['q'] ?? '';
    final link = _geoLink(kind);
    final base = _geoOf(kind);
    if (base['state'] == baseIdle) {
      base['state'] = baseLoading;
      base['step'] = 0;
    }
    final state = '${base['state']}';
    final out = <String, dynamic>{
      'kind': kind,
      'q': name,
      'origin': link.origin,
      'state': state,
      'loaded': state == baseLoaded,
      'listed': state != baseNone,
      'exact': false,
      'resolved': '',
      'ambiguous': <String>[],
      'suggestions': <String>[],
      'matches': <String>[],
    };
    if (state != baseLoaded || name.trim().isEmpty) return out;
    final names = demoCategories(kind, link.origin);
    final r = resolveCategory(names, name);
    out['exact'] = r.exact;
    out['resolved'] = r.name;
    out['ambiguous'] = r.ambiguous;
    out['suggestions'] = r.suggestions;
    out['matches'] = completeCategory(names, name);
    return out;
  }

  @override
  Future<dynamic> call(String method, String path, [Object? body]) async {
    await Future.delayed(const Duration(milliseconds: 120));
    final b = (body as Map?)?.cast<String, dynamic>() ?? {};
    final seg = path.split('?').first.split('/').where((s) => s.isNotEmpty).toList(); // v1, …
    final route = '$method /${seg.skip(1).map((s) => s.length == 6 && seg[1] == 'subscriptions' && s != 'refresh' && s != 'hidden' ? '{id}' : s).join('/')}';
    String id() => seg[2];

    if (seg.length >= 5 && seg[1] == 'servers' && seg[4] == 'config') return _serverJson(method, seg, Uri.parse(path).queryParameters, b);

    switch (route) {
      case 'DELETE /subscriptions/{id}/overrides':
        final q = Uri.parse(path).queryParameters;
        final s = _subBy(id());
        if (s['locked'] == true) throw const ApiError(403, _lockedText);
        final list = _edits[id()] ?? [];
        final before = list.length;
        list.removeWhere((e) => e['name'] == q['name'] && e['core'] == q['core']);
        if (list.length == before) throw const ApiError(404, 'this server has no changes of its own for that core');
        _emit({'kind': 'store', 'reason': 'subscription-updated', 'subscription': id()});
        return _view(s);
      case 'GET /status':
        return _statusJson();
      case 'GET /info':
        return {
          'version': appVersion == 'dev' ? '0.2.0' : appVersion,
          'build': appBuild,
          'commit': appCommit,
          'cores': [
            for (final k in ['xray', 'sing-box', 'mihomo'])
              {
                'kind': k,
                'installed': true,
                'version': _versions[k],
                'features': [for (final f in _features[k]!) _featureName(f)],
              },
          ],
          'tun_available': true,
          'proxy_port': 17890,
          'store': true,
        };
      case 'POST /connect':
        if (b['subscription'] != null) {
          _selection = {'subscription': b['subscription'], 'fingerprint': b['fingerprint'], 'name': b['name'] ?? ''};
          _emit({'kind': 'store', 'reason': 'selection', 'subscription': b['subscription']});
        }
        final sel = _selectionJson();
        if (sel['available'] != true) throw const ApiError(409, 'no node selected');
        await _connect(sel['node'] as Json);
        return _statusJson();
      case 'GET /ip':
        return _status['state'] == 'connected' ? {'ip': '203.0.113.7', 'country': 'DE', 'vpn': true} : {'ip': '198.51.100.20', 'country': 'RU', 'vpn': false};
      case 'GET /stats':
        return _stats(int.tryParse(Uri.parse(path).queryParameters['days'] ?? '') ?? 30);
      case 'POST /speedtest':
        return _speedTest();
      case 'POST /leaktest':
        if (_status['state'] != 'connected') throw const ApiError(409, 'not connected');
        return leakSample();
      case 'POST /checkup':
        return _checkup(b['speed'] == true);
      case 'POST /dnscheck':
        return _dnsCheck(b);
      case 'POST /reconnect':
        if (_lastNode == null) throw const ApiError(502, 'nothing to reconnect');
        await _connect(_lastNode!);
        return _statusJson();
      case 'POST /disconnect':
        _stop();
        return _statusJson();
      case 'GET /settings':
        return jsonDecode(jsonEncode(_settings));
      case 'GET /settings/defaults':
        return jsonDecode(jsonEncode(_defaults));
      case 'PUT /settings':
        final dns = (b['dns'] as Map?)?['remote'] as String? ?? '';
        if (!RegExp(r'^(https?|tls|udp|tcp|quic|h3)://|^\d').hasMatch(dns)) {
          throw ApiError(400, 'dns.remote: DNS server "$dns": unsupported scheme');
        }
        final routing = (b['routing'] as Map?) ?? const {};
        final problems = <String>[];
        List<String> names(String key) {
          final out = <String>[];
          for (final d in routing[key] as List? ?? const []) {
            // Like the daemon: a name in another script is kept in punycode.
            final v = domainToAscii('$d'.trim().toLowerCase().replaceAll(RegExp(r'^\.+|\.+$'), ''));
            if (v.isEmpty) continue;
            if (!RegExp(r'^[a-z0-9_-]+(\.[a-z0-9_-]+)*$').hasMatch(v)) {
              problems.add('routing.$key: "$d" is not a domain');
            } else if (!out.contains(v)) {
              out.add(v);
            }
          }
          return out;
        }

        List<String> addrs(String key) {
          final out = <String>[];
          for (final d in routing[key] as List? ?? const []) {
            final v = '$d'.trim();
            if (v.isEmpty) continue;
            if (!RegExp(r'^[0-9a-fA-F:.]+(/\d{1,3})?$').hasMatch(v) || !RegExp(r'[.:]').hasMatch(v)) {
              problems.add('routing.$key: "$d" is not an address or subnet');
            } else if (v.startsWith('198.18.')) {
              problems.add('routing.$key: "$d" overlaps the tunnel\'s own addresses 198.18.0.0/15');
            } else if (!out.contains(v)) {
              out.add(v);
            }
          }
          return out;
        }

        List<String> apps(String key) {
          final out = <String>[];
          for (final a in routing[key] as List? ?? const []) {
            var name = '$a'.trim().split(RegExp(r'[\\/]')).last.trim();
            if (name.isEmpty) continue;
            if (!name.contains('.')) name += '.exe';
            if (!out.any((x) => x.toLowerCase() == name.toLowerCase())) out.add(name);
          }
          return out;
        }

        // The user's rules, tidied and checked as the service does; of two
        // for the same thing the first is kept.
        final rules = <Map<String, dynamic>>[];
        for (final r in routing['rules'] as List? ?? const []) {
          final match = '${(r as Map)['match'] ?? ''}';
          if (match.trim().isEmpty) continue;
          final parsed = parseRule(match);
          final action = '${r['action'] ?? ''}'.trim().toLowerCase();
          if (parsed.error != null) {
            problems.add('routing.rules: ${parsed.error}');
          } else if (!ruleActions.any((a) => a.$1 == action)) {
            problems.add('routing.rules: "$match": "$action" is not an action');
          } else if (!rules.any((x) => x['match'] == parsed.match)) {
            rules.add({'match': parsed.match, 'action': action});
          }
        }
        final geo = Map<String, dynamic>.from(routing['geo'] as Map? ?? const {});
        for (final key in ['geosite_url', 'geoip_url']) {
          final err = sourceLinkError('${geo[key] ?? ''}');
          if (err != null) problems.add('routing.geo.$key: $err');
        }
        final clean = {
          'rules': rules,
          'direct_domains': names('direct_domains'),
          'proxy_domains': names('proxy_domains'),
          'block_domains': names('block_domains'),
          'direct_ips': addrs('direct_ips'),
          'proxy_ips': addrs('proxy_ips'),
          'direct_apps': apps('direct_apps'),
          'proxy_apps': apps('proxy_apps'),
        };
        if (problems.isNotEmpty) throw ApiError(400, problems.join('\n'));
        _settings = jsonDecode(jsonEncode(b)) as Json;
        _settings['routing'].addAll(clean);
        if (_status['state'] == 'connected') _pending = _connPart(_settings) != _connSettings;
        _geoPrefetch();
        _emit({'kind': 'store', 'reason': 'settings'});
        return jsonDecode(jsonEncode(_settings));
      case 'GET /geo/status':
        return _geoStatus();
      case 'GET /geo/categories':
        return _geoCategories(Uri.parse(path).queryParameters);
      case 'POST /geo/reload':
        for (final kind in ['geosite', 'geoip']) {
          if (b['kind'] != null && b['kind'] != kind) continue;
          final base = _geoOf(kind);
          if (base['state'] == baseNone) continue;
          base['retries'] = (base['retries'] as int? ?? 0) + 1;
          base['state'] = baseLoading;
          base['step'] = 0;
        }
        return _geoStatus();
      case 'GET /subscriptions':
        return [for (final s in _subs) _view(s)];
      case 'POST /subscriptions':
        await Future.delayed(const Duration(milliseconds: 700));
        final url = (b['url'] as String? ?? '').trim();
        final content = b['content'] as String? ?? '';
        // A coreshift://crypt/ link: the demo takes any data as a link made
        // for it, and locks the subscription as the service does.
        final sealed = url.toLowerCase().startsWith('coreshift://crypt/') && url.length > 'coreshift://crypt/'.length;
        if (url.isNotEmpty && !url.startsWith('http') && !sealed) throw const ApiError(400, 'a subscription URL starts with https:// or http://');
        if (url.contains('fail')) throw const ApiError(502, 'fetch subscription: server returned 404 Not Found');
        final nodes = url.isNotEmpty
            ? [
                ['Paris', 'vless', 'ws', 'tls', 'fr1.example'],
                ['Madrid', 'trojan', 'tcp', 'tls', 'es1.example'],
              ]
            : [
                for (final l in content.split('\n').where((l) => _demoSchemes.contains(l.trim().split('://').first.toLowerCase()) && l.contains('://')))
                  [_demoName(l.split('#').last), l.split('://').first == 'hy2' ? 'hysteria2' : l.split('://').first, 'tcp', 'tls', 'local.example'],
              ];
        // As the service words it (engine/internal/subscription/parse.go):
        // links of no scheme it reads, or no links at all.
        if (nodes.isEmpty) {
          throw ApiError(400, content.contains('://') ? 'subscription contains no usable nodes' : 'unrecognized subscription format');
        }
        // Like the daemon: servers pasted without a name join the list
        // pasted before.
        final into = url.isEmpty && (b['name'] as String? ?? '').isEmpty ? _subs.where((s) => s['url'] == '' && s['name'] == '').firstOrNull : null;
        if (into != null) {
          final have = {for (final n in into['nodes'] as List) n['name']};
          final fresh = nodes.where((n) => !have.contains(n[0])).map(_node).toList();
          if (fresh.isEmpty) throw const ApiError(409, 'these servers are already added');
          into['nodes'] = [...into['nodes'] as List, ...fresh];
          _emit({'kind': 'store', 'reason': 'subscription-updated', 'subscription': into['id']});
          return _view(into);
        }
        final sub = _makeSub(
          _rand.nextInt(0xffffff).toRadixString(16).padLeft(6, '0'),
          b['name'] as String? ?? '',
          url,
          nodes,
          title: url.isNotEmpty ? 'New panel' : '',
        );
        if (url.isEmpty) {
          sub['display_name'] = (b['name'] as String?)?.isNotEmpty == true ? b['name'] : 'Local nodes';
          sub.remove('next_update');
        }
        if (sealed) {
          sub['locked'] = true;
          sub['display_name'] = (b['name'] as String?)?.isNotEmpty == true ? b['name'] : 'Protected panel';
        }
        _subs.add(sub);
        _emit({'kind': 'store', 'reason': 'subscription-added', 'subscription': sub['id']});
        return _view(sub);
      case 'GET /subscriptions/{id}':
        return _view(_subBy(id()));
      case 'GET /subscriptions/{id}/url':
        if (_subBy(id())['locked'] == true) throw const ApiError(403, _lockedText);
        return {'url': _subBy(id())['url']};
      case 'PATCH /subscriptions/{id}':
        final s = _subBy(id());
        if (s['locked'] == true && (b['url'] != null || b['user_agent'] != null || b['content'] != null)) throw const ApiError(403, _lockedText);
        if (b['name'] != null) {
          s['name'] = b['name'];
          s['display_name'] = (b['name'] as String).isNotEmpty ? b['name'] : (s['info']['title'] as String? ?? 'Subscription');
        }
        if (b['provider_routing'] != null && s['provider'] is Map) {
          (s['provider'] as Json)['enabled'] = b['provider_routing'] == true;
        }
        _emit({'kind': 'store', 'reason': 'subscription-updated', 'subscription': id()});
        return _view(s);
      case 'DELETE /subscriptions/{id}':
        _subs.remove(_subBy(id()));
        _hidden.remove(id());
        _edits.remove(id());
        if (_selection?['subscription'] == id()) _selection = null;
        _emit({'kind': 'store', 'reason': 'subscription-removed', 'subscription': id()});
        return null;
      case 'POST /subscriptions/{id}/refresh':
        final s = _subBy(id());
        await Future.delayed(const Duration(milliseconds: 900));
        final now = DateTime.now().toUtc();
        s['updated_at'] = now.toIso8601String();
        s['checked_at'] = now.toIso8601String();
        s['next_update'] = now.add(const Duration(hours: 12)).toIso8601String();
        // The panel sends its servers anew; the latency results stay, as
        // the daemon keeps them apart from the list.
        final old = {for (final n in (s['nodes'] as List).cast<Json>()) n['fingerprint']: n};
        s['nodes'] = [
          for (final n in (s['nodes'] as List).cast<Json>())
            {
              ..._node([n['name'], n['protocol'], n['transport'], n['security'], n['server']]),
              for (final k in const [
                'latency_ms',
                'latency_error',
                'latency_core',
                'latency_method',
                'latency_error_code',
                'latency_at',
                'speed_mbps',
                'speed_bytes',
                'speed_source',
                'speed_error',
                'speed_error_code',
                'speed_error_args',
                'speed_at',
              ])
                if (old[n['fingerprint']]?[k] != null) k: old[n['fingerprint']]![k],
            },
        ];
        _emit({'kind': 'store', 'reason': 'subscription-updated', 'subscription': id()});
        return _view(s);
      case 'POST /subscriptions/{id}/hidden':
        final s = _subBy(id());
        final fps = [for (final f in b['fingerprints'] as List? ?? const []) '$f'];
        if (fps.isEmpty || b['hidden'] is! bool) throw const ApiError(400, 'need "fingerprints" and "hidden"');
        final set = _hidden[id()] ??= {};
        for (final fp in fps) {
          if (b['hidden'] == true) {
            if (!(s['nodes'] as List).any((n) => n['fingerprint'] == fp)) throw ApiError(400, 'subscription has no node $fp');
            set.add(fp);
          } else {
            set.remove(fp);
          }
        }
        _emit({'kind': 'store', 'reason': 'subscription-updated', 'subscription': id()});
        return _view(s);
      case 'POST /latency':
        if (_latencyRunning) throw const ApiError(409, 'a latency test is already running');
        if (_speedRunning) throw const ApiError(409, 'a server speed test is already running');
        if (_latencyRunning) throw const ApiError(409, 'a latency test is already running');
        final subId = b['subscription'] as String?;
        final targets = <(Json, Json)>[
          for (final s in _subs.where((s) => subId == null || s['id'] == subId))
            for (final n in (s['nodes'] as List).cast<Json>())
              if (!_isHidden(s['id'], n)) (s, n), // removed from the list
        ];
        _latencyRunning = true;
        _latencyStop = false;
        _emit({'kind': 'latency', 'reason': 'started', 'total': targets.length});
        for (final (s, n) in targets) {
          await Future.delayed(Duration(milliseconds: 60 + _rand.nextInt(120)));
          // Stopped: the rest keep what they had, as the engine does.
          if (_latencyStop) break;
          final ms = _pingOf(n['name'] as String) ?? 0;
          final bad = ms == 0 || (n['cores'] as List).isEmpty;
          final at = DateTime.now().toUtc().toIso8601String();
          n['latency_ms'] = bad ? null : ms;
          n['latency_error'] = bad ? 'context deadline exceeded' : null;
          n['latency_error_code'] = bad ? 'latency.timeout' : null;
          n['latency_at'] = at;
          final core = (n['cores'] as List).isEmpty ? '' : (n['cores'] as List).first;
          n['latency_core'] = core;
          // Through the server, "proxy"; a ping is a TCP handshake, ICMP for UDP
          // protocols. What does not answer is told by a test through the core.
          final viaServer = _settings['cores']['latency_test'] == 'proxy' || bad;
          final method = viaServer ? 'proxy' : (const ['hysteria2', 'tuic', 'wireguard'].contains(n['protocol']) ? 'icmp' : 'tcp');
          n['latency_method'] = method;
          _emit({
            'kind': 'latency',
            'time': at,
            'subscription': s['id'],
            'fingerprint': n['fingerprint'],
            'core': core,
            'method': method,
            if (bad) ...{'error': 'context deadline exceeded', 'code': 'latency.timeout'} else 'latency_ms': ms,
          });
        }
        final stopped = _latencyStop;
        _latencyRunning = false;
        _latencyStop = false;
        _emit({'kind': 'latency', 'reason': 'finished', if (stopped) 'line': 'stopped'});
        return [];
      case 'DELETE /latency':
        _latencyStop = true;
        return null;
      case 'POST /speedtest/nodes':
        if (_speedRunning) throw const ApiError(409, 'a server speed test is already running');
        final subId = b['subscription'] as String?;
        final only = (b['nodes'] as List?)?.map((e) => '$e').toSet();
        final each = (b['bytes'] as num?)?.toInt() ?? ((_settings['cores']['speed_mb'] as num).toInt() << 20);
        if (each < 1 << 20 || each > 100 << 20) throw ApiError(400, 'bytes: $each is outside ${1 << 20} to ${100 << 20}');
        final targets = <(Json, Json)>[
          for (final s in _subs.where((s) => subId == null || s['id'] == subId))
            for (final n in (s['nodes'] as List).cast<Json>())
              if (!_isHidden(s['id'], n) && (only == null || only.contains(n['fingerprint']))) (s, n),
        ];
        if (targets.isEmpty) throw const ApiError(400, 'no servers to test');
        _speedRunning = true;
        _speedStop = false;
        _speedDone = 0;
        _speedTotal = targets.length;
        _speedBytes = 0;
        _speedEach = each;
        _emit({'kind': 'nodespeed', 'reason': 'started', 'total': targets.length, 'bytes': each});
        unawaited(_runNodeSpeed(targets, each));
        return {'total': targets.length, 'bytes': each, 'estimate': each * targets.length};
      case 'GET /speedtest/nodes':
        return {
          'running': _speedRunning,
          'done': _speedDone,
          'total': _speedTotal,
          'bytes': _speedBytes,
          if (_speedRunning) 'bytes_per_node': _speedEach,
          'mobile': mobileData,
        };
      case 'DELETE /speedtest/nodes':
        _speedStop = true;
        return {'running': _speedRunning, 'done': _speedDone, 'total': _speedTotal, 'bytes': _speedBytes, 'mobile': mobileData};
      case 'GET /apps':
        return [
          for (final (n, p) in const [
            ('chrome.exe', r'C:\Program Files\Google\Chrome\Application\chrome.exe'),
            ('Discord.exe', r'C:\Users\user\AppData\Local\Discord\app-1.0.9200\Discord.exe'),
            ('qbittorrent.exe', r'C:\Program Files\qBittorrent\qbittorrent.exe'),
            ('steam.exe', r'C:\Program Files (x86)\Steam\steam.exe'),
            ('Telegram.exe', r'C:\Users\user\AppData\Roaming\Telegram Desktop\Telegram.exe'),
          ])
            {'name': n, 'path': p},
        ];
      case 'POST /cores/return':
        final chain = (_status['chain'] as List?)?.cast<String>() ?? const [];
        if (_status['state'] != 'connected') throw const ApiError(409, 'not connected');
        if (chain.isEmpty || _status['core'] == chain.first) throw const ApiError(409, 'already on the primary core');
        await Future.delayed(const Duration(milliseconds: 600));
        final from = _status['core'] as String;
        _status = {..._status, 'core': chain.first, 'failed': <String, String>{}};
        _emit({'kind': 'swap', 'core': chain.first, 'from': from, 'reason': 'return-to-primary'});
        _emit({'kind': 'core-state', 'core': chain.first, 'reason': 'connected'});
        return _statusJson();
      case 'GET /app-update':
        return _appUpdate;
      case 'POST /app-update/check':
        _demoAppUpdate();
        return {..._appUpdate, 'state': 'checking'};
      case 'POST /app-update/install':
        if (_appUpdate['state'] != 'ready') throw const ApiError(409, 'no update is ready to install');
        _appUpdate = {..._appUpdate, 'state': 'installing', 'waiting': false};
        _emit({'kind': 'app-update', 'reason': 'installing', 'line': '0.3.0'});
        return _appUpdate;
      case 'GET /cores/updates':
        await Future.delayed(const Duration(milliseconds: 700));
        return [
          for (final k in ['xray', 'sing-box', 'mihomo'])
            {
              'kind': k,
              'current': _versions[k],
              'latest': k == 'sing-box' ? '1.14.3' : _versions[k],
              'available': k == 'sing-box' && _versions[k] != '1.14.3',
              'size': 32857903,
            },
        ];
      case 'GET /selection':
        return _selectionJson();
      case 'PUT /selection':
        final n = _findNode(b['subscription'] ?? '', b['fingerprint'] ?? '');
        if (n == null) throw const ApiError(400, 'subscription has no such node');
        _selection = {'subscription': b['subscription'], 'fingerprint': b['fingerprint'], 'name': n['name']};
        _emit({'kind': 'store', 'reason': 'selection', 'subscription': b['subscription']});
        return _selectionJson();
    }
    if (method == 'POST' && seg.length == 4 && seg[1] == 'cores' && seg[3] == 'update') {
      await Future.delayed(const Duration(milliseconds: 1500));
      final k = seg[2];
      if (k == 'sing-box') _versions[k] = '1.14.3';
      _emit({'kind': 'cores', 'core': k, 'reason': 'updated', 'line': _versions[k]});
      // The service moves a connection to the new core once it is quiet.
      if (_status['state'] == 'connected') _emit({'kind': 'cores', 'core': k, 'reason': 'applied', 'line': _versions[k]});
      return {'kind': k, 'version': _versions[k]};
    }
    throw ApiError(404, 'demo: $route');
  }

  /// The engine's DNS leak test when DNS goes through the tunnel as it
  /// should, to the DNS the user chose: AdGuard, whose resolvers answer
  /// apps from Germany while the VPN server is in the Netherlands (no leak),
  /// and the server's own resolvers look up the names of connections. The
  /// exit address is in the Netherlands for bash.ws and one more service and
  /// in Germany for three (the databases disagree, as they often do).
  static Future<Json> leakSample() async {
    await Future.delayed(const Duration(milliseconds: 1200));
    return {
      'server': 'Amsterdam',
      'server_ip': '203.0.113.40',
      'exit': {'ip': '203.0.113.40', 'country': 'nl', 'country_name': 'Netherlands', 'org': 'Example Hosting'},
      'exit_geo': {
        'country': 'de',
        'country_name': 'Germany',
        'city': 'Frankfurt am Main',
        'org': 'Example Hosting',
        'votes': 3,
        'total': 5,
        'groups': [
          {
            'country': 'de',
            'country_name': 'Germany',
            'sources': ['ipwho.is', 'ipinfo.io', 'geojs.io'],
          },
          {
            'country': 'nl',
            'country_name': 'Netherlands',
            'sources': ['bash.ws', 'freeipapi'],
          },
        ],
        'sources': [
          {'name': 'bash.ws', 'ok': true, 'country': 'nl', 'country_name': 'Netherlands', 'org': 'Example Hosting'},
          {'name': 'ipwho.is', 'ok': true, 'country': 'de', 'city': 'Frankfurt am Main', 'org': 'Example Hosting'},
          {'name': 'ipinfo.io', 'ok': true, 'country': 'de', 'city': 'Frankfurt am Main', 'org': 'Example Hosting'},
          {'name': 'geojs.io', 'ok': true, 'country': 'de', 'city': 'Frankfurt', 'org': 'EXAMPLE-HOSTING'},
          {'name': 'freeipapi', 'ok': true, 'country': 'nl', 'city': 'Amsterdam', 'org': 'Example Hosting'},
          {'name': 'ipapi.co', 'ok': false},
        ],
      },
      'dns': [
        {'ip': '94.140.14.1', 'country': 'de', 'country_name': 'Germany', 'org': 'DataCamp Limited', 'path': 'system', 'role': 'own'},
        {'ip': '94.140.14.2', 'country': 'de', 'country_name': 'Germany', 'org': 'DataCamp Limited', 'path': 'system', 'role': 'own'},
        {'ip': '172.253.10.1', 'country': 'nl', 'country_name': 'Netherlands', 'org': 'Google LLC', 'path': 'proxy', 'role': 'vpn'},
        {'ip': '162.158.1.1', 'country': 'nl', 'country_name': 'Netherlands', 'org': 'CloudFlare Inc', 'path': 'proxy', 'role': 'vpn'},
      ],
      'system': {'checked': true},
      'home': {'ip': '198.51.100.20', 'country': 'RU'},
      'verdict': 'ok',
      'provider': 'AdGuard',
    };
  }

  static String _featureName(String f) => switch (f) {
    'reality' => 'reality',
    'ws' || 'grpc' || 'http' || 'httpupgrade' || 'xhttp' => 'transport:$f',
    _ => 'protocol:$f',
  };

  @override
  Stream<Event> events() async* {
    for (final e in List.of(_recent)) {
      yield e;
    }
    yield* _events.stream;
  }
}
