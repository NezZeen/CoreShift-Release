import 'package:flutter_test/flutter_test.dart';

import 'package:coreshift/api/demo_backend.dart';
import 'package:coreshift/api/models.dart';
import 'package:coreshift/state/app_state.dart';

// A subscription removed with «Отменить» still on screen, and the app quit
// before the toast's time was up (the tray's «Выход»): it came back at the
// next start. Quitting removes it at once.
void main() {
  test('quitting removes at once a subscription whose undo still waits', () async {
    final backend = DemoBackend();
    final state = AppState(backend);
    addTearDown(state.dispose);
    state.start();
    for (var i = 0; i < 750 && !state.loaded; i++) {
      await Future.delayed(const Duration(milliseconds: 20));
    }
    expect(state.loaded, isTrue);
    final id = state.subscriptions.first.id;
    state.removeSubscriptionLater(id, grace: const Duration(hours: 1));
    expect(state.subscriptionById(id), isNull);

    await state.removeSubscriptionsNow();
    final listed = [
      for (final s in await backend.call('GET', '/v1/subscriptions') as List) Subscription.fromJson((s as Map).cast()).id,
    ];
    expect(listed, isNot(contains(id)));
    // Nothing waits any more: a second quit has nothing to do.
    await state.removeSubscriptionsNow();
  });
}
