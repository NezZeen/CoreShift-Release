import 'package:flutter/material.dart';

import '../../api/models.dart';
import '../../l10n/strings.dart';
import '../../platform/platform.dart' as platform;
import '../../state/app_state.dart';
import '../../state/errors.dart';
import '../shell.dart';
import '../theme.dart';
import '../widgets.dart';

/// The cores: which ones CoreShift uses and in what order, their versions,
/// and when it switches to the next one. Opened from the settings.
class CoresPage extends StatelessWidget {
  final AppState state;
  const CoresPage({super.key, required this.state});

  @override
  Widget build(BuildContext context) {
    // New versions are looked for by the app itself; the list shows them.
    final header = PageHeader(tr('cores.title'), subtitle: tr('cores.subtitle'), back: (tr('settings.title'), () => Nav.to(context, PageId.settings)));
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
                header,
                _Backup(state: state),
                _CoreList(state: state),
                const SizedBox(height: 16),
                _RulesCard(state: state),
              ],
            ),
          ),
        ),
      ],
    );
  }
}

/// Under a core once updates were looked for: up to date, a newer
/// version with a button, or why the check failed.
class _UpdateRow extends StatelessWidget {
  final AppState state;
  final CoreUpdate update;
  final bool updating;
  const _UpdateRow({required this.state, required this.update, required this.updating});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    if (update.error.isNotEmpty) {
      return Tooltip(
        message: update.error,
        child: Row(
          children: [
            const Icon(Icons.error_outline, size: 15, color: warnColor),
            const SizedBox(width: 6),
            Expanded(
              child: Text(
                humanError(update.error),
                style: TextStyle(fontSize: 12, color: p.muted),
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
              ),
            ),
          ],
        ),
      );
    }
    // Installed by the app itself, the VPN on or off: said only while it
    // waits (a connection coming up or going down) or works.
    final text = tr(updating ? 'cores.update.installing' : 'cores.update.soon', {'latest': update.latest});
    return Row(
      children: [
        if (updating)
          SizedBox(width: 13, height: 13, child: CircularProgressIndicator(strokeWidth: 1.5, color: p.dim))
        else
          Icon(Icons.schedule, size: 15, color: p.dim),
        const SizedBox(width: 6),
        Expanded(
          child: Text(
            text,
            style: TextStyle(fontSize: 12, color: p.muted),
            overflow: TextOverflow.ellipsis,
          ),
        ),
      ],
    );
  }
}

/// Every core in one list: its version, its update, whether it is used and
/// its place in the queue. One core switched on is what the manual mode
/// was: no switching then.
class _CoreList extends StatelessWidget {
  final AppState state;
  const _CoreList({required this.state});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final st = state.status;
    // The manual mode of earlier versions shows as its one core switched on;
    // any change saves the list in the automatic mode.
    final manual = state.setting('cores.mode', 'auto') == 'manual';
    final picked = state.setting('cores.manual', '');
    final saved = state.setting<List>('cores.priority', const []).cast<String>();
    final prio = manual && allCores.contains(picked) ? [picked] : saved;
    final off = allCores.where((k) => !prio.contains(k)).toList();

    void save(List<String> next) => state.updateSettings((s) {
      s['cores']['priority'] = next;
      s['cores']['mode'] = 'auto';
    });

    Widget item(String k, int? index) {
      final s = coreStyle(k);
      final installed = state.info.installed(k);
      final on = index != null;
      final version = state.info.versionOf(k);
      final update = state.updateOf(k);
      final (pill, pillColor) = st.active && st.core == k
          ? (tr('cores.pill.running'), okColor)
          : st.active && st.failed.containsKey(k)
          ? (tr('cores.pill.failed'), errColor)
          : ('', p.dim);
      final heading = Row(
        children: [
          SizedBox(
            width: scaledWidth(context, 22, max: 40),
            child: Text(on ? '${index + 1}' : '–', style: figures(15, color: p.dim)),
          ),
          const SizedBox(width: 6),
          CoreLogo(k, size: 30, off: !on || !installed),
          const SizedBox(width: 12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                // The state goes under the name when both do not fit.
                Wrap(
                  spacing: 8,
                  runSpacing: 4,
                  crossAxisAlignment: WrapCrossAlignment.center,
                  children: [
                    Text(
                      s.name,
                      style: TextStyle(fontWeight: FontWeight.w600, color: on ? p.text : p.muted),
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                    ),
                    if (pill.isNotEmpty) Pill(pill, color: pillColor),
                  ],
                ),
                Text(
                  !installed
                      ? tr(platform.isAndroid ? 'cores.item.absent.android' : 'cores.item.absent')
                      : (version.isEmpty ? tr('cores.item.installed') : tr('cores.item.version', {'version': version})),
                  style: TextStyle(fontSize: 11.5, color: p.dim, fontFamily: version.isEmpty || !installed ? null : monoFont),
                ),
              ],
            ),
          ),
        ],
      );
      final controls = <Widget>[
        if (on) ...[
          _Arrow(
            icon: Icons.keyboard_arrow_up,
            onTap: index > 0
                ? () => save(
                    [...prio]
                      ..removeAt(index)
                      ..insert(index - 1, k),
                  )
                : null,
          ),
          const SizedBox(width: 4),
          _Arrow(
            icon: Icons.keyboard_arrow_down,
            onTap: index < prio.length - 1
                ? () => save(
                    [...prio]
                      ..removeAt(index)
                      ..insert(index + 1, k),
                  )
                : null,
          ),
          const SizedBox(width: 8),
        ],
        Tooltip(
          message: on ? tr(prio.length == 1 ? 'cores.switch.last' : 'cores.switch.off') : tr('cores.switch.on'),
          child: Transform.scale(
            scale: .8,
            child: Switch(
              value: on,
              onChanged: (on && prio.length == 1) || (!on && !installed) ? null : (v) => save(v ? [...prio, k] : prio.where((x) => x != k).toList()),
            ),
          ),
        ),
      ];
      // A small phone in large type: the arrows and the switch left the
      // name a letter's width, «X r a y» stood in a column. They go on a
      // line of their own under it.
      final row = LayoutBuilder(
        builder: (context, c) => c.maxWidth - (on ? 2 * _Arrow.side(context) + 12 : 0) - 48 - scaledWidth(context, 22, max: 40) - 48 < scaledWidth(context, 120)
            ? Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  heading,
                  Row(mainAxisAlignment: MainAxisAlignment.end, children: controls),
                ],
              )
            : Row(
                children: [
                  Expanded(child: heading),
                  ...controls,
                ],
              ),
      );
      return Container(
        margin: const EdgeInsets.only(bottom: 8),
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
        decoration: BoxDecoration(
          color: p.surface2,
          borderRadius: BorderRadius.circular(11),
          border: Border.all(color: p.border),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            row,
            if (installed && update != null && (update.error.isNotEmpty || update.available))
              Padding(
                padding: const EdgeInsets.only(left: 28, top: 8),
                child: _UpdateRow(state: state, update: update, updating: state.updatingCore == k),
              ),
          ],
        ),
      );
    }

    final single = prio.length == 1;
    final updates = tr(platform.isAndroid ? 'cores.updates.android' : 'cores.updates');
    return Panel(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          PanelTitle(tr('cores.title'), sub: tr(single ? 'cores.list.sub.single' : 'cores.list.sub')),
          for (final (i, k) in prio.indexed) item(k, i),
          for (final k in off) item(k, null),
          const SizedBox(height: 4),
          Text(
            single ? tr('cores.list.note.single', {'name': coreStyle(prio.first).name}) : tr('cores.list.note'),
            style: TextStyle(fontSize: 12, color: p.dim, height: 1.5),
          ),
          const SizedBox(height: 6),
          Row(
            children: [
              Icon(Icons.update, size: 14, color: p.dim),
              const SizedBox(width: 6),
              Expanded(
                child: Text(updates, style: TextStyle(fontSize: 12, color: p.dim)),
              ),
            ],
          ),
        ],
      ),
    );
  }
}

/// While connected on a backup core: which one failed, and the way back
/// without waiting for the timer.
class _Backup extends StatelessWidget {
  final AppState state;
  const _Backup({required this.state});

  @override
  Widget build(BuildContext context) {
    final st = state.status;
    final chain = st.chain;
    final manual = state.setting('cores.mode', 'auto') == 'manual';
    if (st.state != ConnState.connected || manual || chain.length < 2 || st.core.isEmpty || st.core == chain.first) return const SizedBox();
    final primary = coreStyle(chain.first).name;
    final why = st.failed[chain.first] ?? '';
    return Padding(
      padding: const EdgeInsets.only(bottom: 18),
      child: Panel(
        borderColor: swapColor.withValues(alpha: .5),
        padding: const EdgeInsets.fromLTRB(16, 14, 14, 14),
        child: Row(
          children: [
            const Icon(Icons.swap_horiz, color: swapColor),
            const SizedBox(width: 12),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(tr('cores.backup.title', {'name': coreStyle(st.core).name}), style: const TextStyle(fontWeight: FontWeight.w600)),
                  const SizedBox(height: 2),
                  Text(
                    tr('cores.backup.text', {'primary': primary, 'why': why.isEmpty ? '' : ': ${humanError(why)}'}),
                    style: TextStyle(fontSize: 12, color: context.pal.muted),
                  ),
                ],
              ),
            ),
            const SizedBox(width: 12),
            Btn(
              label: tr('cores.backup.return', {'primary': primary}),
              icon: Icons.undo,
              small: true,
              loading: state.returning,
              onPressed: state.busy ? null : state.returnToPrimary,
            ),
          ],
        ),
      ),
    );
  }
}

class _Arrow extends StatelessWidget {
  final IconData icon;
  final VoidCallback? onTap;
  const _Arrow({required this.icon, this.onTap});

  /// What a screen reader says of it: the icon alone says nothing.
  String get _label => tr(icon == Icons.keyboard_arrow_up ? 'cores.move.up' : 'cores.move.down');

  /// The button's side: it grows with the text, and to a finger's size on
  /// a touch screen.
  static double side(BuildContext context) => touchScreen ? 40 : scaledWidth(context, 28, max: 44);

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    return Opacity(
      opacity: onTap == null ? .3 : 1,
      child: Material(
        color: p.surface,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(7),
          side: BorderSide(color: p.border),
        ),
        clipBehavior: Clip.antiAlias,
        child: InkWell(
          onTap: onTap,
          child: Semantics(
            label: _label,
            button: true,
            enabled: onTap != null,
            child: SizedBox.square(
              dimension: side(context),
              child: Icon(icon, size: scaledWidth(context, 18, max: 28), color: p.muted),
            ),
          ),
        ),
      ),
    );
  }
}

/// When to go back to the main core, in sight; the rest of the switching
/// rules under «Дополнительно».
class _RulesCard extends StatefulWidget {
  final AppState state;
  const _RulesCard({required this.state});

  @override
  State<_RulesCard> createState() => _RulesCardState();
}

class _RulesCardState extends State<_RulesCard> {
  bool more = false;

  AppState get state => widget.state;

  Future<String?> _int(String key, String v) => state.updateSettings((s) => s['cores'][key] = int.tryParse(v) ?? 0);

  /// The engine's defaults of «Дополнительно» (store.Defaults).
  static const _defaults = <String, Object>{
    'health_failures': 3,
    'health_interval_s': 15,
    'max_latency_ms': 0,
    'health_url': 'http://cp.cloudflare.com/generate_204',
  };

  bool get _isDefault => _defaults.entries.every((e) => state.setting<Object?>('cores.${e.key}', null) == e.value);

  Future<void> _reset() async {
    final err = await state.updateSettings((s) => (s['cores'] as Map).addAll(_defaults));
    if (err == null) state.toast(tr('cores.rules.reset.done'), ToastKind.ok);
  }

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final interval = state.setting('cores.health_interval_s', 15);
    final failures = state.setting('cores.health_failures', 3);
    final maxLatency = state.setting('cores.max_latency_ms', 0);
    final returnAfter = state.setting('cores.return_after_min', 10);
    final small = TextStyle(fontSize: 12, color: p.muted);

    Widget inline(String key, int value) => Padding(
      padding: const EdgeInsets.symmetric(horizontal: 6),
      child: SavingField(value: '$value', width: 58, numeric: true, align: TextAlign.center, onSave: (v) => _int(key, v)),
    );

    return Panel(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          PanelTitle(tr('cores.rules.title')),
          SettingRow(
            first: true,
            title: tr('cores.rules.return.title'),
            descriptionWidget: returnAfter > 0
                ? Wrap(
                    crossAxisAlignment: WrapCrossAlignment.center,
                    children: [
                      Text(tr('cores.rules.return.before'), style: small),
                      inline('return_after_min', returnAfter),
                      Text(tr('cores.rules.return.after'), style: small),
                    ],
                  )
                : Text(tr('cores.rules.return.stay'), style: small),
            trailing: Switch(value: returnAfter > 0, onChanged: (v) => state.updateSettings((s) => s['cores']['return_after_min'] = v ? 10 : 0)),
          ),
          InkWell(
            borderRadius: BorderRadius.circular(8),
            onTap: () => setState(() => more = !more),
            child: Padding(
              padding: const EdgeInsets.symmetric(vertical: 10),
              child: Row(
                children: [
                  Text(
                    tr('cores.rules.more'),
                    style: TextStyle(fontSize: 13, color: p.accentInk, fontWeight: FontWeight.w600),
                  ),
                  Icon(more ? Icons.keyboard_arrow_up : Icons.keyboard_arrow_down, size: 18, color: p.accentInk),
                  const SizedBox(width: 8),
                  Expanded(
                    child: Text(
                      tr('cores.rules.more.sub'),
                      style: TextStyle(fontSize: 12, color: p.dim),
                      overflow: TextOverflow.ellipsis,
                    ),
                  ),
                ],
              ),
            ),
          ),
          if (more) ...[
            SettingRow(
              title: tr('cores.rules.health.title'),
              descriptionWidget: Wrap(
                crossAxisAlignment: WrapCrossAlignment.center,
                runSpacing: 6,
                children: [
                  Text(tr('cores.rules.health.before'), style: small),
                  inline('health_failures', failures),
                  Text(tr('cores.rules.health.middle'), style: small),
                  inline('health_interval_s', interval),
                  Text(tr('cores.rules.health.after'), style: small),
                ],
              ),
            ),
            SettingRow(
              title: tr('cores.rules.latency.title'),
              descriptionWidget: maxLatency > 0
                  ? Wrap(
                      crossAxisAlignment: WrapCrossAlignment.center,
                      children: [
                        Text(tr('cores.rules.latency.before'), style: small),
                        inline('max_latency_ms', maxLatency),
                        Text(tr('cores.rules.latency.after'), style: small),
                      ],
                    )
                  : Text(tr('cores.rules.latency.off'), style: small),
              trailing: Switch(value: maxLatency > 0, onChanged: (v) => state.updateSettings((s) => s['cores']['max_latency_ms'] = v ? 800 : 0)),
            ),
            SettingRow(
              title: tr('cores.rules.url.title'),
              description: tr('cores.rules.url.desc'),
              trailing: SavingField(
                value: state.setting('cores.health_url', ''),
                width: 380,
                mono: true,
                onSave: (v) => state.updateSettings((s) => s['cores']['health_url'] = v.trim()),
              ),
            ),
            Padding(
              padding: const EdgeInsets.only(top: 4),
              child: Text(tr('cores.rules.note'), style: TextStyle(fontSize: 12, color: p.dim)),
            ),
            // What is usual, and the way back to it.
            Padding(
              padding: const EdgeInsets.only(top: 10),
              child: Wrap(
                spacing: 10,
                runSpacing: 8,
                crossAxisAlignment: WrapCrossAlignment.center,
                children: [
                  Text(tr('cores.rules.defaults'), key: const ValueKey('cores-defaults'), style: small),
                  Btn(key: const ValueKey('cores-reset'), label: tr('cores.rules.reset'), small: true, onPressed: _isDefault ? null : _reset),
                ],
              ),
            ),
          ],
        ],
      ),
    );
  }
}
