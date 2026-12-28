import 'dart:async';

import 'package:flutter/material.dart';

import '../../api/dns_address.dart';
import '../../l10n/engine_strings.dart';
import '../../l10n/strings.dart';
import '../../platform/desktop.dart' as desktop;
import '../../platform/platform.dart' as platform;
import '../../state/app_state.dart';
import '../../state/errors.dart';
import '../checkup.dart';
import '../disclaimer.dart';
import '../shell.dart';
import '../update_offer.dart';
import '../theme.dart';
import '../widgets.dart';
import 'dns_check.dart';
import 'leak_check.dart';
import 'proxy_mode.dart';
import 'routing_page.dart';
import 'user_rules.dart';

/// What the self-update is doing, in words.
String _appUpdateText(AppState state) {
  final u = state.appUpdate;
  String when(DateTime t) =>
      '${t.day.toString().padLeft(2, '0')}.${t.month.toString().padLeft(2, '0')} '
      '${t.hour.toString().padLeft(2, '0')}:${t.minute.toString().padLeft(2, '0')}';
  return switch (u.state) {
    'off' when platform.isAndroid => tr('settings.update.off.android'),
    // The Linux daemon never installs CoreShift: the package manager does;
    // a release build still announces new versions ('available').
    'off' when platform.isLinux => tr('settings.update.off.linux'),
    'available' => tr('settings.update.available', {'label': u.label}),
    'off' => tr('settings.update.off'),
    'checking' => tr('settings.update.checking'),
    'downloading' => tr('settings.update.downloading', {'label': u.label}),
    'ready' when u.waiting => tr('settings.update.ready.waiting', {'label': u.label}),
    'ready' when platform.isAndroid => tr('settings.update.ready.android', {'label': u.label}),
    'ready' => tr('settings.update.ready', {'label': u.label}),
    'installing' => tr('settings.update.installing', {'label': u.label}),
    'error' => humanError(u.error),
    _ when u.manual && u.checkedAt != null => tr('settings.update.latest.manual', {'when': when(u.checkedAt!)}),
    _ => u.checkedAt == null ? tr('settings.update.never') : tr('settings.update.latest', {'when': when(u.checkedAt!)}),
  };
}

/// Why a DNS address typed cannot be saved, and that the old one stays.
String? _dnsInvalid(String v, {bool allowEmpty = false}) {
  final err = dnsAddressError(v, allowEmpty: allowEmpty);
  return err == null ? null : '$err ${tr('settings.dns.kept')}';
}

class SettingsPage extends StatelessWidget {
  final AppState state;
  final ThemeMode themeMode;
  final ValueChanged<ThemeMode> onThemeMode;

  const SettingsPage({super.key, required this.state, required this.themeMode, required this.onThemeMode});

  Future<void> _reset(BuildContext context) async {
    final ok = await askChoice<bool>(
      context,
      title: tr('settings.reset.ask.title'),
      text: tr('settings.reset.ask.text'),
      choices: [(false, tr('settings.reset.ask.cancel')), (true, tr('settings.reset.ask.ok'))],
    );
    if (ok == true) await state.resetSettings();
  }

  Widget _switch(String path, {bool enabled = true}) {
    final keys = path.split('.');
    return Switch(
      value: state.setting(path, false),
      onChanged: enabled
          ? (v) => state.updateSettings((s) {
              Map m = s;
              for (final k in keys.take(keys.length - 1)) {
                m = m[k] as Map;
              }
              m[keys.last] = v;
            })
          : null,
    );
  }

  /// «Приложение»: autostart, notifications, theme, language.
  Widget _general(BuildContext context, ThemeMode mode, ValueChanged<ThemeMode> onMode) {
    return Panel(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          SettingRow(
            first: true,
            title: tr('settings.autostart.title'),
            description: platform.isAndroid
                ? tr('settings.autostart.desc.android')
                : tr(platform.isLinux ? 'settings.autostart.desc.linux' : 'settings.autostart.desc.windows'),
            trailing: _switch('auto_connect'),
          ),
          // The engine slows down with the screen off (engine/internal/service/power.go).
          if (platform.isAndroid && state.hasSetting('battery_saving'))
            SettingRow(title: tr('settings.battery.title'), description: tr('settings.battery.desc'), trailing: _switch('battery_saving')),
          if (desktop.canNotify)
            SettingRow(
              title: tr('settings.notifications.title'),
              description: tr('settings.notifications.desc'),
              trailing: Switch(value: state.systemNotifications, onChanged: (v) => state.setPref('notifications', v)),
            ),
          SettingRow(
            title: tr('settings.clipboard.title'),
            description: tr('settings.clipboard.desc'),
            trailing: Switch(value: state.clipboardImport, onChanged: (v) => state.setPref('clipboard_import', v)),
          ),
          SettingRow(
            title: tr('settings.theme.title'),
            trailing: Seg<ThemeMode>(
              value: mode,
              options: [
                (ThemeMode.dark, tr('settings.theme.dark')),
                (ThemeMode.light, tr('settings.theme.light')),
                (ThemeMode.system, tr('settings.theme.system')),
              ],
              onChanged: onMode,
            ),
          ),
          // A phone has the system's text size.
          if (platform.isLinux || platform.isWindows)
            SettingRow(
              title: tr('settings.scale.title'),
              description: tr('settings.scale.desc'),
              trailing: Seg<String>(
                value: state.uiScale,
                options: [('auto', tr('settings.scale.auto')), ('100', '100 %'), ('115', '115 %'), ('130', '130 %')],
                onChanged: (v) => state.setPref('ui_scale', v),
              ),
            ),
          if (englishReady)
            SettingRow(
              title: tr('settings.language'),
              trailing: Seg<String>(
                value: state.languagePref,
                options: [('system', tr('settings.language.system')), ('ru', tr('settings.language.ru')), ('en', tr('settings.language.en'))],
                onChanged: state.setLanguage,
              ),
            ),
        ],
      ),
    );
  }

  /// On Android with every app through the VPN the panel may have nothing
  /// to offer: then it is left out.
  /// «Прокси без VPN» on Android, with an engine that knows it.
  bool get _androidProxy => platform.isAndroid && state.hasSetting('proxy.user');

  bool get _rowsBefore =>
      !platform.isAndroid ||
      _androidProxy ||
      !state.setting('tun', true) ||
      state.hasSetting('ipv6') ||
      state.hasSetting('cores.fragment') ||
      state.hasSetting('cores.switch_server') ||
      state.hasSetting('kill_switch');

  bool get _hasNetwork => _rowsBefore || state.hasSetting('dns.block_dot') || state.hasSetting('dns.block_browser_doh');

  /// «Подключение»: TUN, proxy, IPv6, DPI, tests, DNS leak guard.
  Widget _network(BuildContext context) {
    final info = state.info;
    final androidProxy = _androidProxy;
    final tunOff = !state.setting('tun', true);
    final rowsBefore = _rowsBefore;
    return Panel(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          // Off, the VPN carries only what uses the proxy: said at the top,
          // as on the rules page.
          if (tunOff)
            Padding(
              padding: const EdgeInsets.only(bottom: 12),
              child: TunOffNotice(state: state),
            ),
          // On Android every app goes through the VPN: the switch shows
          // only to undo a proxy-only mode chosen somehow.
          if (androidProxy) ...[
            ProxyOnlyRow(state: state, first: true),
            if (tunOff) ProxyAccessCard(state: state),
          ] else if (!platform.isAndroid || tunOff)
            SettingRow(
              first: true,
              title: tr('settings.tun.title'),
              short: tr('settings.tun.short'),
              description: info.tunAvailable
                  ? tr('settings.tun.desc', {'port': info.proxyPort})
                  : engineText(info.tunUnavailableCode, null, info.tunUnavailable),
              trailing: Switch(
                value: state.setting('tun', false),
                onChanged: info.tunAvailable || state.setting('tun', false) ? (v) => setAllApps(context, state, v) : null,
              ),
              enabled: info.tunAvailable || state.setting('tun', false),
            ),
          if (!platform.isAndroid && state.hasSetting('proxy.system')) SystemProxyRow(state: state, enabled: tunOff),
          if (state.hasSetting('ipv6'))
            SettingRow(
              first: platform.isAndroid && !androidProxy && state.setting('tun', true),
              title: tr('settings.ipv6.title'),
              description: tr('settings.ipv6.desc'),
              trailing: _switch('ipv6'),
            ),
          if (state.hasSetting('cores.fragment'))
            SettingRow(
              first: platform.isAndroid && !androidProxy && state.setting('tun', true) && !state.hasSetting('ipv6'),
              title: tr('settings.dpi.title'),
              description: tr('settings.dpi.desc'),
              short: tr('settings.dpi.short'),
              trailing: _switch('cores.fragment'),
            ),
          if (state.hasSetting('cores.switch_server'))
            SettingRow(title: tr('settings.switch_server.title'), description: tr('settings.switch_server.desc'), trailing: _switch('cores.switch_server')),
          // Keeps the tunnel up, refusing traffic, when the connection fails
          // (engine/internal/service/killswitch.go); the TUN layer's own.
          if (state.hasSetting('kill_switch') && state.setting('tun', true))
            SettingRow(title: tr('settings.killswitch.title'), description: tr('settings.killswitch.desc'), trailing: _switch('kill_switch')),
          // If Android kills the app, only the system can still block: its own switch.
          if (platform.isAndroid && state.hasSetting('kill_switch') && state.setting('tun', true))
            SettingRow(
              title: tr('settings.killswitch.android.title'),
              description: tr('settings.killswitch.android'),
              trailing: Btn(label: tr('settings.killswitch.android.button'), small: true, onPressed: state.openVpnSettings),
            ),
          if (state.hasSetting('cores.latency_test'))
            SettingRow(
              first: !rowsBefore,
              title: tr('settings.latency.title'),
              description: tr('settings.latency.desc'),
              short: tr('settings.latency.short'),
              trailing: Seg<String>(
                value: state.setting('cores.latency_test', 'proxy'),
                // Both words fit a phone's width only without the hints; the text explains them.
                options: isCompact(context)
                    ? [('proxy', tr('settings.latency.proxy')), ('ping', tr('settings.latency.ping'))]
                    : [('proxy', tr('settings.latency.proxy.long')), ('ping', tr('settings.latency.ping.long'))],
                onChanged: (v) => state.updateSettings((s) => s['cores']['latency_test'] = v),
              ),
            ),
          // The speed test of the servers: how it measures, for how long,
          // and, for the quick way, how much a server may download.
          if (state.hasSetting('cores.speed_mode'))
            SettingRow(
              key: const ValueKey('speed-mode'),
              first: !rowsBefore && !state.hasSetting('cores.latency_test'),
              title: tr('settings.speed.mode.title'),
              description: tr('settings.speed.mode.desc.${state.speedMode}'),
              trailing: Seg<String>(
                value: state.speedMode,
                options: [for (final m in speedModes) (m, tr('settings.speed.mode.$m'))],
                onChanged: (v) => state.updateSettings((s) => s['cores']['speed_mode'] = v),
              ),
            ),
          if (state.hasSetting('cores.speed_seconds'))
            SettingRow(
              key: const ValueKey('speed-seconds'),
              title: tr('settings.speed.seconds.title'),
              description: tr(state.speedMode == 'quick' ? 'settings.speed.seconds.desc.quick' : 'settings.speed.seconds.desc'),
              trailing: Seg<int>(
                value: state.speedSeconds,
                options: [
                  for (final n in speedDurations) (n, tr('settings.speed.seconds', {'n': n})),
                ],
                onChanged: (v) => state.updateSettings((s) => s['cores']['speed_seconds'] = v),
              ),
            ),
          if (state.hasSetting('cores.speed_mb') && state.speedMode == 'quick')
            SettingRow(
              first: !rowsBefore && !state.hasSetting('cores.latency_test') && !state.hasSetting('cores.speed_mode'),
              title: tr('settings.speed.title'),
              description: tr('settings.speed.desc'),
              trailing: Seg<int>(
                value: state.setting<num>('cores.speed_mb', 10).toInt(),
                options: [
                  for (final n in const [5, 10, 25]) (n, tr('settings.speed.mb', {'n': n})),
                ],
                onChanged: (v) => state.updateSettings((s) => s['cores']['speed_mb'] = v),
              ),
            ),
          if (state.hasSetting('cores.speed_no_ask') && state.speedMode != 'quick')
            SettingRow(
              key: const ValueKey('speed-ask'),
              title: tr('settings.speed.ask.title'),
              description: tr('settings.speed.ask.desc'),
              trailing: Switch(value: !state.speedNoAsk, onChanged: (v) => state.updateSettings((s) => s['cores']['speed_no_ask'] = !v)),
            ),
          _LeakGuard(state: state, first: !rowsBefore && !state.hasSetting('cores.latency_test') && !state.hasSetting('cores.speed_mb')),
          // The test of what the switch guards against, beside it.
          LeakCheck(state: state),
          // Every check at once, the leak test among them.
          CheckupSettingRow(state: state),
        ],
      ),
    );
  }

  /// Subscription updates and the User-Agent.
  Widget _subscriptions(BuildContext context) {
    final info = state.info;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        SectionLabel(tr('settings.subs.label')),
        SettingRow(first: true, title: tr('settings.subs.auto.title'), description: tr('settings.subs.auto.desc'), trailing: _switch('updates.auto')),
        SettingRow(
          title: tr('settings.ua.title'),
          description: tr('settings.ua.desc'),
          trailing: SavingField(
            value: state.setting('updates.user_agent', ''),
            width: 170,
            mono: true,
            hint: info.version.isEmpty || info.version == 'dev' ? 'CoreShift' : 'CoreShift/${info.version}',
            onSave: (v) => state.updateSettings((s) => s['updates']['user_agent'] = v.trim()),
          ),
        ),
      ],
    );
  }

  /// DNS servers, Fake-IP and each leak guard on its own.
  Widget _dns(BuildContext context, {bool scrollTo = false, bool guards = false}) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        // «Настройки DNS» on the home page brings the user here.
        ScrollIntoViewOnce(request: scrollTo, child: const SectionLabel('DNS')),
        const DnsHint(),
        SettingRow(
          first: true,
          title: tr('settings.dns.remote.title'),
          description: tr('settings.dns.remote.desc'),
          descriptionWidget: DnsCheckLine(state: state, which: 'remote'),
          trailing: SavingField(
            value: state.setting('dns.remote', ''),
            width: 300,
            mono: true,
            explain: true,
            validate: (v) => _dnsInvalid(v),
            onSave: (v) async {
              final err = await state.updateSettings((s) => s['dns']['remote'] = v.trim());
              if (err == null) unawaited(state.checkDns('remote'));
              return err == null ? null : '$err ${tr('settings.dns.kept')}';
            },
          ),
        ),
        SettingRow(
          title: tr('settings.dns.direct.title'),
          description: tr('settings.dns.direct.desc'),
          descriptionWidget: DnsCheckLine(state: state, which: 'direct'),
          trailing: SavingField(
            value: state.setting('dns.direct', ''),
            width: 300,
            mono: true,
            explain: true,
            validate: (v) => _dnsInvalid(v, allowEmpty: true),
            hint: tr('settings.dns.direct.hint'),
            onSave: (v) async {
              final err = await state.updateSettings((s) => s['dns']['direct'] = v.trim());
              if (err == null) unawaited(state.checkDns('direct'));
              return err == null ? null : '$err ${tr('settings.dns.kept')}';
            },
          ),
        ),
        SettingRow(title: tr('settings.fakeip.title'), description: tr('settings.fakeip.desc'), trailing: _switch('dns.fake_ip')),
        // Each guard of «Защита от утечек DNS» on its own, for when one of
        // them gets in the way.
        if (_LeakGuard.parts.any((g) => state.hasSetting(g.$1))) ...[
          const SizedBox(height: 14),
          ScrollIntoViewOnce(request: guards, child: SectionLabel(tr('settings.guard.parts'))),
          for (final (i, (path, title, description)) in _LeakGuard.parts.where((g) => state.hasSetting(g.$1)).indexed)
            SettingRow(first: i == 0, title: title, description: description, trailing: _switch(path)),
        ],
      ],
    );
  }

  /// Settings few people touch, folded away under «Дополнительно» on a computer.
  Widget _expert(BuildContext context, {bool scrollTo = false, bool guards = false}) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      _subscriptions(context),
      const SizedBox(height: 14),
      _dns(context, scrollTo: scrollTo, guards: guards),
    ],
  );

  /// Version, updates, disclaimer.
  Widget _about(BuildContext context) {
    final p = context.pal;
    final info = state.info;
    return Panel(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          SettingRow(
            first: true,
            title: tr('settings.version.title'),
            description: state.version.commit.isEmpty ? null : tr('settings.version.commit', {'commit': state.version.commit}),
            trailing: SelectableText(
              state.version.known ? state.version.label : info.buildVersion.label,
              style: TextStyle(color: p.muted, fontFamily: monoFont),
            ),
          ),
          // On Android the engine is inside the app: one version.
          if (!platform.isAndroid && state.versionMismatch)
            SettingRow(
              title: tr('settings.service_version.title'),
              description: state.versionMismatchAdvice,
              trailing: SelectableText(
                state.serviceVersionLabel,
                style: TextStyle(color: p.warnInk, fontFamily: monoFont),
              ),
            ),
          SettingRow(
            title: tr('settings.updates.title'),
            description: _appUpdateText(state),
            trailing: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                if (state.appUpdate.state == 'ready') ...[
                  Btn(
                    label: tr(platform.isAndroid ? 'settings.updates.install.android' : 'settings.updates.install'),
                    icon: Icons.system_update_alt,
                    kind: BtnKind.primary,
                    small: true,
                    tooltip: state.status.active && !platform.isAndroid ? tr('settings.updates.install.tip') : null,
                    onPressed: state.online ? state.installAppUpdate : null,
                  ),
                  const SizedBox(width: 8),
                ],
                // Linux: a new version is downloaded from its page by hand.
                if (state.appUpdate.state == 'available') ...[
                  Btn(label: tr('settings.updates.download'), icon: Icons.open_in_new, kind: BtnKind.primary, small: true, onPressed: state.openUpdatePage),
                  const SizedBox(width: 8),
                ],
                // A development build on Linux checks nothing.
                if (!(platform.isLinux && state.appUpdate.off))
                  Btn(
                    label: tr('settings.updates.check'),
                    small: true,
                    loading: state.appUpdate.busy,
                    onPressed: state.online && !state.appUpdate.off ? state.checkAppUpdate : null,
                  ),
              ],
            ),
          ),
          if (state.hasSetting('app_update.auto') && !platform.isAndroid && !platform.isLinux)
            SettingRow(title: tr('settings.updates.auto.title'), description: tr('settings.updates.auto.desc'), trailing: _switch('app_update.auto')),
          // Everything turned that stopped the internet: back as installed.
          SettingRow(
            key: const ValueKey('settings-reset'),
            title: tr('settings.reset.title'),
            description: tr('settings.reset.desc'),
            trailing: Btn(label: tr('settings.reset.btn'), small: true, onPressed: state.online ? () => _reset(context) : null),
          ),
          SettingRow(
            title: tr('settings.disclaimer.title'),
            description: tr('settings.disclaimer.desc'),
            trailing: Btn(label: tr('settings.disclaimer.read'), small: true, onPressed: () => showDisclaimer(context)),
          ),
        ],
      ),
    );
  }

  /// The cores in use, in the order of switching.
  List<String> get _priority =>
      state.setting('cores.mode', 'auto') == 'manual' ? [state.setting('cores.manual', '')] : state.setting<List>('cores.priority', const []).cast<String>();

  /// The cores: what is used, in what order, and whether a newer version
  /// waits. The whole list is a page of its own, opened from here only.
  Widget _coresRow(BuildContext context) {
    final p = context.pal;
    final prio = _priority;
    return Panel(
      onTap: () => Nav.to(context, PageId.cores),
      child: Row(
        children: [
          Text(tr('settings.cores.title'), style: display(16)),
          const SizedBox(width: 16),
          Expanded(
            child: Wrap(
              spacing: 6,
              runSpacing: 6,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
                for (final (i, k) in prio.indexed) ...[
                  if (i > 0) Icon(Icons.chevron_right, size: 16, color: p.dim),
                  CoreLogo(k, size: 22),
                  Text(coreStyle(k).name, style: const TextStyle(fontWeight: FontWeight.w500)),
                ],
              ],
            ),
          ),
          const SizedBox(width: 10),
          Icon(Icons.chevron_right, color: p.dim),
        ],
      ),
    );
  }

  /// «Готовые наборы» and «Источник баз», which a phone keeps here and not
  /// on the rules page.
  List<Widget> _rulesExtras() => [
    if (state.setting('routing.mode', 'all') == 'selected' || state.hasSetting('routing.russia_direct')) RulePresets(state: state),
    if (state.hasSetting('routing.geo'))
      Fold(
        title: tr('rules.geo.fold'),
        sub: geoFoldSub(state),
        child: GeoSourcePanel(state: state),
      ),
  ];

  Widget _label(BuildContext context, String text) => Padding(
    padding: const EdgeInsets.fromLTRB(4, 0, 0, 8),
    child: Text(
      text.toUpperCase(),
      style: TextStyle(fontSize: 11, letterSpacing: .8, fontWeight: FontWeight.w600, color: context.pal.muted),
    ),
  );

  @override
  Widget build(BuildContext context) {
    // The home page sent the user to the DNS fields: the fold opens on them.
    final openDns = state.takeDnsSettingsRequest();
    // «Настроить по отдельности» under the leak guard: the guards one by one.
    final openGuards = state.takeGuardSettingsRequest();
    if (isCompact(context)) return _phone(context, openDns, openGuards);

    Widget gap(Widget w) => Padding(padding: const EdgeInsets.only(bottom: 16), child: w);
    // One column of sections, the most used first: a settings page is
    // read from the top, not scanned across.
    return PageFrame(
      children: [
        // At the other pages' left edge, not centred: on a wide monitor
        // the title jumped 200 px between the tabs.
        Align(
          alignment: Alignment.topLeft,
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 780),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                PageHeader(tr('settings.title')),
                _label(context, tr('settings.app.title')),
                gap(_general(context, themeMode, onThemeMode)),
                if (_hasNetwork) ...[_label(context, tr('settings.network.title')), gap(_network(context))],
                gap(_coresRow(context)),
                _label(context, tr('settings.about.title')),
                gap(_about(context)),
                Fold(
                  title: tr('settings.more.title'),
                  sub: tr('settings.more.sub'),
                  initiallyOpen: openDns || openGuards,
                  child: _expert(context, scrollTo: openDns, guards: openGuards),
                ),
              ],
            ),
          ),
        ),
      ],
    );
  }

  /// A phone: the sections as rows, each opening a page of its own.
  Widget _phone(BuildContext context, bool openDns, bool openGuards) {
    void open(String title, Widget Function(BuildContext, ThemeMode, ValueChanged<ThemeMode>) body) {
      Navigator.of(context).push(
        MaterialPageRoute<void>(
          builder: (_) => _SettingsSubPage(title: title, state: state, themeMode: themeMode, onThemeMode: onThemeMode, body: body),
        ),
      );
    }

    void openDnsPage({bool guards = false}) => open(
      'DNS',
      (c, _, _) => Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [_dns(c, guards: guards)],
      ),
    );
    // «Настройки DNS» on the home page: straight to the DNS page; the leak
    // guard's parts are on it too.
    if (openDns || openGuards) WidgetsBinding.instance.addPostFrameCallback((_) => openDnsPage(guards: openGuards));

    final u = state.appUpdate;
    final names = _priority.map((k) => coreStyle(k).name).join(' · ');
    final version = state.version.known ? state.version.label : state.info.buildVersion.label;
    return PageFrame(
      children: [
        PageHeader(tr('settings.title')),
        if (u.state == 'available' || u.state == 'ready') ...[
          _UpdatePill(text: tr('settings.pill.update', {'label': u.label}), onTap: () => showUpdateOffer(context, state)),
          const SizedBox(height: 12),
        ],
        _SectionRow(
          icon: Icons.tune,
          tint: accent,
          title: tr('settings.app.title'),
          summary: tr('settings.sum.app'),
          onTap: () => open(
            tr('settings.app.title'),
            (c, mode, onMode) =>
                Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [_general(c, mode, onMode), const SizedBox(height: 18), _subscriptions(c)]),
          ),
        ),
        _SectionRow(
          icon: Icons.settings_ethernet,
          tint: okColor,
          title: tr('settings.network.title'),
          summary: tr('settings.sum.network'),
          onTap: () => open(
            tr('settings.network.title'),
            (c, _, _) => Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                if (_hasNetwork) _network(c),
                for (final w in _rulesExtras()) ...[const SizedBox(height: 18), w],
              ],
            ),
          ),
        ),
        _SectionRow(icon: Icons.dns_outlined, tint: okColor, title: 'DNS', summary: tr('settings.sum.dns'), onTap: openDnsPage),
        _SectionRow(
          icon: Icons.memory,
          tint: protocolColor('vless'),
          title: tr('settings.cores.title'),
          summary: names.isEmpty ? tr('settings.cores.chain') : names,
          onTap: () => Nav.to(context, PageId.cores),
        ),
        _SectionRow(
          icon: Icons.info_outline,
          tint: context.pal.muted,
          title: tr('settings.about.title'),
          summary: tr('settings.sum.about', {'v': version}),
          onTap: () => open(tr('settings.about.title'), (c, _, _) => _about(c)),
        ),
      ],
    );
  }
}

/// The full-width amber button above the sections: a new version waits.
class _UpdatePill extends StatelessWidget {
  final String text;
  final VoidCallback onTap;
  const _UpdatePill({required this.text, required this.onTap});

  @override
  Widget build(BuildContext context) {
    return Material(
      color: accent,
      borderRadius: BorderRadius.circular(14),
      child: InkWell(
        borderRadius: BorderRadius.circular(14),
        onTap: onTap,
        child: Container(
          height: 48,
          alignment: Alignment.center,
          padding: const EdgeInsets.symmetric(horizontal: 14),
          child: Text(
            text,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: const TextStyle(fontSize: 15, fontWeight: FontWeight.w700, color: onAccent),
          ),
        ),
      ),
    );
  }
}

/// One section on a phone: a coloured badge, the name, what is inside.
class _SectionRow extends StatelessWidget {
  final IconData icon;
  final Color tint;
  final String title;
  final String summary;
  final VoidCallback onTap;
  const _SectionRow({required this.icon, required this.tint, required this.title, required this.summary, required this.onTap});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    return Padding(
      padding: const EdgeInsets.only(bottom: 10),
      child: Material(
        color: p.surface,
        borderRadius: BorderRadius.circular(16),
        child: InkWell(
          borderRadius: BorderRadius.circular(16),
          onTap: onTap,
          child: Container(
            constraints: const BoxConstraints(minHeight: 68),
            padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
            decoration: BoxDecoration(
              borderRadius: BorderRadius.circular(16),
              border: Border.all(color: p.border),
            ),
            child: Row(
              children: [
                Container(
                  width: 40,
                  height: 40,
                  decoration: BoxDecoration(color: tint.withValues(alpha: .16), borderRadius: BorderRadius.circular(11)),
                  child: Icon(icon, size: 21, color: tint),
                ),
                const SizedBox(width: 14),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(title, style: const TextStyle(fontSize: 15, fontWeight: FontWeight.w700)),
                      const SizedBox(height: 2),
                      Text(
                        summary,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(fontSize: 12, color: p.muted),
                      ),
                    ],
                  ),
                ),
                Icon(Icons.chevron_right, color: p.dim),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

/// A section of the settings on a phone, as a page of its own. It listens
/// to the state itself: the route sits above the shell, which does not
/// rebuild it.
class _SettingsSubPage extends StatefulWidget {
  final String title;
  final AppState state;
  final ThemeMode themeMode;
  final ValueChanged<ThemeMode> onThemeMode;
  final Widget Function(BuildContext, ThemeMode, ValueChanged<ThemeMode>) body;
  const _SettingsSubPage({required this.title, required this.state, required this.themeMode, required this.onThemeMode, required this.body});

  @override
  State<_SettingsSubPage> createState() => _SettingsSubPageState();
}

class _SettingsSubPageState extends State<_SettingsSubPage> {
  late ThemeMode _mode = widget.themeMode;

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    // A window widened past the phone's layout: back to the page, which
    // shows every section itself there.
    if (!isCompact(context)) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (context.mounted) Navigator.of(context).maybePop();
      });
    }
    return Scaffold(
      backgroundColor: p.bg,
      body: SafeArea(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(4, 8, 16, 0),
              child: Row(
                children: [
                  IconButton(
                    icon: const Icon(Icons.arrow_back),
                    tooltip: MaterialLocalizations.of(context).backButtonTooltip,
                    onPressed: () => Navigator.pop(context),
                  ),
                  Expanded(
                    child: Text(widget.title, style: display(22), overflow: TextOverflow.ellipsis),
                  ),
                ],
              ),
            ),
            Expanded(
              child: ListenableBuilder(
                listenable: widget.state,
                builder: (context, _) => PageFrame(
                  children: [
                    widget.body(context, _mode, (m) {
                      setState(() => _mode = m);
                      widget.onThemeMode(m);
                    }),
                  ],
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

/// One switch for the guards against DNS going round the tunnel: browsers'
/// own DNS, DNS-over-TLS and, on Windows, the other adapters' DNS. On sets
/// every guard, so none is weakened by the single control.
class _LeakGuard extends StatelessWidget {
  final AppState state;
  final bool first;
  const _LeakGuard({required this.state, this.first = false});

  /// The guards one by one, as «Дополнительно» lists them.
  static List<(String, String, String)> get parts => [
    ('dns.block_browser_doh', tr('settings.guard.doh.title'), tr('settings.guard.doh.desc')),
    ('dns.block_dot', tr('settings.guard.dot.title'), tr(platform.isAndroid ? 'settings.guard.dot.desc.android' : 'settings.guard.dot.desc')),
    // dns.strict is a Windows setting; the Linux daemon ignores it.
    if (platform.isWindows) ('dns.strict', tr('settings.guard.strict.title'), tr('settings.guard.strict.desc')),
  ];

  List<String> get _guards => [for (final (path, _, _) in parts) path].where(state.hasSetting).toList();

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final guards = _guards;
    if (guards.isEmpty) return const SizedBox();
    final on = guards.where((g) => state.setting(g, false)).length;
    final partly = on > 0 && on < guards.length;
    return SettingRow(
      first: first,
      title: tr('settings.guard.title'),
      description: platform.isAndroid
          ? tr('settings.guard.desc.android')
          : platform.isWindows
          ? tr('settings.guard.desc.windows')
          : tr('settings.guard.desc'),
      descriptionWidget: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (partly)
            Text(tr('settings.guard.partly', {'on': on, 'total': guards.length}), style: TextStyle(fontSize: 12, color: p.warnInk))
          // Off, as on a fresh install: why, and when it is worth turning on.
          else if (on == 0)
            Text(tr('settings.guard.why'), style: TextStyle(fontSize: 12, color: p.muted)),
          // The guards one by one are folded away under «Дополнительно».
          InkWell(
            key: const ValueKey('guard-parts-link'),
            onTap: state.showGuardSettings,
            child: Padding(
              padding: const EdgeInsets.symmetric(vertical: 3),
              child: Text(
                tr('settings.guard.parts.link'),
                style: TextStyle(fontSize: 12, color: p.accentInk, fontWeight: FontWeight.w600),
              ),
            ),
          ),
        ],
      ),
      trailing: Switch(
        value: on == guards.length,
        onChanged: (v) => state.updateSettings((x) {
          for (final path in guards) {
            final keys = path.split('.');
            (x[keys.first] as Map)[keys.last] = v;
          }
        }),
      ),
    );
  }
}
