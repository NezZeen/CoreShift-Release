// The engine's errors as the user reads them (state/errors.dart): each one
// the engine really sends (engine/internal/**, quoted as it words them) said
// in Russian and in English, none of them shown in English to a Russian
// reader, and the advice fitting the trouble.
import 'package:flutter_test/flutter_test.dart';

import 'package:coreshift/api/backend.dart';
import 'package:coreshift/api/demo_backend.dart';
import 'package:coreshift/api/models.dart';
import 'package:coreshift/l10n/engine_strings.dart';
import 'package:coreshift/l10n/strings.dart';
import 'package:coreshift/state/app_state.dart';
import 'package:coreshift/state/errors.dart';

/// The engine's text, then what the Russian and the English say (a part).
const table = <(String, String, String)>[
  // Connecting (supervisor, service/connect.go, api.go).
  (
    'every compatible core failed: xray: health check failed: Get "http://cp.cloudflare.com/generate_204": EOF; '
        'sing-box: health check failed: Get "http://cp.cloudflare.com/generate_204": context deadline exceeded',
    'Сервер не отвечает. Попробуйте другой сервер',
    'The server does not answer',
  ),
  (
    'every compatible core failed: xray: health check failed: Get "http://cp.cloudflare.com/generate_204": EOF; '
        'core log: transport/internet/reality: REALITY: processed invalid connection',
    'Сервер отвечает, но не принимает подключение',
    'answers but does not accept',
  ),
  ('every compatible core failed: xray: the core could not open its port 127.0.0.1:17890: another program holds it', 'Порт 17890', 'Port 17890'),
  ('open the SOCKS port: listen tcp 127.0.0.1:17891: bind: address already in use', 'Порт 17891', 'Port 17891'),
  ('no installed core supports this node (xray: unexpected transport "kcp")', 'установленные ядра не поддерживают', 'the installed cores do not support'),
  ('no installed core supports this node: "mihomo" is not installed', 'Включено только ядро mihomo', 'Only the mihomo core'),
  (
    'no installed core supports this node: none of the switched-on cores (mihomo) is installed',
    'Ни одно из включённых ядер (mihomo) не установлено',
    'None of the switched-on cores (mihomo)',
  ),
  ('context deadline exceeded', 'не успело установиться за 2 минуты', 'within 2 minutes'),
  ('context canceled', 'Действие прервано', 'interrupted'),
  ('disconnected while connecting', 'Подключение отменено', 'Connecting was canceled'),
  (
    'start TUN layer: sing-box: exit status 1: FATAL[0000] configure tun interface: The system cannot find the file specified.',
    'сетевой адаптер VPN',
    'VPN network adapter',
  ),
  ('TUN layer stopped: exit status 2', 'неожиданно остановился', 'stopped unexpectedly'),
  // Subscriptions (subscription/*.go, store/*.go).
  (
    'this is a Remnawave template, not a subscription: the panel adds the servers when it serves it to an app',
    'шаблон панели, а не подписка',
    'panel template, not a subscription',
  ),
  ('invalid JSON: unexpected end of JSON input', 'в повреждённом виде', 'damaged'),
  ('invalid JSON: neither a sing-box nor an Xray config', 'в повреждённом виде', 'damaged'),
  ('the subscription could not be read: it is malformed', 'в повреждённом виде', 'damaged'),
  (
    'unrecognized subscription format: a Surge / Loon / Quantumult config; ask the provider for a link for v2rayN, Clash or sing-box',
    'нет серверов, которые понимает',
    'no servers CoreShift understands',
  ),
  (
    'subscription contains no usable nodes (2 entries skipped, first: #1 (unknown): not a share link)',
    'нет серверов, которые понимает',
    'no servers CoreShift understands',
  ),
  ('invalid Clash YAML: yaml: line 3: mapping values are not allowed in this context', 'в повреждённом виде', 'damaged'),
  ('fetch subscription: server returned 404 Not Found', 'Возьмите свежую ссылку', 'Take a fresh link'),
  (
    'fetch subscription: Get "https://panel.example.com/sub/abc": dial tcp 1.2.3.4:443: connect: connection refused',
    'Проверьте интернет',
    'Check your internet',
  ),
  ('a pasted list has nothing to refresh', 'вставлен вручную', 'pasted by hand'),
  ('a pasted list has no URL; add the subscription anew', 'нет ссылки', 'has no link'),
  ('the nodes of a URL subscription come from its panel', 'задаёт провайдер', 'set by the provider'),
  ('too many hidden servers', 'Скрыто слишком много серверов', 'Too many servers are hidden'),
  ('no such subscription', 'Такой подписки больше нет', 'no longer exists'),
  // A server's link (subscription/links.go, node/node.go).
  ('not a share link', 'Это не ссылка на сервер', 'not a server link'),
  ('unsupported scheme "ssr"', '«ssr://»', '“ssr://”'),
  ('vless: missing uuid', 'не хватает данных', 'missing data'),
  ('trojan: missing server', 'не хватает данных', 'missing data'),
  ('vless: reality: missing public key', 'не хватает данных', 'missing data'),
  ('vmess: invalid JSON payload', 'не хватает данных', 'missing data'),
  ('ss: missing password', 'не хватает данных', 'missing data'),
  ('hy2: invalid port', 'не хватает данных', 'missing data'),
  ('hy2: invalid port range "abc"', 'не хватает данных', 'missing data'),
  ('hy2: salamander obfuscation without a password', 'не хватает данных', 'missing data'),
  ('could not be read (malformed entry)', 'не хватает данных', 'missing data'),
  ('vmess: payload is neither base64 JSON nor a URL', 'не хватает данных', 'missing data'),
  ('this is a subscription URL, not a node link; download it with Fetch', 'добавьте её как подписку', 'add it as a subscription'),
  // The service itself (service/api.go, api_store.go, store/persist.go).
  ('the daemon runs without a store', 'не может открыть свои данные', 'cannot open its data'),
  ('no store', 'не может открыть свои данные', 'cannot open its data'),
  (r'store: open C:\ProgramData\CoreShift\store.json: Access is denied.', 'не может открыть свои данные', 'cannot open its data'),
  ('missing or wrong token', 'Перезапустите CoreShift', 'Restart CoreShift'),
  ('forbidden host', 'Перезапустите CoreShift', 'Restart CoreShift'),
  // Updates of CoreShift (selfupdate, service/appupdate.go).
  (
    'download update: Get "https://github.com/x/y/releases/download/v0.9/CoreShift-setup.exe": dial tcp: i/o timeout',
    'Не удалось скачать обновление',
    'Could not download the update',
  ),
  ('download update: got 1048576 bytes of 31457280', 'скачалось не полностью', 'not downloaded completely'),
  ('update manifest: bad version "0.9"', 'Описание новой версии', 'description of the new version'),
  ('self-update is off: only the installed service of a release build updates itself', 'не ', 'not'),
  ('no update is ready to install', 'ещё не скачано', 'not downloaded yet'),
  ('check for updates: GitLab returned 503 Service Unavailable', 'GitLab ответило ошибкой 503', 'GitLab mirror answered with error 503'),
  // Cores (coreupdate, core/version.go).
  ('unknown core "hysteria"', '«hysteria»', '“hysteria”'),
  ('cores.priority: unknown core "hysteria"', '«hysteria»', '“hysteria”'),
  ('sing-box: download: Get "https://github.com/x.zip": unexpected EOF', 'Связь с GitHub оборвалась', 'broke off'),
  ('xray: download: Get "https://github.com/x.zip": dial tcp: i/o timeout', 'Нет связи с GitHub', 'No connection to GitHub'),
  ('xray: download: got 10 bytes of 20', 'скачалось не полностью', 'not downloaded completely'),
  ('mihomo: download: 404 Not Found', 'ошибка 404', 'error 404'),
  // Speed tests (service/speedtest.go, nodespeed.go).
  ('a server speed test is already running', 'уже идёт', 'already running'),
  ('a speed test is already running', 'уже идёт', 'already running'),
  ('no servers to test', 'Нет серверов для проверки', 'no servers to test'),
  ('speed test server unreachable: dial tcp: i/o timeout', 'speedtest.net', 'speedtest.net'),
  ('download: Get "https://speed.cloudflare.com/__down": context deadline exceeded', 'замерить загрузку', 'measure'),
  // Settings (store/proxy.go).
  ('proxy: user and pass go together', 'и логин, и пароль', 'both a login and a password'),
  ('proxy.user: no colon', 'двоеточия', 'colon'),
];

final _cyrillic = RegExp('[а-яёА-ЯЁ]');

void main() {
  tearDown(() => appLang.value = Lang.ru);

  test('every error the engine sends is said in Russian and in English', () {
    for (final (raw, ru, en) in table) {
      appLang.value = Lang.ru;
      final r = humanError(raw);
      expect(r, contains(ru), reason: raw);
      expect(r, isNot(contains(raw)), reason: raw);
      expect(_cyrillic.hasMatch(r), isTrue, reason: '$raw: $r');
      expect(knownError(raw), isTrue, reason: raw);
      appLang.value = Lang.en;
      final e = humanError(raw);
      expect(e.toLowerCase(), contains(en.toLowerCase()), reason: raw);
      // «ssr» and the like are the user's own words; the rest is English.
      expect(_cyrillic.hasMatch(e), isFalse, reason: '$raw: $e');
    }
  });

  test('an error not known is not shown in English to a Russian reader; the journal has it as it came', () {
    const raw = 'something quite new: EOF';
    expect(knownError(raw), isFalse);
    expect(humanError(raw), 'Что-то пошло не так. Подробности в журнале.');
    expect(journalError(raw), raw);
    appLang.value = Lang.en;
    expect(humanError(raw), raw);
    appLang.value = Lang.ru;
    // The engine's own Russian, a sentence, the same with a capital or not.
    expect(humanError('адрес не найден'), 'Адрес не найден.');
    expect(humanError('Для работы нужны права'), 'Для работы нужны права.');
  });

  test('the journal keeps what each core answered beside the words', () {
    const raw = 'every compatible core failed: xray: health check failed: EOF; sing-box: health check failed: context deadline exceeded';
    expect(journalError(raw), allOf(startsWith('Сервер не отвечает.'), contains('Подробности: $raw')));
    // A plain refusal needs no more.
    expect(journalError('too many hidden servers'), humanError('too many hidden servers'));
  });

  test('a failed connection is told by what helps against it', () {
    expect(failKind('tun.unavailable.no_admin', 'Чтобы пускать…'), FailKind.rights);
    expect(failKind('server.resolve.not_found', 'адрес…'), FailKind.server);
    expect(failKind('', 'every compatible core failed: xray: the core could not open its port 127.0.0.1:17890: another program holds it'), FailKind.port);
    expect(failKind('', 'every compatible core failed: xray: EOF; core log: REALITY: processed invalid connection'), FailKind.rejected);
    expect(failKind('', 'every compatible core failed: xray: EOF'), FailKind.server);
    // The service's own word that the server takes a handshake: a VLESS
    // server closes on a wrong UUID without one.
    expect(
      failKind('', 'every compatible core failed: xray: health check failed: EOF; sing-box: health check failed: EOF; the server takes a handshake from here'),
      FailKind.rejected,
    );
    expect(failKind('', 'every compatible core failed: xray: health check failed: EOF'), FailKind.server);
    expect(failKind('', 'start TUN layer: wintun: access denied'), FailKind.adapter);
    expect(failKind('', 'TUN layer stopped: exit status 2'), FailKind.adapter);
    expect(failKind('', 'no installed core supports this node (xray: unexpected transport "kcp")'), FailKind.noCore);
    expect(failKind('', 'TUN mode needs the sing-box core installed'), FailKind.rights);
  });

  test('a reason after a colon goes on in small letters, a name keeps its capital', () {
    expect(errorClause('Панель отказала в доступе (ошибка 403).'), 'панель отказала в доступе (ошибка 403).');
    expect(errorClause('GitHub временно ограничил проверки.'), 'GitHub временно ограничил проверки.');
    expect(errorClause('Android выключил VPN.'), 'Android выключил VPN.');
    expect(errorClause('DNS не отвечает.'), 'DNS не отвечает.');
    expect(errorClause(humanError('sing-box: download: Get "https://github.com/x.zip": unexpected EOF')), isNot(startsWith('Не удалось')));
  });

  test('an answer with a code is said in the app\'s language, as its event is', () {
    final ru = engineMessage('tun.unavailable.no_admin', null, Lang.ru)!;
    final err = ApiError(502, ru, code: 'tun.unavailable.no_admin');
    appLang.value = Lang.en;
    expect(humanApiError(err), allOf(startsWith('To send all apps through the VPN'), endsWith('.')));
    expect(humanApiError(err), humanCodedError('tun.unavailable.no_admin', const {}, ru));
    // Without a code: its words by the text.
    expect(humanApiError(const ApiError(404, 'no such subscription')), contains('no longer exists'));
  });

  test('a failed connect is one toast, in the app\'s language, though the answer has no code', () async {
    appLang.value = Lang.en;
    final ru = engineMessage('tun.unavailable.no_admin', null, Lang.ru)!;
    late AppState s;
    final b = _FailingConnect(() {
      s.injectEvent(Event.fromJson({'kind': 'state', 'state': 'failed', 'error': ru, 'code': 'tun.unavailable.no_admin'}));
      throw ApiError(502, ru);
    });
    s = AppState(b, prefs: {'disclaimer_accepted': true});
    await s.connect();
    await Future<void>.delayed(const Duration(milliseconds: 1700));
    expect(s.toasts.map((t) => t.message), [startsWith('To send all apps through the VPN')]);
    s.dispose();
  });

  test('a VPN that was up and dropped is told apart from one that did not come up', () {
    final s = AppState(DemoBackend(), prefs: {'disclaimer_accepted': true});
    s.injectEvent(Event.fromJson({'kind': 'state', 'state': 'connected'}));
    s.injectEvent(Event.fromJson({'kind': 'state', 'state': 'failed', 'error': 'TUN layer stopped: exit status 2'}));
    expect(s.droppedAfterUp, isTrue);
    s.injectEvent(Event.fromJson({'kind': 'state', 'state': 'idle'}));
    s.injectEvent(Event.fromJson({'kind': 'state', 'state': 'connecting'}));
    s.injectEvent(Event.fromJson({'kind': 'state', 'state': 'failed', 'error': 'every compatible core failed: xray: EOF'}));
    expect(s.droppedAfterUp, isFalse);
    s.dispose();
  });
}

/// The demo, whose connect fails as the service's does: the state event,
/// then the answer, its text without the code.
class _FailingConnect extends DemoBackend {
  final Object? Function() fail;
  _FailingConnect(this.fail);

  @override
  Future<dynamic> call(String method, String path, [Object? body]) async {
    if (method == 'POST' && path == '/v1/connect') return fail();
    return super.call(method, path, body);
  }
}
