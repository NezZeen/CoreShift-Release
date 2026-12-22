import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../../api/models.dart';
import '../../l10n/strings.dart' show tr;
import '../../state/app_state.dart';
import '../../state/json_check.dart';
import '../countries.dart' show cleanNodeName;
import '../json_editor.dart';
import '../theme.dart';
import '../widgets.dart';

/// The cores whose JSON of a server can be changed (mihomo's is YAML).
const serverJsonCores = ['xray', 'sing-box'];

/// «JSON-конфиг» of a server: a page with a tab for each core, the outbound
/// of the server to read and change, and the whole config of the core, read
/// only. A full-screen page on a phone, a large dialog on a computer.
Future<void> showServerJson(BuildContext context, AppState state, Subscription sub, NodeView n) => showDialog(
  context: context,
  barrierDismissible: false,
  builder: (_) => ServerJsonDialog(state: state, sub: sub, node: n),
);

class ServerJsonDialog extends StatefulWidget {
  final AppState state;
  final Subscription sub;
  final NodeView node;
  const ServerJsonDialog({super.key, required this.state, required this.sub, required this.node});

  @override
  State<ServerJsonDialog> createState() => _ServerJsonDialogState();
}

class _ServerJsonDialogState extends State<ServerJsonDialog> {
  late String core;

  /// The tabs that hold text not saved yet, to ask before closing.
  final dirty = <String>{};

  @override
  void initState() {
    super.initState();
    final n = widget.node;
    core = serverJsonCores.firstWhere(
      (k) => n.edited.contains(k),
      orElse: () => serverJsonCores.firstWhere(n.cores.contains, orElse: () => serverJsonCores.first),
    );
  }

  Future<void> _close() async {
    if (dirty.isNotEmpty) {
      final leave = await askChoice<bool>(
        context,
        title: tr('servers.json.unsaved.title'),
        text: tr('servers.json.unsaved.text'),
        choices: [(false, tr('servers.json.unsaved.stay')), (true, tr('servers.json.unsaved.leave'))],
      );
      if (leave != true || !mounted) return;
    }
    if (mounted) Navigator.pop(context);
  }

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final compact = isCompact(context);
    final n = widget.node;
    final body = Padding(
      padding: EdgeInsets.fromLTRB(compact ? 14 : 22, compact ? 10 : 18, compact ? 14 : 22, compact ? 12 : 18),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(tr('servers.json.title'), style: dialogTitle),
                    Text(
                      cleanNodeName(n.name),
                      style: TextStyle(fontSize: 12.5, color: p.muted),
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                    ),
                  ],
                ),
              ),
              IconButton(
                tooltip: tr('servers.json.close'),
                onPressed: _close,
                icon: Icon(Icons.close, color: p.muted),
              ),
            ],
          ),
          const SizedBox(height: 10),
          Align(
            alignment: Alignment.centerLeft,
            child: Seg<String>(options: [for (final k in serverJsonCores) (k, coreStyle(k).name)], value: core, onChanged: (k) => setState(() => core = k)),
          ),
          const SizedBox(height: 10),
          Expanded(
            // Every tab stays built: what was typed in one is still there
            // when the user comes back.
            child: IndexedStack(
              index: serverJsonCores.indexOf(core),
              children: [
                for (final k in serverJsonCores)
                  ServerJsonTab(
                    key: ValueKey('json-tab/$k'),
                    state: widget.state,
                    sub: widget.sub,
                    node: n,
                    core: k,
                    onDirty: (d) => d ? dirty.add(k) : dirty.remove(k),
                  ),
              ],
            ),
          ),
        ],
      ),
    );
    return PopScope(
      canPop: dirty.isEmpty,
      onPopInvokedWithResult: (didPop, _) {
        if (!didPop) _close();
      },
      child: compact
          ? Dialog.fullscreen(
              backgroundColor: p.bg,
              child: SafeArea(child: body),
            )
          : Dialog(
              child: ConstrainedBox(
                constraints: BoxConstraints(maxWidth: 960, maxHeight: MediaQuery.sizeOf(context).height - 80),
                child: SizedBox(width: 960, height: 760, child: body),
              ),
            ),
    );
  }
}

/// One core's tab: the outbound in an editor, the checks and the full
/// config under it.
class ServerJsonTab extends StatefulWidget {
  final AppState state;
  final Subscription sub;
  final NodeView node;
  final String core;
  final ValueChanged<bool> onDirty;
  const ServerJsonTab({super.key, required this.state, required this.sub, required this.node, required this.core, required this.onDirty});

  @override
  State<ServerJsonTab> createState() => _ServerJsonTabState();
}

class _ServerJsonTabState extends State<ServerJsonTab> {
  final editor = JsonEditingController();
  final full = JsonEditingController();
  final subscriptionText = JsonEditingController();
  ServerConfig? cfg;
  bool loading = true;

  /// What the editor held when it was loaded or saved.
  String saved = '';

  /// The syntax check as it is typed, and the service's answer to the last
  /// check or save.
  JsonProblem? problem;
  JsonVerdict? verdict;
  String busy = '';
  bool showFull = false;
  bool showSubscription = false;

  AppState get s => widget.state;
  String get coreName => coreStyle(widget.core).name;
  bool get isDirty => editor.text != saved;

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    editor.dispose();
    full.dispose();
    subscriptionText.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    final c = await s.loadServerConfig(widget.sub, widget.node, widget.core);
    if (!mounted) return;
    setState(() {
      loading = false;
      _take(c);
    });
  }

  void _take(ServerConfig? c) {
    cfg = c;
    if (c == null) return;
    editor.text = c.outbound;
    saved = c.outbound;
    full.text = c.full.isNotEmpty ? c.full : c.fullError;
    subscriptionText.text = c.subscription;
    problem = null;
    verdict = null;
    editor.errorLine = null;
    widget.onDirty(false);
  }

  void _typed(String text) {
    final pr = checkOutboundText(text);
    setState(() {
      problem = pr;
      verdict = null;
      editor.errorLine = pr?.line == 0 ? null : pr?.line;
    });
    widget.onDirty(isDirty);
  }

  void _show(JsonVerdict v) {
    verdict = v;
    editor.errorLine = !v.ok && v.line > 0 ? v.line : null;
  }

  Future<void> _check() async {
    setState(() {
      busy = 'check';
      verdict = null;
    });
    final v = await s.checkServerJson(widget.sub, widget.node, widget.core, editor.text);
    if (!mounted) return;
    setState(() {
      busy = '';
      _show(v);
    });
  }

  Future<void> _save() async {
    setState(() {
      busy = 'save';
      verdict = null;
    });
    final (v, c) = await s.saveServerJson(widget.sub, widget.node, widget.core, editor.text);
    if (!mounted) return;
    setState(() {
      busy = '';
      if (v.ok && c != null) {
        _take(c);
        s.toast(tr('servers.json.saved', {'core': coreName}), ToastKind.ok);
        if (s.isSelected(widget.sub, widget.node) && s.status.active) s.toast(tr('servers.json.reconnect'));
      } else {
        _show(v);
      }
    });
  }

  Future<void> _reset() async {
    final c = cfg;
    if (c == null) return;
    if (!c.edited) {
      // Nothing saved: back to the subscription's text.
      setState(() {
        editor.text = c.subscription;
        _typed(editor.text);
      });
      return;
    }
    setState(() => busy = 'reset');
    final fresh = await s.resetServerJson(widget.sub, widget.node, widget.core);
    if (!mounted) return;
    setState(() {
      busy = '';
      if (fresh != null) {
        _take(fresh);
        s.toast(tr('servers.json.reset_done'), ToastKind.ok);
      }
    });
  }

  Future<void> _resolve(bool keepMine) async {
    setState(() => busy = 'resolve');
    final fresh = await s.resolveServerConflict(widget.sub, widget.node, widget.core, keepMine: keepMine);
    if (!mounted) return;
    setState(() {
      busy = '';
      if (fresh != null) _take(fresh);
    });
  }

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final c = cfg;
    if (loading) return const Center(child: CircularProgressIndicator(strokeWidth: 2, color: accent));
    if (c == null) {
      return Center(
        child: Text(tr('servers.json.load_failed'), style: TextStyle(color: p.muted)),
      );
    }
    if (c.unsupported.isNotEmpty) {
      return _Note(icon: Icons.block, color: p.dim, text: tr('servers.json.unsupported', {'core': coreName}), detail: c.unsupported);
    }
    final shown = problem?.message ?? (verdict != null && !verdict!.ok ? verdict!.message : null);
    final working = busy.isNotEmpty;
    final compact = isCompact(context);
    final canCheck = problem == null && !working && editor.text.trim().isNotEmpty;
    final canSave = canCheck && isDirty;
    final buttons = Wrap(
      spacing: 8,
      runSpacing: 8,
      children: [
        Btn(
          label: tr('servers.json.check'),
          icon: Icons.fact_check_outlined,
          loading: busy == 'check',
          onPressed: canCheck ? _check : null,
          tooltip: tr('servers.json.check_tip', {'core': coreName}),
        ),
        Btn(label: tr('servers.json.save'), icon: Icons.save_outlined, kind: BtnKind.primary, loading: busy == 'save', onPressed: canSave ? _save : null),
        Btn(
          label: tr('servers.json.reset'),
          icon: Icons.restore,
          loading: busy == 'reset',
          onPressed: !working && (c.edited || isDirty) ? _reset : null,
          tooltip: tr('servers.json.reset_tip'),
        ),
      ],
    );
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (c.conflict) ...[
          _Conflict(
            busy: busy == 'resolve',
            onKeep: () => _resolve(true),
            onTake: () => _resolve(false),
            showing: showSubscription,
            onToggle: () => setState(() => showSubscription = !showSubscription),
          ),
          if (showSubscription) ...[const SizedBox(height: 8), SizedBox(height: 150, child: JsonEditor(controller: subscriptionText, readOnly: true))],
          const SizedBox(height: 10),
        ],
        if (c.pinned && !c.conflict) ...[_Pinned(core: coreName), const SizedBox(height: 8)],
        if (!c.installed) ...[
          _Note(icon: Icons.warning_amber_rounded, color: warnColor, text: tr('servers.json.not_installed', {'core': coreName}), inline: true),
          const SizedBox(height: 8),
        ],
        Expanded(
          flex: showFull ? 5 : 1,
          child: JsonEditor(key: ValueKey('json-editor/${widget.core}'), controller: editor, onChanged: _typed),
        ),
        const SizedBox(height: 6),
        SizedBox(
          height: compact ? 38 : 22,
          child: shown != null
              ? Text(
                  shown,
                  key: const ValueKey('json-error'),
                  style: TextStyle(fontSize: 12.5, color: p.errInk),
                  maxLines: compact ? 2 : 1,
                  overflow: TextOverflow.ellipsis,
                )
              : verdict != null
              ? Row(
                  children: [
                    Icon(Icons.check_circle_outline, size: 15, color: p.okInk),
                    const SizedBox(width: 6),
                    Flexible(
                      child: Text(
                        tr('servers.json.ok', {'core': coreName}),
                        key: const ValueKey('json-ok'),
                        style: TextStyle(fontSize: 12.5, color: p.okInk),
                      ),
                    ),
                  ],
                )
              : Text(
                  tr('servers.json.hint'),
                  style: TextStyle(fontSize: 12, color: p.dim),
                  maxLines: compact ? 2 : 1,
                  overflow: TextOverflow.ellipsis,
                ),
        ),
        const SizedBox(height: 6),
        buttons,
        const SizedBox(height: 10),
        InkWell(
          borderRadius: BorderRadius.circular(8),
          onTap: () => setState(() => showFull = !showFull),
          child: Padding(
            padding: const EdgeInsets.symmetric(vertical: 6),
            child: Row(
              children: [
                Icon(showFull ? Icons.expand_less : Icons.expand_more, size: 20, color: p.muted),
                const SizedBox(width: 6),
                Expanded(
                  child: Text(
                    tr('servers.json.full'),
                    style: TextStyle(fontSize: 13, fontWeight: FontWeight.w600, color: p.text),
                  ),
                ),
                if (showFull)
                  Btn(
                    label: tr('servers.json.copy'),
                    icon: Icons.copy_rounded,
                    small: true,
                    onPressed: () {
                      Clipboard.setData(ClipboardData(text: full.text));
                      s.toast(tr('servers.json.copied'), ToastKind.ok);
                    },
                  ),
              ],
            ),
          ),
        ),
        if (showFull) ...[
          Text(tr('servers.json.full_note'), style: TextStyle(fontSize: 12, color: p.dim)),
          const SizedBox(height: 6),
          Expanded(
            flex: 4,
            child: JsonEditor(key: ValueKey('json-full/${widget.core}'), controller: full, readOnly: true),
          ),
        ],
      ],
    );
  }
}

/// A line of what the page cannot do or should say, with an icon.
class _Note extends StatelessWidget {
  final IconData icon;
  final Color color;
  final String text;
  final String detail;
  final bool inline;
  const _Note({required this.icon, required this.color, required this.text, this.detail = '', this.inline = false});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final row = Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Icon(icon, size: 18, color: color),
        const SizedBox(width: 10),
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(text, style: TextStyle(fontSize: 13, color: p.muted, height: 1.4)),
              if (detail.isNotEmpty) Text(detail, style: TextStyle(fontSize: 12, color: p.dim, height: 1.4)),
            ],
          ),
        ),
      ],
    );
    return inline ? row : Padding(padding: const EdgeInsets.only(top: 20), child: row);
  }
}

class _Pinned extends StatelessWidget {
  final String core;
  const _Pinned({required this.core});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    return Row(
      key: const ValueKey('json-pinned'),
      children: [
        Icon(Icons.push_pin_outlined, size: 15, color: p.accentInk),
        const SizedBox(width: 8),
        Expanded(
          child: Text(tr('servers.json.pinned', {'core': core}), style: TextStyle(fontSize: 12.5, color: p.muted)),
        ),
      ],
    );
  }
}

/// The panel changed the server after the user changed its JSON: keep the
/// edit or take the panel's.
class _Conflict extends StatelessWidget {
  final bool busy;
  final VoidCallback onKeep, onTake, onToggle;
  final bool showing;
  const _Conflict({required this.busy, required this.onKeep, required this.onTake, required this.onToggle, required this.showing});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    return Container(
      key: const ValueKey('json-conflict'),
      padding: const EdgeInsets.fromLTRB(14, 10, 12, 10),
      decoration: BoxDecoration(
        color: warnColor.withValues(alpha: .07),
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: warnColor.withValues(alpha: .3)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Icon(Icons.sync_problem, size: 17, color: p.ink(warnColor)),
              const SizedBox(width: 10),
              Expanded(
                child: Text.rich(
                  TextSpan(
                    style: TextStyle(fontSize: 13, color: p.muted, height: 1.4),
                    children: [
                      TextSpan(
                        text: '${tr('servers.json.conflict.title')} ',
                        style: TextStyle(color: p.text, fontWeight: FontWeight.w600),
                      ),
                      TextSpan(text: tr('servers.json.conflict.text')),
                    ],
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 10),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              Btn(label: tr('servers.json.conflict.keep'), icon: Icons.edit_note, kind: BtnKind.primary, small: true, onPressed: busy ? null : onKeep),
              Btn(label: tr('servers.json.conflict.take'), icon: Icons.cloud_download_outlined, small: true, onPressed: busy ? null : onTake),
              Btn(label: showing ? tr('servers.json.conflict.hide') : tr('servers.json.conflict.show'), small: true, kind: BtnKind.ghost, onPressed: onToggle),
            ],
          ),
        ],
      ),
    );
  }
}
