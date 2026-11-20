import 'dart:io';

import 'package:flutter_test/flutter_test.dart';

import 'package:coreshift/platform/platform_io.dart' as io;

/// The preferences and the journal kept beside them, in a real folder.
void main() {
  late Directory dir;
  setUp(() {
    dir = Directory.systemTemp.createTempSync('coreshift-prefs');
    io.debugConfigDir = dir.path;
  });
  tearDown(() {
    io.debugConfigDir = null;
    dir.deleteSync(recursive: true);
  });

  test('preferences saved one after another without waiting: the last ones are read back whole', () async {
    // setPref saves at once and does not wait: a long save and a short one
    // after it wrote into the same file together, and a file of the short
    // one's start and the long one's end was no JSON at the next start, all
    // the preferences lost, the disclaimer and the wizard asked again.
    final long = {
      'theme': 'dark',
      'servers_folded': [for (var i = 0; i < 4000; i++) 'c:country-$i'],
    };
    final short = {'theme': 'light'};
    final saves = <Future<void>>[];
    for (var i = 0; i < 20; i++) {
      saves.add(io.savePrefs(i.isEven ? long : short));
    }
    saves.add(io.savePrefs({...short, 'last': true}));
    await Future.wait(saves);
    expect(await io.loadPrefs(), {'theme': 'light', 'last': true});
    expect(dir.listSync().map((e) => e.uri.pathSegments.last), ['ui.json'], reason: 'no temporary file is left');
  });

  test('a damaged or missing file reads as no preferences', () async {
    expect(await io.loadPrefs(), isEmpty);
    File('${dir.path}/ui.json').writeAsStringSync('{"theme": "da');
    expect(await io.loadPrefs(), isEmpty);
  });

  test('the journal kept: the last text written, read back', () async {
    expect(await io.loadKeptJournal(), isNull);
    final writes = [for (var i = 0; i < 10; i++) io.keepJournal('line $i\n' * (i.isEven ? 2000 : 1))];
    await Future.wait(writes);
    expect(await io.loadKeptJournal(), 'line 9\n');
    expect(dir.listSync().map((e) => e.uri.pathSegments.last), ['journal.jsonl']);
  });
}
