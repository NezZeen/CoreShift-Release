part of '../app_state.dart';

/// The server list's own state: favourites, the last servers used, how the
/// list is sorted and grouped. Kept in the app's preferences, per user. The
/// servers removed from the list are the daemon's (Subscription.hiddenNodes):
/// it leaves them out of the switch to another server too.
extension AppStateServers on AppState {
  static String key(String subscription, String fingerprint) => '$subscription/$fingerprint';

  List<String> _prefList(String name) => [for (final v in (prefs[name] as List?) ?? const []) '$v'];

  Set<String> get favorites => _prefList('favorites').toSet();

  bool isFavorite(Subscription sub, NodeView n) => favorites.contains(key(sub.id, n.fingerprint));

  void toggleFavorite(Subscription sub, NodeView n) {
    final list = _prefList('favorites');
    final k = key(sub.id, n.fingerprint);
    if (!list.remove(k)) list.add(k);
    setPref('favorites', list);
  }

  /// Remembers the server connected to, the newest first.
  void noteRecent(String subscription, String fingerprint) {
    if (subscription.isEmpty || fingerprint.isEmpty) return;
    final k = key(subscription, fingerprint);
    final list = _prefList('recent')
      ..remove(k)
      ..insert(0, k);
    prefs['recent'] = list.take(8).toList();
    savePrefs?.call(prefs);
  }

  /// The favourites, in the order they were starred, then the servers used
  /// last, the newest first: up to [limit] in all, though every favourite is
  /// there. The ones a subscription no longer has, or that were removed from
  /// the list, are left out.
  List<(Subscription, NodeView)> quickNodes({int limit = 6}) {
    final out = <(Subscription, NodeView)>[];
    final seen = <String>{};
    final favs = _prefList('favorites');
    for (final (i, k) in [...favs, ..._prefList('recent')].indexed) {
      if ((i >= favs.length && out.length >= limit) || !seen.add(k)) continue;
      final at = k.indexOf('/');
      if (at < 0) continue;
      final sub = subscriptionById(k.substring(0, at));
      final node = sub?.nodes.where((n) => n.fingerprint == k.substring(at + 1)).firstOrNull;
      if (sub != null && node != null) out.add((sub, node));
    }
    return out;
  }

  /// The working node with the lowest ping among all subscriptions, if any
  /// was tested. While the connected server does not answer it is left out,
  /// in every subscription that has it: its ping is from before, and
  /// «Другой сервер» offered it again.
  ///
  /// The servers tested through themselves come first: a port that answers
  /// says nothing of whether the traffic goes through (the subscription may
  /// have run out, the key changed). Only when no server was tested so are
  /// the ones whose port or host answered taken. Results older than
  /// [Latency.fresh], or from another network, are left out.
  ///
  /// When the selected server is within a few milliseconds of the best, it
  /// is the one returned: a move for 3 ms would cost a reconnect.
  (Subscription, NodeView)? fastestNode({DateTime? now}) {
    final at = now ?? DateTime.now();
    final skip = serverUnresponsive ? selection.fingerprint : null;
    (Subscription, NodeView)? best, bestLight, current;
    var bestMs = 0, bestLightMs = 0, currentMs = 0;
    for (final sub in subscriptions) {
      for (final n in sub.nodes) {
        if (n.fingerprint == skip) continue;
        final l = latencyOf(sub.id, n.fingerprint);
        if (l == null || !l.ok || n.cores.isEmpty || l.staleAt(at, since: latencyNetworkSince)) continue;
        if (l.light) {
          if (bestLight == null || l.ms < bestLightMs) (bestLight, bestLightMs) = ((sub, n), l.ms);
        } else if (best == null || l.ms < bestMs) {
          (best, bestMs) = ((sub, n), l.ms);
        }
        if (isSelected(sub, n)) (current, currentMs) = ((sub, n), l.ms);
      }
    }
    final (pick, pickMs) = best != null ? (best, bestMs) : (bestLight, bestLightMs);
    if (pick == null) return null;
    final cur = current;
    if (cur != null && !isSelected(pick.$1, pick.$2)) {
      final curLight = latencyOf(cur.$1.id, cur.$2.fingerprint)!.light;
      final pickLight = latencyOf(pick.$1.id, pick.$2.fingerprint)!.light;
      if (curLight == pickLight && currentMs - pickMs <= max(10, pickMs ~/ 10)) return cur;
    }
    return pick;
  }

  /// How the server list is ordered: "sub" (as the subscription has it),
  /// "ping", "speed" or "name".
  String get serverSort => const {'sub', 'ping', 'speed', 'name'}.contains(prefs['server_sort']) ? prefs['server_sort'] as String : 'sub';

  bool get serverGroup => prefs['server_group'] == true;

  /// Removes the servers [fingerprints] of subscription [id] from the list,
  /// or brings them back. Returns whether the daemon took it.
  Future<bool> setNodesHidden(String id, List<String> fingerprints, {required bool hidden}) => _act(() async {
    final sub = Subscription.fromJson(await backend.call('POST', '/v1/subscriptions/$id/hidden', {'fingerprints': fingerprints, 'hidden': hidden}) as Json);
    subscriptions = [for (final s in subscriptions) s.id == id ? sub : s];
    _notify();
  });

  /// «Удалить из подписки»: the server leaves the list, with a toast to
  /// take it back. [label] is its name as the list shows it.
  Future<void> hideNode(Subscription sub, NodeView n, {String? label}) => hideNodes([(sub, n)], label: label);

  /// Removes [rows] from the list, one request per subscription, with one
  /// toast that brings them all back. [label] names a single server.
  Future<void> hideNodes(List<(Subscription, NodeView)> rows, {String? label}) async {
    final bySub = <String, Set<String>>{};
    for (final (sub, n) in rows) {
      (bySub[sub.id] ??= {}).add(n.fingerprint);
    }
    if (bySub.isEmpty) return;
    final done = <String, List<String>>{};
    for (final MapEntry(key: id, value: fps) in bySub.entries) {
      if (await setNodesHidden(id, fps.toList(), hidden: true)) done[id] = fps.toList();
    }
    if (done.isEmpty) return;
    final count = done.values.fold(0, (n, fps) => n + fps.length);
    final names = {for (final (_, n) in rows) n.name};
    _logAction(tr('servers.log.remove', {'names': names.join(', ')}));
    Future<void> undo() async {
      for (final MapEntry(key: id, value: fps) in done.entries) {
        await setNodesHidden(id, fps, hidden: false);
      }
    }

    toast(count == 1 ? tr('servers.removed.one', {'name': label ?? rows.first.$2.name}) : tr('servers.removed.many', {'n': count}), ToastKind.info, (
      tr('servers.undo'),
      undo,
    ));
  }
}
