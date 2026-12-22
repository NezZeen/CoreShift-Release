part of '../servers_page.dart';

class _Chip extends StatelessWidget {
  final String label;
  final bool on;
  final VoidCallback onTap;
  final IconData? icon;

  /// A cross after the label that clears what the chip chose: a
  /// subscription's filter.
  final bool clear;

  /// The widest the chip grows; a longer label ends in «…».
  final double? maxWidth;
  const _Chip({required this.label, required this.on, required this.onTap, this.icon, this.clear = false, this.maxWidth});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final compact = isCompact(context);
    return MouseRegion(
      cursor: SystemMouseCursors.click,
      child: GestureDetector(
        onTap: onTap,
        child: Container(
          constraints: maxWidth == null ? null : BoxConstraints(maxWidth: maxWidth!),
          padding: EdgeInsets.fromLTRB(compact ? 14 : 12, compact ? 8 : 5, clear ? 8 : (compact ? 14 : 12), compact ? 8 : 5),
          decoration: BoxDecoration(
            color: on ? p.text : p.surface2,
            borderRadius: BorderRadius.circular(99),
            border: Border.all(color: on ? p.text : (compact ? Colors.transparent : p.border)),
          ),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              if (icon != null) ...[Icon(icon, size: 14, color: on ? p.bg : p.muted), const SizedBox(width: 5)],
              Flexible(
                child: Text(
                  label,
                  style: TextStyle(fontSize: compact ? 13 : 12, fontWeight: on ? FontWeight.w600 : FontWeight.w500, color: on ? p.bg : p.muted),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                ),
              ),
              if (clear) ...[const SizedBox(width: 6), Icon(Icons.close, size: 14, color: on ? p.bg : p.muted)],
            ],
          ),
        ),
      ),
    );
  }
}

/// A phone's way to order the servers: a chip naming the order, which opens
/// the same three choices the desktop shows side by side.
class _SortChip extends StatelessWidget {
  final AppState state;
  const _SortChip({required this.state});

  @override
  Widget build(BuildContext context) {
    final sort = state.serverSort;
    final orders = [
      ('sub', 'servers.sort.sub'),
      ('ping', 'servers.sort.ping'),
      if (state.speedSupported) ('speed', 'servers.sort.speed'),
      ('name', 'servers.sort.name'),
    ];
    return PopupMenuButton<String>(
      tooltip: tr('servers.sort.menu'),
      onSelected: (v) => state.setPref('server_sort', v),
      position: PopupMenuPosition.under,
      itemBuilder: (_) => [for (final (v, title) in orders) CheckedPopupMenuItem(value: v, checked: sort == v, child: Text(tr(title)))],
      child: IgnorePointer(
        child: _Chip(label: tr(orders.firstWhere((e) => e.$1 == sort).$2), icon: Icons.swap_vert, on: sort != 'sub', onTap: () {}),
      ),
    );
  }
}

/// A phone's «add a subscription»: a round amber button in the header.
class _RoundAdd extends StatelessWidget {
  final VoidCallback onTap;
  const _RoundAdd({required this.onTap});

  @override
  Widget build(BuildContext context) => Tooltip(
    message: tr('servers.add'),
    child: Material(
      color: accent,
      shape: const CircleBorder(),
      child: InkWell(
        customBorder: const CircleBorder(),
        onTap: onTap,
        child: const SizedBox(width: 40, height: 40, child: Icon(Icons.add, size: 22, color: onAccent)),
      ),
    ),
  );
}

/// The servers' table when the search or the filter leaves none: says so,
/// with the way back to all of them.
class _NothingFound extends StatelessWidget {
  final String reset;
  final VoidCallback? onReset;
  const _NothingFound({required this.reset, required this.onReset});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    return Padding(
      padding: const EdgeInsets.all(30),
      child: Center(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Text(tr('servers.table.empty'), style: TextStyle(color: p.dim)),
            if (onReset != null) ...[const SizedBox(height: 12), Btn(label: reset, icon: Icons.close, small: true, onPressed: onReset)],
          ],
        ),
      ),
    );
  }
}

class _EmptySubs extends StatelessWidget {
  final VoidCallback onAdd;
  const _EmptySubs({required this.onAdd});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    return Panel(
      padding: const EdgeInsets.symmetric(vertical: 48, horizontal: 24),
      child: Column(
        children: [
          Icon(Icons.cloud_download_outlined, size: 40, color: p.dim),
          const SizedBox(height: 14),
          Text(tr('servers.empty.title'), style: dialogTitle),
          const SizedBox(height: 6),
          Text(
            tr('servers.empty.text'),
            textAlign: TextAlign.center,
            style: TextStyle(color: p.muted),
          ),
          const SizedBox(height: 18),
          Btn(label: tr('servers.add'), icon: Icons.add, kind: BtnKind.primary, onPressed: onAdd),
        ],
      ),
    );
  }
}

class _SubCard extends StatelessWidget {
  final AppState state;
  final Subscription sub;
  final bool selected;
  final VoidCallback onTap;
  const _SubCard({required this.state, required this.sub, required this.selected, required this.onTap});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final i = sub.info;
    final refreshing = state.refreshing.contains(sub.id);
    final daysLeft = i.expire == null ? null : subscriptionDaysLeft(i.expire!);
    final expired = i.expire != null && i.expire!.isBefore(DateTime.now());
    final expiresSoon = daysLeft != null && daysLeft <= 7;
    final compact = isCompact(context);
    return Panel(
      padding: compact ? const EdgeInsets.fromLTRB(14, 4, 4, 12) : const EdgeInsets.fromLTRB(16, 12, 8, 14),
      borderColor: selected ? accent : null,
      color: selected ? accent.withValues(alpha: .07) : null,
      onTap: onTap,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          LayoutBuilder(
            builder: (context, c) {
              // The name comes first: the support chip keeps its word only
              // while the whole name fits beside it, the logo alone otherwise.
              final name = TextPainter(
                text: TextSpan(text: sub.displayName, style: display(16)),
                textScaler: MediaQuery.textScalerOf(context),
                maxLines: 1,
                textDirection: TextDirection.ltr,
              )..layout();
              final besides = 48 + (i.supportUrl.isEmpty ? 0 : 116) + (i.webPageUrl.isEmpty ? 0 : 40);
              final iconOnly = name.width + besides > c.maxWidth;
              name.dispose();
              return Row(
                children: [
                  Expanded(
                    child: Text(sub.displayName, style: display(16), overflow: TextOverflow.ellipsis),
                  ),
                  // The panel's support-url header: its support chat.
                  if (i.supportUrl.isNotEmpty) ...[
                    const SizedBox(width: 8),
                    SupportButton(state: state, url: i.supportUrl, urgent: expired || sub.lastError.isNotEmpty, iconOnly: iconOnly),
                    const SizedBox(width: 4),
                  ],
                  // The profile-web-page-url header: the subscription's page.
                  if (i.webPageUrl.isNotEmpty) ...[
                    SizedBox(width: i.supportUrl.isEmpty ? 8 : 4),
                    SiteButton(state: state, url: i.webPageUrl, iconOnly: true),
                    const SizedBox(width: 4),
                  ],
                  if (refreshing) const SizedBox(width: 14, height: 14, child: CircularProgressIndicator(strokeWidth: 2)),
                  _SubMenu(state: state, sub: sub),
                ],
              );
            },
          ),
          // Where the servers come from and how fresh they are: «обновлено
          // 12 мин назад» on every card, with a term or without. A phone
          // leaves the panel's address out.
          if (sub.lastError.isEmpty || sub.isLocal)
            Padding(
              padding: const EdgeInsets.only(right: 8),
              child: Text.rich(
                TextSpan(
                  children: [
                    // A locked subscription has no address to show.
                    if (!sub.locked && (!compact || sub.isLocal))
                      TextSpan(
                        text: sub.isLocal ? tr('servers.sub.pasted') : sub.host,
                        style: const TextStyle(fontFamily: monoFont, fontFamilyFallback: monoFallback),
                      ),
                    if (!compact && !sub.isLocal && !sub.locked) const TextSpan(text: '  ·  '),
                    if (!sub.isLocal) TextSpan(text: tr('servers.sub.updated', {'ago': formatAgo(sub.updatedAt)})),
                  ],
                ),
                style: TextStyle(fontSize: 12, color: p.dim),
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
              ),
            )
          else
            // The last refresh failed: said on the card, not in a tooltip a
            // phone cannot open, with the way to try again.
            _StaleNote(state: state, sub: sub, refreshing: refreshing),
          if (sub.locked) _LockedNote(),
          // Edits of JSON whose server the panel no longer sends.
          for (final e in sub.lostEdits) _LostEditNote(state: state, sub: sub, edit: e),
          if (sub.auto.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(top: 4, right: 8),
              child: Row(
                children: [
                  Icon(Icons.swap_horiz, size: 14, color: p.dim),
                  const SizedBox(width: 6),
                  Expanded(
                    child: Text(
                      tr('servers.sub.auto', {'servers': serversCount(sub.auto.length)}),
                      style: TextStyle(fontSize: 12, color: p.dim),
                      overflow: TextOverflow.ellipsis,
                    ),
                  ),
                ],
              ),
            ),
          if (compact)
            _compactFacts(context, expired: expired, daysLeft: daysLeft)
          else
            Padding(
              padding: const EdgeInsets.only(right: 8),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  SizedBox(height: compact ? 4 : 12),
                  // What the panel says about the subscription: the traffic
                  // on the left, how long it lasts on the right.
                  Row(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Expanded(
                        flex: 3,
                        child: _Fact(
                          label: i.total > 0 ? tr('servers.sub.traffic') : (i.used > 0 ? tr('servers.sub.used') : tr('servers.sub.servers')),
                          value: i.total > 0 || i.used > 0 ? formatQuota(i.used) : '${sub.nodes.length}',
                          note: i.total > 0 ? tr('servers.sub.of_total', {'total': formatQuota(i.total)}) : (i.used > 0 ? tr('servers.sub.no_limit') : ''),
                          color: i.total > 0 && i.used / i.total > .9 ? errColor : null,
                          progress: i.total > 0 ? (i.used / i.total).clamp(0, 1).toDouble() : null,
                        ),
                      ),
                      const SizedBox(width: 14),
                      Expanded(
                        flex: 2,
                        child: i.expire != null
                            ? _Fact(
                                label: expired ? tr('servers.sub.expired') : tr('servers.sub.left'),
                                value: expired
                                    ? formatDate(i.expire!)
                                    : (daysLeft! < 1 ? tr('servers.sub.less_than_day') : tr('servers.sub.days', {'n': daysLeft})),
                                note: expired ? tr('servers.sub.renew') : tr('servers.sub.until', {'date': formatDate(i.expire!)}),
                                color: expired ? errColor : (expiresSoon ? warnColor : null),
                              )
                            : _Fact(
                                label: tr('servers.sub.term'),
                                value: tr('servers.sub.forever'),
                                note: sub.isLocal ? '' : tr('servers.sub.updated', {'ago': formatAgo(sub.updatedAt)}),
                              ),
                      ),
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

/// «Сервера больше нет в подписке»: the user's own JSON of a server that the
/// panel stopped sending, with the way to delete it. It comes back by itself
/// if the server does.
class _LostEditNote extends StatelessWidget {
  final AppState state;
  final Subscription sub;
  final LostEdit edit;
  const _LostEditNote({required this.state, required this.sub, required this.edit});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    return Padding(
      key: ValueKey('lost-edit/${edit.name}/${edit.core}'),
      padding: const EdgeInsets.only(top: 4, right: 8),
      child: Row(
        children: [
          Icon(Icons.edit_off_outlined, size: 14, color: p.warnInk),
          const SizedBox(width: 6),
          Expanded(
            child: Text(
              tr('servers.json.lost', {'name': cleanNodeName(edit.name), 'core': coreStyle(edit.core).name}),
              style: TextStyle(fontSize: 12, color: p.muted),
              maxLines: 2,
              overflow: TextOverflow.ellipsis,
            ),
          ),
          TextButton(
            onPressed: () => state.dropLostEdit(sub, edit),
            style: TextButton.styleFrom(foregroundColor: p.errInk, minimumSize: const Size(0, 30), padding: const EdgeInsets.symmetric(horizontal: 8)),
            child: Text(tr('servers.json.lost.delete'), style: const TextStyle(fontSize: 12.5)),
          ),
        ],
      ),
    );
  }
}

/// «Настройки скрыты провайдером» with a lock: under a locked subscription's
/// name, where its address would be.
class _LockedNote extends StatelessWidget {
  const _LockedNote();

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    return Padding(
      padding: const EdgeInsets.only(top: 2, right: 8),
      child: Row(
        children: [
          Icon(Icons.lock_outline, size: 13, color: p.dim),
          const SizedBox(width: 5),
          Expanded(
            child: Text(
              tr('servers.locked.label'),
              style: TextStyle(fontSize: 12, color: p.dim),
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
            ),
          ),
        ],
      ),
    );
  }
}

/// A phone's facts about a subscription on one line, «142 ГБ из 500 ГБ · 47 дн.
/// · обновлено 9 мин назад», and a thin bar of the traffic used.
extension _CompactFacts on _SubCard {
  Widget _compactFacts(BuildContext context, {required bool expired, required int? daysLeft}) {
    final p = context.pal;
    final i = sub.info;
    final String term;
    if (i.expire == null) {
      term = tr('servers.sub.forever');
    } else if (expired) {
      term = '${tr('servers.sub.expired')} ${formatDate(i.expire!)}';
    } else {
      term = daysLeft! < 1 ? tr('servers.sub.less_than_day') : tr('servers.sub.days', {'n': daysLeft});
    }
    final parts = [
      if (i.total > 0)
        '${formatQuota(i.used)} ${tr('servers.sub.of_total', {'total': formatQuota(i.total)})}'
      else if (i.used > 0)
        '${formatQuota(i.used)} · ${tr('servers.sub.no_limit')}'
      else
        serversCount(sub.nodes.length),
      term,
      if (!sub.isLocal) tr('servers.sub.updated', {'ago': formatAgo(sub.updatedAt)}),
    ];
    final used = i.total > 0 ? (i.used / i.total).clamp(0, 1).toDouble() : null;
    return Padding(
      padding: const EdgeInsets.only(right: 10, top: 2),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            parts.join(' · '),
            style: TextStyle(fontSize: 12, color: expired ? p.errInk : p.muted),
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
          ),
          if (used != null) ...[
            const SizedBox(height: 8),
            ClipRRect(
              borderRadius: BorderRadius.circular(9),
              child: LinearProgressIndicator(value: used, minHeight: 4, backgroundColor: p.surface3, color: used > .9 ? errColor : accent),
            ),
          ],
        ],
      ),
    );
  }
}

/// «Не обновляется 9 дн.: …» and «Повторить», on the card of a subscription
/// whose last refresh failed: its servers may no longer work.
class _StaleNote extends StatelessWidget {
  final AppState state;
  final Subscription sub;
  final bool refreshing;
  const _StaleNote({required this.state, required this.sub, required this.refreshing});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final ink = p.ink(warnColor);
    final at = sub.updatedAt;
    final days = at == null ? 0 : DateTime.now().difference(at).inDays;
    final head = days >= 1 ? tr('servers.sub.stale_days', {'n': days}) : tr('servers.sub.stale');
    return Padding(
      padding: const EdgeInsets.only(top: 4, right: 8),
      child: Container(
        padding: const EdgeInsets.fromLTRB(10, 6, 4, 6),
        decoration: BoxDecoration(
          color: warnColor.withValues(alpha: .1),
          borderRadius: BorderRadius.circular(8),
          border: Border.all(color: ink.withValues(alpha: .45)),
        ),
        child: Row(
          children: [
            Icon(Icons.error_outline, size: 16, color: ink),
            const SizedBox(width: 8),
            // Cut to three lines; a tap shows the reason whole.
            Expanded(
              child: Tooltip(
                message: humanError(sub.lastError),
                child: MouseRegion(
                  cursor: SystemMouseCursors.click,
                  child: GestureDetector(
                    behavior: HitTestBehavior.opaque,
                    onTap: () => showErrorDetails(context, text: humanError(sub.lastError), raw: sub.lastError),
                    child: Text.rich(
                      TextSpan(
                        children: [
                          TextSpan(
                            text: '$head ',
                            style: const TextStyle(fontWeight: FontWeight.w600),
                          ),
                          TextSpan(text: humanError(sub.lastError)),
                        ],
                      ),
                      style: TextStyle(fontSize: 12, color: ink, height: 1.3),
                      maxLines: 3,
                      overflow: TextOverflow.ellipsis,
                    ),
                  ),
                ),
              ),
            ),
            const SizedBox(width: 4),
            // A phone's card is narrow: the button as an icon leaves the
            // reason its room.
            Btn(
              label: isCompact(context) ? null : tr('servers.sub.retry'),
              icon: isCompact(context) ? Icons.refresh : null,
              tooltip: isCompact(context) ? tr('servers.sub.retry') : null,
              small: true,
              kind: BtnKind.ghost,
              loading: refreshing,
              onPressed: () => state.refreshSubscription(sub.id),
            ),
          ],
        ),
      ),
    );
  }
}

/// One fact about a subscription: a caption, the value, a note, and for
/// the traffic how much of it is used.
class _Fact extends StatelessWidget {
  final String label;
  final String value;
  final String note;
  final Color? color;
  final double? progress;

  const _Fact({required this.label, required this.value, this.note = '', this.color, this.progress});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(label, style: TextStyle(fontSize: 11, color: p.dim)),
        const SizedBox(height: 2),
        Text.rich(
          TextSpan(
            children: [
              TextSpan(
                text: value,
                style: figures(17, weight: FontWeight.w600, color: color == null ? p.text : p.ink(color!)),
              ),
              if (note.isNotEmpty && progress != null)
                TextSpan(
                  text: ' $note',
                  style: TextStyle(fontSize: 12, color: p.muted),
                ),
            ],
          ),
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
        ),
        if (progress != null) ...[
          const SizedBox(height: 6),
          ClipRRect(
            borderRadius: BorderRadius.circular(9),
            child: LinearProgressIndicator(value: progress, minHeight: 5, backgroundColor: p.surface3, color: color ?? accent),
          ),
        ],
        if (note.isNotEmpty && progress == null)
          Text(
            note,
            style: TextStyle(fontSize: 11.5, color: p.muted),
            // A longer note, such as "обновлено только что", wraps rather
            // than being cut off.
            maxLines: 2,
            overflow: TextOverflow.ellipsis,
          ),
      ],
    );
  }
}

class _SubMenu extends StatelessWidget {
  final AppState state;
  final Subscription sub;
  const _SubMenu({required this.state, required this.sub});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    return PopupMenuButton<String>(
      tooltip: tr('servers.sub.actions'),
      icon: Icon(Icons.more_vert, size: 18, color: p.muted),
      padding: EdgeInsets.zero,
      constraints: const BoxConstraints(minWidth: 180),
      onSelected: (v) async {
        switch (v) {
          case 'refresh':
            state.refreshSubscription(sub.id);
          case 'rename':
            final name = await _askText(context, tr('servers.sub.rename'), sub.name.isEmpty ? sub.displayName : sub.name);
            if (name != null) state.renameSubscription(sub.id, name);
          case 'provider':
            await showProviderRouting(context, state, sub.id);
          case 'qr':
            final url = await state.subscriptionUrl(sub.id);
            if (url != null && context.mounted) await showSubscriptionQr(context, sub, url);
          case 'delete':
            // The selected server goes with it: said before, not found after.
            final chosen = sub.id == state.selection.subscription ? sub.nodes.where((n) => state.isSelected(sub, n)).firstOrNull : null;
            final text = [
              tr('servers.sub.delete_text'),
              if (chosen != null) tr('servers.sub.delete_selected', {'name': cleanNodeName(chosen.name)}),
            ].join('\n\n');
            if (await _confirm(context, tr('servers.sub.delete_title', {'name': sub.displayName}), text)) {
              state.removeSubscriptionLater(sub.id);
            }
        }
      },
      itemBuilder: (context) => [
        if (!sub.isLocal) _item('refresh', Icons.refresh, tr('servers.sub.refresh')),
        _item('rename', Icons.edit_outlined, tr('servers.sub.rename')),
        if (sub.provider != null) _item('provider', Icons.alt_route, tr('provider.menu')),
        // The link of a locked subscription is not given out: no QR code.
        if (!sub.isLocal && !sub.locked) _item('qr', Icons.qr_code_2, platform.isAndroid ? tr('servers.sub.qr_android') : tr('servers.sub.qr_desktop')),
        _item('delete', Icons.delete_outline, tr('servers.sub.delete'), color: errColor),
      ],
    );
  }

  PopupMenuItem<String> _item(String v, IconData icon, String label, {Color? color}) => PopupMenuItem(
    value: v,
    height: 38,
    child: Row(
      children: [
        Icon(icon, size: 16, color: color),
        const SizedBox(width: 10),
        Text(label, style: TextStyle(color: color)),
      ],
    ),
  );
}

/// The selected server above the list, wherever the list is scrolled or
/// folded: green and "Сейчас" once connected, amber while chosen or
/// connecting. A tap shows it in the list.
class _CurrentBar extends StatelessWidget {
  final AppState state;
  final Subscription sub;
  final NodeView node;
  final bool showSub;
  final VoidCallback onShow;
  const _CurrentBar({required this.state, required this.sub, required this.node, required this.showSub, required this.onShow});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final compact = isCompact(context);
    final connected = state.status.state == ConnState.connected;
    final color = connected ? okColor : accent;
    final ink = p.ink(color);
    final label = connected ? tr('servers.current.now') : (state.status.active ? tr('servers.current.connecting') : tr('servers.current.selected'));
    if (compact) {
      // A phone: the word over the name, the protocol and the delay under
      // it, a check once connected.
      final l = state.latencyOf(sub.id, node.fingerprint);
      return Material(
        color: Colors.transparent,
        child: InkWell(
          onTap: onShow,
          borderRadius: BorderRadius.circular(14),
          child: Ink(
            padding: const EdgeInsets.fromLTRB(12, 8, 6, 8),
            decoration: BoxDecoration(
              color: color.withValues(alpha: .12),
              borderRadius: BorderRadius.circular(14),
              border: Border.all(color: color.withValues(alpha: .45)),
            ),
            child: Row(
              children: [
                CountryBadge(countryOf(node.name, node.server), width: 32),
                const SizedBox(width: 10),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Text(
                        label,
                        style: TextStyle(fontSize: 11, fontWeight: FontWeight.w600, color: ink),
                      ),
                      Text(
                        cleanNodeName(node.name),
                        style: const TextStyle(fontWeight: FontWeight.w700),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                      ),
                      _protoMs(context, node, l, msFirst: false, color: ink),
                    ],
                  ),
                ),
                if (connected)
                  const Padding(
                    padding: EdgeInsets.all(10),
                    child: Icon(Icons.check_circle, size: 22, color: okColor),
                  )
                else
                  Btn(icon: Icons.my_location, small: true, tooltip: tr('servers.current.show_tip'), onPressed: onShow),
              ],
            ),
          ),
        ),
      );
    }
    return Material(
      color: Colors.transparent,
      child: InkWell(
        onTap: onShow,
        borderRadius: BorderRadius.circular(10),
        child: Ink(
          padding: const EdgeInsets.fromLTRB(12, 6, 6, 6),
          decoration: BoxDecoration(
            color: color.withValues(alpha: p.isLight ? .14 : .12),
            borderRadius: BorderRadius.circular(10),
            border: Border.all(color: ink.withValues(alpha: .6)),
          ),
          child: Row(
            children: [
              Text(
                label,
                style: TextStyle(fontSize: 12, fontWeight: FontWeight.w600, color: ink),
              ),
              const SizedBox(width: 10),
              CountryBadge(countryOf(node.name, node.server), width: 26),
              const SizedBox(width: 9),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Text(
                      cleanNodeName(node.name),
                      style: const TextStyle(fontWeight: FontWeight.w700),
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                    ),
                    if (showSub)
                      Text(
                        sub.displayName,
                        style: TextStyle(fontSize: 11, color: p.dim),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                      ),
                  ],
                ),
              ),
              const SizedBox(width: 8),
              SizedBox(
                width: compact ? 66 : 84,
                child: _LatencyCell(latency: state.latencyOf(sub.id, node.fingerprint), bare: compact, stale: state.latencyStale(sub.id, node.fingerprint)),
              ),
              Btn(
                label: compact ? null : tr('servers.current.show'),
                icon: Icons.my_location,
                small: true,
                tooltip: tr('servers.current.show_tip'),
                onPressed: onShow,
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// Tells a phone's user about the swipe and the picking, until they use
/// one or close it.
class _SwipeHint extends StatelessWidget {
  final VoidCallback onClose;
  const _SwipeHint({required this.onClose});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    return Container(
      margin: const EdgeInsets.only(top: 12),
      padding: const EdgeInsets.fromLTRB(12, 4, 2, 4),
      decoration: BoxDecoration(
        color: accent.withValues(alpha: .08),
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: accent.withValues(alpha: .3)),
      ),
      child: Row(
        children: [
          Icon(Icons.swipe, size: 17, color: p.accentInk),
          const SizedBox(width: 10),
          Expanded(
            child: Text(tr('servers.swipe_hint'), style: TextStyle(fontSize: 12, color: p.muted)),
          ),
          IconButton(
            onPressed: onClose,
            visualDensity: VisualDensity.compact,
            icon: Icon(Icons.close, size: 16, color: p.dim),
            tooltip: tr('servers.swipe_hint.ok'),
          ),
        ],
      ),
    );
  }
}

/// Whether a subscription needs the user: its refresh failed, or its term
/// is over.
bool subTrouble(Subscription sub) => sub.lastError.isNotEmpty || (sub.info.expire != null && sub.info.expire!.isBefore(DateTime.now()));

/// A phone's subscriptions side by side, swiped through, with a dot for
/// each under them: how many there are and which one is in view; an amber
/// dot for one in trouble.
class _SubCarousel extends StatefulWidget {
  final List<Subscription> subs;
  final double width;
  final Widget Function(Subscription) card;
  const _SubCarousel({required this.subs, required this.width, required this.card});

  @override
  State<_SubCarousel> createState() => _SubCarouselState();
}

class _SubCarouselState extends State<_SubCarousel> {
  final _scroll = ScrollController();
  int _at = 0;

  @override
  void initState() {
    super.initState();
    _scroll.addListener(() {
      final pos = _scroll.position;
      // The last card cannot scroll to the left edge: at the end, it is the one in view.
      final at = pos.pixels >= pos.maxScrollExtent - 1 ? widget.subs.length - 1 : (pos.pixels / (widget.width + 10)).round();
      if (at != _at) setState(() => _at = at);
    });
  }

  @override
  void dispose() {
    _scroll.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        SingleChildScrollView(
          controller: _scroll,
          scrollDirection: Axis.horizontal,
          clipBehavior: Clip.none,
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              for (final (i, sub) in widget.subs.indexed) ...[if (i > 0) const SizedBox(width: 10), SizedBox(width: widget.width, child: widget.card(sub))],
            ],
          ),
        ),
        const SizedBox(height: 8),
        Semantics(
          label: tr('servers.sub.carousel', {'at': _at + 1, 'n': widget.subs.length}),
          child: Row(
            mainAxisAlignment: MainAxisAlignment.center,
            children: [
              for (final (i, sub) in widget.subs.indexed)
                AnimatedContainer(
                  key: ValueKey('sub-dot/${sub.id}'),
                  duration: const Duration(milliseconds: 150),
                  margin: const EdgeInsets.symmetric(horizontal: 3),
                  width: i == _at ? 16 : 6,
                  height: 6,
                  decoration: BoxDecoration(
                    color: subTrouble(sub) ? p.ink(warnColor) : (i == _at ? p.text : p.border2),
                    borderRadius: BorderRadius.circular(3),
                  ),
                ),
            ],
          ),
        ),
      ],
    );
  }
}
