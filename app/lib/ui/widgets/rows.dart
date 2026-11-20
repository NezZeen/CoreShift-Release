part of '../widgets.dart';

class SectionLabel extends StatelessWidget {
  final String text;
  const SectionLabel(this.text, {super.key});

  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.only(bottom: 8),
    child: Text(
      text,
      style: TextStyle(fontSize: 12, color: context.pal.dim, fontWeight: FontWeight.w600),
    ),
  );
}

/// A settings line: title and description on the left, a control on the right.
/// While [enabled] is false the whole line reads as switched off: dimmed,
/// with the control itself disabled.
class SettingRow extends StatelessWidget {
  final String title;
  final String? description;
  final Widget? descriptionWidget;
  final Widget? trailing;
  final bool first;
  final bool enabled;

  /// What a phone shows of [description] under the title; its first
  /// sentence when not given. The whole of it is behind an icon.
  final String? short;

  const SettingRow({
    super.key,
    required this.title,
    this.description,
    this.descriptionWidget,
    this.trailing,
    this.first = false,
    this.enabled = true,
    this.short,
  });

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final compact = isCompact(context);
    final lead = compact && description != null ? (short ?? leadSentence(description!)) : null;
    final text = Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        if (compact && description != null) ...[
          // On a phone a line of the explanation, the rest behind an icon.
          Row(
            children: [
              Flexible(
                child: Text(title, style: const TextStyle(fontWeight: FontWeight.w500)),
              ),
              if (lead != description) InfoIcon(title: title, text: description!),
            ],
          ),
          Padding(
            padding: const EdgeInsets.only(top: 2),
            child: Text(
              lead!,
              maxLines: 2,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(fontSize: 12, color: p.muted),
            ),
          ),
        ] else
          Text(title, style: const TextStyle(fontWeight: FontWeight.w500)),
        if (description != null && !compact)
          Padding(
            padding: const EdgeInsets.only(top: 2),
            child: Text(description!, style: TextStyle(fontSize: 12, color: p.muted)),
          ),
        if (descriptionWidget != null) Padding(padding: const EdgeInsets.only(top: 4), child: descriptionWidget!),
      ],
    );
    // On a phone a wide control goes under the text; a switch, a word or a short field stays beside it.
    final t = trailing;
    final narrow = t is Switch || t is Text || (t is SavingField && t.width <= 100);
    // A segmented control that leaves the words too little room goes under
    // them on a desktop too: in large type it ran past the window's edge.
    return LayoutBuilder(
      builder: (context, c) {
        final below = t != null && !narrow && (compact || (t is Seg && c.maxWidth - t.rowWidth(context) - 14 < scaledWidth(context, 180)));
        return _body(p, text, below);
      },
    );
  }

  /// A switch says on its own only whether it is on: a screen reader
  /// names it by the line's title.
  Widget _labelled(Widget t) => t is Switch ? Semantics(label: title, child: t) : t;

  Widget _body(Palette p, Widget text, bool below) {
    final t = trailing;
    final body = Container(
      padding: EdgeInsets.only(top: first ? 0 : 13, bottom: 13),
      decoration: BoxDecoration(
        border: first ? null : Border(top: BorderSide(color: p.border)),
      ),
      child: below
          ? Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                text,
                const SizedBox(height: 10),
                // A field takes the whole width, so an address is seen whole;
                // a segmented control has it to tell whether it fits a row.
                if (t is SavingField || t is Seg)
                  t!
                else
                  Align(
                    alignment: Alignment.centerLeft,
                    child: SingleChildScrollView(scrollDirection: Axis.horizontal, child: trailing),
                  ),
              ],
            )
          : Row(
              children: [
                Expanded(child: text),
                if (trailing != null) ...[const SizedBox(width: 14), _labelled(trailing!)],
              ],
            ),
    );
    if (enabled) return body;
    return Opacity(opacity: .55, child: body);
  }
}

/// The first sentence of [text], or its first line: what a phone shows of
/// an explanation.
String leadSentence(String text) {
  final nl = text.indexOf('\n');
  final line = nl < 0 ? text : text.substring(0, nl);
  final end = RegExp(r'[.!?…](?=\s)').firstMatch(line);
  return (end == null ? line : line.substring(0, end.end)).trim();
}

/// An "i" that shows [text] in a sheet: a phone's stand-in for the
/// explanations a desktop page shows inline.
class InfoIcon extends StatelessWidget {
  final String title;
  final String text;
  const InfoIcon({super.key, required this.title, required this.text});

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    return Semantics(
      label: tr('rows.info', {'title': title}),
      button: true,
      child: InkResponse(
        radius: 18,
        onTap: () => showModalBottomSheet<void>(
          context: context,
          backgroundColor: p.surface,
          builder: (context) => SafeArea(
            child: Padding(
              padding: const EdgeInsets.fromLTRB(20, 22, 20, 24),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(title, style: dialogTitle),
                  const SizedBox(height: 8),
                  Text(text, style: TextStyle(color: p.muted, height: 1.45)),
                ],
              ),
            ),
          ),
        ),
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
          child: Icon(Icons.info_outline, size: scaledWidth(context, 15, max: 26), color: p.dim),
        ),
      ),
    );
  }
}
