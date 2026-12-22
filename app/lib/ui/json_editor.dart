import 'package:flutter/material.dart';

import 'theme.dart';

/// What a stretch of JSON text is, for its colour.
enum JsonTokenKind { key, string, number, literal, punct, space, other }

/// A stretch of text: [start] up to [end], of one [kind]. No stretch crosses
/// a line, so a line is coloured whole.
class JsonToken {
  final JsonTokenKind kind;
  final int start, end;
  const JsonToken(this.kind, this.start, this.end);
}

/// Cuts [s] into [JsonToken]s that cover it from the first character to the
/// last. It reads what is there, right or wrong, and never fails: the text
/// is coloured while it is being typed.
List<JsonToken> tokenizeJson(String s) {
  final out = <JsonToken>[];
  var i = 0;
  bool isSpace(int c) => c == 0x20 || c == 0x09 || c == 0x0D;
  while (i < s.length) {
    final c = s.codeUnitAt(i);
    final start = i;
    if (c == 0x0A) {
      i++;
      out.add(JsonToken(JsonTokenKind.space, start, i));
    } else if (isSpace(c)) {
      while (i < s.length && isSpace(s.codeUnitAt(i))) {
        i++;
      }
      out.add(JsonToken(JsonTokenKind.space, start, i));
    } else if (c == 0x22) {
      i++;
      while (i < s.length) {
        final d = s.codeUnitAt(i);
        if (d == 0x5C) {
          i += 2;
          continue;
        }
        i++;
        if (d == 0x22 || d == 0x0A) break;
      }
      i = i.clamp(0, s.length);
      // A key when a colon follows on the line.
      var j = i;
      while (j < s.length && isSpace(s.codeUnitAt(j))) {
        j++;
      }
      out.add(JsonToken(j < s.length && s.codeUnitAt(j) == 0x3A ? JsonTokenKind.key : JsonTokenKind.string, start, i));
    } else if ('{}[],:'.contains(String.fromCharCode(c))) {
      i++;
      out.add(JsonToken(JsonTokenKind.punct, start, i));
    } else if (c == 0x2D || (c >= 0x30 && c <= 0x39)) {
      i++;
      while (i < s.length && RegExp(r'[0-9eE.+\-]').hasMatch(s[i])) {
        i++;
      }
      out.add(JsonToken(JsonTokenKind.number, start, i));
    } else if (RegExp(r'[a-z]').hasMatch(s[i])) {
      while (i < s.length && RegExp(r'[a-z]').hasMatch(s[i])) {
        i++;
      }
      final w = s.substring(start, i);
      out.add(JsonToken(w == 'true' || w == 'false' || w == 'null' ? JsonTokenKind.literal : JsonTokenKind.other, start, i));
    } else {
      i++;
      out.add(JsonToken(JsonTokenKind.other, start, i));
    }
  }
  return out;
}

/// A [TextEditingController] that colours JSON as it is typed (the text
/// itself is untouched, so selection and composing stay right), and marks
/// the line [errorLine] (1-based) when there is a problem on it.
class JsonEditingController extends TextEditingController {
  JsonEditingController({super.text});

  int? _errorLine;
  int? get errorLine => _errorLine;
  set errorLine(int? v) {
    if (v == _errorLine) return;
    _errorLine = v;
    notifyListeners();
  }

  static Color colorOf(Palette p, JsonTokenKind k) => switch (k) {
    JsonTokenKind.key => p.accentInk,
    JsonTokenKind.string => p.okInk,
    JsonTokenKind.number => p.warnInk,
    JsonTokenKind.literal => p.warnInk,
    JsonTokenKind.punct => p.dim,
    JsonTokenKind.space || JsonTokenKind.other => p.text,
  };

  @override
  TextSpan buildTextSpan({required BuildContext context, TextStyle? style, required bool withComposing}) {
    final p = context.pal;
    final t = text;
    var line = 1;
    final bad = _errorLine;
    final spans = <InlineSpan>[];
    for (final tok in tokenizeJson(t)) {
      final onBad = bad != null && line == bad;
      spans.add(
        TextSpan(
          text: t.substring(tok.start, tok.end),
          style: TextStyle(color: colorOf(p, tok.kind), backgroundColor: onBad ? p.errInk.withValues(alpha: .22) : null),
        ),
      );
      if (tok.kind == JsonTokenKind.space && t.codeUnitAt(tok.end - 1) == 0x0A) line++;
    }
    return TextSpan(style: style, children: spans);
  }
}

/// A field for JSON: monospace, coloured by [controller], filling the room
/// it is given and scrolling inside it.
class JsonEditor extends StatelessWidget {
  final JsonEditingController controller;
  final bool readOnly;
  final ValueChanged<String>? onChanged;
  final FocusNode? focusNode;
  final String? semanticLabel;
  final bool expands;

  /// With [expands] false, how many lines the field is at least and most.
  final int minLines, maxLines;

  const JsonEditor({
    super.key,
    required this.controller,
    this.readOnly = false,
    this.onChanged,
    this.focusNode,
    this.semanticLabel,
    this.expands = true,
    this.minLines = 6,
    this.maxLines = 14,
  });

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final border = OutlineInputBorder(
      borderRadius: BorderRadius.circular(10),
      borderSide: BorderSide(color: p.border2),
    );
    return TextField(
      controller: controller,
      focusNode: focusNode,
      readOnly: readOnly,
      onChanged: onChanged,
      expands: expands,
      minLines: expands ? null : minLines,
      maxLines: expands ? null : maxLines,
      textAlignVertical: TextAlignVertical.top,
      keyboardType: TextInputType.multiline,
      autocorrect: false,
      enableSuggestions: false,
      smartDashesType: SmartDashesType.disabled,
      smartQuotesType: SmartQuotesType.disabled,
      style: TextStyle(fontFamily: monoFont, fontFamilyFallback: monoFallback, fontSize: 12.5, height: 1.45, color: p.text),
      decoration: InputDecoration(
        isDense: true,
        filled: true,
        fillColor: readOnly ? p.surface2 : p.bg2,
        contentPadding: const EdgeInsets.all(12),
        border: border,
        enabledBorder: border,
        focusedBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(10),
          borderSide: const BorderSide(color: accent, width: 1.5),
        ),
      ),
    );
  }
}
