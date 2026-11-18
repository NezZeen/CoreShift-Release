import 'package:flutter/widgets.dart';

import '../platform/platform.dart' as platform;
import '../state/app_state.dart';

/// How much larger than drawn by the system the window's content is shown.
/// "auto" leaves a window up to 1600 points wide as it is and grows the
/// content of a wider one, up to a quarter at 2560: on a big monitor at the
/// system's 100 % the pages, kept to 1180 points, sat small in the middle
/// of an empty window, their text a strain to read from a desk's distance.
/// Steps of 5 %, so a window being resized does not lay the pages out at
/// every point of its width. A phone has the system's text size instead.
double uiZoomFor(String pref, double width, {bool desktop = true}) {
  if (!desktop) return 1;
  switch (pref) {
    case '115':
      return 1.15;
    case '130':
      return 1.3;
    case '100':
      return 1;
  }
  final grow = ((width - 1600) / 3840).clamp(0.0, .25);
  return 1 + (grow * 20).floor() / 20;
}

/// The app at the size [uiZoomFor] gives: laid out in a window as many
/// times smaller, then drawn larger, so the pages, the dialogs and the
/// menus grow together and the narrow layouts still see their width. The
/// tree is the same at any size: a change of the size keeps the pages'
/// state, the scroll and the text being typed.
class UiZoom extends StatelessWidget {
  final AppState state;
  final Widget child;
  const UiZoom({super.key, required this.state, required this.child});

  @override
  Widget build(BuildContext context) {
    return ListenableBuilder(
      listenable: state,
      builder: (context, _) {
        final mq = MediaQuery.of(context);
        final z = uiZoomFor(state.uiScale, mq.size.width, desktop: platform.isLinux || platform.isWindows);
        final size = mq.size / z;
        return MediaQuery(
          data: mq.copyWith(
            size: size,
            devicePixelRatio: mq.devicePixelRatio * z,
            padding: mq.padding / z,
            viewPadding: mq.viewPadding / z,
            viewInsets: mq.viewInsets / z,
          ),
          child: FittedBox(
            fit: BoxFit.fill,
            alignment: Alignment.topLeft,
            child: SizedBox.fromSize(size: size, child: child),
          ),
        );
      },
    );
  }
}
