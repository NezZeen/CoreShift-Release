part of '../app_state.dart';

/// Журнал: добавление строки с обрезкой (вывод ядер уходит первым) и очистка.
extension AppStateJournal on AppState {
  /// An error of the app itself (Flutter's, or one nobody caught): into the
  /// journal with the first lines of its stack, for the copy to support.
  /// The same error again within a few seconds (a widget failing at every
  /// frame) is said once.
  void logAppError(Object error, StackTrace? stack) {
    final frames = (stack?.toString() ?? '').split('\n').where((l) => l.trim().isNotEmpty).take(6);
    final text = [error.toString().trim(), ...frames].join('\n');
    final now = DateTime.now();
    final last = _lastAppError;
    if (last != null && last.$1 == text && now.difference(last.$2) < const Duration(seconds: 5)) return;
    _lastAppError = (text, now);
    _log(now, tr('app.src.app'), text, LogLevel.err);
    // The app may not live to the pause's end.
    _keepJournalNow();
  }

  /// The lines kept between runs: the app's and the service's events, not
  /// the cores' output, which names the sites opened and which the service
  /// replays itself. Without secrets ([redactForSupport]): the app's own
  /// lines can carry a subscription's link, and the file is an ordinary one
  /// beside the preferences.
  String keptJournalText() {
    final from = DateTime.now().subtract(AppState.journalKeepFor);
    final lines = [
      for (final l in logs)
        if (!l.output && l.time.isAfter(from)) l,
    ];
    return [
      for (final l in lines.skip(lines.length > AppState.journalKeepLines ? lines.length - AppState.journalKeepLines : 0))
        jsonEncode({'t': l.time.microsecondsSinceEpoch, 's': l.source, 'm': redactForSupport(l.message), 'l': l.level.name}),
    ].join('\n');
  }

  /// Puts back the lines of the earlier runs ([keptJournalText]); a line
  /// that does not read is left out.
  void _restoreJournal(String text) {
    final from = DateTime.now().subtract(AppState.journalKeepFor);
    for (final row in text.split('\n')) {
      if (row.trim().isEmpty) continue;
      try {
        final j = jsonDecode(row) as Map<String, dynamic>;
        final t = DateTime.fromMicrosecondsSinceEpoch(j['t'] as int);
        if (t.isBefore(from)) continue;
        final level = LogLevel.values.firstWhere((v) => v.name == j['l'], orElse: () => LogLevel.info);
        logs.add(LogLine(t, j['s'] as String, j['m'] as String, level));
      } catch (_) {}
    }
    logs.sort((a, b) => a.time.compareTo(b.time));
    logsRevision++;
  }

  void _keepJournalSoon() {
    if (journalKeeper == null || _disposed) return;
    _keepTimer ??= Timer(const Duration(seconds: 3), _keepJournalNow);
  }

  void _keepJournalNow() {
    _keepTimer?.cancel();
    _keepTimer = null;
    journalKeeper?.call(keptJournalText());
  }

  /// Adds a line to the journal, in the order of time rather than of
  /// arrival: the app's own first lines (the update notice) come before the
  /// service's replay of what happened earlier. A line already there, the
  /// same event replayed when the event stream reconnects, is not added
  /// twice. The output of cores and of the TUN layer comes in bursts, so it
  /// redraws only now and then.
  void _log(DateTime t, String source, String msg, LogLevel level, {bool output = false}) {
    // Nearly always the end: the walk back is over the few later lines.
    var i = logs.length;
    while (i > 0 && logs[i - 1].time.isAfter(t)) {
      i--;
    }
    for (var j = i - 1; j >= 0 && logs[j].time.isAtSameMomentAs(t); j--) {
      if (logs[j].source == source && logs[j].message == msg) return;
    }
    final line = LogLine(t, source, msg, level, output: output);
    logs.insert(i, line);
    // The cores' plain output (a verbose journal: hundreds of lines a
    // minute, which the page hides) goes first when the journal is full,
    // so it cannot push the connection's own lines out.
    if (AppState._chatter(line)) _chatterLines++;
    if (_chatterLines > AppState.chatterKeep) {
      final j = logs.indexWhere(AppState._chatter);
      if (j >= 0) {
        logs.removeAt(j);
        _chatterLines--;
      }
    }
    if (logs.length > AppState.logsKeep) {
      final gone = logs.length - AppState.logsKeep;
      _chatterLines -= logs.take(gone).where(AppState._chatter).length;
      logs.removeRange(0, gone);
    }
    logsRevision++;
    // The app's own lines can matter beyond the journal (a banner, the
    // checkup): they notify at once. The cores' output only ticks the
    // journal page, and not often.
    if (!output) {
      _notify();
      _keepJournalSoon();
    }
    _tickLogs();
  }

  /// Tells the journal page of new lines: at once if it has not just been
  /// told, else once the pause (a fifth of a second) is over.
  void _tickLogs() {
    if (_disposed) return;
    if (_logTimer != null) {
      _logPending = true;
      return;
    }
    logTick.value++;
    _logTimer = Timer(const Duration(milliseconds: 200), () {
      _logTimer = null;
      if (_logPending && !_disposed) {
        _logPending = false;
        _tickLogs();
      }
    });
  }
}
