import 'package:flutter/material.dart';

import '../../api/models.dart';
import '../../l10n/strings.dart';
import '../../state/app_state.dart';
import '../theme.dart';
import '../widgets.dart';

/// The routing a subscription's panel sent: the switch, what is in effect
/// now, the rules by what they do (direct, through the VPN, blocked) and
/// what CoreShift left out. The page of the rules shows it for the selected
/// server's subscription, the servers' menu for any.
class ProviderRoutingPanel extends StatelessWidget {
  final AppState state;
  final Subscription sub;

  /// Without the rules fold below: in a dialog the rules are the body.
  final bool withRules;
  const ProviderRoutingPanel({super.key, required this.state, required this.sub, this.withRules = true});

  /// 'active', or why not: 'off' (the user's switch), 'selected' («Только
  /// выбранное»), 'proxy' (no TUN layer, where the cores send everything
  /// to the server).
  static String statusOf(AppState s, ProviderRouting r) {
    if (!r.enabled) return 'off';
    if (s.setting('tun', true) != true) return 'proxy';
    if (s.setting('routing.mode', 'all') == 'selected') return 'selected';
    return 'active';
  }

  @override
  Widget build(BuildContext context) {
    final r = sub.provider;
    if (r == null) return const SizedBox();
    final p = context.pal;
    final status = statusOf(state, r);
    final active = status == 'active';
    final skipped = r.skipped + r.skippedItems + r.skippedDns;
    final panel = Panel(
      key: const ValueKey('provider-routing'),
      borderColor: active ? accent.withValues(alpha: .5) : null,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          SettingRow(
            first: true,
            title: tr('provider.title'),
            description: tr('provider.desc', {'name': sub.displayName}),
            trailing: Switch(key: const ValueKey('provider-switch'), value: r.enabled, onChanged: (v) => state.setProviderRouting(sub.id, v)),
          ),
          const SizedBox(height: 10),
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Icon(active ? Icons.check_circle_outline : Icons.info_outline, size: 16, color: active ? p.ink(accent) : p.muted),
              const SizedBox(width: 8),
              Expanded(
                child: Text(
                  tr('provider.status.$status', {'n': r.rules}),
                  key: ValueKey('provider-status-$status'),
                  style: TextStyle(fontSize: 12.5, color: active ? p.text : p.muted, height: 1.4),
                ),
              ),
            ],
          ),
          const SizedBox(height: 10),
          Wrap(
            spacing: 6,
            runSpacing: 6,
            children: [
              Pill(tr('provider.n.direct', {'n': r.direct}), color: okColor),
              Pill(tr('provider.n.proxy', {'n': r.proxy}), color: accent),
              Pill(tr('provider.n.block', {'n': r.block}), color: errColor),
              if (skipped > 0) Pill(tr('provider.n.skipped', {'n': skipped}), color: warnColor),
            ],
          ),
          if (skipped > 0) ...[
            const SizedBox(height: 8),
            Text(
              tr('provider.skipped', {'rules': r.skipped, 'items': r.skippedItems, 'dns': r.skippedDns}),
              key: const ValueKey('provider-skipped'),
              style: TextStyle(fontSize: 12, color: p.muted, height: 1.4),
            ),
          ],
        ],
      ),
    );
    if (!withRules) return panel;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        panel,
        const SizedBox(height: 12),
        Fold(
          key: const ValueKey('provider-rules-fold'),
          title: tr('provider.rules.title'),
          sub: tr('provider.rules.sub', {'n': r.rules}),
          child: ProviderRulesList(routing: r),
        ),
      ],
    );
  }
}

/// The rules by what they do: a few of each kind, and how many more.
class ProviderRulesList extends StatelessWidget {
  final ProviderRouting routing;
  const ProviderRulesList({super.key, required this.routing});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    Widget group(String action, Color color) {
      final shown = routing.samples[action] ?? const <String>[];
      final more = routing.count(action) - shown.length;
      return Padding(
        padding: const EdgeInsets.only(bottom: 14),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Container(
                  width: 8,
                  height: 8,
                  decoration: BoxDecoration(color: color, shape: BoxShape.circle),
                ),
                const SizedBox(width: 8),
                Text(tr('provider.group.$action', {'n': routing.count(action)}), style: const TextStyle(fontWeight: FontWeight.w600)),
              ],
            ),
            const SizedBox(height: 6),
            if (shown.isEmpty)
              Text(tr('provider.group.empty'), style: TextStyle(fontSize: 12, color: p.dim))
            else
              for (final line in shown)
                Padding(
                  padding: const EdgeInsets.only(bottom: 3),
                  child: Text(
                    line,
                    style: TextStyle(fontSize: 12, color: p.muted, fontFamily: monoFont, height: 1.35),
                  ),
                ),
            if (more > 0) Text(tr('provider.group.more', {'n': more}), style: TextStyle(fontSize: 12, color: p.dim)),
          ],
        ),
      );
    }

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        group('direct', okColor),
        group('proxy', accent),
        group('block', errColor),
        Text(tr('provider.strategy.${routing.strategy}'), style: TextStyle(fontSize: 12, color: p.muted, height: 1.4)),
        if (routing.dns > 0) ...[
          const SizedBox(height: 6),
          Text(tr('provider.dns', {'n': routing.dns}), style: TextStyle(fontSize: 12, color: p.muted, height: 1.4)),
        ],
      ],
    );
  }
}

/// The routing of [sub] in a window, from the servers' menu.
Future<void> showProviderRouting(BuildContext context, AppState state, String subId) => showDialog<void>(
  context: context,
  builder: (_) => ListenableBuilder(
    listenable: state,
    builder: (context, _) {
      final sub = state.subscriptionById(subId);
      return Dialog(
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 560),
          child: SingleChildScrollView(
            padding: const EdgeInsets.all(18),
            child: sub == null || sub.provider == null
                ? Text(tr('provider.gone'))
                : Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      ProviderRoutingPanel(state: state, sub: sub, withRules: false),
                      const SizedBox(height: 14),
                      ProviderRulesList(routing: sub.provider!),
                      const SizedBox(height: 10),
                      Align(
                        alignment: Alignment.centerRight,
                        child: Btn(label: tr('provider.close'), small: true, onPressed: () => Navigator.of(context).pop()),
                      ),
                    ],
                  ),
          ),
        ),
      );
    },
  ),
);
