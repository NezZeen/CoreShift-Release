# Безопасность / Security

🇷🇺 **Русский** | 🇺🇸 [English](#english)

## Как сообщить об уязвимости

Не публикуйте уязвимость в открытых issue и в чате. Напишите приватно через [GitHub Security Advisories](https://github.com/NezZeen/CoreShift-Release/security/advisories/new): опишите, что не так, как это повторить и на какой версии CoreShift и какой системе. Не прикладывайте ссылки на подписку, ключи и адреса серверов — для проверки хватит обезличенного примера.

Обычно ответ приходит в течение нескольких дней. Исправление выходит обычным обновлением, которое CoreShift ставит сам; в описании выпуска уязвимость описывается после того, как обновление вышло.

## Что считается уязвимостью

- обход проверки подписи обновлений программы или ядер;
- доступ к локальному API службы без токена или с чужой машины;
- утечка трафика или DNS мимо VPN, когда он включён;
- запись ссылок подписок, ключей или паролей в журналы и отчёты в открытом виде;
- запуск чужого кода через ссылки `coreshift://`, подписки или конфиги.

Работа серверов, подписок и панелей провайдера сюда не относится: о них пишите своему провайдеру.

## Что защищено

- Обновления CoreShift подписаны Ed25519, установщик сверяется по SHA-256; ключ подписи в репозиторий не попадает.
- Служба слушает только `127.0.0.1`, принимает запросы с токеном и правильным `Host`, а приложение доверяет службе, только когда та докажет знание токена.
- Ядра получают SOCKS-вход с новым логином и паролем при каждом запуске.

Поддерживается последняя версия: исправления выходят только в ней.

---

<a id="english"></a>

## Reporting a vulnerability

Please don't post a vulnerability in public issues or in the chat. Report it privately through [GitHub Security Advisories](https://github.com/NezZeen/CoreShift-Release/security/advisories/new): what is wrong, how to reproduce it, and which CoreShift version and system. Don't attach subscription links, keys or server addresses — an anonymised example is enough.

An answer usually comes within a few days. The fix ships as a regular update, which CoreShift installs itself; the release notes describe the vulnerability once the update is out.

## What counts

- bypassing the signature check of program or core updates;
- reaching the service's local API without the token or from another machine;
- traffic or DNS leaking around the VPN while it is on;
- subscription links, keys or passwords written in clear text to journals or reports;
- running foreign code through `coreshift://` links, subscriptions or configs.

Servers, subscriptions and provider panels are out of scope: report those to your provider.

## What is protected

- CoreShift updates are signed with Ed25519 and the installer is checked against its SHA-256; the signing key never enters the repository.
- The service listens only on `127.0.0.1`, accepts requests with the token and the right `Host`, and the app trusts the service only once it proves it knows the token.
- Cores get a SOCKS inbound with a new login and password on every start.

Only the latest version is supported: fixes ship in it alone.
