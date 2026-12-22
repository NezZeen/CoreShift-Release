part of '../servers_page.dart';

// ------------------------------------------------------------------ dialogs

/// What the add dialog's field holds.
enum AddSource { empty, link, servers, content, unknown, otherAppEncrypted }

/// The schemes of the server links the service reads
/// (engine/internal/subscription/links.go).
final _serverLinkRe = RegExp(r'^\s*(vless|vmess|trojan|ss|hy2|hysteria2|tuic|anytls|wireguard|wg)://\S', caseSensitive: false, multiLine: true);

/// How many server links [text] holds, one per line.
int serverLinkCount(String text) => _serverLinkRe.allMatches(text).length;

/// Tells a subscription link from server links, a subscription's content
/// (base64, Clash, sing-box or Xray JSON) and text that is none of them,
/// such as a provider's whole message copied by mistake. The service has
/// the last word; this is what the dialog says before it is asked.
AddSource addSourceKind(String text) {
  final t = text.trim();
  if (t.isEmpty) return AddSource.empty;
  if (RegExp(r'^https?://\S+$', caseSensitive: false).hasMatch(t) || isSealedLink(t)) return AddSource.link;
  // Happ's encrypted link, which only Happ opens.
  if (!t.contains('\n') && (parseImportLink(t)?.error.isNotEmpty ?? false)) return AddSource.otherAppEncrypted;
  if (serverLinkCount(t) > 0) return AddSource.servers;
  if (t.startsWith('{') || t.startsWith('[')) return AddSource.content;
  if (t.startsWith('proxies:') || t.contains('\nproxies:')) return AddSource.content;
  // Base64 of a list of links: one word of its alphabet, long enough.
  if (t.length >= 16 && RegExp(r'^[A-Za-z0-9+/=_\-\s]+$').hasMatch(t) && !t.contains(' ')) return AddSource.content;
  return AddSource.unknown;
}

Future<void> showAddSubscription(BuildContext context, AppState state) => showDialog(
  context: context,
  builder: (_) => _AddDialog(state: state),
);

class _AddDialog extends StatefulWidget {
  final AppState state;
  const _AddDialog({required this.state});

  @override
  State<_AddDialog> createState() => _AddDialogState();
}

class _AddDialogState extends State<_AddDialog> {
  final source = TextEditingController();
  final name = TextEditingController();
  bool busy = false;
  String? error;

  @override
  void initState() {
    super.initState();
    source.addListener(() => setState(() => error = null));
    _pasteIfLink();
  }

  /// Most users come with the link just copied: take it from the clipboard
  /// when it looks like one.
  Future<void> _pasteIfLink() async {
    final d = await Clipboard.getData(Clipboard.kTextPlain);
    final t = d?.text?.trim() ?? '';
    if (!mounted || source.text.isNotEmpty) return;
    if (RegExp(r'^((https?|vless|vmess|trojan|ss|hy2|hysteria2|tuic|anytls|wireguard)://|coreshift://crypt/)\S+', caseSensitive: false).hasMatch(t)) {
      source.text = t;
      source.selection = TextSelection(baseOffset: 0, extentOffset: t.length);
    }
  }

  @override
  void dispose() {
    source.dispose();
    name.dispose();
    super.dispose();
  }

  /// What the field holds, said under it as it is typed or pasted.
  (String, bool) get _detected {
    final t = source.text.trim();
    return switch (addSourceKind(t)) {
      AddSource.empty => (tr('servers.add.need_link'), false),
      AddSource.link => (tr('servers.add.detected_link'), false),
      AddSource.servers => (tr('servers.add.detected_servers', {'n': serverLinkCount(t)}), false),
      AddSource.content => (tr('servers.add.detected_content'), false),
      AddSource.unknown => (tr('servers.add.not_link'), true),
      AddSource.otherAppEncrypted => (tr('state.import.happCrypt'), true),
    };
  }

  /// Fills the form from a QR code: a subscription link, a panel's button
  /// link or server links.
  Future<void> _scan() async {
    String? text;
    try {
      text = await platform.scanQr();
    } catch (e) {
      setState(() => error = platform.scanQrError(e));
      return;
    }
    if (!mounted || text == null) return;
    final link = parseImportLink(text);
    if (link == null || link.error.isNotEmpty) {
      setState(() => error = link?.error ?? tr('servers.add.qr_empty'));
      return;
    }
    source.text = link.url.isNotEmpty ? link.url : link.content;
    if (link.name.isNotEmpty && name.text.isEmpty) name.text = link.name;
  }

  Future<void> _submit() async {
    if (source.text.trim().isEmpty) return;
    setState(() => busy = true);
    final err = await widget.state.addSubscription(source: source.text, name: name.text);
    if (!mounted) return;
    if (err == null) {
      Navigator.pop(context);
    } else {
      setState(() {
        busy = false;
        error = err;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final label = TextStyle(fontSize: 12, color: p.muted, fontWeight: FontWeight.w500);
    final compact = isCompact(context);
    final (detected, warn) = _detected;
    return Dialog(
      // A phone: the dialog takes the width, the paste button its icon.
      insetPadding: compact ? const EdgeInsets.symmetric(horizontal: 14, vertical: 24) : null,
      child: SizedBox(
        width: 520,
        child: Padding(
          padding: EdgeInsets.all(compact ? 18 : 22),
          // The form scrolls and the buttons stay under it: a phone on its
          // side, or one with the keyboard open, has 350 px of height, and
          // «Добавить» was under the edge.
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Flexible(
                child: SingleChildScrollView(
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(tr('servers.add'), style: dialogTitle),
                      const SizedBox(height: 4),
                      Text(platform.canScanQr ? tr('servers.add.info_scan') : tr('servers.add.info'), style: TextStyle(fontSize: 12, color: p.muted)),
                      const SizedBox(height: 14),
                      Text(tr('servers.add.link'), style: label),
                      const SizedBox(height: 6),
                      TextField(
                        controller: source,
                        autofocus: true,
                        minLines: 3,
                        maxLines: 6,
                        style: const TextStyle(fontFamily: monoFont, fontFamilyFallback: monoFallback, fontSize: 12.5),
                        decoration: InputDecoration(hintText: tr('servers.add.link_hint')),
                      ),
                      const SizedBox(height: 8),
                      ConstrainedBox(
                        constraints: const BoxConstraints(minHeight: 18),
                        child: Row(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            if (error != null) ...[const Icon(Icons.error_outline, size: 15, color: errColor), const SizedBox(width: 6)],
                            if (error == null && warn) ...[Icon(Icons.warning_amber_rounded, size: 15, color: p.ink(warnColor)), const SizedBox(width: 6)],
                            Expanded(
                              child: Text(
                                error ?? detected,
                                style: TextStyle(fontSize: 12, color: error != null ? errColor : (warn ? p.ink(warnColor) : p.muted)),
                              ),
                            ),
                          ],
                        ),
                      ),
                      const SizedBox(height: 8),
                      Text(tr('servers.add.name'), style: label),
                      const SizedBox(height: 6),
                      TextField(
                        controller: name,
                        style: const TextStyle(fontSize: 13),
                        decoration: InputDecoration(hintText: tr('servers.add.name_hint')),
                        onSubmitted: (_) => _submit(),
                      ),
                    ],
                  ),
                ),
              ),
              const SizedBox(height: 20),
              Row(
                children: [
                  Btn(
                    label: compact ? null : tr('servers.add.clipboard'),
                    tooltip: compact ? tr('servers.add.clipboard_tip') : null,
                    icon: Icons.content_paste,
                    kind: BtnKind.ghost,
                    onPressed: () async {
                      final d = await Clipboard.getData(Clipboard.kTextPlain);
                      if (d?.text != null) source.text = d!.text!.trim();
                    },
                  ),
                  if (platform.canScanQr)
                    Btn(tooltip: tr('servers.add.scan_tip'), icon: Icons.qr_code_scanner, kind: BtnKind.ghost, onPressed: busy ? null : _scan),
                  const SizedBox(width: 8),
                  // With large text the two go one under the other.
                  Expanded(
                    child: Wrap(
                      alignment: WrapAlignment.end,
                      spacing: 8,
                      runSpacing: 8,
                      children: [
                        Btn(label: tr('servers.cancel'), onPressed: busy ? null : () => Navigator.pop(context)),
                        Btn(label: tr('servers.add.short'), kind: BtnKind.primary, loading: busy, onPressed: source.text.trim().isEmpty ? null : _submit),
                      ],
                    ),
                  ),
                ],
              ),
            ],
          ),
        ),
      ),
    );
  }
}

/// The subscription's link as a QR code, to add it on a phone: CoreShift's
/// scanner or any other app's reads it. The link is the access key, so the
/// window says so.
Future<void> showSubscriptionQr(BuildContext context, Subscription sub, String url) {
  final QrCode code;
  try {
    code = QrCode.text(url);
  } on ArgumentError {
    return Future.value();
  }
  return showDialog<void>(
    context: context,
    builder: (context) {
      final p = context.pal;
      final compact = isCompact(context);
      return Dialog(
        insetPadding: compact ? const EdgeInsets.symmetric(horizontal: 14, vertical: 24) : null,
        child: SizedBox(
          width: 380,
          child: SingleChildScrollView(
            padding: EdgeInsets.all(compact ? 18 : 22),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                Text(sub.displayName, style: dialogTitle, textAlign: TextAlign.center),
                const SizedBox(height: 4),
                Text(
                  platform.isAndroid ? tr('servers.qr.android') : tr('servers.qr.desktop'),
                  style: TextStyle(fontSize: 12, color: p.muted),
                  textAlign: TextAlign.center,
                ),
                const SizedBox(height: 16),
                QrView(code: code, size: compact ? 260 : 280),
                const SizedBox(height: 14),
                Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    const Icon(Icons.lock_outline, size: 15, color: warnColor),
                    const SizedBox(width: 8),
                    Expanded(
                      child: Text(tr('servers.qr.warning'), style: TextStyle(fontSize: 12, color: p.muted)),
                    ),
                  ],
                ),
                const SizedBox(height: 18),
                Align(
                  alignment: Alignment.centerRight,
                  child: Btn(label: tr('servers.qr.done'), kind: BtnKind.primary, onPressed: () => Navigator.pop(context)),
                ),
              ],
            ),
          ),
        ),
      );
    },
  );
}

Future<String?> _askText(BuildContext context, String title, String initial) {
  final c = TextEditingController(text: initial);
  return showDialog<String>(
    context: context,
    builder: (context) => Dialog(
      child: SizedBox(
        width: 420,
        child: SingleChildScrollView(
          padding: const EdgeInsets.all(22),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(title, style: dialogTitle),
              const SizedBox(height: 14),
              TextField(controller: c, autofocus: true, onSubmitted: (v) => Navigator.pop(context, v.trim())),
              const SizedBox(height: 8),
              Text(tr('servers.rename.hint'), style: TextStyle(fontSize: 12, color: context.pal.dim)),
              const SizedBox(height: 18),
              Row(
                mainAxisAlignment: MainAxisAlignment.end,
                children: [
                  Btn(label: tr('servers.cancel'), onPressed: () => Navigator.pop(context)),
                  const SizedBox(width: 8),
                  Btn(label: tr('servers.save'), kind: BtnKind.primary, onPressed: () => Navigator.pop(context, c.text.trim())),
                ],
              ),
            ],
          ),
        ),
      ),
    ),
  );
}

Future<bool> _confirm(BuildContext context, String title, String text) async {
  final r = await showDialog<bool>(
    context: context,
    builder: (context) => Dialog(
      child: SizedBox(
        width: 420,
        child: SingleChildScrollView(
          padding: const EdgeInsets.all(22),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(title, style: dialogTitle),
              const SizedBox(height: 10),
              Text(text, style: TextStyle(color: context.pal.muted)),
              const SizedBox(height: 20),
              // Wraps rather than overflows on a narrow phone or in large type.
              Wrap(
                alignment: WrapAlignment.end,
                spacing: 8,
                runSpacing: 8,
                children: [
                  Btn(label: tr('servers.cancel'), onPressed: () => Navigator.pop(context, false)),
                  Btn(label: tr('servers.sub.delete'), kind: BtnKind.danger, onPressed: () => Navigator.pop(context, true)),
                ],
              ),
            ],
          ),
        ),
      ),
    ),
  );
  return r == true;
}
