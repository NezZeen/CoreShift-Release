<div align="center">

🇷🇺 [Русский](README.md) | 🇺🇸 **English**

# CoreShift

[![Download for Windows](https://img.shields.io/badge/Windows-download-0078D4?style=for-the-badge&logo=windows&logoColor=white)](https://github.com/NezZeen/CoreShift-Release/releases/latest/download/CoreShift-Setup.exe)
[![Download for Linux](https://img.shields.io/badge/Linux-download-FCC624?style=for-the-badge&logo=linux&logoColor=black)](https://github.com/NezZeen/CoreShift-Release/releases/latest)
[![Download for Android](https://img.shields.io/badge/Android-download%20APK-3DDC84?style=for-the-badge&logo=android&logoColor=white)](https://github.com/NezZeen/CoreShift-Release/releases/latest/download/CoreShift.apk)

[![Latest version](https://img.shields.io/github/v/release/NezZeen/CoreShift-Release?label=version&color=6D8CFF)](https://github.com/NezZeen/CoreShift-Release/releases/latest)
[![Downloads](https://img.shields.io/github/downloads/NezZeen/CoreShift-Release/total?label=downloads&color=34D399)](https://github.com/NezZeen/CoreShift-Release/releases)
[![Telegram chat](https://img.shields.io/badge/Telegram-chat-26A5E4?logo=telegram&logoColor=white)](https://t.me/CoreShift_app)

</div>
A VPN client for subscriptions on Windows, Linux and Android. It keeps the connection up by itself: it watches the core, the server and the network and fixes what broke, without the user's help.

Inside are three proxy cores — **Xray, sing-box and mihomo**. If the current core crashes, rejects its config or stops passing traffic, CoreShift switches to the next one, while the tunnel and DNS stay as they are and apps keep their connections.

<p align="center">
  <img src="docs/screenshots/desktop-home-en.png" alt="CoreShift on desktop: Home" width="62%">
  &nbsp;
  <img src="docs/screenshots/phone-home-en.png" alt="CoreShift on a phone: Home" width="23%">
</p>

<details>
<summary>More screenshots</summary>
<br>

| Servers | Rules | Light theme |
| --- | --- | --- |
| <img src="docs/screenshots/desktop-servers-en.png" alt="Servers"> | <img src="docs/screenshots/desktop-rules.png" alt="Rules"> | <img src="docs/screenshots/desktop-home-light.png" alt="Light theme"> |

| Phone: servers | Phone: rules |
| --- | --- |
| <img src="docs/screenshots/phone-servers.png" alt="Servers on a phone" width="260"> | <img src="docs/screenshots/phone-rules.png" alt="Rules on a phone" width="260"> |

The screenshots are taken in demo mode: the servers and addresses in them are not real.

</details>

## Download

| System | File | What for |
| --- | --- | --- |
| Windows 10 and 11 | [CoreShift-Setup.exe](https://github.com/NezZeen/CoreShift-Release/releases/latest/download/CoreShift-Setup.exe) | Installer: the app, the service and the cores. |
| Android 7 and newer | [CoreShift.apk](https://github.com/NezZeen/CoreShift-Release/releases/latest/download/CoreShift.apk) | Fits every phone. If you're not sure which one to take, take this one. |
| | [CoreShift-arm64.apk](https://github.com/NezZeen/CoreShift-Release/releases/latest/download/CoreShift-arm64.apk) | Half the size, for modern 64-bit phones. |
| | [CoreShift-armv7.apk](https://github.com/NezZeen/CoreShift-Release/releases/latest/download/CoreShift-armv7.apk) | For old 32-bit phones. |
| Ubuntu, Debian, Mint | [CoreShift-amd64.deb](https://github.com/NezZeen/CoreShift-Release/releases/latest/download/CoreShift-amd64.deb) | `sudo apt install ./CoreShift-amd64.deb` |
| Fedora, openSUSE | [CoreShift-x86_64.rpm](https://github.com/NezZeen/CoreShift-Release/releases/latest/download/CoreShift-x86_64.rpm) | `sudo dnf install ./CoreShift-x86_64.rpm` or `sudo zypper in ./CoreShift-x86_64.rpm` |
| Arch, Manjaro | [CoreShift-x86_64.pkg.tar.zst](https://github.com/NezZeen/CoreShift-Release/releases/latest/download/CoreShift-x86_64.pkg.tar.zst) | `sudo pacman -U CoreShift-x86_64.pkg.tar.zst` |
| Other Linux, Alpine (service only) | [CoreShift-linux-amd64.tar.gz](https://github.com/NezZeen/CoreShift-Release/releases/latest/download/CoreShift-linux-amd64.tar.gz) | Unpack and run `sudo ./install.sh`. |

Every release with its changes is on the [Releases](https://github.com/NezZeen/CoreShift-Release/releases) page (the notes are in Russian). If GitHub doesn't open for you, the same files are on the mirror: [gitlab.com/NezZeen/coreshift](https://gitlab.com/NezZeen/coreshift/-/releases).

## Quick start

1. Download and install CoreShift for your system.
2. On the first start, read and accept the terms.
3. Add a subscription: press «Add to CoreShift» on your provider's subscription page, paste the link from the clipboard, or scan a QR code.
4. Press «Connect». Pick a server on the Servers tab or leave «Fastest».

Your VPN provider sells the subscription: CoreShift is only the program that connects to it.

## What the client does

### Subscriptions and servers

- **Formats.** `https://…` subscription links, server lists with VLESS (Reality, XHTTP, gRPC, WS…), VMess, Trojan, Shadowsocks, Hysteria2, TUIC, AnyTLS, WireGuard, Xray JSON (for example from Remnawave) and Clash configs. Each server runs on a core that supports it.
- **Adding.** With the «Добавить в CoreShift» button on a panel's subscription page (a `coreshift://add/<link>` link), from the clipboard (links meant for Happ, v2rayNG, v2RayTun, Hiddify, Clash and sing-box work too), from a QR code, or by hand. CoreShift asks before adding and never shows the key from the link. The system opens CoreShift only for `coreshift://`; other clients' schemes are left to them.
- **Subscription updates** at the interval the panel suggests, or your own. Traffic and expiry are shown in the same units as the panel; a few days before expiry and at 90% traffic a warning with a «Renew» button and a notification appear.
- **Choosing a server.** Pings to every server and «Fastest» in one tap. A server that doesn't answer a plain ping is tested with a real request through a core.
- **A server's JSON.** The config of a server for Xray and sing-box can be viewed and edited; the edit survives subscription updates, and when the subscription's version changes CoreShift asks which one to keep.
- **«Another server».** When a server stops answering, CoreShift moves to a working server of the subscription and says which one failed.

### A connection that holds

- **Three cores with automatic switching.** Xray → sing-box → mihomo; when the main core is fine again, CoreShift can go back to it by itself.
- **Connectivity check** through the tunnel: one address, the fallbacks only when it fails. A check cut short by a core switch doesn't count as failed.
- **«No network».** CoreShift tells a lost internet connection from a dead server. Without a network it doesn't cycle through cores and servers: it waits, shows «No network» and carries on when the network is back. «Connect» without a network shows «Waiting for network…» and connects by itself.
- **DNS after the phone sleeps.** The tunnel's DNS connections are renewed after sleep and long idle periods, and a failed query is retried once.
- **DPI bypass.** One switch splits the start of encrypted connections so the provider's filters no longer recognise it.

### Routing

- Everything through the VPN except exceptions, or only what you choose.
- «Russian sites direct» with one switch, while Google, YouTube and sites blocked in Russia go through the VPN; a separate switch can send Russian sites hosted abroad through the VPN too. The site databases are built into the app and update themselves; a new copy is accepted only if it passes checks.
- Ad blocking (runetfreedom's list: v2fly, AdGuard DNS filter, Peter Lowe), on by default.
- Ready-made sets for popular services, your own sites (through the VPN, around it, or blocked), internationalized domain names.
- Your own rules such as `geosite:category-ads-all` → block, `geosite:youtube` → through the VPN, `geoip:ru` → direct; categories come from SagerNet, runetfreedom or your own link (`.srs` or a v2ray `geosite.dat`/`geoip.dat`).
- Individual programs on Windows and Linux and apps on Android — through the VPN or around it.
- Proxy mode without TUN when «All apps through the VPN» is off: a «System proxy» switch (CoreShift sets the system proxy itself) or a manual setup.
- The local network (router, printers, virtual machines) keeps working with the VPN on.

### Leak protection

- DNS is intercepted system-wide (on Windows with NRPT and `strict_route`, on Linux with systemd-resolved, resolvconf, netconfig or `resolv.conf`); every change is written to a rollback journal and undone even after a crash.
- DNS-over-TLS can be blocked. A built-in check shows whether sites see your real DNS.
- With IPv6 off, its traffic doesn't bypass the VPN: the tunnel takes it and refuses it at once, so programs fall back to IPv4 without delays.

### Interface

- Five tabs, the same on desktop and phone: Home, Servers, Rules, Journal, Settings. Fine-tuning lives under «Advanced».
- On Home: your IP and country, speed, traffic for the week, a speed test via speedtest.net through the VPN or without it.
- Journal: repeated core lines are folded («— N more times in 30 s»), errors in red, warnings in yellow, search and filter. The copy for support hides subscription links and UUIDs.
- Russian and English: the system's language or the one chosen in the settings.
- Dark and light themes, connect at startup, tray on desktop, a notification with the speed on Android. With the screen off, Android polls traffic and connectivity less often and saves battery.
- The «Support» button opens the provider's chat if the panel gives one.

### Updates

- **CoreShift** looks for a new version once a day in the public [NezZeen/CoreShift-Release](https://github.com/NezZeen/CoreShift-Release), or on the mirror [gitlab.com/NezZeen/coreshift](https://gitlab.com/NezZeen/coreshift) when GitHub can't be reached. The manifest is signed with Ed25519 and checked against built-in keys, the installer against its SHA-256. On Windows the update is installed while the VPN is off and doesn't drop the connection; on Android the system installs it when you confirm; on Linux the app announces the new version and the package manager installs it.
- **Cores** update themselves from their projects' releases. A new core is test-started first; if it doesn't start, the old one stays.

## For providers

CoreShift works with subscriptions from the usual panels (Remnawave, Marzban, 3x-ui and others) with nothing to set up on the server. To make it easier for your users:

- **An «Add to CoreShift» button.** A `coreshift://add/<subscription link>` link opens CoreShift and adds the subscription once the user confirms.
- **User-Agent.** CoreShift requests a subscription with `User-Agent: CoreShift/<version>`, for example `CoreShift/0.13.0`. A panel can use it to give CoreShift the format you want: a base64 list, Xray JSON or a Clash config.
- **Subscription headers.** `Subscription-Userinfo`, `Profile-Title`, `Profile-Update-Interval`, `Profile-Web-Page-Url`, `Support-Url` (the «Support» button), `Announce` and `Announce-Url` are supported.
- **Hidden settings** *(experimental)*. A `Hide-Settings: 1` header or a `#hide-settings: 1` line in the subscription body hides the subscription link and the server addresses from the user, and the server JSON is not available.
- **Encrypted links and subscriptions** *(experimental, not yet tried with a real panel)*. A `coreshift://crypt/…` link and a subscription body encrypted with [age](https://age-encryption.org) open only in CoreShift. The public keys are in [packaging/link-recipients.txt](packaging/link-recipients.txt): the `age1…` key goes into a Remnawave response rule (`responseModifications.encryption`). This protects against casual forwarding, not against a determined attacker: the decryption key is in every copy of the program. Details, and the `coreshift-crypt` service that hands out such links, are in [docs/crypt-links.md](docs/crypt-links.md).

## Questions

<details>
<summary><b>Windows says «Windows protected your PC»</b></summary>

The installer is not signed with a paid Microsoft certificate, so SmartScreen doesn't know it. Press «More info» → «Run anyway». CoreShift checks its own updates: the manifest is signed and the installer is matched against its SHA-256.
</details>

<details>
<summary><b>Android won't install the APK</b></summary>

Allow installing unknown apps for the browser or file manager you open the file with. If Play Protect warns about an unknown app, choose «Install anyway». After that CoreShift updates itself.
</details>

<details>
<summary><b>Which APK should I pick?</b></summary>

`CoreShift.apk` fits every phone. `arm64` and `armv7` are smaller builds for 64-bit and 32-bit processors. A wrong pick does no harm: Android simply won't install an APK that doesn't fit.
</details>

<details>
<summary><b>GitHub doesn't open</b></summary>

Every release is mirrored at [gitlab.com/NezZeen/coreshift](https://gitlab.com/NezZeen/coreshift/-/releases). An installed CoreShift looks for updates there itself when GitHub can't be reached.
</details>

<details>
<summary><b>How to report a problem</b></summary>

On the Journal tab press the copy button: the journal is copied together with the versions and the mode (on desktop it is also saved as a file in Downloads), with subscription links and UUIDs hidden. Send it to the [chat](https://t.me/CoreShift_app) or attach it to an [issue](https://github.com/NezZeen/CoreShift-Release/issues). Don't post your subscription link or server addresses: anyone can connect to your VPN with them.
</details>

<details>
<summary><b>Does CoreShift collect data?</b></summary>

No. CoreShift collects no statistics and sends nothing about you anywhere. On its own it contacts only GitHub and GitLab (updates of the program, the cores and the site databases), the services that show your IP and country on Home, the connectivity check addresses, DNS servers (DoH) when your provider's DNS can't find a server's name, and, when you press the button, speedtest.net. The subscription is requested from your provider.
</details>

## Development

You need Go, Flutter and Git. How the code is laid out, checked and built is in [docs/architecture.md](docs/architecture.md) (in Russian), releases and updates in [packaging/README.md](packaging/README.md). Bugs and ideas go to [Issues](https://github.com/NezZeen/CoreShift-Release/issues), vulnerabilities as described in [SECURITY.md](SECURITY.md).

## License

CoreShift is licensed under the [GNU GPL 3.0 or later](LICENSE): you may use, study, change and share it for free, and modified versions must be released under the same license with their source code.

The cores are included unchanged and come under their own licenses: [Xray](https://github.com/XTLS/Xray-core) — MPL 2.0, [sing-box](https://github.com/SagerNet/sing-box) and [mihomo](https://github.com/MetaCubeX/mihomo) — GPL 3.0. Their source code is in those projects' repositories.

## Disclaimer

- CoreShift does not provide servers, subscriptions or VPN services and is not affiliated with those who sell them. Your provider is responsible for how the servers work, what they carry and their terms.
- You decide how to use the program, and you are responsible for complying with the laws of your country.
- The program is distributed «as is», without any warranty. The author is not liable for damage, loss of data or any other consequences of its use.

On the first start CoreShift shows these terms and works only once you accept them; you can read them again in the settings.
