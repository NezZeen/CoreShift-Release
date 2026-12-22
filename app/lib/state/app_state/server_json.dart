part of '../app_state.dart';

/// The JSON of a server (part B): the outbound the user may read and change
/// for Xray and sing-box, kept by the service (engine api_servercfg.go). A
/// server with its own JSON for a core runs on that core alone.
extension AppStateServerJson on AppState {
  static String _path(Subscription sub, NodeView n, [String tail = '']) => '/v1/servers/${sub.id}/${n.fingerprint}/config$tail';

  static Map<String, dynamic> _body(NodeView n, String core, [String? outbound]) => {'core': core, 'name': n.name, 'outbound': ?outbound};

  /// The service's list of [sub], after the edits changed it: the labels
  /// and the conflicts on its servers.
  Future<void> _reloadSubscription(String id) async {
    final sub = Subscription.fromJson(await backend.call('GET', '/v1/subscriptions/$id') as Json);
    subscriptions = [for (final s in subscriptions) s.id == id ? sub : s];
    _notify();
  }

  /// The JSON of [n] for [core]; null (with a toast) when the service refuses.
  Future<ServerConfig?> loadServerConfig(Subscription sub, NodeView n, String core) async {
    try {
      final q = Uri(queryParameters: {'core': core, 'name': n.name}).query;
      return ServerConfig.fromJson(await backend.call('GET', '${_path(sub, n)}?$q') as Json);
    } catch (e) {
      _failed(e);
      return null;
    }
  }

  JsonVerdict _verdict(Object e) {
    if (e is ApiError && e.status == 400) {
      final line = (e.body['line'] as num?)?.toInt() ?? 0;
      final kind = e.body['kind'] as String? ?? '';
      if (kind == 'core-missing') return JsonVerdict.bad(tr('servers.json.err.core_missing'), kind: kind);
      if (kind == 'core') return JsonVerdict.bad(tr('servers.json.err.core', {'error': _coreText(e.message)}), kind: kind);
      return JsonVerdict.bad(tr('servers.json.err.syntax', {'line': line}), line: line, kind: 'syntax');
    }
    _failed(e);
    return JsonVerdict.bad(humanApiError(e));
  }

  /// The core's own words of a refusal, without the colours of its terminal.
  static String _coreText(String raw) => raw.replaceAll(RegExp('\u001b\\[[0-9;]*m'), '').trim();

  /// «Проверить ядром»: the service checks [text] (syntax, the whole config,
  /// the core itself), saving nothing.
  Future<JsonVerdict> checkServerJson(Subscription sub, NodeView n, String core, String text) async {
    try {
      await backend.call('POST', _path(sub, n, '/check'), _body(n, core, text));
      return const JsonVerdict.ok();
    } catch (e) {
      return _verdict(e);
    }
  }

  /// «Сохранить»: checks as above, and keeps [text] as the server's JSON
  /// for [core]. The verdict, and the server's JSON as saved.
  Future<(JsonVerdict, ServerConfig?)> saveServerJson(Subscription sub, NodeView n, String core, String text) async {
    try {
      final cfg = ServerConfig.fromJson(await backend.call('PUT', _path(sub, n), _body(n, core, text)) as Json);
      _logAction(tr('servers.json.log.saved', {'name': n.name, 'core': core}));
      await _reloadSubscription(sub.id);
      return (const JsonVerdict.ok(), cfg);
    } catch (e) {
      return (_verdict(e), null);
    }
  }

  /// «Сбросить к подписке»: the server goes back to what the panel gives.
  Future<ServerConfig?> resetServerJson(Subscription sub, NodeView n, String core) async {
    try {
      final q = Uri(queryParameters: {'core': core, 'name': n.name}).query;
      final cfg = ServerConfig.fromJson(await backend.call('DELETE', '${_path(sub, n)}?$q') as Json);
      _logAction(tr('servers.json.log.reset', {'name': n.name, 'core': core}));
      await _reloadSubscription(sub.id);
      return cfg;
    } catch (e) {
      _failed(e);
      return null;
    }
  }

  /// The user's choice for a server the panel changed after an edit:
  /// [keepMine] makes the edit hold against the new server, else the edit
  /// goes and the panel's version is used.
  Future<ServerConfig?> resolveServerConflict(Subscription sub, NodeView n, String core, {required bool keepMine}) async {
    try {
      final cfg = ServerConfig.fromJson(
        await backend.call('POST', _path(sub, n, '/resolve'), {..._body(n, core), 'action': keepMine ? 'keep' : 'subscription'}) as Json,
      );
      await _reloadSubscription(sub.id);
      return cfg;
    } catch (e) {
      _failed(e);
      return null;
    }
  }

  /// Deletes an edit whose server the panel no longer sends.
  Future<bool> dropLostEdit(Subscription sub, LostEdit e) => _act(() async {
    final q = Uri(queryParameters: {'name': e.name, 'core': e.core, 'fingerprint': e.fingerprint}).query;
    final s = Subscription.fromJson(await backend.call('DELETE', '/v1/subscriptions/${sub.id}/overrides?$q') as Json);
    subscriptions = [for (final x in subscriptions) x.id == sub.id ? s : x];
    _notify();
  });
}
