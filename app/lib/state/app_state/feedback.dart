part of '../app_state.dart';

/// Что видит пользователь: всплывающие сообщения, неудачные действия и открытие ссылок.
extension AppStateFeedback on AppState {
  /// Opens a link the panel sent (its support chat, the subscription's
  /// page). Only web, Telegram and mail links: another scheme could start
  /// a program. The link is not shown, it may carry the subscription's token.
  Future<void> openLink(String url) async {
    final u = Uri.tryParse(url.trim());
    final ok = u != null && (u.scheme == 'tg' || u.scheme == 'mailto' || ((u.scheme == 'https' || u.scheme == 'http') && u.host.isNotEmpty));
    if (!ok) {
      toast(tr('state.link.cannotOpen'), ToastKind.err);
      return;
    }
    if (linkOpener == null && backend is DemoBackend) {
      toast(tr('state.link.demo'));
      return;
    }
    try {
      if (await (linkOpener ?? platform.openUrl)(u.toString())) return;
    } catch (_) {}
    toast(tr('state.link.noApp'), ToastKind.err);
  }

  // ---------------------------------------------------------------- toasts

  /// Shows [message] for a few seconds; one with an [action] («Отменить»)
  /// stays a little longer, to give time to press it, and so does an error
  /// of more than a line, to be read to its end. [key] is what it reports,
  /// when the same may be reported twice in other words: a failed connect
  /// comes as the response and as an event of the daemon, the response's
  /// text maybe without the code the event has.
  void toast(String message, [ToastKind kind = ToastKind.info, (String, VoidCallback)? action, String? key]) {
    final now = DateTime.now();
    _toastKeys.removeWhere((_, at) => now.difference(at) > const Duration(seconds: 15));
    if (toasts.any((t) => t.message == message)) return;
    if (key != null && key.isNotEmpty) {
      if (_toastKeys.containsKey(key)) return;
      _toastKeys[key] = now;
    }
    final t = Toast(++_toastSeq, message, kind, action: action);
    toasts.add(t);
    _notify();
    final long = kind == ToastKind.err && message.length > 70;
    Timer(Duration(seconds: action != null || long ? 9 : 5), () {
      toasts.remove(t);
      _notify();
    });
  }

  /// An error [humanApiError] has no words for, which it says only as
  /// «Что-то пошло не так»: the journal has it as it came.
  void _noteUnknown(Object e) {
    if (e is ApiError && e.code.isNotEmpty) return;
    final raw = (e is ApiError ? e.message : '$e').trim();
    if (raw.isEmpty || knownError(raw) || RegExp('[а-яёА-ЯЁ]').hasMatch(raw)) return;
    _log(DateTime.now(), tr('app.src.service'), raw, LogLevel.err);
  }

  void dismissToast(Toast t) {
    toasts.remove(t);
    _notify();
  }

  /// Runs an action, turning failures into an error toast. Returns whether
  /// it succeeded.
  Future<bool> _act(Future<void> Function() f) async {
    try {
      await f();
      return true;
    } catch (e) {
      _failed(e);
      if (e is DaemonOffline) _lost(e);
      return false;
    }
  }

  /// Says that an action failed with [e]: a toast in the app's language,
  /// and in the journal what it was when the toast says no more than
  /// «Что-то пошло не так». [delay]: the service's event about it may come
  /// a moment later and says the same, with its code.
  void _failed(Object e, {Duration delay = Duration.zero}) {
    final raw = e is ApiError ? e.message : '$e';
    void say() {
      if (!_toastKeys.containsKey(raw.trim())) _noteUnknown(e);
      toast(humanApiError(e), ToastKind.err, null, raw.trim());
    }

    if (delay == Duration.zero) {
      say();
    } else {
      Timer(delay, () {
        if (!_disposed) say();
      });
    }
  }
}
