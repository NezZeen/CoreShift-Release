part of '../app_state.dart';

/// Where a link to add came from.
enum ImportFrom {
  /// A panel's "add to app" button, or a link opened with CoreShift.
  link,
  clipboard,
  qr,
}

/// Subscriptions that come from outside the add dialog: links opened with
/// CoreShift, the clipboard, QR codes. Each is offered first ([pendingImport],
/// which the shell shows); nothing is added without the user.
extension AppStateImports on AppState {
  /// Offers to add what [text] links to. From the clipboard only links that
  /// look like subscriptions count, each offered once, and nothing is said
  /// about the rest; elsewhere a link that is no subscription says so.
  Future<void> offerImport(String text, ImportFrom from) async {
    final quiet = from == ImportFrom.clipboard;
    final link = parseImportLink(text, strict: quiet);
    if (link == null) {
      if (!quiet) toast(tr(from == ImportFrom.qr ? 'state.import.qrNoLink' : 'state.import.notLink'), ToastKind.err);
      return;
    }
    if (link.error.isNotEmpty) {
      if (!quiet) toast(link.error, ToastKind.err);
      return;
    }
    // A coreshift://crypt/ link hides its address from the app: the service
    // tells a subscription added twice (409).
    if (link.url.isNotEmpty && !link.sealed) {
      // The list has the links without their tokens, and two links of one
      // panel can look alike that way (a short path, the same last four
      // characters): a look-alike is compared whole before saying so.
      final lookAlikes = subscriptions.where((s) => s.url == maskedUrl(link.url)).toList();
      if (subscriptions.any((s) => s.url == link.url) || (lookAlikes.isNotEmpty && await _addedAs(lookAlikes, link.url))) {
        if (!quiet) toast(tr('state.import.alreadyAdded'));
        return;
      }
    }
    if (quiet) {
      // Only a fingerprint: the link itself carries an access token.
      final fp = linkFingerprint(link.source);
      if (prefs['clipboard_offered'] == fp) return;
      setPref('clipboard_offered', fp);
    }
    pendingImport = link;
    importFrom = from;
    _notify();
  }

  /// Whether one of [subs], whose links look like [url] without their
  /// tokens, has [url] itself; the service tells their whole links. One it
  /// cannot tell (an older service) counts as the same, as before.
  Future<bool> _addedAs(List<Subscription> subs, String url) async {
    for (final s in subs) {
      try {
        if ((await backend.call('GET', '/v1/subscriptions/${s.id}/url') as Json)['url'] == url) return true;
      } catch (_) {
        return true;
      }
    }
    return false;
  }

  /// Adds the offered subscription; returns the error, if any, for the
  /// window to show.
  Future<String?> acceptImport() async {
    final l = pendingImport;
    if (l == null) return null;
    final err = await addSubscription(source: l.url.isNotEmpty ? l.url : l.content, name: l.name);
    if (err == null) {
      pendingImport = null;
      _notify();
    }
    return err;
  }

  void dismissImport() {
    pendingImport = null;
    _notify();
  }

  /// "Ссылки из буфера обмена" in the settings, on unless turned off.
  bool get clipboardImport => prefs['clipboard_import'] != false;

  /// Offers a subscription link the user has just copied, as Happ does.
  /// Called when the app comes to the front.
  Future<void> checkClipboard() async {
    if (!loaded || !online || !clipboardImport || pendingImport != null || backend is DemoBackend) return;
    try {
      final text = (await Clipboard.getData(Clipboard.kTextPlain))?.text;
      if (text != null) await offerImport(text, ImportFrom.clipboard);
    } catch (_) {
      // No access to the clipboard right now; next time.
    }
  }

  /// Scans a QR code with the phone's camera and offers what it links to.
  Future<void> scanQr() async {
    try {
      final text = await platform.scanQr();
      if (text != null) await offerImport(text, ImportFrom.qr);
    } catch (e) {
      toast(platform.scanQrError(e), ToastKind.err);
    }
  }
}
