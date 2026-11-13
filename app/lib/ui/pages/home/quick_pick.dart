part of '../home_page.dart';

/// Opens the quick server pick: a sheet on a phone, a window on the desktop.
/// [onAll] goes to the full list of servers.
Future<void> showQuickPick(BuildContext context, AppState state, {required VoidCallback onAll}) {
  final p = context.pal;
  if (isCompact(context)) {
    return showModalBottomSheet<void>(
      context: context,
      backgroundColor: p.surface,
      isScrollControlled: true,
      showDragHandle: true,
      builder: (c) => SafeArea(
        child: ConstrainedBox(
          constraints: BoxConstraints(maxHeight: MediaQuery.sizeOf(c).height * .82),
          child: _QuickPick(state: state, onAll: onAll),
        ),
      ),
    );
  }
  return showDialog<void>(
    context: context,
    builder: (c) => Dialog(
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 460),
        child: _QuickPick(state: state, onAll: onAll),
      ),
    ),
  );
}

/// The favourites and the servers used last, the fastest one on top, and a
/// way to the whole list: what most people want when they change server.
class _QuickPick extends StatefulWidget {
  final AppState state;
  final VoidCallback onAll;
  const _QuickPick({required this.state, required this.onAll});

  @override
  State<_QuickPick> createState() => _QuickPickState();
}

class _QuickPickState extends State<_QuickPick> {
  /// A route has no primary scroll controller of its own, so the bar needs
  /// the list's.
  final _scroll = ScrollController();

  @override
  void dispose() {
    _scroll.dispose();
    super.dispose();
  }

  AppState get state => widget.state;
  VoidCallback get onAll => widget.onAll;

  @override
  Widget build(BuildContext context) {
    final compact = isCompact(context);
    return ListenableBuilder(
      listenable: state,
      builder: (context, _) {
        final p = context.pal;
        final fastest = state.fastestNode();
        final nodes = state.quickNodes();
        final favs = state.favorites;
        bool isFav((Subscription, NodeView) r) => favs.contains(AppStateServers.key(r.$1.id, r.$2.fingerprint));
        final starred = nodes.where(isFav).toList(), recent = nodes.where((r) => !isFav(r)).toList();
        void pick(Subscription sub, NodeView n) {
          Navigator.pop(context);
          _connectTo(state, sub, n);
        }

        // A mouse drags the list too, and the bar at its side is always
        // there on the desktop.
        return ScrollConfiguration(
          behavior: const DragScrollBehavior(),
          child: Scrollbar(
            controller: _scroll,
            thumbVisibility: !compact,
            child: SingleChildScrollView(
              controller: _scroll,
              padding: EdgeInsets.fromLTRB(compact ? 12 : 18, compact ? 0 : 18, compact ? 12 : 18, compact ? 12 : 16),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Padding(
                    padding: const EdgeInsets.fromLTRB(4, 0, 4, 12),
                    child: Row(
                      children: [
                        Expanded(child: Text(tr('servers.quick.title'), style: dialogTitle)),
                        if (!compact)
                          IconButton(
                            onPressed: () => Navigator.pop(context),
                            icon: Icon(Icons.close, size: 18, color: p.muted),
                            tooltip: tr('servers.close'),
                          ),
                      ],
                    ),
                  ),
                  _FastestTile(state: state, fastest: fastest, onPick: pick),
                  const SizedBox(height: 14),
                  if (starred.isNotEmpty) ...[
                    Padding(padding: const EdgeInsets.only(left: 4), child: SectionLabel(tr('servers.section.favorites'))),
                    for (final (sub, n) in starred) _QuickRow(state: state, sub: sub, node: n, onTap: () => pick(sub, n)),
                    if (recent.isNotEmpty) const SizedBox(height: 10),
                  ],
                  if (recent.isNotEmpty || starred.isEmpty) Padding(padding: const EdgeInsets.only(left: 4), child: SectionLabel(tr('servers.quick.recent'))),
                  if (nodes.isEmpty)
                    Padding(
                      padding: const EdgeInsets.fromLTRB(4, 4, 4, 8),
                      child: Text(tr('servers.quick.empty'), style: TextStyle(color: p.muted, fontSize: 13, height: 1.4)),
                    )
                  else
                    for (final (sub, n) in recent) _QuickRow(state: state, sub: sub, node: n, onTap: () => pick(sub, n)),
                  const SizedBox(height: 10),
                  Btn(
                    label: tr('servers.quick.all', {'n': state.nodeCount}),
                    icon: Icons.public,
                    onPressed: () {
                      Navigator.pop(context);
                      onAll();
                    },
                  ),
                ],
              ),
            ),
          ),
        );
      },
    );
  }
}

/// Picking a server in the quick pick is asking for it: connected, the
/// connection moves to it; not connected, it connects there. While the
/// connection is changing, or without a network, the server is only chosen
/// and the user is told.
void _connectTo(AppState state, Subscription sub, NodeView n) {
  if (state.online && !state.busy) {
    state.connect(subscription: sub.id, fingerprint: n.fingerprint, name: n.name);
    return;
  }
  if (!state.status.active) state.selectNode(sub.id, n.fingerprint, n.name);
  state.toast(state.busy ? tr('servers.quick.busy') : tr('servers.quick.offline'));
}

class _FastestTile extends StatelessWidget {
  final AppState state;
  final (Subscription, NodeView)? fastest;
  final void Function(Subscription, NodeView) onPick;
  const _FastestTile({required this.state, required this.fastest, required this.onPick});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final f = fastest;
    final l = f == null ? null : state.latencyOf(f.$1.id, f.$2.fingerprint)!;
    final ms = l?.ms ?? 0;
    // Already on it: a tap would only reconnect, and stop a test that runs.
    final here = f != null && state.status.active && state.isSelected(f.$1, f.$2);
    // Not while the servers' speed test downloads: the two would spoil
    // each other's figures.
    final canTest = !state.testingLatency && !state.testingSpeed && state.online;
    final sub = f == null
        ? ''
        : [
            if (here) tr('servers.quick.already') else cleanNodeName(f.$2.name),
            // Only the port, or the host, answered: nothing went through it.
            if (l!.light) tr('servers.quick.port_only'),
          ].join(' · ');
    return Material(
      color: accent.withValues(alpha: .10),
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(12),
        side: BorderSide(color: accent.withValues(alpha: .45)),
      ),
      clipBehavior: Clip.antiAlias,
      child: InkWell(
        onTap: f != null ? (here ? null : () => onPick(f.$1, f.$2)) : (canTest ? () => state.testLatency() : null),
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 14),
          child: Row(
            children: [
              Icon(Icons.bolt, color: p.accentInk, size: 22),
              const SizedBox(width: 12),
              Expanded(
                child: f != null
                    ? Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(tr('servers.quick.fastest'), style: const TextStyle(fontWeight: FontWeight.w600)),
                          const SizedBox(height: 2),
                          Text(
                            sub,
                            style: TextStyle(fontSize: 12.5, color: p.muted),
                            overflow: TextOverflow.ellipsis,
                          ),
                        ],
                      )
                    : Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(tr('servers.quick.find'), style: const TextStyle(fontWeight: FontWeight.w600)),
                          const SizedBox(height: 2),
                          Text(
                            state.testingLatency
                                ? tr('servers.quick.progress', {'done': state.latencyDone, 'total': state.latencyTotal})
                                : tr('servers.quick.will_check'),
                            style: TextStyle(fontSize: 12.5, color: p.muted),
                          ),
                        ],
                      ),
              ),
              if (f != null)
                Text(tr('servers.ms', {'ms': ms}), style: figures(15, color: p.ink(latencyColor(ms, l!.method))))
              else if (state.testingLatency)
                const SizedBox(width: 16, height: 16, child: CircularProgressIndicator(strokeWidth: 2))
              else
                Icon(Icons.speed, color: p.muted, size: 20),
            ],
          ),
        ),
      ),
    );
  }
}

class _QuickRow extends StatelessWidget {
  final AppState state;
  final Subscription sub;
  final NodeView node;
  final VoidCallback onTap;
  const _QuickRow({required this.state, required this.sub, required this.node, required this.onTap});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final sel = state.isSelected(sub, node);
    final l = state.latencyOf(sub.id, node.fingerprint);
    final unusable = node.cores.isEmpty;
    return Opacity(
      opacity: unusable ? .45 : 1,
      child: InkWell(
        borderRadius: BorderRadius.circular(10),
        onTap: unusable ? null : onTap,
        child: Container(
          constraints: const BoxConstraints(minHeight: 56),
          padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 8),
          decoration: BoxDecoration(color: sel ? accent.withValues(alpha: .10) : Colors.transparent, borderRadius: BorderRadius.circular(10)),
          child: Row(
            children: [
              CountryBadge(countryOf(node.name, node.server), width: 34),
              const SizedBox(width: 12),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        Flexible(
                          child: Text(
                            cleanNodeName(node.name),
                            style: const TextStyle(fontWeight: FontWeight.w500),
                            overflow: TextOverflow.ellipsis,
                          ),
                        ),
                      ],
                    ),
                    const SizedBox(height: 3),
                    Row(
                      children: [
                        ProtoBadge(node.protocol),
                        const SizedBox(width: 6),
                        Flexible(
                          child: Text(
                            sub.displayName,
                            style: TextStyle(fontSize: 11.5, color: p.dim),
                            overflow: TextOverflow.ellipsis,
                          ),
                        ),
                      ],
                    ),
                  ],
                ),
              ),
              if (l != null && l.ok) Text(tr('servers.ms', {'ms': l.ms}), style: figures(13, color: p.ink(latencyColor(l.ms, l.method)))),
              const SizedBox(width: 8),
              Icon(sel ? Icons.radio_button_checked : Icons.radio_button_off, size: 18, color: sel ? accent : p.dim),
            ],
          ),
        ),
      ),
    );
  }
}
