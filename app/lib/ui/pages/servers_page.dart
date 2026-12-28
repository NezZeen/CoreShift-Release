import 'dart:async';
import 'dart:collection' show HashMap;
import 'dart:math';

import 'package:flutter/foundation.dart' show listEquals;
import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart' show ScrollCacheExtent;
import 'package:flutter/services.dart';

import '../../api/models.dart';
import '../../l10n/strings.dart' show appLang, tr;
import '../../platform/platform.dart' as platform;
import '../../state/app_state.dart';
import '../../state/errors.dart';
import '../../state/import_link.dart';
import '../announcement.dart';
import '../countries.dart';
import '../qr.dart';
import '../shell.dart';
import 'provider_routing.dart';
import '../support.dart';
import '../theme.dart';
import '../widgets.dart';
import 'server_json.dart';

part 'servers/cards.dart';
part 'servers/nodes.dart';
part 'servers/dialogs.dart';
part 'servers/actions.dart';
part 'servers/picking.dart';
part 'servers/speed.dart';

class ServersPage extends StatefulWidget {
  final AppState state;

  /// Focused by Ctrl+F.
  final FocusNode? searchFocus;
  const ServersPage({super.key, required this.state, this.searchFocus});

  @override
  State<ServersPage> createState() => _ServersPageState();
}

/// A run of rows under one heading: the favourites, a country, a
/// subscription, or the whole list with none.
class _Section {
  final String id;
  final String? title;
  final Widget? leading;
  final List<(Subscription, NodeView)> rows;

  /// Whether the heading folds the rows away.
  final bool collapsible;

  /// Whether each row names its subscription.
  final bool showSub;
  const _Section({required this.id, this.title, this.leading, required this.rows, this.collapsible = false, this.showSub = false});
}

class _ServersPageState extends State<ServersPage> {
  String? subFilter; // null = all subscriptions
  String query = '';

  /// Folded countries and subscriptions; kept, so they stay folded when
  /// the user comes back.
  late final collapsed = <String>{...?(widget.state.prefs['servers_folded'] as List?)?.whereType<String>()};

  AppState get s => widget.state;

  /// Picking servers to remove, as messages are picked in Telegram: a press
  /// held on a row starts it, see servers/picking.dart.
  late final _picking = _Picking(this);

  void _toggle(String id) {
    setState(() => collapsed.contains(id) ? collapsed.remove(id) : collapsed.add(id));
    s.setPref('servers_folded', collapsed.toList());
  }

  @override
  void initState() {
    super.initState();
    _picking.addListener(_picked);
    HardwareKeyboard.instance.addHandler(_picking.onKey);
    if (!s.latencyAutoTested && s.online && !s.testingLatency && s.latency.isEmpty && s.nodeCount > 0) {
      s.latencyAutoTested = true;
      // Not while the page is being built: the test notifies listeners.
      WidgetsBinding.instance.addPostFrameCallback((_) => s.testLatency());
    }
  }

  void _picked() => setState(() {});

  void _clearSearch() => setState(() {
    query = '';
    _search.clear();
  });

  /// Whether the phone's swipe hint shows: on the first visit only, and
  /// until the user swipes, picks or closes it. Seen once it counts as
  /// read ('seen'), so it no longer pushes the servers down the screen on
  /// every visit after; used or closed, the pref is true.
  bool? _hint;
  bool _hintOnce() {
    if (_hint == null) {
      _hint = s.prefs[serverHintPref] == null;
      if (_hint!) WidgetsBinding.instance.addPostFrameCallback((_) => s.setPref(serverHintPref, 'seen'));
    }
    return _hint! && s.prefs[serverHintPref] != true;
  }

  /// The search's text, cleared when the selected server is shown.
  final _search = TextEditingController();

  @override
  void dispose() {
    HardwareKeyboard.instance.removeHandler(_picking.onKey);
    _picking.dispose();
    _search.dispose();
    _scroll.dispose();
    super.dispose();
  }

  /// The selected server, if it is still in its subscription.
  (Subscription, NodeView)? _current() {
    final sub = s.subscriptionById(s.selection.subscription);
    if (sub == null) return null;
    for (final n in sub.nodes) {
      if (s.isSelected(sub, n)) return (sub, n);
    }
    return null;
  }

  /// Scrolls the list to the selected server: the search, the filter or a
  /// folded section that hides it gives way first.
  void _reveal(Subscription sub, NodeView n) {
    setState(() {
      if (subFilter != null && subFilter != sub.id) subFilter = null;
      if (query.isNotEmpty && !_matches(n, sub)) {
        query = '';
        _search.clear();
      }
    });
    final code = countryOf(n.name, n.server) ?? '';
    final homes = {'fav', 'c:$code', 's:${sub.id}', 'all'};
    if (collapsed.any(homes.contains)) {
      setState(() => collapsed.removeAll(homes));
      s.setPref('servers_folded', collapsed.toList());
    }
    _scrollTo(sub, n);
  }

  /// The page's scroll.
  final _scroll = ScrollController();

  /// Scrolls to the row of [n]. Only the rows near the screen are built: one
  /// far from it is first come near by its place among the rows, then
  /// brought into view.
  void _scrollTo(Subscription sub, NodeView n, [int tries = 6]) {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      final row = _picking.rowKey(sub, n).currentContext;
      if (row != null && row.mounted) {
        Scrollable.ensureVisible(row, alignment: .35, duration: const Duration(milliseconds: 300), curve: Curves.easeOutCubic);
        return;
      }
      final i = _picking.indexOf(sub, n);
      if (tries == 0 || i < 0 || !_scroll.hasClients) return;
      final pos = _scroll.position;
      pos.jumpTo((pos.maxScrollExtent * i / max(1, _picking.count - 1)).clamp(pos.minScrollExtent, pos.maxScrollExtent));
      _scrollTo(sub, n, tries - 1);
    });
  }

  /// The rows in the order and groups the user chose: the favourites first,
  /// then by country, or by subscription, or as one list. Sorted, the
  /// servers of several subscriptions make one list; countries keep the
  /// order of their names.
  List<_Section> _sections(List<(Subscription, NodeView)> rows, {required bool multi}) {
    final sort = s.serverSort;
    // While a test runs, the list sorted by ping keeps the order it had when
    // the test began: re-sorted with every few results, rows jumped from
    // under the finger. It sorts anew when the test ends.
    final frozen = sort == 'ping' ? s.latencyFrozen : null;
    Latency? latencyOf(Subscription sub, NodeView n) => frozen != null ? frozen['${sub.id}/${n.fingerprint}'] : s.latencyOf(sub.id, n.fingerprint);
    List<(Subscription, NodeView)> order(List<(Subscription, NodeView)> r) =>
        sortServers(r, sort, latencyOf, speedOf: (sub, n) => s.speedOf(sub.id, n.fingerprint));
    final favs = s.favorites;
    bool isFav((Subscription, NodeView) r) => favs.contains(AppStateServers.key(r.$1.id, r.$2.fingerprint));
    final fav = rows.where(isFav).toList();
    final rest = rows.where((r) => !isFav(r)).toList();
    final out = <_Section>[];
    if (fav.isNotEmpty) {
      out.add(
        _Section(
          id: 'fav',
          title: tr('servers.section.favorites'),
          leading: const SizedBox(width: 26, child: Icon(Icons.star_rounded, size: 19, color: warnColor)),
          rows: order(fav),
          collapsible: true,
          showSub: multi,
        ),
      );
    }
    if (s.serverGroup) {
      final by = <String, List<(Subscription, NodeView)>>{};
      for (final r in rest) {
        (by[countryOf(r.$2.name, r.$2.server) ?? ''] ??= []).add(r);
      }
      final codes = by.keys.toList()
        ..sort((a, b) {
          if (a.isEmpty != b.isEmpty) return a.isEmpty ? 1 : -1;
          return countryName(a).compareTo(countryName(b));
        });
      for (final code in codes) {
        out.add(
          _Section(
            id: 'c:$code',
            title: code.isEmpty ? tr('servers.section.other') : countryName(code),
            leading: CountryBadge(code, width: 26),
            rows: order(by[code]!),
            collapsible: true,
            showSub: multi,
          ),
        );
      }
    } else if (multi && sort == 'sub') {
      for (final sub in s.subscriptions) {
        final mine = rest.where((r) => r.$1.id == sub.id).toList();
        if (mine.isNotEmpty) out.add(_Section(id: 's:${sub.id}', title: sub.displayName, rows: mine, collapsible: true));
      }
    } else if (rest.isNotEmpty) {
      // Under the favourites the rest needs a heading of its own.
      out.add(_Section(id: 'all', title: fav.isEmpty ? null : tr('servers.section.rest'), rows: order(rest), showSub: multi));
    }
    return out;
  }

  @override
  Widget build(BuildContext context) {
    final subs = s.subscriptions;
    if (subFilter != null && s.subscriptionById(subFilter!) == null) subFilter = null;
    final rows = <(Subscription, NodeView)>[
      for (final sub in subs)
        if (subFilter == null || sub.id == subFilter)
          for (final n in sub.nodes)
            if (_matches(n, sub)) (sub, n),
    ];
    final compact = isCompact(context);
    final sections = _sections(rows, multi: subs.length > 1 && subFilter == null);
    final hidden = subs.where((sub) => subFilter == null || sub.id == subFilter).fold(0, (n, sub) => n + sub.hiddenNodes.length);
    final folded = query.isEmpty ? collapsed : const <String>{};
    _picking.listed([
      for (final sec in sections)
        if (!folded.contains(sec.id)) ...sec.rows,
    ]);

    final search = plainScroll(
      TextField(
        controller: _search,
        focusNode: widget.searchFocus,
        onChanged: (v) => setState(() => query = v.trim().toLowerCase()),
        style: TextStyle(fontSize: compact ? 14 : 13),
        decoration: InputDecoration(
          hintText: compact ? tr('servers.search.short') : tr('servers.search.long'),
          prefixIcon: Icon(Icons.search, size: compact ? 20 : 17, color: context.pal.dim),
          prefixIconConstraints: BoxConstraints(minWidth: compact ? 42 : 34),
          // A phone's field: a filled, rounded box.
          filled: compact ? true : null,
          fillColor: compact ? context.pal.bg2 : null,
          enabledBorder: compact
              ? OutlineInputBorder(
                  borderRadius: BorderRadius.circular(12),
                  borderSide: BorderSide(color: context.pal.border),
                )
              : null,
          focusedBorder: compact
              ? OutlineInputBorder(
                  borderRadius: BorderRadius.circular(12),
                  borderSide: BorderSide(color: context.pal.border2),
                )
              : null,
          // A cross to clear it: erasing a word by hand is slow on a phone.
          suffixIcon: query.isEmpty
              ? null
              : Tooltip(
                  message: tr('servers.search.clear'),
                  child: InkResponse(
                    onTap: _clearSearch,
                    radius: 18,
                    child: SizedBox(width: 34, height: 34, child: Icon(Icons.close, size: 17, color: context.pal.dim)),
                  ),
                ),
          suffixIconConstraints: const BoxConstraints(minWidth: 34, minHeight: 34),
        ),
      ),
    );
    // The search finds protocols too, so there is no protocol filter; the
    // fastest server is picked in the home page's quick pick.
    final chips = [
      if (compact) _SortChip(state: s),
      _Chip(label: tr('servers.chip.by_country'), on: s.serverGroup, onTap: () => s.setPref('server_group', !s.serverGroup)),
      // The filter by a subscription: its name, cut short, and a cross after it.
      if (subFilter != null)
        _Chip(label: s.subscriptionById(subFilter!)?.displayName ?? '', on: true, clear: true, maxWidth: 200, onTap: () => setState(() => subFilter = null)),
    ];
    // How to ping is the service's choice: a ping, or a request through the
    // core for a server a ping cannot time.
    // While it runs, the button says how far the test is and stops it: the
    // servers tested keep their new results, the rest their earlier ones.
    final pinging = s.testingLatency;
    final progress = tr('servers.ping.progress', {'done': s.latencyDone, 'total': s.latencyTotal});
    final ping = Btn(
      label: pinging ? progress : tr('servers.ping.check'),
      icon: Icons.speed,
      small: true,
      // The spinner says it runs; a press stops it.
      loading: pinging,
      stoppable: true,
      tooltip: pinging ? tr('servers.ping.stop_tip') : (subFilter == null ? tr('servers.ping.tip_all') : tr('servers.ping.tip_sub')),
      // Not while the speed test downloads: the two would spoil each other.
      onPressed: pinging ? s.stopLatencyTest : (s.testingSpeed ? null : () => s.testLatency(subFilter)),
    );

    // The back gesture, like Esc, ends the picking before it leaves.
    return PopScope(
      canPop: !_picking.active,
      onPopInvokedWithResult: (didPop, _) {
        if (!didPop) _picking.cancel();
      },
      child: _page(context, compact: compact, subs: subs, search: search, chips: chips, ping: ping, rows: rows, sections: sections, hidden: hidden),
    );
  }

  Widget _page(
    BuildContext context, {
    required bool compact,
    required List<Subscription> subs,
    required Widget search,
    required List<Widget> chips,
    required Btn ping,
    required List<(Subscription, NodeView)> rows,
    required List<_Section> sections,
    required int hidden,
  }) {
    final header = PageHeader(
      tr('servers.title'),
      subtitle: tr(touchScreen ? 'servers.subtitle.touch' : 'servers.subtitle'),
      actions: [
        if (subs.any((x) => !x.isLocal))
          Btn(
            label: compact ? null : tr('servers.refresh_all'),
            icon: Icons.refresh,
            tooltip: compact ? tr('servers.refresh_subs') : null,
            loading: s.refreshing.isNotEmpty,
            onPressed: s.refreshAll,
          ),
        // Without subscriptions the page's own button is the one.
        if (subs.isNotEmpty)
          if (compact)
            _RoundAdd(onTap: () => showAddSubscription(context, s))
          else
            Btn(label: tr('servers.add'), icon: Icons.add, kind: BtnKind.primary, onPressed: () => showAddSubscription(context, s)),
      ],
    );
    // The servers are dragged by a mouse too, not only wheeled or scrolled
    // by the bar. The page is PageFrame made of slivers: only the rows on
    // the screen, and some past its edges, are built and laid out.
    return ScrollConfiguration(
      behavior: const DragScrollBehavior(),
      child: Scrollbar(
        controller: _scroll,
        child: CustomScrollView(
          controller: _scroll,
          // Rows built past the screen's edges, ready when scrolled to or
          // passed by a drag that picks; of a list of hundreds, only those
          // around what is shown.
          scrollCacheExtent: const ScrollCacheExtent.pixels(1500),
          slivers: [
            SliverLayoutBuilder(
              builder: (context, c) {
                // As PageFrame: its padding, and at most 1180 points wide in
                // the middle.
                final pad = compact ? const EdgeInsets.fromLTRB(16, 16, 16, 28) : const EdgeInsets.fromLTRB(32, 28, 32, 40);
                final side = max(0.0, (c.crossAxisExtent - pad.horizontal - 1180) / 2);
                final width = c.crossAxisExtent - pad.horizontal - 2 * side;
                return SliverPadding(
                  padding: pad.add(EdgeInsets.symmetric(horizontal: side)) as EdgeInsets,
                  sliver: SliverMainAxisGroup(
                    slivers: [
                      SliverToBoxAdapter(child: header),
                      if (subs.isEmpty)
                        SliverToBoxAdapter(child: _EmptySubs(onAdd: () => showAddSubscription(context, s)))
                      else
                        _subsAndServers(
                          context,
                          width: width,
                          compact: compact,
                          subs: subs,
                          list: _serverList(
                            context,
                            compact: compact,
                            search: search,
                            chips: chips,
                            ping: ping,
                            rows: rows,
                            sections: sections,
                            hidden: hidden,
                          ),
                        ),
                    ],
                  ),
                );
              },
            ),
          ],
        ),
      ),
    );
  }

  /// The subscriptions' cards and, beside them or above them, the servers
  /// ([list], a sliver).
  Widget _subsAndServers(BuildContext context, {required double width, required bool compact, required List<Subscription> subs, required Widget list}) {
    Widget card(Subscription sub) =>
        _SubCard(state: s, sub: sub, selected: subFilter == sub.id, onTap: () => setState(() => subFilter = subFilter == sub.id ? null : sub.id));
    // A wide window: the subscriptions as a column beside the servers, like
    // folders beside their files.
    if (!compact && width >= 940) {
      return SliverCrossAxisGroup(
        slivers: [
          SliverConstrainedCrossAxis(
            maxExtent: 330,
            sliver: SliverToBoxAdapter(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  for (final (i, sub) in subs.indexed) ...[if (i > 0) const SizedBox(height: 12), card(sub)],
                  if (subs.length > 1) ...[
                    const SizedBox(height: 10),
                    Text(
                      subFilter == null ? tr('servers.hint.filter') : tr('servers.hint.filter_off'),
                      style: TextStyle(fontSize: 11.5, color: context.pal.dim),
                    ),
                  ],
                ],
              ),
            ),
          ),
          const SliverConstrainedCrossAxis(maxExtent: 20, sliver: SliverToBoxAdapter(child: SizedBox.shrink())),
          SliverCrossAxisExpanded(flex: 1, sliver: list),
        ],
      );
    }
    final Widget top;
    if (compact) {
      // A phone: the subscriptions side by side, swiped through, so the
      // servers start high on the screen.
      top = Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (subs.length == 1)
            card(subs.single)
          else
            _SubCarousel(
              // The ones in trouble first: one out of sight past the edge
              // would go unnoticed.
              subs: [...subs.where(subTrouble), ...subs.where((x) => !subTrouble(x))],
              width: min(300, width - 44),
              card: card,
            ),
          const SizedBox(height: 14),
        ],
      );
    } else {
      final cols = (width / 272).floor().clamp(1, 4);
      final w = (width - 12 * (cols - 1)) / cols;
      top = Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Wrap(
            spacing: 12,
            runSpacing: 12,
            children: [for (final sub in subs) SizedBox(width: w, child: card(sub))],
          ),
          const SizedBox(height: 18),
        ],
      );
    }
    return SliverMainAxisGroup(
      slivers: [
        SliverToBoxAdapter(child: top),
        list,
      ],
    );
  }

  /// The search, the filters and the servers.
  Widget _serverList(
    BuildContext context, {
    required bool compact,
    required Widget search,
    required List<Widget> chips,
    required Btn ping,
    required List<(Subscription, NodeView)> rows,
    required List<_Section> sections,
    required int hidden,
  }) {
    final current = _current();
    // The orders as chips like «По странам» beside them, not a segmented
    // box of their own.
    const sortTips = {'ping': 'servers.sort.tip.ping', 'speed': 'servers.sort.tip.speed'};
    final sortChips = [
      for (final (v, label) in [
        ('sub', 'servers.sort.sub'),
        ('ping', 'servers.sort.ping'),
        if (s.speedSupported) ('speed', 'servers.sort.speed'),
        ('name', 'servers.sort.name'),
      ])
        Tooltip(
          message: sortTips[v] == null ? '' : tr(sortTips[v]!),
          child: _Chip(label: tr(label), on: s.serverSort == v, onTap: () => s.setPref('server_sort', v)),
        ),
    ];
    final sort = Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        for (final (i, c) in sortChips.indexed) ...[if (i > 0) const SizedBox(width: 6), c],
      ],
    );
    // The download speed of the servers shown: a button that becomes the
    // way to stop the test while it runs.
    final testing = s.testingSpeed;
    final speed = !s.speedSupported
        ? null
        : Btn(
            label: compact ? null : (testing ? tr('servers.speed.stop') : tr('servers.speed.button')),
            icon: testing ? Icons.stop_rounded : Icons.download_rounded,
            small: !compact,
            tooltip: testing ? tr('servers.speed.stop_tip') : tr('servers.speed.start_tip', {'n': rows.length}),
            onPressed: testing ? s.stopNodeSpeed : (s.testingLatency ? null : () => _startSpeedTest(context, s, rows)),
          );
    final Widget toolbar;
    if (compact) {
      // A phone: the search, and one named button for the checks, which
      // offers the ping and the speed (two icons side by side were taken
      // one for the other, and named they left no room to type); then the
      // filters.
      final check = s.testingLatency
          ? Btn(label: ping.label, icon: ping.icon, tooltip: ping.tooltip, loading: true, stoppable: true, onPressed: ping.onPressed)
          : speed == null
          ? Btn(label: tr('servers.ping.short'), icon: ping.icon, tooltip: ping.tooltip, loading: ping.loading, onPressed: ping.onPressed)
          : testing
          ? Btn(icon: Icons.stop_rounded, label: tr('servers.check.stop'), tooltip: speed.tooltip, onPressed: speed.onPressed)
          : _CheckMenu(ping: ping, speed: speed);
      // In large type the button left the search a letter, «П…», and ran
      // past the edge: it goes under the search then.
      final stacked = MediaQuery.sizeOf(context).width < scaledWidth(context, 260);
      toolbar = Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (stacked) ...[
            search,
            const SizedBox(height: 8),
            Align(alignment: Alignment.centerLeft, child: check),
          ] else
            Row(
              children: [
                Expanded(child: search),
                const SizedBox(width: 8),
                check,
              ],
            ),
          const SizedBox(height: 10),
          // A second line rather than past the edge: the filter came last.
          Wrap(spacing: 6, runSpacing: 8, children: chips),
        ],
      );
    } else {
      // The order, the grouping and the ping beside the search; under
      // it when the list is too narrow for them all.
      toolbar = LayoutBuilder(
        builder: (context, c) {
          final filters = [
            sort,
            for (final ch in chips) ...[const SizedBox(width: 10), ch],
          ];
          // A subscription's filter takes room of its own: beside the
          // search only in a wide window.
          if (c.maxWidth >= scaledWidth(context, subFilter == null ? 860 : 1080)) {
            return Row(
              children: [
                Expanded(child: search),
                const SizedBox(width: 10),
                ...filters,
                const SizedBox(width: 10),
                ping,
                if (speed != null) ...[const SizedBox(width: 8), speed],
              ],
            );
          }
          return Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              // In large type the buttons go under the search, not past the
              // window's edge.
              if (c.maxWidth < scaledWidth(context, 440)) ...[
                search,
                const SizedBox(height: 10),
                Wrap(spacing: 8, runSpacing: 8, children: [ping, ?speed]),
              ] else
                Row(
                  children: [
                    Expanded(child: search),
                    const SizedBox(width: 10),
                    ping,
                    if (speed != null) ...[const SizedBox(width: 8), speed],
                  ],
                ),
              const SizedBox(height: 10),
              // On a second line when they do not fit: scrolled sideways,
              // the filter at their end was cut by the window's edge.
              Wrap(spacing: 6, runSpacing: 8, crossAxisAlignment: WrapCrossAlignment.center, children: [...sortChips, ...chips]),
            ],
          );
        },
      );
    }
    return SliverMainAxisGroup(
      slivers: [
        SliverToBoxAdapter(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              // While servers are picked their bar takes the toolbar's place,
              // at its height: the rows under the finger must not move.
              Stack(
                children: [
                  Visibility(visible: !_picking.active, maintainSize: true, maintainAnimation: true, maintainState: true, child: toolbar),
                  if (_picking.active)
                    Positioned.fill(
                      child: _PickBar(picking: _picking, compact: compact),
                    ),
                ],
              ),
              if (testing) ...[const SizedBox(height: 10), _SpeedBar(state: s)],
              if (compact && rows.isNotEmpty && _hintOnce()) _SwipeHint(onClose: () => s.setPref(serverHintPref, true)),
              // Kept while picking, only idle: gone, it would move the rows
              // under the finger.
              if (current != null) ...[
                const SizedBox(height: 12),
                IgnorePointer(
                  ignoring: _picking.active,
                  child: _CurrentBar(
                    state: s,
                    sub: current.$1,
                    node: current.$2,
                    showSub: s.subscriptions.length > 1,
                    onShow: () => _reveal(current.$1, current.$2),
                  ),
                ),
              ],
              const SizedBox(height: 12),
            ],
          ),
        ),
        // Each row is a layer of its own (the list's): the spinner of the
        // ping button, the toasts or a hover elsewhere redraw the toolbar,
        // not the rows.
        _NodeTable(
          state: s,
          sections: sections,
          // A search shows what it found, folded or not.
          collapsed: query.isEmpty ? collapsed : const {},
          onToggle: _toggle,
          picking: _picking,
          // A server's place in its subscription. Where several
          // subscriptions make one list, sorted or by country, the numbers
          // repeated («1» at two servers) and read as a rank.
          numbers: s.subscriptions.length == 1 || subFilter != null || (s.serverSort == 'sub' && !s.serverGroup),
          resetLabel: query.isNotEmpty ? tr('servers.search.reset') : tr('servers.filter.reset'),
          onReset: query.isNotEmpty ? _clearSearch : (subFilter != null ? () => setState(() => subFilter = null) : null),
        ),
        if (hidden > 0)
          SliverToBoxAdapter(
            child: _HiddenFooter(
              count: hidden,
              onShow: () => showHiddenServers(context, s, scope: subFilter),
            ),
          ),
      ],
    );
  }

  bool _matches(NodeView n, Subscription sub) {
    if (query.isEmpty) return true;
    final code = countryOf(n.name, n.server);
    return n.name.toLowerCase().contains(query) ||
        n.server.toLowerCase().contains(query) ||
        protocolLabel(n.protocol).toLowerCase().contains(query) ||
        n.protocol.toLowerCase().contains(query) ||
        (query == 'hy2' && n.protocol == 'hysteria2') ||
        (query == 'ss' && n.protocol == 'shadowsocks') ||
        (code != null && (code.toLowerCase() == query || countryName(code).toLowerCase().contains(query))) ||
        sub.displayName.toLowerCase().contains(query);
  }
}

/// "5 серверов" / "5 servers", with the plural of the language.
String serversCount(int n) => tr('servers.count', {'n': n});
