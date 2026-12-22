# Как устроен CoreShift

Для тех, кто читает или собирает код. Описание для пользователей — в [README](../README.md).

## Папки

| Папка | Что там |
| --- | --- |
| `engine/` | Движок на Go. На ПК работает системной службой `coreshiftd`, на Android — библиотекой внутри приложения (`engine/mobile`, gomobile). |
| `app/` | Интерфейс на Flutter для Windows, Linux и Android (и веб-демо). На ПК говорит со службой по локальному HTTP API, на Android вызывает движок напрямую. |
| `packaging/` | Сборка и выпуск: установщик Windows (Inno Setup), APK, пакеты Linux, подписанные манифесты обновлений, публикация. Подробнее — [packaging/README.md](../packaging/README.md) и [packaging/linux/README.md](../packaging/linux/README.md). |
| `docs/` | Устройство программы и заметки для провайдеров. |

## Движок (`engine/internal`)

| Пакет | Задача |
| --- | --- |
| `service` | Сердце службы: состояние подключения, переподключение, «Нет сети», выбор и смена сервера, журнал, локальное API и поток событий для интерфейса. |
| `supervisor` | Запускает ядра отдельными процессами, проверяет их здоровье и переключает на следующее при сбое. |
| `core` | Конфиги для Xray, sing-box и mihomo из одного описания сервера. |
| `tunlayer` | Постоянный слой TUN + DNS на sing-box (fake-ip): живёт отдельно от сменяемого ядра. |
| `dnsguard` | Направляет DNS системы в туннель и откатывает изменения по журналу. |
| `dnswake` | Обновляет DNS-соединения туннеля после сна устройства (Android). |
| `subscription`, `node` | Разбор подписок всех форматов и описание серверов. |
| `store` | Настройки и подписки на диске, атомарная запись. |
| `ruleset` | Встроенные базы сайтов для правил, их проверка при обновлении и чтение v2ray-файлов `geosite.dat`/`geoip.dat`. |
| `ping` | Пинг серверов, проверка маршрута по умолчанию («есть ли сеть»). |
| `doh` | DNS-over-HTTPS для имён серверов, которые не находит DNS провайдера. |
| `apps`, `proc` | Список запущенных программ для правил и управление процессами. |
| `coreupdate` | Обновление ядер из их релизов на GitHub. |
| `selfupdate` | Самообновление CoreShift: поиск релиза, проверка подписи и SHA-256, загрузка. |
| `fsutil` | Общие файловые помощники. |

Команды: `engine/cmd/coreshiftd` — служба и её подкоманды (установка службы, проверка обновлений, подключение без интерфейса), `engine/cmd/coreshift-release` — подготовка и подпись файлов выпуска, обновление встроенных баз правил.

## Интерфейс (`app/lib`)

| Папка | Что там |
| --- | --- |
| `api/` | Клиент API службы, модели, проверка подлинности службы (`proof.dart`), демо-бэкенд. |
| `state/` | Состояние приложения, перевод ошибок службы на русский, разбор ссылок импорта, проверка утечек, скрытие данных в журнале. |
| `ui/` | Страницы (главная, серверы, правила, журнал, настройки, ядра), общие виджеты, тема, QR. |
| `platform/` | Различия систем: трей и окно на ПК, служба Windows, Linux-рабочий стол, доступ к API. |

## Главные решения

- **Ядро сменяемо, туннель постоянен.** Ядра работают отдельными процессами с SOCKS-входом (с логином и паролем на каждый запуск). TUN и DNS держит отдельный слой, поэтому смена ядра не трогает маршруты и DNS системы.
- **Права разделены.** На Windows служба работает от SYSTEM, интерфейс — без прав; на Linux служба — root в песочнице systemd, на Android — `VpnService`.
- **Локальное API защищено.** Служба слушает `127.0.0.1` на случайном порту, принимает только запросы с токеном из `api.json` и правильным `Host`, а приложение доверяет службе, только когда та докажет знание токена (HMAC). На Windows службой пользуются только члены группы «CoreShift Users», на Linux — группы `coreshift`. Размер запросов, время ожидания и число потоков событий ограничены.
- **Обновления проверяются подписью**, ключ подписи в репозиторий не попадает.

## Разработка

Нужны Go, Flutter и Git. Для сборки под Windows — Visual Studio (C++) и Inno Setup 6, для Android — Android SDK с NDK 28.2 и `gomobile`, для Linux — WSL с Ubuntu 24.04.

Движок:

```
cd engine
go vet ./...
go test ./...
GOOS=linux go build ./... && GOOS=linux go vet ./...
GOOS=android GOARCH=arm64 go vet ./mobile
```

Интерфейс:

```
cd app
flutter analyze
flutter test
flutter run -d windows --dart-define=DEMO=true   # с демо-бэкендом, без службы
```

Код Dart форматируется `dart format --line-length 160`. Ядра (xray, sing-box, mihomo) в git не хранятся: сборка берёт их из `engine/testdata/bin`.

## Сборка и выпуск

Версия — файл `VERSION`, номер сборки — число коммитов (пользователь видит только версию).

```
powershell -ExecutionPolicy Bypass -File packaging\windows\build.ps1               # установщик Windows
powershell -ExecutionPolicy Bypass -File packaging\android\build.ps1               # APK для телефона (arm64; -Abi armeabi-v7a, -Abi universal)
powershell -ExecutionPolicy Bypass -File packaging\android\build.ps1 -Abi x86_64   # APK для эмулятора
powershell -ExecutionPolicy Bypass -File packaging\linux\build-wsl.ps1 -Ref main   # .deb, .rpm, Arch, .tar.gz (в WSL)
```

Выпуск целиком: `packaging\release.ps1 -Version X` собирает все системы и подписывает манифесты, `packaging\publish.ps1 -Version X` выкладывает релиз в [NezZeen/CoreShift-Release](https://github.com/NezZeen/CoreShift-Release). Подробности — в [packaging/README.md](../packaging/README.md).

