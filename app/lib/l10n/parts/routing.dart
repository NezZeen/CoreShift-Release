/// The UI's texts of the rules page, own rules, lists, leak and DNS checks, keys "rules.…", "leak.…", "dnscheck.…" (see strings.dart):
/// Russian, the source of truth, and English, key for key.
library;

const routingRu = <String, String>{
  // The routing a panel sent with its servers (ui/pages/provider_routing.dart).
  'provider.title': 'Маршрутизация провайдера',
  'provider.menu': 'Правила провайдера',
  'provider.desc': 'Панель подписки «{name}» прислала свои правила: что идёт напрямую, что через VPN, что блокируется. Ваши списки «Всегда через VPN» и «Всегда напрямую», блокировки и свои правила работают выше. Выключите, чтобы остаться на маршрутизации CoreShift.',
  'provider.status.active': 'Сейчас действуют правила провайдера: {n}.',
  'provider.status.off': 'Выключено: идёт маршрутизация CoreShift. Изменение вступит в силу при следующем подключении.',
  'provider.status.selected': 'Не применяется: включён режим «Только выбранное». Правила заработают в режиме «Всё через VPN».',
  'provider.status.proxy': 'Не применяется: без режима «Все приложения через VPN» ядро отправляет весь трафик на сервер, разделять его нечем.',
  'provider.n.direct': 'Напрямую {n}',
  'provider.n.proxy': 'Через VPN {n}',
  'provider.n.block': 'Блок {n}',
  'provider.n.skipped': 'Пропущено {n}',
  'provider.skipped': 'Пропущено: правил {rules}, условий внутри правил {items}, DNS-серверов {dns}. У CoreShift для них нет аналога (источник, пользователь, файлы .dat провайдера и подобное), они не применяются.',
  'provider.rules.title': 'Правила провайдера',
  'provider.rules.sub': 'Правил: {n}, по порядку: первое подошедшее решает',
  'provider.group.direct': 'Напрямую · {n}',
  'provider.group.proxy': 'Через VPN · {n}',
  'provider.group.block': 'Блокируются · {n}',
  'provider.group.empty': 'Нет правил',
  'provider.group.more': 'и ещё {n}',
  'provider.strategy.asis': 'Адреса проверяются только у соединений по IP-адресу, имя сайта по адресу не ищется.',
  'provider.strategy.ipifnonmatch': 'Если ни одно правило по имени не подошло, адрес сайта ищется и проверяется правилами по адресам (geoip).',
  'provider.strategy.ipondemand': 'Адрес сайта ищется при первом правиле по адресам.',
  'provider.dns': 'DNS-серверов у провайдера: {n}. Используются только для имён, которые он сам пускает напрямую; остальные имена разрешает DNS CoreShift.',
  'provider.gone': 'У этой подписки больше нет правил провайдера.',
  'provider.close': 'Закрыть',
  // The rules page (ui/pages/routing_page.dart).
  'rules.page.title': 'Правила',
  'rules.page.sub.selected': 'Через VPN идут только выбранные сайты и программы, остальное — напрямую.',
  'rules.page.sub.all': 'Сайты и программы, которые работают напрямую, без VPN. Всё остальное идёт через VPN.',
  'rules.always_direct.tip': 'Что всегда работает напрямую',
  'rules.always_direct.title': 'Всегда напрямую',
  'rules.always_direct.selected': 'Локальная сеть и российские сайты в этом режиме и так работают напрямую.',
  'rules.always_direct.all': 'Локальная сеть (10.0.0.0/8, 192.168.0.0/16, .local, .lan) и адрес VPN-сервера всегда работают напрямую.',
  'rules.sub.domains': 'сайт и все его поддомены',
  'rules.add': 'Добавить',
  'rules.tab.proxy': 'Через VPN',
  'rules.tab.direct': 'Напрямую',
  'rules.tab.block': 'Блок',
  'rules.hint.settings': 'Готовые наборы и источник баз (geosite, geoip) — в Настройках → Подключение',
  'rules.list.empty': 'Пока пусто',
  'rules.list.remove': 'Убрать из списка',
  'rules.proxy.title': 'Сайты и адреса через VPN',
  'rules.proxy.desc': 'Только они идут через VPN. Всё остальное открывается напрямую, как без VPN.',
  'rules.proxy.empty': 'Пока ничего не выбрано',
  'rules.proxy.remove': 'Больше не через VPN',
  'rules.proxy.apps.desc': 'Весь трафик этих программ идёт через VPN, куда бы они ни подключались. Удобно для мессенджеров и игр, заблокированных целиком.',
  'rules.direct.title': 'Сайты и адреса без VPN',
  'rules.direct.desc': 'Можно указать IP-адрес или подсеть, например 10.8.0.0/16 для рабочей сети.',
  'rules.direct.empty': 'Своих исключений пока нет',
  'rules.direct.remove': 'Снова через VPN',
  'rules.always.title': 'Всегда через VPN',
  'rules.always.sub': 'важнее исключений',
  'rules.always.desc': 'Для сайтов, которые попали под исключения, но без VPN не открываются: например, заблокированный сайт в зоне .ru.',
  'rules.notice.title': 'Выключено «Все приложения через VPN».',
  'rules.notice.title.android': 'Включён «Прокси без VPN».',
  'rules.notice.manual': 'Через VPN идут только программы, в которых прокси 127.0.0.1:{port} настроен вручную, остальное — напрямую.',
  'rules.notice.system': 'Через VPN идут браузеры и программы, которые берут системный прокси, остальное — напрямую.',
  'rules.notice.android': 'Через VPN идут только приложения, в которых вы указали прокси, остальные — напрямую.',
  'rules.notice.rules': 'Правила на этой странице сейчас не действуют.',
  'rules.notice.btn': 'Вернуть все приложения',
  'rules.nothing.title': 'Через VPN сейчас ничего не идёт.',
  'rules.nothing.text':
      'В режиме «Только выбранное» ничего не выбрано, поэтому весь трафик идёт напрямую, как без VPN. '
      'Отметьте сервисы ниже или верните «Всё через VPN».',
  'rules.mode.kept': 'Ваши сайты и программы без VPN ({n}) сохранены: они снова заработают в режиме «Всё через VPN».',
  'rules.mode.ask.title': 'Только выбранное через VPN?',
  'rules.mode.ask.text':
      'В этом режиме через VPN идёт только то, что вы отметите: сервисы, сайты, программы. '
      'Сейчас ничего не отмечено, поэтому весь трафик пойдёт напрямую, как без VPN, пока вы что-нибудь не выберете.',
  'rules.mode.ask.cancel': 'Отмена',
  'rules.mode.ask.ok': 'Переключить',
  'rules.mode.all.title': 'Всё через VPN',
  'rules.mode.selected.title': 'Только выбранное',
  'rules.mode.all.text': 'Кроме исключений. Скрывает весь трафик, российские сайты можно пустить напрямую.',
  'rules.mode.selected.text': 'Через VPN идут только выбранные сервисы, остальное напрямую. Банки и российские сайты работают как без VPN.',
  'rules.presets.title': 'Готовые наборы',
  'rules.presets.russia.title': 'Российские сайты напрямую',
  'rules.presets.russia.desc':
      'Госуслуги, банки, Яндекс, VK и другие российские сервисы откроются без VPN — '
      'быстрее и без блокировок «из-за границы». Google и YouTube всегда идут через VPN, как и сайты, заблокированные в России, даже на .ru. '
      'Списки обновляются сами.',
  'rules.presets.abroad.title': 'Российские сайты на зарубежных серверах — через VPN',
  'rules.presets.abroad.desc':
      'Сайт на .ru за Cloudflare или у зарубежного хостинга пойдёт через VPN: напрямую такие часто тормозят. '
      'Если сервис не пускает из-за границы, добавьте его в «Сайты и адреса без VPN».',
  'rules.presets.ads.title': 'Блокировка рекламы',
  'rules.presets.ads.on': 'включена',
  'rules.presets.ads.desc':
      'Рекламные и следящие сайты (список category-ads-all) не открываются. Пока это не выключается. '
      'Если из-за неё сломался сайт (кнопка оплаты, видео, ссылка из письма), добавьте его в «Сайты и адреса без VPN» '
      'или «Всегда через VPN»: ваши списки важнее блокировки.',
  'rules.presets.ads.desc.selected':
      'Рекламные и следящие сайты (список category-ads-all) не открываются. Пока это не выключается. '
      'Если из-за неё сломался сайт (кнопка оплаты, видео, ссылка из письма), добавьте его в «Сайты и адреса через VPN»: '
      'ваши списки важнее блокировки.',
  'rules.geo.fold': 'Источник баз',
  'rules.block.title': 'Блокировать',
  'rules.block.sub': 'не открывать совсем',
  'rules.block.desc': 'Сайты из этого списка не откроются ни через VPN, ни напрямую: реклама, трекеры, отвлекающие сайты.',
  'rules.block.remove': 'Разблокировать',

  // Popular services (ui/pages/rule_lists.dart).
  'rules.list.toast.added': 'Добавлено: {n}',
  'rules.list.taken': 'Из ссылки взят адрес сайта: {list}',
  'rules.list.more': 'Показать ещё {n} (скрыто {all})',
  'rules.list.err.word': '«{v}» — это не адрес сайта. Введите адрес, например vk.com или gosuslugi.ru.',
  'rules.svc.title': 'Популярные сервисы',
  'rules.svc.sub': 'в один клик',
  'rules.svc.addresses': '+ адреса серверов',
  'rules.svc.instagram_facebook': 'Instagram и Facebook',
  'rules.svc.toast.off': '{name} больше не идёт через VPN',
  'rules.svc.toast.on': '{name} теперь идёт через VPN',

  // The user's own rules (ui/pages/user_rules.dart).
  'rules.own.title': 'Свои правила',
  'rules.own.sub': 'сверху вниз',
  'rules.own.info':
      'Правила проверяются по порядку: первое подходящее решает. Они важнее готовых наборов, '
      'но ваши списки сайтов «без VPN», «через VPN» и «Блокировать» важнее правил. '
      'Правила geoip срабатывают для сайтов, которых нет ни в одном правиле по имени.',
  'rules.own.desc':
      'Категория сайтов, адресов, сайт или подсеть. Например: geosite:category-ads-all — блокировать, '
      'geosite:youtube — через VPN, geoip:ru — напрямую.',
  'rules.own.empty': 'Пока нет своих правил',
  'rules.own.err.action': 'Выберите, что делать: через VPN, напрямую или блокировать.',
  'rules.own.toast.changed': 'Правило изменено',
  'rules.own.toast.added': 'Правило добавлено',
  'rules.own.up': 'Выше',
  'rules.own.down': 'Ниже',
  'rules.own.delete': 'Удалить правило',
  'rules.geo.err': 'База не загрузилась: категорию проверить нельзя.',
  'rules.geo.idle': 'База ещё не загружена.',
  'rules.geo.loading': 'База ещё загружается…',
  'rules.geo.loading_pct': 'База ещё загружается… {pct}%',
  'rules.geo.found': 'Есть {where}.',
  'rules.geo.resolved': 'Будет использована',
  'rules.geo.ambiguous': 'Подходит несколько категорий, выберите:',
  'rules.geo.typo': 'Нет в базе. Может быть,',
  'rules.geo.missing': 'Нет такой категории {where}.',
  'rules.note.waiting': 'ждёт базу',
  'rules.note.missing': 'нет в базе',
  'rules.note.maybe': 'Может быть:',
  'rules.note.ambiguous': 'неоднозначно',
  'rules.note.choose': 'Выберите:',
  'rules.note.error': 'база не загрузилась',
  'rules.geo.retry': 'Повторить',
  'rules.geo.load': 'Загрузить',
  'rules.geo.categories': '{n} {n|категория|категории|категорий}',
  'rules.geo.sub.loading': '{name} · загружается…',
  'rules.geo.sub.error': '{name} · ошибка загрузки',
  'rules.geo.src.runetfreedom':
      'Списки runetfreedom (russia-blocked-geosite): ru-blocked — сайты, заблокированные в России, category-ads-all — реклама, '
      'и категории v2fly. Это один файл geosite.dat на десятки мегабайт; категории geoip берутся у SagerNet.',
  'rules.geo.src.custom':
      'Ссылка https с {name} на файлы .srs, например https://example.org/geosite-{name}.srs, '
      'или ссылка на geosite.dat / geoip.dat в формате v2ray. Пустое поле — эти категории у SagerNet.',
  'rules.geo.src.sagernet': 'Категории SagerNet (sing-geosite, sing-geoip): geosite:youtube, geosite:category-ads-all, geoip:ru и другие.',
  'rules.geo.src.intro': 'Откуда берутся категории geosite: и geoip: для своих правил.',
  'rules.geo.src.geosite_url': 'Категории сайтов (geosite)',
  'rules.geo.src.geoip_url': 'Категории адресов (geoip)',
  'rules.geo.src.presets.title': 'Готовые наборы — тоже отсюда',
  'rules.geo.src.presets.desc':
      'Списки «Российские сайты напрямую» и блокировки рекламы возьмутся из этого источника. '
      'Если нужной категории там нет, работает встроенная копия.',
  'rules.geo.src.third_party': 'Списки ведёт сторонний источник: CoreShift проверяет только их формат и размер.',

  // The DNS leak check (ui/pages/leak_check.dart).
  'leak.title': 'Проверка утечки DNS',
  'leak.desc.ready': 'Узнать, видит ли провайдер ваши DNS-запросы. Проверка идёт через туннель, как у приложений. Использует сервис bash.ws; страну адреса VPN-сервера (не вашего) сверяет ещё с несколькими сервисами: ipwho.is, ipinfo.io и другими',
  'leak.desc.not_ready': 'Подключитесь в режиме «Все приложения», чтобы проверить',
  'leak.btn': 'Проверить DNS',
  'leak.failed': 'Проверка не удалась',
  'leak.advice.android':
      'Что сделать: уберите «Частный DNS», заданный вручную в настройках Android, включите «Защиту от утечек DNS» выше, '
      'переподключитесь и проверьте снова.',
  'leak.advice.other':
      'Что сделать: включите «Защиту от утечек DNS» выше, переподключитесь и проверьте снова. '
      'Если не поможет, проверьте, не идёт ли bash.ws напрямую по вашим правилам.',
  'leak.own': 'ваш DNS',
  'leak.dns.apps': 'DNS, которым пользуются приложения (через VPN){provider}',
  'leak.ok.title': 'Утечки нет',
  'leak.ok.own': 'DNS идёт через VPN к выбранному вами DNS{place}. Провайдер этих запросов не видит.',
  'leak.ok.fakeip': 'Адреса сайтов приложениям выдаёт сам туннель, а имена разрешает VPN-сервер. Провайдер ваших DNS-запросов не видит.',
  'leak.ok.vpn': 'DNS-запросы приложений уходят через VPN к серверам на его стороне. Провайдер их не видит.',
  'leak.leak.title': 'Есть утечка DNS',
  'leak.leak.text': 'Часть DNS-запросов обрабатывает DNS вашего провайдера или сети: он видит, какие сайты вы открываете.',
  'leak.bypass.title': 'Проверка прошла мимо VPN',
  'leak.bypass.text':
      'bash.ws увидел ваш настоящий адрес, поэтому результат недостоверен. Похоже, сервер пускает этот сайт напрямую. '
      'Выберите другой сервер или переподключитесь и проверьте снова.',
  'leak.unknown.title': 'Результат неточный',
  'leak.unknown.no_exit': 'bash.ws не сообщил, откуда пришла проверка. Попробуйте ещё раз.',
  'leak.unknown.no_home': 'Не удалось узнать ваш адрес без VPN, поэтому нельзя сказать, шла ли проверка через VPN. Попробуйте ещё раз.',
  'leak.exit.seen': 'Сайты видят вас из',
  'leak.exit.vpn': 'Адрес VPN-сервера для сайтов',
  'leak.home': 'Ваш адрес без VPN',
  'leak.dns.servers': 'DNS-серверы',
  'leak.tunnel_answers': 'Отвечает сам туннель, наружу запросы не уходят',
  'leak.dns.vpn_side': 'DNS на стороне VPN-сервера',
  'leak.country_note':
      'Страна — по базе сервиса проверки, у разных баз может отличаться; '
      'у DNS вроде AdGuard и Cloudflare серверы по всему миру, отвечает ближайший к VPN-серверу',
  'leak.apps_failed': 'Запросы приложений через туннель проверить не удалось.',
  'leak.vote': '{place} — {votes} из {total} баз',
  'leak.vote.tie': '{place} — {votes} из {total} баз (поровну)',
  'leak.geo.more': 'Подробнее по базам',
  'leak.geo.no_answer': 'не ответил',

  // The DNS fields of the settings (ui/pages/dns_check.dart, state/app_state/dns_check.dart).
  'dnscheck.hint':
      'Свой DNS с блокировкой рекламы (например, AdGuard) лучше указывать в поле «через VPN»: туда провайдер не дотянется. '
      'В поле «напрямую» его может заблокировать провайдер или белый список.',
  'dnscheck.not_yet': 'ещё не проверен',
  'dnscheck.running': 'проверяю…',
  'dnscheck.check': 'Проверить',
  'dnscheck.again': 'Проверить ещё раз',
  'dnscheck.name.direct': 'DNS напрямую',
  'dnscheck.name.remote': 'DNS через VPN',
  'dnscheck.failed': 'не удалось проверить: {error}',
  'dnscheck.log.net': 'сеть',
};

const routingEn = <String, String>{
  // The routing a panel sent with its servers (ui/pages/provider_routing.dart).
  'provider.title': 'Provider routing',
  'provider.menu': 'Provider rules',
  'provider.desc': 'The panel of “{name}” sent its own rules: what goes direct, what goes through the VPN, what is blocked. Your “Always through VPN” and “Always direct” lists, blocks and own rules work above them. Turn it off to stay on CoreShift routing.',
  'provider.status.active': 'Provider rules are in effect: {n}.',
  'provider.status.off': 'Off: CoreShift routing is used. The change takes effect at the next connection.',
  'provider.status.selected': 'Not applied: “Only selected” mode is on. The rules work in “Everything through VPN” mode.',
  'provider.status.proxy': 'Not applied: without the “All apps through VPN” mode the core sends all traffic to the server and has nothing to split it with.',
  'provider.n.direct': 'Direct {n}',
  'provider.n.proxy': 'Through VPN {n}',
  'provider.n.block': 'Blocked {n}',
  'provider.n.skipped': 'Skipped {n}',
  'provider.skipped': 'Skipped: {rules} rules, {items} conditions inside rules, {dns} DNS servers. CoreShift has no equivalent for them (source, user, the provider’s .dat files and the like), so they are not applied.',
  'provider.rules.title': 'Provider rules',
  'provider.rules.sub': '{n} rules, in order: the first that matches decides',
  'provider.group.direct': 'Direct · {n}',
  'provider.group.proxy': 'Through VPN · {n}',
  'provider.group.block': 'Blocked · {n}',
  'provider.group.empty': 'No rules',
  'provider.group.more': 'and {n} more',
  'provider.strategy.asis': 'Addresses are checked only for connections made by IP address; a site’s name is not looked up.',
  'provider.strategy.ipifnonmatch': 'If no rule by name matches, the site’s address is looked up and checked by the rules by address (geoip).',
  'provider.strategy.ipondemand': 'The site’s address is looked up at the first rule by address.',
  'provider.dns': 'The provider has {n} DNS servers. They are used only for names it sends direct; other names are resolved by CoreShift’s DNS.',
  'provider.gone': 'This subscription has no provider rules any more.',
  'provider.close': 'Close',
  // The rules page (ui/pages/routing_page.dart).
  'rules.page.title': 'Rules',
  'rules.page.sub.selected': 'Only the selected sites and apps go through the VPN, everything else goes direct.',
  'rules.page.sub.all': 'Sites and apps that work direct, outside the VPN. Everything else goes through the VPN.',
  'rules.always_direct.tip': 'What always works direct',
  'rules.always_direct.title': 'Always direct',
  'rules.always_direct.selected': 'The local network and Russian sites already work direct in this mode.',
  'rules.always_direct.all': 'The local network (10.0.0.0/8, 192.168.0.0/16, .local, .lan) and the VPN server address always work direct.',
  'rules.sub.domains': 'a site and all its subdomains',
  'rules.add': 'Add',
  'rules.tab.proxy': 'Through VPN',
  'rules.tab.direct': 'Direct',
  'rules.tab.block': 'Block',
  'rules.hint.settings': 'Ready-made sets and the database source (geosite, geoip) are in Settings → Connection',
  'rules.list.empty': 'Empty for now',
  'rules.list.remove': 'Remove from the list',
  'rules.proxy.title': 'Sites and addresses through VPN',
  'rules.proxy.desc': 'Only these go through the VPN. Everything else opens direct, as without a VPN.',
  'rules.proxy.empty': 'Nothing selected yet',
  'rules.proxy.remove': 'No longer through VPN',
  'rules.proxy.apps.desc': 'All traffic of these apps goes through the VPN, wherever they connect. Handy for messengers and games that are blocked entirely.',
  'rules.direct.title': 'Sites and addresses without VPN',
  'rules.direct.desc': 'You can enter an IP address or a subnet, for example 10.8.0.0/16 for a work network.',
  'rules.direct.empty': 'No exceptions of your own yet',
  'rules.direct.remove': 'Through VPN again',
  'rules.always.title': 'Always through VPN',
  'rules.always.sub': 'overrides exceptions',
  'rules.always.desc': 'For sites that fall under the exceptions but do not open without a VPN: for example, a blocked site in the .ru zone.',
  'rules.notice.title': '“All apps through VPN” is off.',
  'rules.notice.title.android': '“Proxy without VPN” is on.',
  'rules.notice.manual': 'Only programs with the proxy 127.0.0.1:{port} set up by hand go through the VPN, the rest goes direct.',
  'rules.notice.system': 'Browsers and programs that use the system proxy go through the VPN, the rest goes direct.',
  'rules.notice.android': 'Only apps where you set the proxy go through the VPN, the rest go direct.',
  'rules.notice.rules': 'The rules on this page do not apply now.',
  'rules.notice.btn': 'Back to all apps',
  'rules.nothing.title': 'Nothing goes through the VPN now.',
  'rules.nothing.text':
      'Nothing is selected in “Only selected” mode, so all traffic goes direct, as without a VPN. '
      'Pick services below or go back to “Everything through VPN”.',
  'rules.mode.kept': 'Your sites and apps without VPN ({n}) are kept: they work again in “Everything through VPN” mode.',
  'rules.mode.ask.title': 'Only selected through VPN?',
  'rules.mode.ask.text':
      'In this mode only what you pick goes through the VPN: services, sites, programs. '
      'Nothing is picked yet, so all traffic will go direct, as without a VPN, until you pick something.',
  'rules.mode.ask.cancel': 'Cancel',
  'rules.mode.ask.ok': 'Switch',
  'rules.mode.all.title': 'Everything through VPN',
  'rules.mode.selected.title': 'Only selected',
  'rules.mode.all.text': 'Except for exceptions. Hides all your traffic; Russian sites can go direct.',
  'rules.mode.selected.text': 'Only the selected services go through the VPN, the rest goes direct. Banks and Russian sites work as without a VPN.',
  'rules.presets.title': 'Ready-made sets',
  'rules.presets.russia.title': 'Russian sites direct',
  'rules.presets.russia.desc':
      'Gosuslugi, banks, Yandex, VK and other Russian services open without a VPN — '
      'faster and without “from abroad” blocks. Google and YouTube always go through the VPN, as do sites blocked in Russia, even on .ru. '
      'The lists update themselves.',
  'rules.presets.abroad.title': 'Russian sites on foreign servers — through VPN',
  'rules.presets.abroad.desc':
      'A .ru site behind Cloudflare or on foreign hosting goes through the VPN: direct, such sites are often slow. '
      'If a service does not let you in from abroad, add it to “Sites and addresses without VPN”.',
  'rules.presets.ads.title': 'Ad blocking',
  'rules.presets.ads.on': 'on',
  'rules.presets.ads.desc':
      'Ad and tracking sites (the category-ads-all list) do not open. This cannot be turned off for now. '
      'If it breaks a site (a payment button, a video, a link from an email), add the site to “Sites and addresses without VPN” '
      'or “Always through VPN”: your lists take precedence over the blocking.',
  'rules.presets.ads.desc.selected':
      'Ad and tracking sites (the category-ads-all list) do not open. This cannot be turned off for now. '
      'If it breaks a site (a payment button, a video, a link from an email), add the site to “Sites and addresses through VPN”: '
      'your lists take precedence over the blocking.',
  'rules.geo.fold': 'Database source',
  'rules.block.title': 'Block',
  'rules.block.sub': 'do not open at all',
  'rules.block.desc': 'Sites in this list will not open, neither through the VPN nor direct: ads, trackers, distracting sites.',
  'rules.block.remove': 'Unblock',

  // Popular services (ui/pages/rule_lists.dart).
  'rules.list.toast.added': 'Added: {n}',
  'rules.list.taken': 'The site was taken from the link: {list}',
  'rules.list.more': 'Show {n} more ({all} hidden)',
  'rules.list.err.word': '“{v}” is not a website address. Enter an address, for example vk.com or gosuslugi.ru.',
  'rules.svc.title': 'Popular services',
  'rules.svc.sub': 'in one click',
  'rules.svc.addresses': '+ server addresses',
  'rules.svc.instagram_facebook': 'Instagram and Facebook',
  'rules.svc.toast.off': '{name} no longer goes through the VPN',
  'rules.svc.toast.on': '{name} now goes through the VPN',

  // The user's own rules (ui/pages/user_rules.dart).
  'rules.own.title': 'Your rules',
  'rules.own.sub': 'top to bottom',
  'rules.own.info':
      'Rules are checked in order: the first match decides. They take precedence over the ready-made sets, '
      'but your “without VPN”, “through VPN” and “Block” site lists take precedence over the rules. '
      'geoip rules apply to sites that no name rule matches.',
  'rules.own.desc':
      'A category of sites or addresses, a site or a subnet. For example: geosite:category-ads-all — block, '
      'geosite:youtube — through VPN, geoip:ru — direct.',
  'rules.own.empty': 'No rules of your own yet',
  'rules.own.err.action': 'Choose what to do: through VPN, direct or block.',
  'rules.own.toast.changed': 'Rule changed',
  'rules.own.toast.added': 'Rule added',
  'rules.own.up': 'Up',
  'rules.own.down': 'Down',
  'rules.own.delete': 'Delete rule',
  'rules.geo.err': 'The database failed to load: the category cannot be checked.',
  'rules.geo.idle': 'The database is not loaded yet.',
  'rules.geo.loading': 'The database is still loading…',
  'rules.geo.loading_pct': 'The database is still loading… {pct}%',
  'rules.geo.found': 'Found {where}.',
  'rules.geo.resolved': 'Will be used:',
  'rules.geo.ambiguous': 'Several categories fit, pick one:',
  'rules.geo.typo': 'Not in the database. Maybe',
  'rules.geo.missing': 'No such category {where}.',
  'rules.note.waiting': 'waiting for database',
  'rules.note.missing': 'not in database',
  'rules.note.maybe': 'Maybe:',
  'rules.note.ambiguous': 'ambiguous',
  'rules.note.choose': 'Pick one:',
  'rules.note.error': 'database failed to load',
  'rules.geo.retry': 'Retry',
  'rules.geo.load': 'Load',
  'rules.geo.categories': '{n} {n|category|categories}',
  'rules.geo.sub.loading': '{name} · loading…',
  'rules.geo.sub.error': '{name} · load error',
  'rules.geo.src.runetfreedom':
      'runetfreedom lists (russia-blocked-geosite): ru-blocked — sites blocked in Russia, category-ads-all — ads, '
      'and the v2fly categories. It is one geosite.dat file of tens of megabytes; the geoip categories come from SagerNet.',
  'rules.geo.src.custom':
      'An https link with {name} for .srs files, for example https://example.org/geosite-{name}.srs, '
      'or a link to geosite.dat / geoip.dat in the v2ray format. With an empty field, these categories come from SagerNet.',
  'rules.geo.src.sagernet': 'SagerNet categories (sing-geosite, sing-geoip): geosite:youtube, geosite:category-ads-all, geoip:ru and others.',
  'rules.geo.src.intro': 'Where the geosite: and geoip: categories for your rules come from.',
  'rules.geo.src.geosite_url': 'Site categories (geosite)',
  'rules.geo.src.geoip_url': 'Address categories (geoip)',
  'rules.geo.src.presets.title': 'Ready-made sets come from here too',
  'rules.geo.src.presets.desc':
      'The “Russian sites direct” and ad-blocking lists will be taken from this source. '
      'If the category you need is not there, the built-in copy is used.',
  'rules.geo.src.third_party': 'The lists are maintained by a third party: CoreShift only checks their format and size.',

  // The DNS leak check (ui/pages/leak_check.dart).
  'leak.title': 'DNS leak check',
  'leak.desc.ready': 'Find out whether your provider can see your DNS queries. The check goes through the tunnel, like your apps. It uses the bash.ws service; the country of the VPN server address (not yours) is also checked against several other services: ipwho.is, ipinfo.io and others',
  'leak.desc.not_ready': 'Connect in “All apps” mode to run the check',
  'leak.btn': 'Check DNS',
  'leak.failed': 'The check failed',
  'leak.advice.android':
      'What to do: remove the “Private DNS” set manually in Android settings, turn on “DNS leak protection” above, '
      'reconnect and check again.',
  'leak.advice.other':
      'What to do: turn on “DNS leak protection” above, reconnect and check again. '
      'If that does not help, check whether bash.ws goes direct under your rules.',
  'leak.own': 'your DNS',
  'leak.dns.apps': 'DNS used by apps (through VPN){provider}',
  'leak.ok.title': 'No leak',
  'leak.ok.own': 'DNS goes through the VPN to the DNS you chose{place}. Your provider cannot see these queries.',
  'leak.ok.fakeip': 'The tunnel itself gives apps the site addresses, and the VPN server resolves the names. Your provider cannot see your DNS queries.',
  'leak.ok.vpn': 'The apps\' DNS queries go through the VPN to servers on its side. Your provider cannot see them.',
  'leak.leak.title': 'DNS leak found',
  'leak.leak.text': 'Some DNS queries are handled by your provider\'s or network\'s DNS: it sees which sites you open.',
  'leak.bypass.title': 'The check went around the VPN',
  'leak.bypass.text':
      'bash.ws saw your real address, so the result is unreliable. The server seems to let this site go direct. '
      'Pick another server or reconnect and check again.',
  'leak.unknown.title': 'Result is inconclusive',
  'leak.unknown.no_exit': 'bash.ws did not say where the check came from. Try again.',
  'leak.unknown.no_home': 'Could not find out your address without the VPN, so it is unclear whether the check went through the VPN. Try again.',
  'leak.exit.seen': 'Sites see you from',
  'leak.exit.vpn': 'VPN server address as sites see it',
  'leak.home': 'Your address without VPN',
  'leak.dns.servers': 'DNS servers',
  'leak.tunnel_answers': 'The tunnel itself answers, no queries leave it',
  'leak.dns.vpn_side': 'DNS on the VPN server side',
  'leak.country_note':
      'The country comes from the check service\'s database and may differ between databases; '
      'DNS like AdGuard and Cloudflare have servers worldwide, the one closest to the VPN server answers',
  'leak.apps_failed': 'Could not check the apps\' queries through the tunnel.',
  'leak.vote': '{place} — {votes} of {total} databases',
  'leak.vote.tie': '{place} — {votes} of {total} databases (tie)',
  'leak.geo.more': 'Details by database',
  'leak.geo.no_answer': 'no answer',

  // The DNS fields of the settings (ui/pages/dns_check.dart, state/app_state/dns_check.dart).
  'dnscheck.hint':
      'A custom DNS with ad blocking (for example, AdGuard) is best set in the “through VPN” field: your provider cannot reach it there. '
      'In the “direct” field your provider or a whitelist may block it.',
  'dnscheck.not_yet': 'not checked yet',
  'dnscheck.running': 'checking…',
  'dnscheck.check': 'Check',
  'dnscheck.again': 'Check again',
  'dnscheck.name.direct': 'Direct DNS',
  'dnscheck.name.remote': 'DNS through VPN',
  'dnscheck.failed': 'could not check: {error}',
  'dnscheck.log.net': 'network',
};
