import 'package:flutter/foundation.dart';

import 'dart:ui' show PlatformDispatcher;

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'api/backend.dart';
import 'api/demo_backend.dart';
import 'l10n/strings.dart';
import 'platform/desktop.dart' as desktop;
import 'platform/platform.dart' as platform;
import 'state/app_state.dart';
import 'ui/shell.dart';
import 'ui/theme.dart';
import 'ui/zoom.dart';

/// `flutter run --dart-define=DEMO=true` runs on simulated data, without the
/// daemon.
const demo = bool.fromEnvironment('DEMO');

/// `--dart-define=DEMO_EMPTY=true` with DEMO: the demo starts as a fresh
/// install, with the first-run wizard.
const demoEmpty = bool.fromEnvironment('DEMO_EMPTY');

/// The bundled fonts' licences (SIL OFL 1.1), shown with the others.
Stream<LicenseEntry> _fontLicenses() async* {
  for (final (name, file) in [('Manrope', 'Manrope-OFL.txt'), ('JetBrains Mono', 'JetBrainsMono-OFL.txt')]) {
    yield LicenseEntryWithLineBreaks([name], await rootBundle.loadString('assets/fonts/$file'));
  }
}

/// `--tray` starts hidden in the tray: the service starts the app so after
/// updating CoreShift, and Windows at sign-in ("Автозапуск").
Future<void> main(List<String> args) async {
  WidgetsFlutterBinding.ensureInitialized();
  LicenseRegistry.addLicense(_fontLicenses);
  await desktop.initWindow(hidden: args.contains('--tray'));
  if (!demo) await platform.initPlatform();
  final prefs = await platform.loadPrefs();
  final keptJournal = demo ? null : await platform.loadKeptJournal();
  final Backend backend = demo ? DemoBackend(empty: demoEmpty, android: platform.isAndroid) : platform.createBackend();
  final state =
      AppState(
          backend,
          prefs: prefs,
          savePrefs: platform.savePrefs,
          daemonStarter: demo ? null : platform.daemonStarter,
          autostartSetter: demo ? null : platform.autostartSetter,
          askDisclaimer: true,
          askWizard: true,
          journalSaver: demo ? null : platform.saveJournal,
          keptJournal: keptJournal,
          journalKeeper: demo ? null : platform.keepJournal,
        )
        ..applyLanguage()
        ..start();
  // The app's own errors go into the journal, which support gets; they are
  // printed as before too.
  final flutterError = FlutterError.onError;
  FlutterError.onError = (d) {
    flutterError?.call(d);
    state.logAppError(d.exception, d.stack);
  };
  PlatformDispatcher.instance.onError = (e, st) {
    state.logAppError(e, st);
    return false;
  };
  // Links from a panel's "add to app" button: the one CoreShift was opened
  // with, and those opened while it runs.
  platform.onLink((link) => state.offerImport(link, ImportFrom.link));
  final link = await platform.initialLink(args);
  if (link != null) state.offerImport(link, ImportFrom.link);
  runApp(CoreShiftApp(state: state));
}

class CoreShiftApp extends StatefulWidget {
  final AppState state;
  const CoreShiftApp({super.key, required this.state});

  @override
  State<CoreShiftApp> createState() => _CoreShiftAppState();
}

class _CoreShiftAppState extends State<CoreShiftApp> {
  late ThemeMode themeMode = ThemeMode.values.asNameMap()[widget.state.prefs['theme']] ?? ThemeMode.dark;

  void _setTheme(ThemeMode m) {
    setState(() => themeMode = m);
    widget.state.setPref('theme', m.name);
  }

  @override
  void dispose() {
    widget.state.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    // Another language (the settings' «Язык») builds everything again.
    return ValueListenableBuilder<Lang>(valueListenable: appLang, builder: (context, _, _) => _app());
  }

  Widget _app() {
    return MaterialApp(
      title: 'CoreShift',
      debugShowCheckedModeBanner: false,
      theme: buildTheme(Brightness.light),
      darkTheme: buildTheme(Brightness.dark),
      themeMode: themeMode,
      // The colours blend from one theme into the other.
      themeAnimationDuration: const Duration(milliseconds: 450),
      themeAnimationCurve: Curves.easeInOut,
      builder: (context, child) => desktop.DesktopFrame(
        state: widget.state,
        child: UiZoom(state: widget.state, child: child!),
      ),
      home: Shell(state: widget.state, themeMode: themeMode, onThemeMode: _setTheme),
    );
  }
}
