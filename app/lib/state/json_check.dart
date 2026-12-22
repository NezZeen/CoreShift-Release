import 'dart:convert';

import '../l10n/strings.dart' show tr;

/// What is wrong with the text of a server's JSON, and where: [line] is the
/// 1-based line, 0 when the problem is not at a place.
class JsonProblem {
  final int line;
  final String message;
  const JsonProblem(this.line, this.message);

  @override
  String toString() => message;
}

/// The tag the outbound keeps (engine core.OutboundTag): the config's
/// routing leads to it.
const outboundTag = 'proxy';

/// The 1-based line of [offset] in [text].
int lineAt(String text, int offset) {
  final end = offset.clamp(0, text.length);
  var line = 1;
  for (var i = 0; i < end; i++) {
    if (text.codeUnitAt(i) == 0x0A) line++;
  }
  return line;
}

/// Checks [text] as the outbound of a server on the spot, as the service
/// will: JSON, one object, the tag [outboundTag]. Null when it is fine. The
/// service checks the same again, then the core; this one tells while typing.
JsonProblem? checkOutboundText(String text) {
  if (text.trim().isEmpty) return JsonProblem(1, tr('servers.json.err.empty'));
  Object? v;
  try {
    v = jsonDecode(text);
  } on FormatException catch (e) {
    final at = e.offset ?? text.length;
    final line = lineAt(text, at);
    // Cut off before its end: a bracket or a quote is not closed.
    final last = lineAt(text, text.trimRight().length);
    if (at >= text.trimRight().length) {
      return JsonProblem(last, tr('servers.json.err.end', {'line': last}));
    }
    return JsonProblem(line, tr('servers.json.err.syntax', {'line': line}));
  }
  if (v is! Map) return JsonProblem(1, tr('servers.json.err.object'));
  if (v['tag'] != outboundTag) {
    final at = text.indexOf('"tag"');
    return JsonProblem(at < 0 ? 1 : lineAt(text, at), tr('servers.json.err.tag', {'tag': outboundTag}));
  }
  return null;
}

/// The answer to «Проверить ядром» or «Сохранить»: [ok], else what is wrong
/// ([line] when the service named one) and who found it.
class JsonVerdict {
  final bool ok;
  final String message;
  final int line;

  /// 'syntax' (the service's own check), 'core' (the core refused the
  /// config), 'core-missing' or empty.
  final String kind;
  const JsonVerdict.ok() : ok = true, message = '', line = 0, kind = '';
  const JsonVerdict.bad(this.message, {this.line = 0, this.kind = ''}) : ok = false;
}
