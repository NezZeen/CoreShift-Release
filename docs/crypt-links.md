# Ссылки coreshift://crypt/… для пользователей Remnawave

## Что это и зачем

`coreshift://crypt/<данные>` — ссылка, в которой адрес подписки зашифрован открытым ключом CoreShift (age). Приложение расшифровывает её у себя, добавляет подписку и помечает её «заблокированной провайдером»: адрес и настройки серверов в интерфейсе не показываются (подробнее — в [packaging/README.md](../packaging/README.md)). Пользователь не видит адреса подписки и не может случайно переслать его.

Чтобы владельцу панели не делать ссылки вручную (`coreshift-release crypt-link`), есть маленький сервис `coreshift-crypt`. Он стоит рядом с панелью Remnawave 3.x и делает ссылки по запросу:

- страница `GET /cs/<короткий UUID>` для пользователя: открывает CoreShift сама, с кнопкой «Добавить в CoreShift», QR-кодом и ссылками на скачивание;
- `POST /api/encrypt` для бота поддержки.

Код — `engine/cmd/coreshift-crypt` и `engine/internal/cryptsvc`. Сервису нужен только ОТКРЫТЫЙ ключ CoreShift (он встроен в сервис из `packaging/link-recipients.txt`). Закрытого ключа у сервиса нет и быть не должно.

## Два способа выдать ссылку

### 1. Кнопка на странице подписки

Пользователь открывает страницу подписки Remnawave (subscription page), выбирает платформу и нажимает «Добавить в CoreShift». Кнопка ведёт на сервис: `https://panel.example/cs?u=<ссылка страницы подписки>`.

Какие переменные шаблона доступны в ссылках кнопок (по исходникам remnawave/subscription-page, `frontend/src/shared/utils/template-engine.ts`, и пакету `@remnawave/subscription-page-types`): `{{USERNAME}}`, `{{SUBSCRIPTION_LINK}}`, `{{HAPP_CRYPT3_LINK}}`, `{{HAPP_CRYPT4_LINK}}`, `{{INCY_CRYPT1_LINK}}`. Подставляются они только в кнопках типа `subscriptionLink` и `copyButton`. Короткого UUID среди них нет, но `{{SUBSCRIPTION_LINK}}` — это адрес страницы, у которого последний сегмент пути заменён на короткий UUID пользователя (функция `constructSubscriptionUrl`). Поэтому кнопка отдаёт сервису весь адрес в параметре `u`, а сервис берёт из него последний сегмент пути и больше ничего. Старые ссылки `https://panel.example/cs/<короткий UUID>` тоже работают.

Готовый фрагмент конфигурации страницы подписки (Android, Windows, Linux; кнопки скачивания и «Добавить в CoreShift») — [packaging/crypt/subscription-page-coreshift.json](../packaging/crypt/subscription-page-coreshift.json). Слейте `svgLibrary` и три приложения в конфиг страницы (конструктор страницы подписки в панели), `panel.example` замените на свой адрес, добавьте тексты для остальных включённых у вас языков. Кнопки скачивания ведут на страницу выпусков (GitHub `NezZeen/CoreShift-Release` и зеркало `gitlab.com/NezZeen/coreshift`), чтобы не привязываться к именам файлов.

### 2. API для бота

Заголовок `Authorization: Bearer <CRYPT_BOT_TOKEN>`, тело — адрес подписки или короткий UUID:

```
curl -s -X POST https://panel.example/api/encrypt \
  -H "Authorization: Bearer $CRYPT_BOT_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"shortUuid":"AbCdEf12"}'
# или: -d '{"url":"https://sub.example/AbCdEf12"}'
# ответ: {"link":"coreshift://crypt/…"}
```

Ответы: `401` без токена или с неверным, `400` если адрес не начинается с разрешённого префикса (`CRYPT_SUB_PREFIXES`) или тело неверное, `404` если пользователя нет или он не активен, `429` при частых запросах. Префикс нужен, чтобы сервис нельзя было использовать как шифровальщик чего угодно. Токен сравнивается за постоянное время.

## Установка рядом с панелью

Ничего из этого не делается само: файлы лежат в [packaging/crypt](../packaging/crypt).

1. В панели создайте API-токен (Настройки, API-токены).
2. Соберите образ из корня репозитория: `docker build -t coreshift-crypt -f packaging/crypt/Dockerfile engine` (статическая сборка, пустой образ scratch, не root).
3. Скопируйте [docker-compose.example.yml](../packaging/crypt/docker-compose.example.yml) в папку панели, создайте рядом `.env` с `CRYPT_PANEL_TOKEN` и `CRYPT_BOT_TOKEN` (`openssl rand -hex 24`), поправьте имя сети панели и `CRYPT_SUB_PREFIXES`.
4. Добавьте `location` в nginx ([nginx.example.conf](../packaging/crypt/nginx.example.conf)) или блок в Caddy ([Caddyfile.example](../packaging/crypt/Caddyfile.example)): пути `/cs` и `/api/encrypt`. `/api/encrypt` лучше открыть только адресу бота.

Переменные окружения:

| Переменная | Значение |
| --- | --- |
| `CRYPT_PANEL_URL` | адрес API панели, например `http://remnawave:3000` (обязательна) |
| `CRYPT_PANEL_TOKEN` | API-токен панели (обязательна) |
| `CRYPT_BOT_TOKEN` | токен бота, от 24 символов; пусто — `/api/encrypt` выключен |
| `CRYPT_SUB_PREFIXES` | разрешённые начала адресов подписок через запятую; обязательна, если задан токен бота |
| `CRYPT_RECIPIENT` | открытый ключ CoreShift (`age1…` или `age1pq1…`); по умолчанию встроенный `age1…` |
| `CRYPT_LISTEN` | адрес и порт, по умолчанию `:8080` |
| `CRYPT_RATE_PER_MIN`, `CRYPT_RATE_BURST` | ограничение частоты с одного адреса, по умолчанию 30 и 10 |
| `CRYPT_TRUST_PROXY` | `true`, если перед сервисом прокси, который ставит `X-Real-IP` |

При ошибке в настройках сервис не запускается и печатает все найденные проблемы разом. `GET /healthz` отвечает `ok`. Пользователя сервис ищет запросом `GET /api/users/by-short-uuid/{shortUuid}` с Bearer-токеном (поля `status` и `subscriptionUrl` ответа, активен статус `ACTIVE`). Ответы страницы для неактивного, отключённого и несуществующего пользователя одинаковые, существование пользователя не раскрывается.

## Правило Remnawave для шифрования тела подписки

Ссылка `coreshift://crypt/…` прячет адрес. Чтобы спрятать и само тело подписки (конфигурации серверов), включите в правилах ответа подписки (SRR) шифрование для CoreShift. В правиле, которое отдаёт подписку приложению, добавьте `responseModifications.encryption` с методом `age1` и ОТКРЫТЫМ ключом CoreShift (первая строка в [packaging/link-recipients.txt](../packaging/link-recipients.txt)), а в условие — User-Agent `CoreShift/`:

```json
{
  "name": "CoreShift, encrypted body",
  "enabled": true,
  "operator": "AND",
  "conditions": [
    { "headerName": "user-agent", "operator": "REGEX", "value": "^CoreShift/\\d+\\.\\d+\\.\\d+", "caseSensitive": true }
  ],
  "responseType": "XRAY_JSON",
  "responseModifications": {
    "encryption": { "method": "age1", "key": "age1…открытый ключ CoreShift…" }
  }
}
```

`responseType` — тот формат, который вы отдаёте CoreShift сейчас. Правило ставьте выше общих. CoreShift расшифрует тело встроенным ключом и пометит такую подписку как заблокированную. Имена полей проверены по исходникам remnawave/backend (`response-rule-modifications.schema.ts`).

## Честное ограничение

- Ссылка на страницу подписки в Remnawave и есть ссылка подписки: у `https://sub.example/<короткий UUID>` в браузере открывается страница, а у клиентов тот же адрес отдаёт подписку. Поэтому кнопка на странице скрывает адрес по-настоящему только от тех, кому его не показывали. Кто уже открыл страницу подписки, адрес знает. Адрес скрыт, если пользователю выдают одну crypt-ссылку (бот или поддержка) и страницу подписки ему не дают.
- Ключ внутри приложения можно извлечь: приложение открыто, и закрытый ключ лежит в сборке. Это защита от случайного просмотра и пересылки, а не криптографическая гарантия.
- От раздачи подписки другим по-настоящему защищают привязка устройств (HWID) и лимит устройств на панели. Включайте их.

## Что сервис не хранит

Ничего: ни пользователей, ни адресов подписок, ни ссылок. Каждый запрос идёт в панель и сразу забывается. В журнал пишутся только фиксированный маршрут, код ответа и время: ни адреса подписки, ни короткого UUID, ни токенов, ни IP. Для ограничения частоты в памяти держатся счётчики по адресу клиента, они не пишутся на диск и пропадают при перезапуске. Страницы отдаются с `Cache-Control: no-store`, `Referrer-Policy: no-referrer` и строгим CSP, внешних ресурсов нет.
