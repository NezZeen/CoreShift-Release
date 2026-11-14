part of '../widgets.dart';

enum BtnKind { normal, primary, ghost, danger }

class Btn extends StatelessWidget {
  final String? label;
  final IconData? icon;
  final VoidCallback? onPressed;
  final BtnKind kind;
  final bool small;
  final bool loading;
  final String? tooltip;

  /// While [loading], the button can still be pressed: to stop what runs.
  final bool stoppable;

  const Btn({
    super.key,
    this.label,
    this.icon,
    this.onPressed,
    this.kind = BtnKind.normal,
    this.small = false,
    this.loading = false,
    this.tooltip,
    this.stoppable = false,
  });

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final enabled = onPressed != null && (!loading || stoppable);
    // A primary button that cannot be pressed goes grey: faded orange
    // still read as pressable.
    final off = kind == BtnKind.primary && !enabled && !loading;
    final (bg, fg, border) = switch (kind) {
      BtnKind.primary when off => (p.surface2, p.dim, p.border2),
      BtnKind.primary => (accent, onAccent, accent),
      BtnKind.ghost => (Colors.transparent, p.text, p.border2),
      BtnKind.danger => (Colors.transparent, errColor, errColor.withValues(alpha: .55)),
      BtnKind.normal => (p.surface2, p.text, p.border2),
    };
    // The icon grows with the words beside it.
    final iconSize = scaledWidth(context, small ? 14.0 : 16.0, max: small ? 22 : 26);
    Widget content = Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        if (loading)
          SizedBox(
            width: iconSize,
            height: iconSize,
            child: CircularProgressIndicator(strokeWidth: 2, color: fg),
          )
        else if (icon != null)
          Icon(icon, size: iconSize, color: fg),
        if ((icon != null || loading) && label != null) SizedBox(width: small ? 6 : 7),
        if (label != null)
          Flexible(
            child: Text(
              label!,
              style: TextStyle(color: fg, fontWeight: kind == BtnKind.primary ? FontWeight.w600 : FontWeight.w500, fontSize: small ? 12 : 13),
              overflow: TextOverflow.ellipsis,
            ),
          ),
      ],
    );
    final btn = Opacity(
      opacity: enabled || loading || off ? 1 : .45,
      child: Material(
        color: bg,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(small ? 6 : 8),
          side: BorderSide(color: border),
        ),
        clipBehavior: Clip.antiAlias,
        child: InkWell(
          onTap: enabled ? onPressed : null,
          hoverColor: kind == BtnKind.primary ? Colors.white.withValues(alpha: .18) : p.surface3,
          child: Padding(
            padding: label == null ? EdgeInsets.all(small ? 6 : 8) : EdgeInsets.symmetric(horizontal: small ? 10 : 14, vertical: small ? 6 : 8),
            child: content,
          ),
        ),
      ),
    );
    return tooltip == null ? btn : Tooltip(message: tooltip!, child: btn);
  }
}

/// Segmented control, the prototype's `.seg`.
class Seg<T> extends StatelessWidget {
  final List<(T, String)> options;
  final T value;
  final ValueChanged<T>? onChanged;
  final Set<T> disabled;
  final Map<T, String> tooltips;

  const Seg({super.key, required this.options, required this.value, this.onChanged, this.disabled = const {}, this.tooltips = const {}});

  TextStyle _style(Palette p, T v) =>
      TextStyle(fontSize: 13, fontWeight: v == value ? FontWeight.w600 : FontWeight.w500, color: v == value ? p.bg : (disabled.contains(v) ? p.dim : p.muted));

  /// The width the options take in a row at the user's text size.
  double rowWidth(BuildContext context) {
    final scaler = MediaQuery.textScalerOf(context);
    var w = 3.0 * 2 + 2;
    for (final (_, label) in options) {
      final tp = TextPainter(
        // In the page's font: the bare default is wider and sent a row
        // that fits under its words.
        text: TextSpan(
          text: label,
          style: DefaultTextStyle.of(context).style.merge(const TextStyle(fontSize: 13, fontWeight: FontWeight.w600)),
        ),
        textDirection: TextDirection.ltr,
        textScaler: scaler,
        maxLines: 1,
      )..layout();
      w += tp.width + 13 * 2 + 2;
      tp.dispose();
    }
    return w;
  }

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    Widget option(T v, String label, {required bool column}) {
      final on = v == value;
      final off = disabled.contains(v) || onChanged == null;
      Widget b = MouseRegion(
        cursor: off ? SystemMouseCursors.basic : SystemMouseCursors.click,
        child: GestureDetector(
          onTap: off || on ? null : () => onChanged!(v),
          child: AnimatedContainer(
            duration: const Duration(milliseconds: 150),
            margin: column ? const EdgeInsets.symmetric(vertical: 1) : const EdgeInsets.symmetric(horizontal: 1),
            padding: EdgeInsets.symmetric(horizontal: 13, vertical: column ? 8 : 6),
            // The chosen option is lit: the panel's ink as its fill.
            decoration: BoxDecoration(color: on ? p.text : Colors.transparent, borderRadius: BorderRadius.circular(column ? 11 : 99)),
            child: Text(label, style: _style(p, v)),
          ),
        ),
      );
      final tip = tooltips[v];
      return tip == null ? b : Tooltip(message: tip, child: b);
    }

    Widget box({required bool column}) => Container(
      padding: const EdgeInsets.all(3),
      decoration: BoxDecoration(
        color: p.bg2,
        borderRadius: BorderRadius.circular(column ? 14 : 99),
        border: Border.all(color: p.border),
      ),
      child: column
          ? Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [for (final (v, label) in options) option(v, label, column: true)])
          : Row(mainAxisSize: MainAxisSize.min, children: [for (final (v, label) in options) option(v, label, column: false)]),
    );
    // Too wide for a phone, or in large type: the options go one under the
    // other. Cut by the screen's edge, «Как в системе» and the second mode
    // of the rules were not seen, nor that the row scrolled.
    return LayoutBuilder(
      builder: (context, c) {
        if (!c.hasBoundedWidth) return box(column: false);
        if (rowWidth(context) > c.maxWidth) return box(column: true);
        return SingleChildScrollView(scrollDirection: Axis.horizontal, child: box(column: false));
      },
    );
  }
}

/// A text field that saves on Enter or when it loses focus, and shows the
/// saved value again if saving fails. With [explain] the text typed stays
/// instead, with why it was not saved under it; [validate] says so before
/// anything is sent.
class SavingField extends StatefulWidget {
  final String value;
  final Future<String?> Function(String) onSave;
  final double width;
  final bool mono;
  final bool numeric;
  final String? hint;
  final TextAlign align;
  final bool enabled;
  final bool explain;
  final String? Function(String)? validate;

  const SavingField({
    super.key,
    required this.value,
    required this.onSave,
    this.width = 160,
    this.mono = false,
    this.numeric = false,
    this.hint,
    this.align = TextAlign.start,
    this.enabled = true,
    this.explain = false,
    this.validate,
  });

  @override
  State<SavingField> createState() => _SavingFieldState();
}

class _SavingFieldState extends State<SavingField> {
  late final TextEditingController _c = TextEditingController(text: widget.value);
  final _focus = FocusNode();
  bool _error = false;
  String? _message;

  @override
  void initState() {
    super.initState();
    _focus.addListener(() {
      if (!_focus.hasFocus) _save();
    });
  }

  @override
  void didUpdateWidget(SavingField old) {
    super.didUpdateWidget(old);
    if (!_focus.hasFocus && old.value != widget.value) _c.text = widget.value;
  }

  Future<void> _save() async {
    if (_c.text == widget.value) {
      setState(() {
        _error = false;
        _message = null;
      });
      return;
    }
    final invalid = widget.validate?.call(_c.text);
    if (invalid != null) {
      setState(() {
        _error = true;
        _message = invalid;
      });
      return;
    }
    final err = await widget.onSave(_c.text);
    if (!mounted) return;
    setState(() {
      _error = err != null;
      _message = widget.explain ? err : null;
    });
    if (err != null && !_focus.hasFocus && !widget.explain) _c.text = widget.value;
  }

  @override
  void dispose() {
    _c.dispose();
    _focus.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return SizedBox(
      width: widget.width,
      child: TextField(
        controller: _c,
        focusNode: _focus,
        enabled: widget.enabled,
        textAlign: widget.align,
        onSubmitted: (_) => _save(),
        // Typing again: the old complaint no longer applies.
        onChanged: _message == null && !_error
            ? null
            : (_) => setState(() {
                _error = false;
                _message = null;
              }),
        keyboardType: widget.numeric ? TextInputType.number : null,
        inputFormatters: widget.numeric ? [FilteringTextInputFormatter.digitsOnly] : null,
        style: TextStyle(fontSize: 13, fontFamily: widget.mono ? monoFont : null, fontFamilyFallback: widget.mono ? monoFallback : null),
        decoration: InputDecoration(
          hintText: widget.hint,
          errorText: _message,
          errorMaxLines: 4,
          enabledBorder: _error
              ? OutlineInputBorder(
                  borderRadius: BorderRadius.circular(9),
                  borderSide: const BorderSide(color: errColor),
                )
              : null,
        ),
      ),
    );
  }
}

/// A question with its answers as buttons, the last one the main: the
/// value of the answer chosen, null when the dialog is closed otherwise.
Future<T?> askChoice<T>(
  BuildContext context, {
  required String title,
  required String text,
  required List<(T, String)> choices,
  BtnKind main = BtnKind.primary,
}) => showDialog<T>(
  context: context,
  builder: (context) => Dialog(
    child: SizedBox(
      width: 440,
      child: Padding(
        padding: const EdgeInsets.all(22),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(title, style: dialogTitle),
            const SizedBox(height: 10),
            Text(text, style: TextStyle(color: context.pal.muted, height: 1.4)),
            const SizedBox(height: 20),
            // Wraps rather than overflows on a narrow phone or in large type.
            Wrap(
              alignment: WrapAlignment.end,
              spacing: 8,
              runSpacing: 8,
              children: [
                for (final (i, (value, label)) in choices.indexed)
                  Btn(label: label, kind: i == choices.length - 1 ? main : BtnKind.normal, onPressed: () => Navigator.pop(context, value)),
              ],
            ),
          ],
        ),
      ),
    ),
  ),
);

/// An error's words cut to [maxLines]: a tap, or a click, shows them whole,
/// with the text the service sent ([raw]) under them for support. The
/// tooltip on a computer has the same words, not the service's English.
class ErrorText extends StatelessWidget {
  final String text;
  final String raw;
  final int maxLines;
  final TextStyle? style;
  final TextAlign? textAlign;
  const ErrorText({super.key, required this.text, this.raw = '', this.maxLines = 3, this.style, this.textAlign});

  @override
  Widget build(BuildContext context) {
    return Tooltip(
      message: text,
      child: MouseRegion(
        cursor: SystemMouseCursors.click,
        child: GestureDetector(
          behavior: HitTestBehavior.opaque,
          onTap: () => showErrorDetails(context, text: text, raw: raw),
          child: Text(text, textAlign: textAlign, maxLines: maxLines, overflow: TextOverflow.ellipsis, style: style),
        ),
      ),
    );
  }
}

/// An error whole: its words, and what the service said for support, to
/// copy, when that is more than the words.
Future<void> showErrorDetails(BuildContext context, {required String text, String raw = ''}) {
  final details = raw.trim();
  return showDialog<void>(
    context: context,
    builder: (context) {
      final p = context.pal;
      return Dialog(
        child: SizedBox(
          width: 460,
          child: SingleChildScrollView(
            padding: const EdgeInsets.all(22),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(tr('fmt.error.title'), style: dialogTitle),
                const SizedBox(height: 10),
                SelectableText(text, style: const TextStyle(height: 1.4)),
                if (details.isNotEmpty && details != text) ...[
                  const SizedBox(height: 14),
                  Text(tr('fmt.error.details'), style: TextStyle(color: p.muted, fontSize: 12)),
                  const SizedBox(height: 4),
                  SelectableText(
                    details,
                    style: TextStyle(color: p.dim, fontSize: 11.5, fontFamily: monoFont, fontFamilyFallback: monoFallback),
                  ),
                ],
                const SizedBox(height: 18),
                Wrap(
                  alignment: WrapAlignment.end,
                  spacing: 8,
                  runSpacing: 8,
                  children: [
                    if (details.isNotEmpty && details != text)
                      Btn(
                        label: tr('fmt.error.copy'),
                        icon: Icons.copy,
                        onPressed: () => Clipboard.setData(ClipboardData(text: '$text\n$details')),
                      ),
                    Btn(label: tr('fmt.error.close'), kind: BtnKind.primary, onPressed: () => Navigator.pop(context)),
                  ],
                ),
              ],
            ),
          ),
        ),
      );
    },
  );
}
