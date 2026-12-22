<div align="center">

🇷🇺 **Русский** | 🇺🇸 [English](README.en.md)

# CoreShift

[![Скачать для Windows](https://img.shields.io/badge/Windows-скачать-0078D4?style=for-the-badge&logo=windows&logoColor=white)](https://github.com/NezZeen/CoreShift-Release/releases/latest/download/CoreShift-Setup.exe)
[![Скачать для Linux](https://img.shields.io/badge/Linux-скачать-FCC624?style=for-the-badge&logo=linux&logoColor=black)](https://github.com/NezZeen/CoreShift-Release/releases/latest)
[![Скачать для Android](https://img.shields.io/badge/Android-скачать%20APK-3DDC84?style=for-the-badge&logo=android&logoColor=white)](https://github.com/NezZeen/CoreShift-Release/releases/latest/download/CoreShift.apk)

[![Последняя версия](https://img.shields.io/github/v/release/NezZeen/CoreShift-Release?label=версия&color=6D8CFF)](https://github.com/NezZeen/CoreShift-Release/releases/latest)
[![Загрузки](https://img.shields.io/github/downloads/NezZeen/CoreShift-Release/total?label=загрузки&color=34D399)](https://github.com/NezZeen/CoreShift-Release/releases)
[![Чат в Telegram](https://img.shields.io/badge/Telegram-чат-26A5E4?logo=telegram&logoColor=white)](https://t.me/CoreShift_app)

</div>
VPN-клиент для подписок на Windows, Linux и Android. Он сам держит соединение: следит за ядром, сервером и сетью и чинит то, что сломалось, без участия пользователя.

Внутри три прокси-ядра — **Xray, sing-box и mihomo**. Если текущее ядро упало, не приняло конфиг или перестало пропускать трафик, CoreShift переключается на следующее, а туннель и DNS при этом не пересоздаются, и соединения у программ не рвутся.

<p align="center">
  <img src="docs/screenshots/desktop-home.png" alt="CoreShift на ПК: главная" width="62%">
  &nbsp;
  <img src="docs/screenshots/phone-home.png" alt="CoreShift на телефоне: главная" width="23%">
</p>

<details>
<summary>Ещё скриншоты</summary>
<br>

| Серверы | Правила | Светлая тема |
| --- | --- | --- |
| <img src="docs/screenshots/desktop-servers.png" alt="Серверы"> | <img src="docs/screenshots/desktop-rules.png" alt="Правила"> | <img src="docs/screenshots/desktop-home-light.png" alt="Светлая тема"> |

| Телефон: серверы | Телефон: правила |
| --- | --- |
| <img src="docs/screenshots/phone-servers.png" alt="Серверы на телефоне" width="260"> | <img src="docs/screenshots/phone-rules.png" alt="Правила на телефоне" width="260"> |

Скриншоты сняты в демо-режиме: серверы и адреса на них ненастоящие.

</details>

## Скачать

| Система | Файл | Для чего |
| --- | --- | --- |
| Windows 10 и 11 | [CoreShift-Setup.exe](https://github.com/NezZeen/CoreShift-Release/releases/latest/download/CoreShift-Setup.exe) | Установщик: приложение, служба и ядра. |
| Android 7 и новее | [CoreShift.apk](https://github.com/NezZeen/CoreShift-Release/releases/latest/download/CoreShift.apk) | Подходит любому телефону. Если не знаете, какой брать, — берите этот. |
| | [CoreShift-arm64.apk](https://github.com/NezZeen/CoreShift-Release/releases/latest/download/CoreShift-arm64.apk) | Вдвое меньше, для современных 64-битных телефонов. |
| | [CoreShift-armv7.apk](https://github.com/NezZeen/CoreShift-Release/releases/latest/download/CoreShift-armv7.apk) | Для старых 32-битных телефонов. |
| Ubuntu, Debian, Mint | [CoreShift-amd64.deb](https://github.com/NezZeen/CoreShift-Release/releases/latest/download/CoreShift-amd64.deb) | `sudo apt install ./CoreShift-amd64.deb` |
| Fedora, openSUSE | [CoreShift-x86_64.rpm](https://github.com/NezZeen/CoreShift-Release/releases/latest/download/CoreShift-x86_64.rpm) | `sudo dnf install ./CoreShift-x86_64.rpm` или `sudo zypper in ./CoreShift-x86_64.rpm` |
| Arch, Manjaro | [CoreShift-x86_64.pkg.tar.zst](https://github.com/NezZeen/CoreShift-Release/releases/latest/download/CoreShift-x86_64.pkg.tar.zst) | `sudo pacman -U CoreShift-x86_64.pkg.tar.zst` |
| Другой Linux, Alpine (только служба) | [CoreShift-linux-amd64.tar.gz](https://github.com/NezZeen/CoreShift-Release/releases/latest/download/CoreShift-linux-amd64.tar.gz) | Распаковать и запустить `sudo ./install.sh`. |

Все выпуски с описанием изменений — на странице [Releases](https://github.com/NezZeen/CoreShift-Release/releases). Если GitHub не открывается, те же файлы есть на зеркале: [gitlab.com/NezZeen/coreshift](https://gitlab.com/NezZeen/coreshift/-/releases).

## Быстрый старт

1. Скачайте и установите CoreShift для своей системы.
2. При первом запуске прочитайте и примите условия.
3. Добавьте подписку: нажмите «Добавить в CoreShift» на странице подписки у провайдера, вставьте ссылку из буфера обмена или отсканируйте QR-код.
4. Нажмите «Подключить». Сервер можно выбрать во вкладке «Серверы» или оставить «Самый быстрый».

Подписку продаёт ваш VPN-провайдер: CoreShift — только программа для подключения.

## Что умеет клиент

### Подписки и серверы

- **Форматы.** Ссылки `https://…` на подписку, списки серверов VLESS (Reality, XHTTP, gRPC, WS…), VMess, Trojan, Shadowsocks, Hysteria2, TUIC, AnyTLS, WireGuard, JSON Xray (например, от Remnawave) и конфиги Clash. Каждый сервер запускается на ядре, которое его поддерживает.
- **Добавление.** Кнопкой «Добавить в CoreShift» на странице подписки панели (ссылка `coreshift://add/<ссылка>`), из буфера обмена (подходят и ссылки для Happ, v2rayNG, v2RayTun, Hiddify, Clash, sing-box), по QR-коду или вручную. Перед добавлением CoreShift спрашивает подтверждение и не показывает ключ из ссылки. Система открывает CoreShift только по `coreshift://`, чужие схемы он не перехватывает.
- **Обновление подписок** по интервалу, который предлагает панель, или по своему. Видны трафик и срок подписки в тех же единицах, что в панели; за несколько дней до конца срока и при 90% трафика появляется предупреждение с кнопкой «Продлить» и уведомление.
- **Выбор сервера.** Пинг до всех серверов, «Самый быстрый» одной кнопкой. Серверы, которые не отвечают на обычный пинг, проверяются настоящим запросом через ядро.
- **JSON сервера.** Конфиг сервера для Xray и sing-box можно посмотреть и поправить; правка переживает обновление подписки, а при расхождении с новой версией CoreShift спросит, какую оставить.
- **«Другой сервер».** Если сервер перестал отвечать, CoreShift сам переходит на живой сервер подписки и пишет, какой не отвечает.

### Устойчивость соединения

- **Три ядра с автопереключением.** Порядок Xray → sing-box → mihomo; когда основное ядро снова в порядке, CoreShift может вернуться на него сам.
- **Проверка связи** через туннель: один адрес, запасные только при сбое. Проверка, прерванная сменой ядра, не считается неудачной.
- **«Нет сети».** CoreShift отличает пропавший интернет от упавшего сервера. Без сети он не перебирает ядра и серверы, а ждёт, пишет «Нет сети» и продолжает работу, когда сеть вернётся. «Подключить» без сети показывает «Ждём сеть…» и подключается само.
- **DNS после сна телефона.** DNS-соединения туннеля обновляются после сна и долгого простоя, запрос повторяется один раз.
- **Обход DPI.** Одним переключателем начало защищённого соединения режется на части, и фильтры провайдера перестают его узнавать.

### Маршрутизация

- Всё через VPN, кроме исключений, или только выбранное.
- «Российские сайты напрямую» одним переключателем; Google, YouTube и заблокированные в России сайты при этом идут через VPN; российские сайты на зарубежных серверах можно отдельным переключателем тоже пустить через VPN. Базы сайтов встроены в приложение и сами обновляются, но новая база принимается, только если проходит проверку.
- Блокировка рекламы (список runetfreedom: v2fly, AdGuard DNS filter, Peter Lowe), включена по умолчанию.
- Готовые наборы популярных сервисов, свои сайты (через VPN, мимо VPN, заблокировать), домены на кириллице.
- Свои правила вида `geosite:category-ads-all` → блокировать, `geosite:youtube` → через VPN, `geoip:ru` → напрямую; базы категорий — от SagerNet, runetfreedom или по своей ссылке (`.srs` или v2ray `geosite.dat`/`geoip.dat`).
- Отдельные программы на Windows и Linux и приложения на Android — через VPN или мимо него.
- Режим прокси без TUN, когда «Все приложения через VPN» выключено: «Системный прокси» одним переключателем (CoreShift сам прописывает прокси в системе) или вручную.
- Локальная сеть (роутер, принтеры, виртуальные машины) работает при включённом VPN.

### Защита от утечек

- DNS перехватывается на уровне системы (на Windows NRPT и `strict_route`, на Linux systemd-resolved, resolvconf, netconfig или `resolv.conf`), каждое изменение записывается в журнал отката и снимается даже после сбоя.
- Можно блокировать DNS-over-TLS. Встроенная проверка показывает, видят ли сайты настоящий DNS.
- Если IPv6 выключен, его трафик не идёт мимо VPN: туннель забирает его и сразу отклоняет, программы без задержек переходят на IPv4.

### Интерфейс

- Пять вкладок, одинаковых на ПК и телефоне: Главная, Серверы, Правила, Журнал, Настройки. Тонкие настройки — в «Дополнительно».
- На главной: IP и страна, скорость, трафик за неделю, тест скорости через speedtest.net через VPN или без него.
- Журнал: одинаковые строки ядер сворачиваются («— ещё N раз за 30 с»), ошибки красные, предупреждения жёлтые, поиск и фильтр. Копия для поддержки скрывает ссылки подписок и UUID.
- Русский и английский языки: как в системе или по выбору в настройках.
- Тёмная и светлая темы, автоподключение при запуске, трей на ПК, уведомление со скоростью на Android. С выключенным экраном Android реже опрашивает трафик и связь и тратит меньше батареи.
- Кнопка «Поддержка» ведёт в чат провайдера, если панель его указала.

### Обновления

- **CoreShift** раз в день ищет новую версию в публичном [NezZeen/CoreShift-Release](https://github.com/NezZeen/CoreShift-Release), а если GitHub недоступен — на зеркале [gitlab.com/NezZeen/coreshift](https://gitlab.com/NezZeen/coreshift). Манифест подписан Ed25519 и проверяется встроенными ключами, установщик — по SHA-256. На Windows обновление ставится, когда VPN выключен, и не рвёт соединение; на Android его ставит система по запросу; на Linux приложение сообщает о новой версии, а ставит её пакетный менеджер.
- **Ядра** обновляются сами из релизов своих проектов. Новое ядро сначала проверяется запуском; если оно не стартует, остаётся прежнее.

## Для провайдеров

CoreShift работает с подписками обычных панелей (Remnawave, Marzban, 3x-ui и других) без настройки на стороне сервера. Чтобы клиентам было удобнее:

- **Кнопка «Добавить в CoreShift».** Ссылка `coreshift://add/<ссылка на подписку>` открывает CoreShift и добавляет подписку после подтверждения.
- **User-Agent.** CoreShift запрашивает подписку с заголовком `User-Agent: CoreShift/<версия>`, например `CoreShift/0.13.0`. По нему панель может отдавать CoreShift нужный формат: base64-список, JSON Xray или конфиг Clash.
- **Заголовки подписки.** Поддерживаются `Subscription-Userinfo`, `Profile-Title`, `Profile-Update-Interval`, `Profile-Web-Page-Url`, `Support-Url` (кнопка «Поддержка»), `Announce` и `Announce-Url`.
- **Скрытые настройки** *(тестовая функция)*. Заголовок `Hide-Settings: 1` или строка `#hide-settings: 1` в теле подписки прячут от пользователя ссылку подписки и адреса серверов, а JSON сервера становится недоступен.
- **Зашифрованные ссылки и подписки** *(тестовая функция, с настоящей панелью ещё не проверялась)*. Ссылка `coreshift://crypt/…` и тело подписки, зашифрованное [age](https://age-encryption.org), открываются только в CoreShift. Публичные ключи — в [packaging/link-recipients.txt](packaging/link-recipients.txt): ключ `age1…` вставляется в правило ответа Remnawave (`responseModifications.encryption`). Это защита от случайной пересылки, а не от взлома: ключ для расшифровки есть в каждой копии программы. Подробности и сервис выдачи таких ссылок `coreshift-crypt` — в [docs/crypt-links.md](docs/crypt-links.md).

## Вопросы

<details>
<summary><b>Windows пишет «Система Windows защитила ваш компьютер»</b></summary>

Установщик не подписан платным сертификатом Microsoft, поэтому SmartScreen его не узнаёт. Нажмите «Подробнее» → «Выполнить в любом случае». Подлинность обновлений CoreShift проверяет сам: манифест подписан, установщик сверяется по SHA-256.
</details>

<details>
<summary><b>Android не даёт установить APK</b></summary>

Разрешите установку из неизвестных источников для браузера или файлового менеджера, через который открываете файл. Если Play Защита предупредит о незнакомом приложении, выберите «Всё равно установить». Дальше CoreShift обновляется сам.
</details>

<details>
<summary><b>Какой APK выбрать?</b></summary>

`CoreShift.apk` подходит всем телефонам. `arm64` и `armv7` — облегчённые сборки для 64- и 32-битных процессоров. Перепутать не страшно: неподходящий APK Android просто не установит.
</details>

<details>
<summary><b>GitHub не открывается</b></summary>

Все выпуски дублируются на [gitlab.com/NezZeen/coreshift](https://gitlab.com/NezZeen/coreshift/-/releases). Установленный CoreShift сам ищет обновления там, если GitHub недоступен.
</details>

<details>
<summary><b>Как сообщить об ошибке</b></summary>

Во вкладке «Журнал» нажмите кнопку копирования: журнал скопируется вместе с версиями и режимом (на ПК он ещё сохранится файлом в «Загрузки»), а ссылки подписок и UUID в нём скрыты. Отправьте его в [чат](https://t.me/CoreShift_app) или приложите к [issue](https://github.com/NezZeen/CoreShift-Release/issues). Не публикуйте ссылку на подписку и адреса серверов: по ним можно подключиться к вашему VPN.
</details>

<details>
<summary><b>Собирает ли CoreShift данные?</b></summary>

Нет. CoreShift не собирает статистику и никуда не отправляет сведения о вас. Сам он обращается только к GitHub и GitLab (обновления программы, ядер и баз сайтов), к сервисам, которые показывают ваш IP и страну на главной, к адресам проверки связи, к DNS-серверам (DoH), когда имя сервера не находит DNS провайдера, и, по кнопке, к speedtest.net. Подписку он запрашивает у вашего провайдера.
</details>

## Разработка

Нужны Go, Flutter и Git. Как устроен код, как его проверять и собирать — в [docs/architecture.md](docs/architecture.md), выпуск и обновления — в [packaging/README.md](packaging/README.md). Ошибки и идеи — в [Issues](https://github.com/NezZeen/CoreShift-Release/issues), об уязвимостях — по [SECURITY.md](SECURITY.md).

## Лицензия

CoreShift распространяется по лицензии [GNU GPL 3.0 или новее](LICENSE): программу можно бесплатно использовать, изучать, менять и распространять, а изменённые версии нужно выпускать под той же лицензией и с исходным кодом.

Ядра входят в сборки без изменений и распространяются по своим лицензиям: [Xray](https://github.com/XTLS/Xray-core) — MPL 2.0, [sing-box](https://github.com/SagerNet/sing-box) и [mihomo](https://github.com/MetaCubeX/mihomo) — GPL 3.0. Их исходный код — в репозиториях этих проектов.

## Отказ от ответственности

- CoreShift не предоставляет серверы, подписки и VPN-услуги и не связан с теми, кто их продаёт. За работу серверов, их содержимое и условия отвечает ваш провайдер.
- Вы сами решаете, как пользоваться программой, и сами отвечаете за соблюдение законов своей страны.
- Программа распространяется «как есть», без каких-либо гарантий. Автор не отвечает за ущерб, потерю данных или иные последствия её использования.

При первом запуске CoreShift показывает эти условия и работает только после согласия; прочитать их снова можно в настройках.
