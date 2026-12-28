part of '../servers_page.dart';

/// The colour of a download speed: green from [speedGoodMbps], amber from
/// [speedFairMbps], red below.
Color speedColor(double mbps) => mbps >= speedGoodMbps ? okColor : (mbps >= speedFairMbps ? warnColor : errColor);

/// «48 Мбит/с», one decimal place below ten.
String formatMbps(double mbps) => tr('servers.mbps', {'value': _mbpsValue(mbps)});

String _mbpsValue(double mbps) => mbps >= 10 ? '${mbps.round()}' : mbps.toStringAsFixed(1);

/// A server's result as the list shows it: «48 Мбит/с» for a download,
/// «↑ 20 Мбит/с» for an upload alone, «↓ 48 · ↑ 20 Мбит/с» for both.
String speedLabel(NodeSpeed sp) {
  if (sp.mbps > 0 && sp.upMbps > 0) return tr('servers.speed.both', {'down': _mbpsValue(sp.mbps), 'up': _mbpsValue(sp.upMbps)});
  if (sp.upMbps > 0) return '↑ ${formatMbps(sp.upMbps)}';
  return formatMbps(sp.mbps);
}

/// A server's download speed as the list shows it, beside its latency.
class _SpeedCell extends StatelessWidget {
  final AppState state;
  final Subscription sub;
  final NodeView node;
  final bool narrow;
  const _SpeedCell({required this.state, required this.sub, required this.node, required this.narrow});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final key = '${sub.id}/${node.fingerprint}';
    final sp = state.nodeSpeeds[key];
    final size = narrow ? 11.5 : 13.0;
    final mono = figures(size);
    // The server being measured now.
    if (state.testingSpeed && state.speedCurrent == key) {
      final spinner = SizedBox(width: 12, height: 12, child: CircularProgressIndicator(strokeWidth: 1.5, color: p.dim));
      if (state.speedLiveMbps <= 0) return Align(alignment: Alignment.centerLeft, child: spinner);
      // A full test's running speed, as Throne shows it.
      return Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          spinner,
          const SizedBox(width: 6),
          Flexible(
            child: Text(
              '${state.speedLiveUp ? '↑' : '↓'} ${formatMbps(state.speedLiveMbps)}',
              style: mono.copyWith(color: p.dim),
              overflow: TextOverflow.ellipsis,
            ),
          ),
        ],
      );
    }
    // Not tested: a narrow row's speed sits under the ping with no heading,
    // where a dash read as a fault of every server.
    if (sp == null) return narrow ? const SizedBox.shrink() : Text('—', style: mono.copyWith(color: p.dim));
    if (!sp.ok) {
      return Tooltip(
        message: sp.errorText,
        child: Text(tr('servers.speed.failed'), style: mono.copyWith(color: p.errInk, fontSize: 11)),
      );
    }
    final ago = sp.at == null ? '' : ', ${formatAgo(sp.at)}';
    final tip = [
      tr('servers.speed.sample', {'bytes': formatBytes(sp.bytes), 'ago': ago}),
      if (sp.server.isNotEmpty)
        tr('servers.speed.sample.server', {'server': sp.server, 'country': sp.country.isEmpty ? '' : ', ${sp.country}', 'ms': sp.latencyMs}),
      if (sp.mbps > 0 && sp.upMbps > 0) tr('servers.speed.sample.both', {'down': formatMbps(sp.mbps), 'up': formatMbps(sp.upMbps)}),
    ].join('\n');
    return Tooltip(
      message: tip,
      child: Text(
        speedLabel(sp),
        style: mono.copyWith(color: p.ink(speedColor(sp.mbps > 0 ? sp.mbps : sp.upMbps))),
        overflow: TextOverflow.ellipsis,
      ),
    );
  }
}

/// The latency and the download speed of a server in the list's last
/// column: side by side on the desktop, one above the other on a phone.
class _PingSpeedCell extends StatelessWidget {
  final AppState state;
  final Subscription sub;
  final NodeView node;
  final bool narrow;
  const _PingSpeedCell({required this.state, required this.sub, required this.node, required this.narrow});

  @override
  Widget build(BuildContext context) {
    final ping = _LatencyCell(
      latency: state.latencyOf(sub.id, node.fingerprint),
      bare: isCompact(context),
      stale: state.latencyStale(sub.id, node.fingerprint),
    );
    if (!state.speedSupported) return ping;
    final speed = _SpeedCell(state: state, sub: sub, node: node, narrow: narrow);
    if (narrow) {
      return Column(crossAxisAlignment: CrossAxisAlignment.start, mainAxisSize: MainAxisSize.min, children: [ping, const SizedBox(height: 3), speed]);
    }
    return Row(
      children: [
        SizedBox(width: 104, child: ping),
        Expanded(child: speed),
      ],
    );
  }
}

/// The column headings over [_PingSpeedCell].
class _PingSpeedHeader extends StatelessWidget {
  final AppState state;
  final TextStyle style;
  const _PingSpeedHeader({required this.state, required this.style});

  @override
  Widget build(BuildContext context) {
    final ping = Tooltip(
      message: tr('servers.speed.ping_legend'),
      child: Text(tr('servers.speed.column_ping'), style: style),
    );
    if (!state.speedSupported) return ping;
    return Row(
      children: [
        SizedBox(width: 104, child: ping),
        Expanded(
          child: Tooltip(
            message: tr('servers.speed.legend', {'good': speedGoodMbps.round(), 'fair': speedFairMbps.round()}),
            child: Text(tr('servers.speed.button'), style: style),
          ),
        ),
      ],
    );
  }
}

/// «Скорость: 3 из 30», how much traffic the test has used so far, and the
/// way to stop it; shown over the list while the servers are tested.
class _SpeedBar extends StatelessWidget {
  final AppState state;
  const _SpeedBar({required this.state});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final total = state.speedTotal;
    final done = state.speedDone.clamp(0, max(total, 1));
    return Container(
      padding: const EdgeInsets.fromLTRB(14, 10, 8, 10),
      decoration: BoxDecoration(
        color: accent.withValues(alpha: .08),
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: accent.withValues(alpha: .35)),
      ),
      child: Row(
        children: [
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text.rich(
                  TextSpan(
                    text: tr('servers.speed.progress', {'done': done, 'total': total}),
                    style: const TextStyle(fontWeight: FontWeight.w600),
                    children: [
                      if (state.speedBytes > 0)
                        TextSpan(
                          text: '  ·  ${formatBytes(state.speedBytes)}',
                          style: TextStyle(fontWeight: FontWeight.w400, fontSize: 12, color: p.dim),
                        ),
                    ],
                  ),
                ),
                const SizedBox(height: 7),
                ClipRRect(
                  borderRadius: BorderRadius.circular(3),
                  child: LinearProgressIndicator(value: total == 0 ? null : done / total, minHeight: 4, color: accent, backgroundColor: p.border),
                ),
              ],
            ),
          ),
          const SizedBox(width: 10),
          Btn(label: tr('servers.speed.stop'), icon: Icons.stop_rounded, small: true, onPressed: state.stopNodeSpeed),
        ],
      ),
    );
  }
}

/// Tests the speed of [rows], the servers the list shows; the ones no core
/// can run are left out. It asks first, with what it would cost in
/// traffic: on mobile data always, and sternly; for a full test anywhere,
/// unless the user said not to; for the quick one on a phone.
Future<void> _startSpeedTest(BuildContext context, AppState s, List<(Subscription, NodeView)> rows) async {
  if (s.testingSpeed || s.testingLatency) return;
  final usable = [
    for (final r in rows)
      if (r.$2.cores.isNotEmpty) r,
  ];
  if (usable.isEmpty) {
    s.toast(tr('servers.speed.none'));
    return;
  }
  final plan = await s.speedPlan([for (final r in usable) '${r.$1.id}/${r.$2.fingerprint}']);
  if (!context.mounted) return;
  final ask = plan.mobile || (!plan.quick && !s.speedNoAsk) || (plan.quick && (platform.isAndroid || isCompact(context)));
  if (ask && !await _confirmSpeedTest(context, s, plan)) return;
  final subs = {for (final r in usable) r.$1.id};
  await s.testNodeSpeed(servers: usable.length, subscription: subs.length == 1 ? subs.single : null, fingerprints: [for (final r in usable) r.$2.fingerprint]);
}

/// «30 серверов × 10 МБ ≈ 300 МБ трафика. Продолжить?». A full test adds
/// that it uses much traffic, the way to the settings where the way of
/// measuring is chosen, and «Больше не показывать»; mobile data a stern
/// word more, and no way to silence it.
Future<bool> _confirmSpeedTest(BuildContext context, AppState s, SpeedPlan plan) async {
  // The dialog sits above the shell: the way to the settings is the page's.
  final page = context;
  var noAsk = false;
  final heavy = !plan.quick;
  final r = await showDialog<bool>(
    context: context,
    builder: (context) => StatefulBuilder(
      builder: (context, setLocal) {
        final p = context.pal;
        return Dialog(
          insetPadding: const EdgeInsets.symmetric(horizontal: 18, vertical: 24),
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 420),
            child: Padding(
              padding: const EdgeInsets.all(22),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(tr('servers.speed.ask_title'), style: dialogTitle),
                  const SizedBox(height: 10),
                  if (heavy) ...[
                    Text(tr('servers.speed.heavy', {'mb': plan.megabytesEach}), style: TextStyle(color: p.text, height: 1.4)),
                    const SizedBox(height: 8),
                  ],
                  Text(tr('servers.speed.ask', {'estimate': plan.estimate}), style: TextStyle(color: p.muted, height: 1.4)),
                  if (plan.mobile) ...[
                    const SizedBox(height: 10),
                    Row(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Icon(Icons.signal_cellular_alt_rounded, size: 16, color: p.ink(warnColor)),
                        const SizedBox(width: 8),
                        Expanded(
                          child: Text(
                            tr(heavy ? 'servers.speed.mobile.heavy' : 'servers.speed.mobile'),
                            style: TextStyle(color: p.ink(warnColor), fontWeight: FontWeight.w600),
                          ),
                        ),
                      ],
                    ),
                  ],
                  const SizedBox(height: 10),
                  // The way of measuring is chosen in the settings.
                  TextButton(
                    key: const ValueKey('speed-ask-settings'),
                    style: TextButton.styleFrom(padding: EdgeInsets.zero, minimumSize: const Size(0, 32), alignment: Alignment.centerLeft),
                    onPressed: () {
                      Navigator.pop(context, false);
                      _openSpeedSettings(page);
                    },
                    child: Text(tr('servers.speed.to_settings')),
                  ),
                  if (heavy && !plan.mobile)
                    InkWell(
                      key: const ValueKey('speed-ask-noask'),
                      onTap: () => setLocal(() => noAsk = !noAsk),
                      child: Row(
                        children: [
                          Checkbox(value: noAsk, onChanged: (v) => setLocal(() => noAsk = v == true)),
                          Expanded(child: Text(tr('servers.speed.no_ask'))),
                        ],
                      ),
                    ),
                  const SizedBox(height: 14),
                  Row(
                    mainAxisAlignment: MainAxisAlignment.end,
                    children: [
                      Btn(label: tr('servers.cancel'), onPressed: () => Navigator.pop(context, false)),
                      const SizedBox(width: 8),
                      Btn(label: tr('servers.speed.continue'), kind: BtnKind.primary, onPressed: () => Navigator.pop(context, true)),
                    ],
                  ),
                ],
              ),
            ),
          ),
        );
      },
    ),
  );
  if (r == true && noAsk) await s.updateSettings((j) => j['cores']['speed_no_ask'] = true);
  return r == true;
}

/// The settings page, where the speed test's way and duration are chosen.
void _openSpeedSettings(BuildContext context) => context.getInheritedWidgetOfExactType<Nav>()?.go(PageId.settings);

/// A phone's «Проверить»: a menu of the ping, quick and free, and the
/// speed, which downloads through every server.
class _CheckMenu extends StatelessWidget {
  final Btn ping;
  final Btn speed;
  const _CheckMenu({required this.ping, required this.speed});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    PopupMenuItem<String> item(String v, IconData icon, String title, String note, bool on) => PopupMenuItem(
      value: v,
      enabled: on,
      child: Row(
        children: [
          Icon(icon, size: 18, color: on ? p.text : p.dim),
          const SizedBox(width: 12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              mainAxisSize: MainAxisSize.min,
              children: [
                Text(title, style: const TextStyle(fontWeight: FontWeight.w600)),
                Text(note, style: TextStyle(fontSize: 11.5, color: p.dim)),
              ],
            ),
          ),
        ],
      ),
    );
    return PopupMenuButton<String>(
      tooltip: tr('servers.check.tip'),
      position: PopupMenuPosition.under,
      onSelected: (v) => (v == 'ping' ? ping.onPressed : speed.onPressed)?.call(),
      itemBuilder: (_) => [
        item('ping', ping.icon!, tr('servers.ping.short'), tr('servers.check.ping_note'), ping.onPressed != null),
        item('speed', speed.icon!, tr('servers.speed.button'), tr('servers.check.speed_note'), speed.onPressed != null),
      ],
      child: IgnorePointer(
        child: Btn(label: tr('servers.check'), icon: Icons.network_check, loading: ping.loading, onPressed: () {}),
      ),
    );
  }
}
