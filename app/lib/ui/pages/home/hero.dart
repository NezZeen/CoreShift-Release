part of '../home_page.dart';

/// The state in words and the colour of its lamp. Without the service the
/// state is not known and nothing can be done from here; connected while
/// nothing gets through ([AppState.serverUnresponsive]) is not the green
/// «Подключено» that says all is well.
(String, Color) _stateTitle(BuildContext context, AppState state) {
  final st = state.shownStatus;
  if (!state.online) return (tr('home.state.no_service'), context.pal.warnInk);
  return switch (st.state) {
    ConnState.connected when state.serverUnresponsive => (tr('home.state.no_traffic'), context.pal.warnInk),
    ConnState.connected => (tr('home.state.connected'), context.pal.okInk),
    ConnState.connecting => (tr('home.state.connecting'), context.pal.accentInk),
    ConnState.disconnecting => (tr('home.state.disconnecting'), context.pal.muted),
    // Up a moment ago: the VPN is off now, not one that did not come up.
    ConnState.failed when state.droppedAfterUp => (tr('home.state.dropped'), context.pal.errInk),
    ConnState.failed => (tr('home.state.failed'), context.pal.errInk),
    ConnState.blocked => (tr('home.state.blocked'), context.pal.errInk),
    ConnState.noNetwork => (tr(st.waiting ? 'home.state.waiting' : 'home.state.no_network'), context.pal.warnInk),
    ConnState.idle => (tr('home.state.idle'), context.pal.text),
  };
}

/// What the big button does now, for a screen reader and its tooltip.
String _buttonLabel(Status st) => switch (st.state) {
  ConnState.connecting => tr('home.connect_cancel'),
  ConnState.noNetwork when st.waiting => tr('home.connect_cancel'),
  _ when st.active => tr('home.disconnect'),
  _ => tr('home.connect'),
};

/// The button, the state in big letters, and what to do about it: the
/// part of the page that connects.
class _Hero extends StatelessWidget {
  final AppState state;
  final double size;

  /// The phone: the state goes into a chip above the button instead of big
  /// letters under it.
  final bool compact;
  const _Hero({required this.state, this.size = 184, this.compact = false});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    // «Подключение…» from the press on; what the button does goes by the
    // service's own status.
    final st = state.shownStatus;
    final sel = state.selection;
    final (title, color) = _stateTitle(context, state);
    final canConnect = state.online && (state.status.active || (sel.available && !state.busy));
    final muted = TextStyle(color: p.muted, fontSize: 13.5);
    // A mouse clicks; a finger taps.
    final touch = touchScreen;
    final target = cleanNodeName(st.node.isEmpty ? sel.name : st.node);
    final Widget line = switch (st.state) {
      // Without the service the button does nothing: no "press to connect".
      _ when !state.online => Text(tr('home.hero.no_service'), textAlign: TextAlign.center, style: muted),
      ConnState.connected when st.since != null => ConnectedTime(
        since: st.since!,
        tun: st.tun,
        systemProxy: !platform.isAndroid && state.setting('proxy.system', false) == true,
        short: isCompact(context),
        ticks: state.traffic,
      ),
      // Cut to three lines; a tap shows it whole.
      ConnState.failed => ErrorText(text: humanCodedError(st.errorCode, st.errorArgs, st.error), raw: st.error, textAlign: TextAlign.center, style: muted),
      ConnState.idle when sel.isEmpty => Text(tr('home.hero.pick_first'), style: muted),
      ConnState.idle when !sel.available => Text(
        tr('home.hero.gone', {'name': sel.name}),
        textAlign: TextAlign.center,
        style: TextStyle(color: p.warnInk, fontSize: 13.5),
      ),
      ConnState.idle => Text(tr(touch ? 'home.hero.tap' : 'home.hero.click'), style: muted),
      ConnState.blocked => Text(tr('home.hero.blocked'), textAlign: TextAlign.center, style: muted),
      // Where it is going, and that the button stops it.
      ConnState.connecting => Text(
        target.isEmpty
            ? tr(touch ? 'home.hero.cancel_tap' : 'home.hero.cancel_click')
            : tr(touch ? 'home.hero.connecting_tap' : 'home.hero.connecting_click', {'name': target}),
        textAlign: TextAlign.center,
        maxLines: 2,
        overflow: TextOverflow.ellipsis,
        style: muted,
      ),
      // The banner under it says what there is to say.
      _ => const SizedBox(),
    };
    if (compact) {
      return Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Center(
            child: _StateChip(title: title, color: color, lit: st.state == ConnState.connected),
          ),
          const SizedBox(height: 26),
          Center(
            child: ConnectButton(
              state: st.state,
              enabled: canConnect,
              onTap: state.toggleConnect,
              size: size,
              trouble: state.serverUnresponsive,
              label: _buttonLabel(st),
              shortcut: !touch,
            ),
          ),
          const SizedBox(height: 18),
          ConstrainedBox(
            constraints: const BoxConstraints(minHeight: 20),
            child: Center(child: line),
          ),
        ],
      );
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Center(
          child: ConnectButton(
            state: st.state,
            enabled: canConnect,
            onTap: state.toggleConnect,
            size: size,
            trouble: state.serverUnresponsive,
            label: _buttonLabel(st),
            shortcut: !touch,
          ),
        ),
        const SizedBox(height: 14),
        Text(
          title,
          textAlign: TextAlign.center,
          style: display(isCompact(context) ? 30 : 34, color: color, spacing: -.4),
        ),
        const SizedBox(height: 6),
        ConstrainedBox(
          constraints: const BoxConstraints(minHeight: 20),
          child: Center(child: line),
        ),
      ],
    );
  }
}

/// The phone's state above the button: a lamp and the word, in a pill tinted
/// with the state's colour.
class _StateChip extends StatelessWidget {
  final String title;
  final Color color;
  final bool lit;
  const _StateChip({required this.title, required this.color, required this.lit});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 18, vertical: 8),
      decoration: BoxDecoration(
        color: lit ? Color.alphaBlend(okColor.withValues(alpha: .12), p.surface) : p.surface,
        borderRadius: BorderRadius.circular(99),
        border: Border.all(color: lit ? okColor.withValues(alpha: .5) : p.border),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Container(
            width: 8,
            height: 8,
            decoration: BoxDecoration(
              shape: BoxShape.circle,
              color: lit ? color : Colors.transparent,
              border: Border.all(color: color, width: 1.5),
            ),
          ),
          const SizedBox(width: 8),
          // A long state («Подключено, но нет связи») or large type takes a
          // second line rather than running past the chip.
          Flexible(
            child: Text(
              title,
              textAlign: TextAlign.center,
              style: TextStyle(color: color, fontSize: 14, fontWeight: FontWeight.w600),
            ),
          ),
        ],
      ),
    );
  }
}

/// The phone's chosen server: one card under the button; a tap opens the
/// quick pick, as the server's station does on the desktop.
class _ServerChip extends StatelessWidget {
  final AppState state;
  const _ServerChip({required this.state});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final sel = state.selection;
    final n = sel.node;
    final sub = state.subscriptionById(sel.subscription);
    final l = n == null ? null : state.latencyOf(sel.subscription, n.fingerprint);
    final detail = <InlineSpan>[
      if (n != null) TextSpan(text: protocolLabel(n.protocol)),
      if (l != null && l.ok) ...[
        const TextSpan(text: ' · '),
        TextSpan(
          text: tr('home.ms', {'ms': l.ms}),
          style: TextStyle(fontFamily: monoFont, fontFamilyFallback: monoFallback, color: p.ink(l.ms < 200 ? okColor : (l.ms < 500 ? warnColor : errColor))),
        ),
      ],
      if (sub != null) TextSpan(text: ' · ${sub.displayName}'),
    ];
    return Material(
      color: p.surface2,
      borderRadius: BorderRadius.circular(16),
      clipBehavior: Clip.antiAlias,
      child: InkWell(
        onTap: () => showQuickPick(context, state, onAll: () => Nav.to(context, PageId.servers)),
        child: Padding(
          padding: const EdgeInsets.fromLTRB(14, 12, 10, 12),
          child: Row(
            children: [
              if (n != null) ...[CountryBadge(countryOf(n.name, n.server), width: 40), const SizedBox(width: 14)],
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      n == null ? (sel.isEmpty ? tr('home.server.choose') : sel.name) : cleanNodeName(n.name),
                      style: display(17, weight: FontWeight.w700, color: n == null ? p.muted : null),
                      overflow: TextOverflow.ellipsis,
                    ),
                    if (detail.isNotEmpty) ...[
                      const SizedBox(height: 3),
                      Text.rich(
                        TextSpan(children: detail),
                        style: TextStyle(fontSize: 13, color: p.muted),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                      ),
                    ],
                  ],
                ),
              ),
              Tooltip(
                message: tr('home.server.change'),
                child: Icon(Icons.chevron_right, size: 22, color: p.muted),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// The way the traffic takes, as stations on a line: this device and its
/// rules, the server, and the address sites see at the end. Lit green
/// while connected.
class _Route extends StatelessWidget {
  final AppState state;
  const _Route({required this.state});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final on = state.status.state == ConnState.connected;
    final stations = <(Color, Widget)>[
      (p.text, _DeviceStation(state: state)),
      (on ? okColor : accent, _ServerStation(state: state)),
      if (!state.ipUnsupported) (on ? okColor : p.dim, _IpCard(state: state)),
    ];
    return Panel(
      padding: const EdgeInsets.symmetric(vertical: 6),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          for (final (i, (dot, child)) in stations.indexed)
            CustomPaint(
              painter: _RoutePainter(
                first: i == 0,
                last: i == stations.length - 1,
                dot: dot,
                line: on ? okColor.withValues(alpha: .7) : p.border2,
                lit: on && i > 0,
                hollow: p.surface,
              ),
              child: Padding(padding: const EdgeInsets.only(left: 42), child: child),
            ),
        ],
      ),
    );
  }
}

class _RoutePainter extends CustomPainter {
  final bool first, last, lit;
  final Color dot, line, hollow;
  _RoutePainter({required this.first, required this.last, required this.dot, required this.line, required this.lit, required this.hollow});

  static const x = 22.0, y = 30.0;

  @override
  void paint(Canvas canvas, Size size) {
    final track = Paint()
      ..color = line
      ..strokeWidth = 2;
    canvas.drawLine(Offset(x, first ? y : 0), Offset(x, last ? y : size.height), track);
    if (lit) canvas.drawCircle(const Offset(x, y), 10, Paint()..color = dot.withValues(alpha: .2));
    canvas.drawCircle(const Offset(x, y), 6, Paint()..color = hollow);
    canvas.drawCircle(
      const Offset(x, y),
      6,
      Paint()
        ..color = dot
        ..style = lit || first ? PaintingStyle.fill : PaintingStyle.stroke
        ..strokeWidth = 2.5,
    );
  }

  @override
  bool shouldRepaint(_RoutePainter old) =>
      old.first != first || old.last != last || old.lit != lit || old.dot != dot || old.line != line || old.hollow != hollow;
}

/// A station's row: a caption, what is there, and the way to change it.
class _Station extends StatelessWidget {
  final String caption;
  final Widget child;
  final Widget? trailing;
  final VoidCallback? onTap;
  const _Station({required this.caption, required this.child, this.trailing, this.onTap});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final body = Padding(
      padding: const EdgeInsets.fromLTRB(4, 12, 12, 12),
      child: Row(
        children: [
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  caption,
                  style: TextStyle(fontSize: 11.5, color: p.dim, fontWeight: FontWeight.w500),
                ),
                const SizedBox(height: 3),
                child,
              ],
            ),
          ),
          ?trailing,
        ],
      ),
    );
    if (onTap == null) return body;
    return InkWell(borderRadius: BorderRadius.circular(10), onTap: onTap, hoverColor: p.surface2, child: body);
  }
}

/// This device: everything or only proxied programs, and the rules.
class _DeviceStation extends StatelessWidget {
  final AppState state;
  const _DeviceStation({required this.state});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final tun = state.setting('tun', true);
    final systemProxy = !platform.isAndroid && state.setting('proxy.system', false) == true;
    final selected = state.setting('routing.mode', 'all') == 'selected';
    final russia = state.setting('routing.russia_direct', false);
    final rules = !tun
        ? (systemProxy ? tr('home.device.rules.system_proxy') : tr('home.device.rules.proxy'))
        : selected && state.selectedNothing
        ? tr('home.device.rules.nothing')
        : selected
        ? tr('home.device.rules.selected')
        : russia
        ? tr('home.device.rules.russia')
        : tr('home.device.rules.all');
    return _Station(
      caption: tr('home.device.caption'),
      onTap: () => Nav.to(context, PageId.routing),
      trailing: Icon(Icons.chevron_right, size: 20, color: p.dim),
      child: Text.rich(
        TextSpan(
          children: [
            TextSpan(
              text: tun ? tr('home.device.all_apps') : (systemProxy ? tr('home.device.system_proxy') : tr('home.device.proxy_only')),
              style: const TextStyle(fontWeight: FontWeight.w600, fontSize: 14),
            ),
            TextSpan(
              text: ' · $rules',
              style: TextStyle(color: state.selectedNothing ? p.warnInk : p.muted, fontSize: 12.5),
            ),
          ],
        ),
        maxLines: 2,
        overflow: TextOverflow.ellipsis,
      ),
    );
  }
}

/// The chosen server; a tap opens the quick pick.
class _ServerStation extends StatelessWidget {
  final AppState state;
  const _ServerStation({required this.state});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final sel = state.selection;
    final n = sel.node;
    final sub = state.subscriptionById(sel.subscription);
    final l = n == null ? null : state.latencyOf(sel.subscription, n.fingerprint);
    return _Station(
      caption: tr('home.server.caption'),
      onTap: () => showQuickPick(context, state, onAll: () => Nav.to(context, PageId.servers)),
      trailing: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (l != null && l.ok) ...[
            Text(tr('home.ms', {'ms': l.ms}), style: figures(14, color: p.ink(latencyColor(l.ms, l.method)))),
            const SizedBox(width: 8),
          ],
          Tooltip(
            message: tr('home.server.change'),
            child: Icon(Icons.unfold_more, size: 20, color: p.dim),
          ),
        ],
      ),
      child: n == null
          ? Text(
              sel.isEmpty ? tr('home.server.choose') : sel.name,
              style: TextStyle(fontWeight: FontWeight.w600, color: p.muted),
            )
          : Row(
              children: [
                CountryBadge(countryOf(n.name, n.server), width: 30),
                const SizedBox(width: 10),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      // A long name says what sets the server apart at its
                      // end («только для YouTube», «резерв»): two lines, and
                      // the whole of it on a hover or a long press.
                      Tooltip(
                        message: cleanNodeName(n.name),
                        child: Text(cleanNodeName(n.name), style: display(17), maxLines: 2, overflow: TextOverflow.ellipsis),
                      ),
                      const SizedBox(height: 3),
                      Row(
                        children: [
                          Flexible(child: ProtoBadge(n.protocol)),
                          if (sub != null) ...[
                            const SizedBox(width: 6),
                            Flexible(
                              child: Text(
                                sub.displayName,
                                style: TextStyle(color: p.muted, fontSize: 12),
                                overflow: TextOverflow.ellipsis,
                              ),
                            ),
                          ],
                        ],
                      ),
                    ],
                  ),
                ),
              ],
            ),
    );
  }
}

/// The connection is up but traffic does not get through: the server is
/// down, blocked or the network is bad. Says which, as the engine found
/// looking past the tunnel, with the server's name, instead of "Подключено"
/// alone, and offers what can help from here: another server, unless the
/// network is at fault, and reconnecting.
class _UnresponsiveBanner extends StatelessWidget {
  final AppState state;
  const _UnresponsiveBanner({required this.state});

  @override
  Widget build(BuildContext context) {
    final problem = state.serverProblem;
    final (title, text) = AppState.serverProblemText(problem, cleanNodeName(state.status.node));
    final offline = problem == 'offline';
    return _Notice(
      color: errColor,
      icon: offline ? Icons.wifi_off_outlined : Icons.cloud_off_outlined,
      title: title,
      text: text,
      actions: [
        if (!offline)
          Btn(
            label: tr('home.btn.another_server'),
            small: true,
            kind: BtnKind.primary,
            onPressed: state.busy ? null : () => showQuickPick(context, state, onAll: () => Nav.to(context, PageId.servers)),
          ),
        Btn(label: tr('home.btn.reconnect'), small: true, onPressed: state.busy ? null : state.reconnect),
        Btn(label: tr('home.btn.check_all'), small: true, icon: Icons.fact_check_outlined, onPressed: () => showCheckup(context, state)),
      ],
    );
  }
}

/// The device has no network: CoreShift waits for it, and says so rather
/// than "Подключено" or an error. While it waits the user can cancel, or
/// turn a held VPN off to use the network without it once it is back. The
/// state above says «Ждём сеть…» or «Нет сети»: the banner has no title of
/// its own, only what to check and what is going on.
class _NoNetworkBanner extends StatelessWidget {
  final AppState state;
  const _NoNetworkBanner({required this.state});

  @override
  Widget build(BuildContext context) {
    final waiting = state.status.waiting;
    return _Notice(
      color: warnColor,
      icon: Icons.wifi_off_outlined,
      text: waiting ? tr('home.nonet.waiting') : tr('home.nonet.lost'),
      actions: [Btn(label: waiting ? tr('home.nonet.cancel') : tr('home.nonet.disconnect'), small: true, onPressed: state.busy ? null : state.disconnect)],
    );
  }
}

/// The connection failed: the reason is under the state, and here what can
/// help against that sort of trouble ([failKind]): trying again or another
/// server when the server is at fault, the settings when the computer is,
/// refreshing the subscription when the server turned the connection down.
/// After a drop it says first that the traffic goes without the VPN now.
class _FailedBanner extends StatelessWidget {
  final AppState state;
  const _FailedBanner({required this.state});

  @override
  Widget build(BuildContext context) {
    final sel = state.selection;
    final st = state.status;
    final ready = state.online && !state.busy;
    final kind = failKind(st.errorCode, st.error);
    final dropped = state.droppedAfterUp;
    final sub = state.subscriptionById(sel.subscription);
    final retry = Btn(
      label: tr('home.btn.retry'),
      small: true,
      // After a drop trying again is what the text offers first.
      kind: dropped || kind == FailKind.server || kind == FailKind.port ? BtnKind.primary : BtnKind.normal,
      onPressed: ready && sel.available ? state.connect : null,
    );
    Btn another({bool main = false}) => Btn(
      label: tr('home.btn.another_server'),
      small: true,
      kind: main ? BtnKind.primary : BtnKind.normal,
      onPressed: ready ? () => showQuickPick(context, state, onAll: () => Nav.to(context, PageId.servers)) : null,
    );
    final settings = Btn(
      label: tr('home.btn.open_settings'),
      small: true,
      kind: dropped ? BtnKind.normal : BtnKind.primary,
      icon: Icons.tune,
      onPressed: () => Nav.to(context, PageId.settings),
    );
    final check = Btn(label: tr('home.btn.check_all'), small: true, icon: Icons.fact_check_outlined, onPressed: () => showCheckup(context, state));
    final text = switch (kind) {
      _ when dropped => tr('home.failed.dropped'),
      FailKind.rejected => tr('home.failed.rejected'),
      FailKind.rights => tr('home.failed.rights'),
      FailKind.adapter => tr('home.failed.adapter'),
      FailKind.port => tr('home.failed.port'),
      FailKind.noCore => tr('home.failed.noCore'),
      FailKind.server => tr('home.failed.text'),
    };
    final actions = switch (kind) {
      FailKind.server => [retry, another(), check],
      FailKind.rejected => [
        if (sub != null && !sub.isLocal)
          Btn(
            label: tr('home.btn.refresh_sub'),
            small: true,
            kind: BtnKind.primary,
            icon: Icons.refresh,
            onPressed: ready ? () => state.refreshSubscription(sub.id) : null,
          ),
        another(main: sub == null || sub.isLocal),
        retry,
      ],
      FailKind.rights || FailKind.adapter => dropped ? [retry, settings, check] : [settings, retry, check],
      FailKind.port => [retry, check],
      FailKind.noCore => [another(main: true), Btn(label: tr('home.btn.cores'), small: true, onPressed: () => Nav.to(context, PageId.cores))],
    };
    return _Notice(color: errColor, icon: Icons.error_outline, text: text, actions: actions);
  }
}

/// Android will not let CoreShift run its VPN ([AppState.vpnBlocked]): it
/// refused, often without asking because another app is the "always-on" VPN,
/// or turned the VPN off for another app. Pressing «Подключить» again does
/// not help; turning that app's «Постоянная VPN» off in the settings does.
class _VpnBlockedBanner extends StatelessWidget {
  final AppState state;
  const _VpnBlockedBanner({required this.state});

  @override
  Widget build(BuildContext context) {
    final refusal = state.vpnRefusal;
    final refused = refusal == null ? null : vpnRefusedText(unasked: refusal == platform.VpnConsent.unasked);
    return _Notice(
      color: errColor,
      icon: Icons.vpn_lock_outlined,
      title: refused?.title ?? vpnRevokedText.title,
      text: refused?.text ?? vpnRevokedText.text,
      actions: [
        Btn(label: tr('home.blocked.settings'), small: true, kind: BtnKind.primary, onPressed: state.openVpnSettings),
        if (refusal != null) Btn(label: tr('home.btn.hide'), small: true, onPressed: state.dismissVpnRefusal),
      ],
    );
  }
}

/// A coloured line on the home page: a warning and what to do about it.
class _Notice extends StatelessWidget {
  final Color color;
  final IconData icon;
  final String? title;
  final String text;
  final Widget? action;

  /// Several ways out, in a row under the text rather than beside it.
  final List<Widget> actions;
  const _Notice({super.key, required this.color, required this.icon, this.title, required this.text, this.action, this.actions = const []});

  @override
  Widget build(BuildContext context) {
    final body = Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        if (title != null) Text(title!, style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w600)),
        Text(text, style: TextStyle(fontSize: 12, color: title == null ? null : context.pal.muted)),
        if (actions.isNotEmpty) ...[const SizedBox(height: 8), Wrap(spacing: 8, runSpacing: 6, children: actions)],
      ],
    );
    return Container(
      clipBehavior: Clip.antiAlias,
      decoration: BoxDecoration(color: color.withValues(alpha: .09), borderRadius: BorderRadius.circular(10)),
      child: IntrinsicHeight(
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Container(width: 3, color: color),
            Expanded(
              child: Padding(
                padding: const EdgeInsets.fromLTRB(10, 9, 9, 9),
                child: Row(
                  children: [
                    // On a light page yellow takes its darker ink.
                    Icon(icon, size: 17, color: context.pal.ink(color)),
                    const SizedBox(width: 10),
                    Expanded(child: body),
                    if (action != null) ...[const SizedBox(width: 8), action!],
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
