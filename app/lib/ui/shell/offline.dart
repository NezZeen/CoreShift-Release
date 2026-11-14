part of '../shell.dart';

class _Offline extends StatefulWidget {
  final AppState state;
  const _Offline({required this.state});

  @override
  State<_Offline> createState() => _OfflineState();
}

class _OfflineState extends State<_Offline> {
  bool starting = false;
  bool details = false;
  String? error;

  Future<void> _start() async {
    setState(() {
      starting = true;
      error = null;
    });
    final err = await platform.startService();
    if (!mounted) return;
    // On success the window connects by itself once the service is up.
    setState(() {
      starting = false;
      error = err;
    });
  }

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final state = widget.state;
    // Not in the group the service's token is for: waiting will not help,
    // an administrator will (the reason says how).
    final denied = platform.daemonAccessDenied(state.offlineReason);
    final reason = state.offlineReason;
    // The spinner only while something is on its way: the app looks for the
    // service the first time, or it is being started. A service that is
    // known not to run is said so, with what to do.
    // The service runs but answered with an error: what it said, and no
    // «Запустить службу».
    final trouble = !denied && state.offlineServiceRuns && reason.isNotEmpty;
    final waiting = !denied && !trouble && (platform.isAndroid || reason.isEmpty || state.daemonStarting || starting);
    final title = denied
        ? tr('shell.offline.denied')
        : trouble
        ? tr('shell.offline.trouble')
        : platform.isAndroid
        ? tr('shell.offline.startingApp')
        : state.daemonStarting || starting
        ? tr('shell.offline.startingService')
        : waiting
        ? tr('shell.offline.connecting')
        : reason;
    // Under the title: why, without repeating the title.
    final why = denied
        ? offlineDeniedText(reason)
        : trouble
        ? reason
        : waiting
        ? (reason.isNotEmpty && !state.daemonStarting
              ? reason
              : (platform.isAndroid ? tr('shell.offline.startingEngine') : tr('shell.offline.lookingForService')))
        : '';
    final command = denied ? offlineCommand(reason) : null;
    final canStart = platform.canStartService && !state.daemonStarting && !denied && !trouble;
    final body = denied
        ? tr('shell.offline.deniedBody', {'group': platform.isLinux ? 'coreshift' : windowsGroup})
        : trouble
        ? tr('shell.offline.troubleBody')
        : platform.isAndroid
        ? tr('shell.offline.androidBody')
        : platform.isLinux
        ? tr('shell.offline.linuxBody')
        : state.daemonStartRefused
        ? tr('shell.offline.refusedBody')
        : tr('shell.offline.windowsBody');
    return Center(
      child: SingleChildScrollView(
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 16),
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 520),
          child: Panel(
            padding: EdgeInsets.all(isCompact(context) ? 20 : 26),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Padding(
                      padding: const EdgeInsets.only(top: 3),
                      child: denied
                          ? const Icon(Icons.lock_outline, size: 20, color: errColor)
                          : waiting
                          ? SizedBox(width: 18, height: 18, child: CircularProgressIndicator(strokeWidth: 2, color: p.muted))
                          : Icon(Icons.power_off_outlined, size: 20, color: p.warnInk),
                    ),
                    const SizedBox(width: 12),
                    Flexible(child: Text(title, style: dialogTitle)),
                  ],
                ),
                if (why.isNotEmpty) ...[const SizedBox(height: 12), Text(why, style: TextStyle(color: p.muted, height: 1.45))],
                if (command != null) ...[const SizedBox(height: 12), _CommandBox(command: command, onCopied: () => state.toast(tr('shell.offline.copied')))],
                // What to do, first: the button and what it asks for.
                if (!waiting && canStart && platform.isLinux) ...[
                  const SizedBox(height: 12),
                  Text(tr('shell.offline.linuxStopped'), style: const TextStyle(height: 1.45)),
                ],
                if (canStart) ...[
                  const SizedBox(height: 16),
                  Wrap(
                    spacing: 12,
                    runSpacing: 8,
                    crossAxisAlignment: WrapCrossAlignment.center,
                    children: [
                      Btn(label: tr('shell.offline.start'), icon: Icons.play_arrow, kind: BtnKind.primary, loading: starting, onPressed: _start),
                      if (!platform.isLinux || waiting)
                        Text(
                          platform.isLinux ? tr('shell.offline.startHintLinux') : tr('shell.offline.startHintWindows'),
                          style: TextStyle(color: p.dim, fontSize: 12),
                        ),
                    ],
                  ),
                  if (error != null) ...[const SizedBox(height: 8), Text(error!, style: const TextStyle(color: errColor, fontSize: 12))],
                ],
                const SizedBox(height: 16),
                Text(body, style: TextStyle(color: p.muted, fontSize: 13, height: 1.5)),
                if (!waiting && !denied && !trouble && !platform.isAndroid) ...[
                  const SizedBox(height: 6),
                  Text(tr('shell.offline.autoConnect'), style: TextStyle(color: p.dim, fontSize: 12.5, height: 1.4)),
                ],
                // Where the address comes from: for support, not for a newcomer.
                if (!platform.isAndroid) ...[
                  const SizedBox(height: 10),
                  Align(
                    alignment: Alignment.centerLeft,
                    child: Btn(
                      label: tr(details ? 'shell.offline.detailsHide' : 'shell.offline.details'),
                      icon: details ? Icons.expand_less : Icons.expand_more,
                      kind: BtnKind.ghost,
                      small: true,
                      onPressed: () => setState(() => details = !details),
                    ),
                  ),
                  if (details)
                    Padding(
                      padding: const EdgeInsets.only(top: 6),
                      child: SelectableText(
                        // And the service's own log, which says why it stopped:
                        // the administrator's to read.
                        '${tr('shell.offline.address', {'source': state.backend.description})}\n'
                        '${tr('shell.offline.serviceLog', {'path': platform.isLinux ? '/var/lib/coreshift/coreshiftd.log' : r'C:\ProgramData\CoreShift\coreshiftd.log'})}',
                        style: TextStyle(color: p.dim, fontSize: 11, fontFamily: monoFont, fontFamilyFallback: monoFallback),
                      ),
                    ),
                ],
              ],
            ),
          ),
        ),
      ),
    );
  }
}

/// [reason], why the service may not be used, without the words that
/// repeat the title («Нет доступа к службе CoreShift:»).
String offlineDeniedText(String reason) {
  final prefix = tr('platform.accessDenied');
  final t = reason.startsWith(prefix) ? reason.substring(prefix.length).trim() : reason;
  return t.isEmpty ? t : t[0].toUpperCase() + t.substring(1);
}

/// The command the reason why the service may not be used gives to run,
/// to be copied as a whole; null when it gives none.
String? offlineCommand(String reason) {
  final m = RegExp(r'sudo usermod -aG \S+ \$USER').firstMatch(reason) ?? RegExp(r'net localgroup "[^"]+" "[^"]+" /add').firstMatch(reason);
  return m?.group(0);
}

/// A command in a box of its own, with «Скопировать».
class _CommandBox extends StatelessWidget {
  final String command;
  final VoidCallback onCopied;
  const _CommandBox({required this.command, required this.onCopied});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    return Container(
      padding: const EdgeInsets.fromLTRB(12, 6, 4, 6),
      decoration: BoxDecoration(
        color: p.surface2,
        borderRadius: BorderRadius.circular(8),
        border: Border.all(color: p.border),
      ),
      child: Row(
        children: [
          Expanded(
            child: SelectableText(
              command,
              key: const ValueKey('offline-command'),
              style: const TextStyle(fontFamily: monoFont, fontFamilyFallback: monoFallback, fontSize: 12.5),
            ),
          ),
          IconButton(
            tooltip: tr('shell.offline.copy'),
            icon: Icon(Icons.copy, size: 18, color: p.muted),
            onPressed: () {
              Clipboard.setData(ClipboardData(text: command));
              onCopied();
            },
          ),
        ],
      ),
    );
  }
}

class _OfflineBanner extends StatefulWidget {
  final String reason;
  const _OfflineBanner({required this.reason});

  @override
  State<_OfflineBanner> createState() => _OfflineBannerState();
}

class _OfflineBannerState extends State<_OfflineBanner> {
  bool starting = false;
  String? error;

  /// Linux: the service stopped while the window was open. Nothing starts
  /// it again by itself (on Windows the app does), so offer what the
  /// start screen offers.
  bool get _canStart => platform.isLinux && platform.canStartService && !platform.daemonAccessDenied(widget.reason);

  Future<void> _start() async {
    setState(() {
      starting = true;
      error = null;
    });
    final err = await platform.startService();
    if (!mounted) return;
    setState(() {
      starting = false;
      error = err;
    });
  }

  @override
  Widget build(BuildContext context) {
    return Container(
      width: double.infinity,
      padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 9),
      color: errColor.withValues(alpha: .12),
      child: Row(
        children: [
          const Icon(Icons.link_off, size: 16, color: errColor),
          const SizedBox(width: 10),
          Expanded(
            child: Text(
              error == null ? tr('shell.offline.reconnecting', {'reason': widget.reason}) : '${widget.reason}. $error',
              style: const TextStyle(fontSize: 13),
            ),
          ),
          if (_canStart) ...[
            const SizedBox(width: 10),
            Btn(label: tr('shell.offline.start'), icon: Icons.play_arrow, small: true, loading: starting, onPressed: _start),
          ],
        ],
      ),
    );
  }
}
