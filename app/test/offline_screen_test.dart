import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:coreshift/api/backend.dart';
import 'package:coreshift/api/models.dart';
import 'package:coreshift/l10n/strings.dart';
import 'package:coreshift/main.dart';
import 'package:coreshift/state/app_state.dart';
import 'package:coreshift/ui/theme.dart';
import 'package:coreshift/ui/widgets.dart';

/// The service is not there, or may not be used: every call fails.
class _NoService implements Backend {
  final bool denied;
  _NoService({this.denied = false});

  @override
  Future<dynamic> call(String method, String path, [Object? body]) async {
    if (denied) {
      throw DaemonOffline(tr('platform.access.linux', {'prefix': tr('platform.accessDenied'), 'group': 'coreshift'}), accessDenied: true);
    }
    throw DaemonOffline(tr('platform.service.notRunning'));
  }

  @override
  Stream<Event> events() => const Stream.empty();

  @override
  String get description => '/var/lib/coreshift/api.json';

  @override
  String get view => '';
}

void main() {
  Future<AppState> pump(WidgetTester tester, Backend backend, Size size) async {
    tester.view.physicalSize = size;
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final state = AppState(backend, prefs: {});
    await tester.runAsync(() async {
      state.start();
      for (var i = 0; i < 50 && state.offlineReason.isEmpty; i++) {
        await Future.delayed(const Duration(milliseconds: 20));
      }
    });
    await tester.pumpWidget(CoreShiftApp(state: state));
    await tester.pump();
    return state;
  }

  Future<void> finish(WidgetTester tester, AppState state) async {
    await tester.pumpWidget(const SizedBox());
    await tester.pump(const Duration(seconds: 10));
  }

  // The screen speaks of Linux's service: the tests run there.
  final linux = Platform.isLinux;

  for (final size in [const Size(360, 780), const Size(1280, 800)]) {
    testWidgets('a stopped service is said so, without a spinner, with what to do (${size.width.round()})', (tester) async {
      final state = await pump(tester, _NoService(), size);
      expect(find.text('Служба CoreShift не запущена'), findsOneWidget, reason: 'the title');
      expect(find.text('Подключение к службе…'), findsNothing);
      expect(find.byType(CircularProgressIndicator), findsNothing, reason: 'nothing is on its way');
      expect(find.text('Запустить службу'), findsOneWidget);
      expect(find.textContaining('Нажмите «Запустить службу»'), findsOneWidget);
      // The path of the service's file is for support, under «Подробнее».
      expect(find.textContaining('/var/lib/coreshift/api.json'), findsNothing);
      await tester.tap(find.text('Подробнее'));
      await tester.pump();
      expect(find.textContaining('/var/lib/coreshift/api.json'), findsOneWidget);
      // The card keeps clear of the screen's edges.
      final card = tester.getRect(find.ancestor(of: find.text('Запустить службу'), matching: find.byType(Panel)).first);
      expect(card.left, greaterThanOrEqualTo(16));
      expect(size.width - card.right, greaterThanOrEqualTo(16));
      if (size.width > 900) {
        // The sidebar's button is grey and says why it does nothing.
        expect(find.text('Служба недоступна'), findsOneWidget);
        final icon = tester.widget<Icon>(find.descendant(of: find.byType(IconButton), matching: find.byIcon(Icons.power_settings_new)).first);
        expect(icon.color, isNot(accent));
        await tester.tap(find.descendant(of: find.byType(IconButton), matching: find.byIcon(Icons.power_settings_new)).first);
        await tester.pump();
        expect(find.text('Подключиться можно будет, когда служба CoreShift ответит'), findsWidgets);
      }
      expect(tester.takeException(), isNull);
      await finish(tester, state);
    }, skip: !linux);

    testWidgets('no access: said once, and the command in a box to copy (${size.width.round()})', (tester) async {
      String? copied;
      tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(SystemChannels.platform, (call) async {
        if (call.method == 'Clipboard.setData') copied = (call.arguments as Map)['text'] as String?;
        return null;
      });
      addTearDown(() => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(SystemChannels.platform, null));
      final state = await pump(tester, _NoService(denied: true), size);
      expect(find.text('Нет доступа к службе'), findsOneWidget);
      expect(find.textContaining('Нет доступа к службе CoreShift'), findsNothing, reason: 'the title is not said twice');
      expect(find.text(r'sudo usermod -aG coreshift $USER'), findsOneWidget);
      expect(find.text('Запустить службу'), findsNothing);
      await tester.tap(find.byTooltip('Скопировать'));
      await tester.pump();
      expect(copied, r'sudo usermod -aG coreshift $USER');
      expect(find.text('Команда скопирована'), findsOneWidget);
      expect(tester.takeException(), isNull);
      await finish(tester, state);
    }, skip: !linux);
  }
}
