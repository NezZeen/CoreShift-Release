import 'package:flutter/material.dart';

import '../l10n/strings.dart';
import '../platform/platform.dart' as platform;
import '../state/app_state.dart';
import 'theme.dart';
import 'widgets.dart';

/// The pref that records the user's yes to [disclaimerPoints].
const disclaimerPref = 'disclaimer_accepted';

/// What CoreShift is and is not answerable for: shown once, before the app
/// is used, and again from the settings. Each point is an icon and the key of
/// its text, said with [tr] where shown.
const disclaimerPoints = [
  (Icons.code, 'disclaimer.point.free'),
  (Icons.dns_outlined, 'disclaimer.point.no_service'),
  (Icons.gavel_outlined, 'disclaimer.point.law'),
  (Icons.shield_outlined, 'disclaimer.point.as_is'),
];

/// Shows the disclaimer once, until it is accepted. Declined, CoreShift
/// closes, and the VPN with it if it runs. It offers to switch the language
/// first: the settings are out of reach until it is answered.
Future<void> offerDisclaimer(BuildContext context, AppState state) async {
  if (state.prefs[disclaimerPref] == true) return;
  final yes = await showDisclaimer(context, ask: true, state: state);
  if (yes == true) {
    state.setPref(disclaimerPref, true);
    return;
  }
  if (state.status.active) await state.disconnect(from: tr('disclaimer.from.decline'));
  await platform.quitApp();
}

/// The disclaimer in a window: with "Выйти" and "Принимаю" when [ask], with
/// "Закрыть" alone from the settings. The buttons stay at the bottom of the
/// window, the text scrolls above them. With [state], when [ask], a
/// «Русский / English» switch is in its corner. Returns whether it was
/// accepted.
Future<bool?> showDisclaimer(BuildContext context, {bool ask = false, AppState? state}) {
  return showDialog<bool>(
    context: context,
    barrierDismissible: !ask,
    builder: (context) => PopScope(
      canPop: !ask,
      // Said again in the language just chosen.
      child: ValueListenableBuilder<Lang>(
        valueListenable: appLang,
        builder: (context, _, _) => _DisclaimerDialog(ask: ask, state: state),
      ),
    ),
  );
}

class _DisclaimerDialog extends StatefulWidget {
  final bool ask;
  final AppState? state;
  const _DisclaimerDialog({required this.ask, this.state});

  @override
  State<_DisclaimerDialog> createState() => _DisclaimerDialogState();
}

class _DisclaimerDialogState extends State<_DisclaimerDialog> {
  final _scroll = ScrollController();

  @override
  void dispose() {
    _scroll.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final ask = widget.ask;
    final state = widget.state;
    return Dialog(
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 480),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(22, 18, 14, 10),
              child: Row(
                children: [
                  Icon(Icons.info_outline, color: p.accentInk),
                  const SizedBox(width: 10),
                  Expanded(child: Text(tr('disclaimer.title'), style: dialogTitle)),
                  if (ask && state != null) _LangSwitch(state: state),
                ],
              ),
            ),
            Flexible(
              child: Scrollbar(
                controller: _scroll,
                thumbVisibility: true,
                child: SingleChildScrollView(
                  controller: _scroll,
                  padding: const EdgeInsets.fromLTRB(22, 4, 22, 4),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      for (final (icon, key) in disclaimerPoints)
                        Padding(
                          padding: const EdgeInsets.only(bottom: 12),
                          child: Row(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Padding(
                                padding: const EdgeInsets.only(top: 1),
                                child: Icon(icon, size: 18, color: p.muted),
                              ),
                              const SizedBox(width: 12),
                              Expanded(child: Text(tr(key), style: const TextStyle(height: 1.45))),
                            ],
                          ),
                        ),
                    ],
                  ),
                ),
              ),
            ),
            Container(
              padding: const EdgeInsets.fromLTRB(22, 12, 22, 18),
              decoration: BoxDecoration(border: Border(top: BorderSide(color: p.border))),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  if (ask) ...[
                    Text(tr('disclaimer.accept_note'), style: TextStyle(fontSize: 12.5, color: p.muted, height: 1.4)),
                    const SizedBox(height: 12),
                  ],
                  Row(
                    mainAxisAlignment: MainAxisAlignment.end,
                    children: ask
                        ? [
                            Btn(label: tr('disclaimer.quit'), onPressed: () => Navigator.pop(context, false)),
                            const SizedBox(width: 8),
                            Btn(label: tr('disclaimer.accept'), icon: Icons.check, kind: BtnKind.primary, onPressed: () => Navigator.pop(context, true)),
                          ]
                        : [Btn(label: tr('disclaimer.close'), onPressed: () => Navigator.pop(context))],
                  ),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }
}

/// «RU | EN»: the language of the app, chosen before anything else.
class _LangSwitch extends StatelessWidget {
  final AppState state;
  const _LangSwitch({required this.state});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    Widget item(Lang l, String label, String tip) {
      final on = appLang.value == l;
      return Semantics(
        button: true,
        selected: on,
        label: tip,
        child: Tooltip(
          message: tip,
          child: InkWell(
            borderRadius: BorderRadius.circular(6),
            onTap: on ? null : () => state.setLanguage(l.name),
            child: Container(
              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
              decoration: BoxDecoration(color: on ? accent.withValues(alpha: .16) : null, borderRadius: BorderRadius.circular(6)),
              child: Text(
                label,
                style: TextStyle(fontSize: 12, fontWeight: FontWeight.w600, color: on ? p.accentInk : p.muted),
              ),
            ),
          ),
        ),
      );
    }

    return Container(
      padding: const EdgeInsets.all(2),
      decoration: BoxDecoration(
        border: Border.all(color: p.border),
        borderRadius: BorderRadius.circular(8),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [item(Lang.ru, 'RU', 'Русский'), item(Lang.en, 'EN', 'English')],
      ),
    );
  }
}
