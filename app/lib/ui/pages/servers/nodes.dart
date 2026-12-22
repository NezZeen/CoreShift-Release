part of '../servers_page.dart';

class _NodeTable extends StatelessWidget {
  final AppState state;
  final List<_Section> sections;
  final Set<String> collapsed;
  final ValueChanged<String> onToggle;
  final _Picking picking;

  /// Whether each row shows its place in the subscription.
  final bool numbers;

  /// With no rows: what brings them back («Сбросить поиск») and its label.
  final String resetLabel;
  final VoidCallback? onReset;
  const _NodeTable({
    required this.state,
    required this.sections,
    required this.collapsed,
    required this.onToggle,
    required this.picking,
    required this.numbers,
    this.resetLabel = '',
    this.onReset,
  });

  /// A sliver: only the rows near the screen are built and laid out. As one
  /// column, a subscription of a thousand servers laid out every row at
  /// every change (a ping result, a second of traffic), seconds a frame.
  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    // A computer's list sits in a panel, as Panel draws it (its border and
    // its padding of 6); a phone's rows are cards of their own.
    Widget panel(Widget sliver) => isCompact(context)
        ? sliver
        : DecoratedSliver(
            decoration: BoxDecoration(
              color: p.surface,
              borderRadius: BorderRadius.circular(14),
              border: Border.all(color: p.border),
            ),
            sliver: SliverPadding(padding: const EdgeInsets.all(7), sliver: sliver),
          );
    if (sections.isEmpty) {
      return panel(
        SliverToBoxAdapter(
          child: _NothingFound(reset: resetLabel, onReset: onReset),
        ),
      );
    }
    final headStyle = TextStyle(fontSize: 11, color: p.muted, fontWeight: FontWeight.w600, letterSpacing: .2);
    // The place of each server in its subscription, worked out once for all
    // the rows (looking for it row by row is a walk of the list per row).
    final positions = HashMap<NodeView, int>.identity();
    if (numbers) {
      for (final sub in state.subscriptions) {
        for (final (i, n) in sub.nodes.indexed) {
          positions[n] = i;
        }
      }
    }
    // What the list shows, in order: the column headings, then each
    // section's heading and its rows.
    final items = <Object?>[null];
    for (final (i, sec) in sections.indexed) {
      if (sec.title != null) items.add((sec, i == 0));
      if (!collapsed.contains(sec.id)) {
        for (final (sub, n) in sec.rows) {
          items.add((sub, n, sec));
        }
      }
    }
    // A row found again by its key after the order changed (a sort, a
    // result), so it keeps its state rather than being built anew.
    final at = <Key, int>{};
    for (final (i, it) in items.indexed) {
      if (it case (Subscription sub, NodeView n, _Section _)) at[picking.rowKey(sub, n)] = i;
    }
    // The columns need about 600 points; narrower, the rows become a list.
    return SliverLayoutBuilder(
      builder: (context, c) {
        final narrow = isCompact(context) || c.crossAxisExtent < 720;
        return panel(
          SliverList(
            delegate: SliverChildBuilderDelegate(
              childCount: items.length,
              findChildIndexCallback: (key) => at[key],
              (context, i) => switch (items[i]) {
                (Subscription sub, NodeView n, _Section sec) => _NodeRow(
                  key: picking.rowKey(sub, n),
                  state: state,
                  sub: sub,
                  node: n,
                  showSub: sec.showSub,
                  narrow: narrow,
                  picking: picking,
                  numbers: numbers,
                  position: positions[n] ?? -1,
                ),
                (_Section sec, bool first) => _SectionHeading(
                  key: ValueKey('section/${sec.id}'),
                  section: sec,
                  first: first,
                  folded: collapsed.contains(sec.id),
                  onTap: sec.collapsible ? () => onToggle(sec.id) : null,
                  state: state,
                ),
                _ => Column(
                  key: const ValueKey('servers-head'),
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    _row(
                      narrow: narrow,
                      header: true,
                      number: numbers ? const SizedBox() : null,
                      // A slot for the checkboxes only while servers are picked.
                      radio: picking.active ? const SizedBox() : null,
                      badge: const SizedBox(),
                      name: Text(tr('servers.table.server'), style: headStyle),
                      proto: Text(tr('servers.table.protocol'), style: headStyle),
                      ping: _PingSpeedHeader(state: state, style: headStyle),
                      action: const SizedBox(),
                      tools: const SizedBox(),
                    ),
                    if (!narrow) Divider(height: 1, color: p.border),
                  ],
                ),
              },
            ),
          ),
        );
      },
    );
  }

  static Widget _row({
    required bool narrow,
    Widget? number,
    Widget? radio,
    required Widget badge,
    required Widget name,
    required Widget proto,
    required Widget ping,
    required Widget action,
    required Widget tools,
    Widget? second,
    bool header = false,
  }) {
    // The place in the subscription, right-aligned in a slot of its own so
    // that the names stay in line.
    final numberSlot = number == null
        ? null
        : SizedBox(
            width: 30,
            child: Align(
              alignment: Alignment.centerRight,
              child: Padding(padding: const EdgeInsets.only(right: 6), child: number),
            ),
          );
    if (narrow) {
      // A phone: a card with the name over the delay and the protocol; the
      // column headings and the cores are left out.
      if (header) return const SizedBox.shrink();
      return ConstrainedBox(
        constraints: const BoxConstraints(minHeight: 52),
        child: Padding(
          padding: const EdgeInsets.only(left: 12, right: 4, top: 6, bottom: 6),
          child: Row(
            children: [
              ?numberSlot,
              // The checkbox while picking, at the slot's left, clear of the
              // flag. The selected server shows by its card's frame instead.
              if (radio != null)
                SizedBox(
                  width: 26,
                  child: Align(alignment: Alignment.centerLeft, child: radio),
                ),
              SizedBox(
                width: 44,
                child: Align(alignment: Alignment.centerLeft, child: badge),
              ),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    name,
                    const SizedBox(height: 2),
                    Align(alignment: Alignment.centerLeft, child: second ?? proto),
                  ],
                ),
              ),
              action,
              tools,
            ],
          ),
        ),
      );
    }
    return ConstrainedBox(
      constraints: BoxConstraints(minHeight: header ? 0 : 44),
      child: Padding(
        padding: EdgeInsets.only(left: 12, right: 4, top: header ? 8 : 4, bottom: header ? 8 : 4),
        child: Row(
          children: [
            ?numberSlot,
            if (radio != null)
              SizedBox(
                width: 28,
                child: Align(alignment: Alignment.centerLeft, child: radio),
              ),
            SizedBox(
              width: 42,
              child: Align(alignment: Alignment.centerLeft, child: badge),
            ),
            Expanded(flex: 14, child: name),
            Expanded(
              flex: 10,
              child: Align(alignment: Alignment.centerLeft, child: proto),
            ),
            SizedBox(width: 196, child: ping),
            // As tall as the "Подключить" button that shows under the pointer:
            // a row that grew when hovered would shift the rows below it and
            // jerk the list as the pointer moves.
            SizedBox(
              width: 118,
              height: header ? null : 28,
              child: Align(
                alignment: Alignment.centerRight,
                child: FittedBox(fit: BoxFit.scaleDown, child: action),
              ),
            ),
            // The star, always in its place.
            SizedBox(width: 36, height: header ? null : 28, child: tools),
          ],
        ),
      ),
    );
  }
}

/// A section's title: the favourites, a country with its best ping, a
/// subscription. A folding one is a tap target the width of the list.
class _SectionHeading extends StatelessWidget {
  final _Section section;
  final bool first;
  final bool folded;
  final VoidCallback? onTap;
  final AppState state;
  const _SectionHeading({super.key, required this.section, required this.first, required this.folded, required this.onTap, required this.state});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    var best = 1 << 30;
    var bestMethod = '';
    for (final (sub, n) in section.rows) {
      final l = state.latencyOf(sub.id, n.fingerprint);
      if (l != null && l.ok && n.cores.isNotEmpty && l.ms < best) (best, bestMethod) = (l.ms, l.method);
    }
    final content = Padding(
      padding: EdgeInsets.fromLTRB(12, first ? 6 : 14, 8, 6),
      child: LayoutBuilder(
        builder: (context, c) {
          final titleStyle = display(15, color: section.leading == null ? p.muted : p.text);
          final countStyle = TextStyle(fontSize: 12, color: p.dim);
          final pingStyle = figures(12.5, color: p.ink(latencyColor(best, bestMethod)));
          final count = '${section.rows.length}', ping = best < 1 << 30 ? tr('servers.ms_from', {'ms': best}) : null;
          final scaler = MediaQuery.textScalerOf(context);
          double width(String s, TextStyle st) {
            final tp = TextPainter(
              text: TextSpan(text: s, style: st),
              textDirection: TextDirection.ltr,
              textScaler: scaler,
              maxLines: 1,
            )..layout();
            final w = tp.width;
            tp.dispose();
            return w;
          }

          // The title takes what it needs and the line the rest, so the fold
          // arrow stays at the right edge; a flexible title would split the
          // free width with the line and leave the arrow halfway. A long
          // title is cut where the line would get too short.
          final others =
              (section.leading != null ? 26 + 9 : 0) +
              8 +
              width(count, countStyle) +
              (ping != null ? 8 + width(ping, pingStyle) : 0) +
              10 +
              24 +
              (onTap != null ? 18 : 0);
          final titleWidth = min(width(section.title!, titleStyle) + 1, max(0.0, c.maxWidth - others));
          return Row(
            children: [
              if (section.leading != null) ...[section.leading!, const SizedBox(width: 9)],
              SizedBox(
                width: titleWidth,
                child: Text(section.title!, style: titleStyle, maxLines: 1, overflow: TextOverflow.ellipsis),
              ),
              const SizedBox(width: 8),
              Text(count, style: countStyle),
              // In large type on a phone the best ping gives way first.
              if (ping != null) ...[
                const SizedBox(width: 8),
                Flexible(
                  child: Text(ping, style: pingStyle, maxLines: 1, softWrap: false, overflow: TextOverflow.fade),
                ),
              ],
              const SizedBox(width: 10),
              Expanded(child: Divider(height: 1, color: p.border)),
              if (onTap != null) Icon(folded ? Icons.expand_more : Icons.expand_less, size: 18, color: p.dim),
            ],
          );
        },
      ),
    );
    if (onTap == null) return content;
    return InkWell(borderRadius: BorderRadius.circular(10), onTap: onTap, child: content);
  }
}

/// «изменён вручную» beside a server's name; a warning colour while the panel
/// has changed the server since, and the user is to choose.
class _EditedTag extends StatelessWidget {
  final bool conflict;
  const _EditedTag({required this.conflict});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final c = conflict ? p.warnInk : p.accentInk;
    return Padding(
      padding: const EdgeInsets.only(left: 6),
      child: Tooltip(
        message: conflict ? tr('servers.json.conflict.tip') : tr('servers.json.edited.tip'),
        child: Container(
          key: const ValueKey('edited-tag'),
          padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 1),
          decoration: BoxDecoration(
            color: c.withValues(alpha: .12),
            borderRadius: BorderRadius.circular(5),
            border: Border.all(color: c.withValues(alpha: .4)),
          ),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              Icon(conflict ? Icons.sync_problem : Icons.edit_outlined, size: 10.5, color: c),
              const SizedBox(width: 3),
              Text(
                conflict ? tr('servers.json.conflict.short') : tr('servers.json.edited'),
                style: TextStyle(fontSize: 10.5, color: c, fontWeight: FontWeight.w600),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _NodeRow extends StatefulWidget {
  final AppState state;
  final Subscription sub;
  final NodeView node;
  final bool showSub;
  final bool narrow;
  final _Picking picking;
  final bool numbers;

  /// The server's place in its subscription, when [numbers] are shown.
  final int position;
  const _NodeRow({
    super.key,
    required this.state,
    required this.sub,
    required this.node,
    required this.showSub,
    required this.narrow,
    required this.picking,
    required this.numbers,
    required this.position,
  });

  @override
  State<_NodeRow> createState() => _NodeRowState();
}

class _NodeRowState extends State<_NodeRow> {
  bool hover = false;

  /// A right click's menu, at [at]: connect, the favourites, removal.
  Future<void> _menu(Offset at) async {
    final s = widget.state;
    final overlay = Overlay.of(context).context.findRenderObject() as RenderBox;
    final v = await showMenu<_NodeAction>(
      context: context,
      position: RelativeRect.fromRect(overlay.globalToLocal(at) & Size.zero, Offset.zero & overlay.size),
      constraints: const BoxConstraints(minWidth: 230),
      items: _serverMenuItems(s, widget.sub, widget.node),
    );
    if (mounted) setState(() => hover = false);
    if (v != null && mounted) _runServerAction(s, widget.sub, widget.node, v, context);
  }

  /// A row is drawn again only when something it shows has changed. The
  /// list redraws on every notification (a latency result, a toast, the
  /// speed of the traffic), and a row is a hundred elements: hundreds of
  /// servers redrawn for each of those left the window frozen. The inputs
  /// are everything the row reads.
  @override
  Widget build(BuildContext context) {
    final s = widget.state;
    final n = widget.node;
    final pick = widget.picking;
    final picking = pick.active;
    final speedKey = '${widget.sub.id}/${n.fingerprint}';
    return _RowMemo(
      inputs: [
        widget.sub,
        n,
        widget.showSub,
        widget.narrow,
        widget.numbers,
        widget.position,
        picking,
        picking && pick.isPicked(widget.sub, n),
        picking && pick.canPick(widget.sub, n),
        s.isSelected(widget.sub, n),
        s.status.state,
        s.busy,
        s.online,
        s.isFavorite(widget.sub, n),
        s.latencyOf(widget.sub.id, n.fingerprint),
        s.speedSupported,
        s.nodeSpeeds[speedKey],
        s.testingSpeed && s.speedCurrent == speedKey,
        hover,
        isCompact(context),
        appLang.value,
        // «5 минут назад» in the speed's tooltip.
        DateTime.now().millisecondsSinceEpoch ~/ 60000,
      ],
      builder: _body,
    );
  }

  Widget _body(BuildContext context) {
    final p = context.pal;
    final s = widget.state;
    final n = widget.node;
    final pick = widget.picking;
    final picking = pick.active;
    final picked = picking && pick.isPicked(widget.sub, n);
    final sel = s.isSelected(widget.sub, n);
    final active = sel && s.status.active;
    final connected = sel && s.status.state == ConnState.connected;
    final unusable = n.cores.isEmpty;
    final narrow = widget.narrow;
    final compact = isCompact(context);
    final fav = s.isFavorite(widget.sub, n);
    final speedKey = '${widget.sub.id}/${n.fingerprint}';
    void connect() => s.connect(subscription: widget.sub.id, fingerprint: n.fingerprint, name: n.name);

    final Widget action;
    if (connected) {
      action = narrow ? const Icon(Icons.check_circle, size: 20, color: okColor) : _ConnectedChip(label: tr('servers.connected'), color: p.okInk);
    } else if (active) {
      action = narrow
          ? const SizedBox(width: 16, height: 16, child: CircularProgressIndicator(strokeWidth: 2, color: accent))
          : Pill(tr('servers.connecting'), color: p.accentInk);
    } else if (picking) {
      // Picking: a tap picks the row, so nothing on it connects.
      action = const SizedBox();
    } else if (!unusable && sel && narrow) {
      action = Btn(
        icon: Icons.power_settings_new,
        small: true,
        kind: BtnKind.primary,
        tooltip: tr('servers.connect'),
        onPressed: s.busy || !s.online ? null : connect,
      );
    } else if (!unusable && (hover || sel) && !narrow) {
      action = Btn(
        label: tr('servers.connect'),
        icon: Icons.power_settings_new,
        small: true,
        kind: sel ? BtnKind.primary : BtnKind.normal,
        onPressed: s.busy || !s.online ? null : connect,
      );
    } else {
      action = const SizedBox();
    }

    // The star: always there, amber when the server is a favourite. A
    // phone's is a finger wide.
    final lat = s.latencyOf(widget.sub.id, n.fingerprint);
    final dead = lat != null && !lat.ok;
    final retry = Tooltip(
      message: tr('servers.ping.retry'),
      child: InkResponse(
        onTap: picking || s.testingLatency || s.testingSpeed ? null : () => s.testLatency(widget.sub.id),
        radius: 22,
        child: SizedBox(width: 40, height: 40, child: Icon(Icons.refresh_rounded, size: 22, color: p.muted)),
      ),
    );
    final star = narrow && dead && !fav
        ? retry
        : Tooltip(
            message: fav ? tr('servers.fav.remove') : tr('servers.fav.add'),
            child: InkResponse(
              onTap: picking ? null : () => s.toggleFavorite(widget.sub, n),
              radius: compact ? 22 : 16,
              child: SizedBox(
                width: compact ? 40 : 32,
                height: compact ? 40 : 28,
                child: Icon(fav ? Icons.star_rounded : Icons.star_outline_rounded, size: compact ? 22 : 19, color: fav ? warnColor : p.dim),
              ),
            ),
          );

    final country = countryOf(n.name, n.server);
    final row = _NodeTable._row(
      narrow: narrow,
      // The place in the subscription's own order, so it stays with the
      // server whatever the sort or the filter.
      number: !widget.numbers
          ? null
          : Text(
              '${widget.position + 1}',
              key: ValueKey('server-number/${widget.sub.id}/${n.fingerprint}'),
              style: TextStyle(fontSize: 11, color: p.muted, fontFamily: monoFont, fontFamilyFallback: monoFallback),
            ),
      radio: picking ? _PickBox(on: picked, enabled: pick.canPick(widget.sub, n)) : null,
      badge: CountryBadge(country, width: narrow ? 32 : 30, tip: false),
      name: Tooltip(
        // A phone's long press picks the row.
        triggerMode: compact ? TooltipTriggerMode.manual : null,
        message:
            '${country == null ? '' : '${countryName(country)}\n'}'
            '${widget.sub.locked ? tr('servers.locked.label') : '${n.server}:${n.port}'}\n'
            '${n.cores.isEmpty ? tr('servers.node.no_core') : tr('servers.node.cores', {'cores': n.cores.map((k) => coreStyle(k).name).join(', ')})}',
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            // A narrow row gives a long name a second line: providers' names
            // differ at their ends («Германия | Premium #3»). A name of one
            // word keeps one line and ends in «…»: on two it broke in the
            // middle, «Singapor / e».
            Text.rich(
              TextSpan(
                children: [
                  // A server of a locked subscription: its settings are
                  // hidden by the provider (the tooltip says so).
                  if (widget.sub.locked)
                    WidgetSpan(
                      alignment: PlaceholderAlignment.middle,
                      child: Icon(Icons.lock_outline, size: 13, color: p.dim),
                    ),
                  if (widget.sub.locked) const TextSpan(text: ' '),
                  TextSpan(text: cleanNodeName(n.name)),
                  // Its JSON was changed by hand: it runs on that core alone.
                  if (n.edited.isNotEmpty)
                    WidgetSpan(
                      alignment: PlaceholderAlignment.middle,
                      child: _EditedTag(conflict: n.conflict),
                    ),
                ],
              ),
              style: TextStyle(fontWeight: narrow ? FontWeight.w600 : (sel && !picking ? FontWeight.w700 : FontWeight.w500), fontSize: narrow ? 14 : null),
              maxLines: narrow && cleanNodeName(n.name).trim().contains(' ') ? 2 : 1,
              overflow: TextOverflow.ellipsis,
            ),
            if (widget.showSub)
              Text(
                widget.sub.displayName,
                style: TextStyle(fontSize: 11, color: p.dim),
                overflow: TextOverflow.ellipsis,
              ),
          ],
        ),
      ),
      proto: ProtoBadge(n.protocol),
      ping: _PingSpeedCell(state: s, sub: widget.sub, node: n, narrow: narrow),
      action: action,
      tools: star,
      second: narrow ? _protoMs(context, n, lat, msFirst: true, speed: s.speedSupported ? s.nodeSpeeds[speedKey] : null) : null,
    );

    // The selected server stands out on any theme: a tint, an edge and a
    // bar at its left, amber while chosen, green once connected, like the
    // button on the home page. A hovered row gets only an edge, so it
    // never looks chosen.
    final lit = sel && !picking;
    final lamp = p.ink(connected ? okColor : accent);
    final Color bg;
    final Color edge;
    if (picked) {
      bg = accent.withValues(alpha: .16);
      edge = Colors.transparent;
    } else if (lit) {
      bg = (connected ? okColor : accent).withValues(alpha: p.isLight ? .18 : .14);
      edge = lamp.withValues(alpha: p.isLight ? .7 : .8);
    } else if (narrow) {
      bg = p.surface;
      edge = p.border;
    } else {
      bg = Colors.transparent;
      edge = hover && !unusable ? p.border2 : Colors.transparent;
    }
    final radius = narrow ? 14.0 : 10.0;
    Widget body = Opacity(
      opacity: picked ? 1 : (unusable ? .45 : (dead ? .62 : 1)),
      child: AnimatedContainer(
        duration: const Duration(milliseconds: 120),
        decoration: BoxDecoration(
          color: bg,
          borderRadius: BorderRadius.circular(radius),
          // Always 1.5 wide, clear when unused: the row keeps its size.
          border: Border.all(color: edge, width: 1.5),
        ),
        child: lit && !narrow
            ? Stack(
                children: [
                  row,
                  Positioned(
                    left: 2,
                    top: 7,
                    bottom: 7,
                    child: Container(
                      width: 3.5,
                      decoration: BoxDecoration(color: lamp, borderRadius: BorderRadius.circular(2)),
                    ),
                  ),
                ],
              )
            : row,
      ),
    );

    if (narrow) body = Padding(padding: const EdgeInsets.symmetric(vertical: 3), child: body);

    Widget tile = MouseRegion(
      cursor: unusable && !picking ? SystemMouseCursors.basic : SystemMouseCursors.click,
      onEnter: (_) => setState(() => hover = true),
      onExit: (_) => setState(() => hover = false),
      child: GestureDetector(
        // A press held, then moved on: the rows it passes are picked.
        onLongPressStart: (d) => pick.start(widget.sub, n, d.globalPosition),
        onLongPressMoveUpdate: (d) => pick.move(d.globalPosition),
        onLongPressEnd: (_) => pick.end(),
        onSecondaryTapUp: picking ? null : (d) => _menu(d.globalPosition),
        onDoubleTap: picking || unusable || compact || s.busy || !s.online || (sel && s.status.active) ? null : connect,
        onTap: picking
            ? () => pick.toggle(widget.sub, n)
            : unusable
            // Nothing to select: say why, a phone has no tooltip on hover.
            ? () => s.toast(tr('servers.node.unusable'))
            : sel
            ? null
            : compact && s.status.active && s.online && !s.busy
            ? connect
            : () => s.selectNode(widget.sub.id, n.fingerprint, n.name),
        child: body,
      ),
    );
    if (narrow) {
      // A phone: swipe right to connect. The row stays where it is; the
      // swipe only triggers the action. Not while picking: the finger
      // picks then. Around the taps, not under them: a screen reader gets
      // one node with the server's name, the tap and the swipe, not a
      // nameless button around a named one.
      tile = Dismissible(
        key: ValueKey('swipe/${widget.sub.id}/${n.fingerprint}/${n.name}'),
        direction: unusable || picking ? DismissDirection.none : DismissDirection.startToEnd,
        dismissThresholds: const {DismissDirection.startToEnd: .28},
        confirmDismiss: (dir) async {
          s.setPref(serverHintPref, true);
          if (!s.busy && s.online) {
            HapticFeedback.selectionClick();
            connect();
          }
          return false;
        },
        background: _SwipeBackground(color: okColor, icon: Icons.power_settings_new, label: tr('servers.connect'), alignLeft: true),
        child: tile,
      );
    }

    // A tooltip is a dozen elements: only a server no core can run has one
    // to show. It stays while picking (empty), so the row keeps its place
    // in the tree under the finger.
    if (!unusable) return tile;
    return Tooltip(triggerMode: compact ? TooltipTriggerMode.manual : null, message: picking ? '' : tr('servers.node.unusable'), child: tile);
  }
}

/// Builds [builder] again only when [inputs] differ from the last build's
/// (or the theme, the text scale or the window's size changed): otherwise
/// the widget built last time is handed back, and the element tree skips
/// everything under it.
class _RowMemo extends StatefulWidget {
  final List<Object?> inputs;
  final WidgetBuilder builder;
  const _RowMemo({required this.inputs, required this.builder});

  @override
  State<_RowMemo> createState() => _RowMemoState();
}

class _RowMemoState extends State<_RowMemo> {
  List<Object?>? _inputs;
  Widget? _built;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    // What the row read from its context (colours, sizes) has changed.
    _built = null;
  }

  @override
  Widget build(BuildContext context) {
    if (_built == null || !listEquals(_inputs, widget.inputs)) {
      _inputs = widget.inputs;
      _built = widget.builder(context);
    }
    return _built!;
  }
}

class _SwipeBackground extends StatelessWidget {
  final Color color;
  final IconData icon;
  final String label;
  final bool alignLeft;
  const _SwipeBackground({required this.color, required this.icon, required this.label, required this.alignLeft});

  @override
  Widget build(BuildContext context) => Container(
    margin: EdgeInsets.zero,
    padding: const EdgeInsets.symmetric(horizontal: 18),
    alignment: alignLeft ? Alignment.centerLeft : Alignment.centerRight,
    decoration: BoxDecoration(color: color.withValues(alpha: .16), borderRadius: BorderRadius.circular(14)),
    child: Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        if (!alignLeft)
          Text(
            label,
            style: TextStyle(color: context.pal.ink(color), fontWeight: FontWeight.w600, fontSize: 13),
          ),
        if (!alignLeft) const SizedBox(width: 8),
        Icon(icon, color: context.pal.ink(color), size: 20),
        if (alignLeft) const SizedBox(width: 8),
        if (alignLeft)
          Text(
            label,
            style: TextStyle(color: context.pal.ink(color), fontWeight: FontWeight.w600, fontSize: 13),
          ),
      ],
    ),
  );
}

class _LatencyCell extends StatelessWidget {
  final Latency? latency;

  /// The number alone, without the method's label: on a phone «TCP» on
  /// every row read as noise, with no tooltip to say what it means, and
  /// took the room of the name. A result of a port check or a ping is
  /// marked «≈» there instead.
  final bool bare;

  /// The result is old, or from another network: shown faded.
  final bool stale;
  const _LatencyCell({required this.latency, this.bare = false, this.stale = false});

  /// The failure in a word or two, for the narrow column; the tooltip says
  /// it in full.
  static String _short(Latency l) => switch (l.errorCode) {
    'latency.timeout' => tr('servers.latency.short.timeout'),
    'latency.refused' => tr('servers.latency.short.refused'),
    'latency.no_address' => tr('servers.latency.short.no_address'),
    'latency.port_open' => tr('servers.latency.short.port_open'),
    'latency.failed' => tr('servers.latency.short.failed'),
    _ => tr('servers.latency.none'),
  };

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final l = latency;
    final mono = figures(13.5);
    if (l == null) {
      // Not tested yet. While a test runs the ping button turns; a mark on
      // every server (a spinner per row, a hundred tickers) redrew the whole
      // list every frame of a test and changed every row as it began.
      return Text('—', style: mono.copyWith(color: p.dim));
    }
    final age = l.at == null ? '' : tr('servers.latency.age', {'ago': formatAgo(l.at)});
    Widget faded(Widget w) => stale ? Opacity(opacity: .5, child: w) : w;
    if (!l.ok) {
      final why = [l.errorLabel, if (l.error.isNotEmpty && l.error != l.errorLabel) l.error, if (age.isNotEmpty) age].join('\n');
      return faded(
        Tooltip(
          message: why,
          child: Text(
            _short(l),
            style: mono.copyWith(color: p.errInk, fontSize: 11),
            maxLines: 2,
            overflow: TextOverflow.ellipsis,
          ),
        ),
      );
    }
    final color = p.ink(latencyColor(l.ms, l.method));
    // A port check or a ping says only that the server answers, not that
    // the traffic goes through it: a short label next to the number says so.
    // A test through the server ("proxy") has none.
    final (label, note) = switch (l.method) {
      'tcp' => ('TCP', tr('servers.latency.tcp_note')),
      'icmp' => ('ping', tr('servers.latency.icmp_note')),
      _ => ('', ''),
    };
    final tag = Text(
      label,
      style: TextStyle(fontSize: 10, color: p.muted, fontWeight: FontWeight.w600),
    );
    final text = Text.rich(
      TextSpan(
        style: mono.copyWith(color: color),
        children: [
          if (label.isNotEmpty && bare) const TextSpan(text: '≈'),
          TextSpan(text: tr('servers.ms', {'ms': l.ms})),
          if (label.isNotEmpty && !bare) ...[
            const TextSpan(text: ' '),
            // A phone's long press on the row picks it, so the label has no
            // tooltip there.
            WidgetSpan(
              alignment: PlaceholderAlignment.middle,
              child: isCompact(context) ? tag : Tooltip(message: note, child: tag),
            ),
          ],
        ],
      ),
    );
    final how = [
      switch (l.method) {
        'icmp' => tr('servers.latency.icmp'),
        'tcp' => tr('servers.latency.tcp'),
        _ when l.core.isNotEmpty => tr('servers.latency.core', {'core': coreStyle(l.core).name}),
        _ => '',
      },
      if (age.isNotEmpty) age,
    ].where((t) => t.isNotEmpty).join('\n');
    return faded(how.isEmpty ? text : Tooltip(message: how, child: text));
  }
}

/// A phone's second line of a server: «40 мс · VLESS» (or «VLESS · 40 мс»),
/// the delay in the mono face and its colour, «нет ответа» in red, and the
/// download speed after them when it was measured.
Widget _protoMs(BuildContext context, NodeView n, Latency? l, {required bool msFirst, Color? color, NodeSpeed? speed}) {
  final p = context.pal;
  const size = 11.5;
  final base = TextStyle(fontSize: size, color: p.muted);
  final mono = TextStyle(fontSize: size, fontFamily: monoFont, fontFamilyFallback: monoFallback);
  final proto = TextSpan(text: protocolLabel(n.protocol), style: base);
  const dot = '  ·  ';
  final spans = <InlineSpan>[];
  if (l == null) {
    spans.add(proto);
  } else if (!l.ok) {
    spans.add(
      TextSpan(
        text: tr('servers.latency.none'),
        style: base.copyWith(color: p.errInk),
      ),
    );
  } else {
    final ms = TextSpan(
      text: tr('servers.ms', {'ms': l.ms}),
      style: mono.copyWith(color: color ?? p.ink(l.ms < 200 ? okColor : (l.ms < 500 ? warnColor : errColor))),
    );
    // A port check or a ping says only that the server answers: a short label says so.
    final how = switch (l.method) {
      'tcp' => 'TCP',
      'icmp' => 'ping',
      _ => '',
    };
    final tag = how.isEmpty
        ? null
        : WidgetSpan(
            alignment: PlaceholderAlignment.middle,
            child: Text(
              how,
              style: TextStyle(fontSize: 10, color: p.muted, fontWeight: FontWeight.w600),
            ),
          );
    final gap = TextSpan(text: dot, style: base);
    spans.addAll(msFirst ? [ms, ?(tag == null ? null : gap), ?tag, gap, proto] : [proto, gap, ms, ?(tag == null ? null : TextSpan(text: ' ')), ?tag]);
  }
  if (speed != null && speed.ok) {
    spans.addAll([
      TextSpan(text: dot, style: base),
      TextSpan(
        text: formatMbps(speed.mbps),
        style: mono.copyWith(color: p.ink(speedColor(speed.mbps))),
      ),
    ]);
  }
  return Text.rich(TextSpan(children: spans), maxLines: 1, overflow: TextOverflow.ellipsis);
}

/// «подключён» as a small outlined chip, the table's current row.
class _ConnectedChip extends StatelessWidget {
  final String label;
  final Color color;
  const _ConnectedChip({required this.label, required this.color});

  @override
  Widget build(BuildContext context) => Container(
    padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 3),
    decoration: BoxDecoration(
      borderRadius: BorderRadius.circular(99),
      border: Border.all(color: color.withValues(alpha: .7)),
    ),
    child: Text(
      label.toLowerCase(),
      style: TextStyle(fontSize: 11, fontWeight: FontWeight.w600, color: color),
    ),
  );
}
