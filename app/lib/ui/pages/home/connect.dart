part of '../home_page.dart';

/// How long the connection has been up, under "Подключено". It ticks on
/// its own, each tick timed to the next whole second since [since], so no
/// second is skipped or shown twice. When [since] moves while connected (a
/// reconnect: the same server picked again, a switch to a spare one, a new
/// network) the count starts over with a note saying so for a moment,
/// rather than seeming to run backwards.
///
/// While [ticks] notifies once a second (the traffic samples, which redraw
/// the speed beside it), the count moves with them rather than on its own:
/// one frame a second instead of two, half a second apart. Each frame
/// draws the whole window, which a computer without a graphics driver does
/// on its processor.
@visibleForTesting
class ConnectedTime extends StatefulWidget {
  final DateTime since;
  final bool tun;

  /// True while «Системный прокси» is on: a connection without TUN sets
  /// the proxy of the system by itself, rather than waiting for programs
  /// set up by hand.
  final bool systemProxy;
  final bool short;

  /// The clock; a fake one in tests.
  final DateTime Function() now;

  /// What else redraws the page about once a second, if anything.
  final Listenable? ticks;
  const ConnectedTime({super.key, required this.since, required this.tun, this.systemProxy = false, this.short = false, this.now = DateTime.now, this.ticks});

  /// How long after the last of [ticks] the count ticks by itself again.
  static const ticksLate = Duration(milliseconds: 1600);

  /// How long «переподключено» stays.
  static const noteFor = Duration(seconds: 3);

  @override
  State<ConnectedTime> createState() => _ConnectedTimeState();
}

class _ConnectedTimeState extends State<ConnectedTime> {
  Timer? _tick;
  Timer? _noteOff;
  bool _reconnected = false;

  /// Hidden (Android in the background, a window in the tray or minimized:
  /// its tickers are off, see DesktopFrame) nothing is drawn, so the time
  /// does not tick until the app shows again.
  bool _appShown = true;
  bool _tickers = true;
  bool get _shown => _appShown && _tickers;
  late final AppLifecycleListener _lifecycle;

  /// Where in the second since [since] the ticks come, in milliseconds,
  /// while they come; null while the count ticks by itself.
  int? _phase;

  @override
  void initState() {
    super.initState();
    widget.ticks?.addListener(_ticked);
    _lifecycle = AppLifecycleListener(
      onHide: () {
        _appShown = false;
        _tick?.cancel();
      },
      onShow: () {
        _appShown = true;
        if (mounted) setState(_schedule);
      },
    );
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final on = TickerMode.valuesOf(context).enabled;
    if (on == _tickers && _tick != null) return;
    _tickers = on;
    _schedule();
  }

  @override
  void didUpdateWidget(ConnectedTime old) {
    super.didUpdateWidget(old);
    if (old.ticks != widget.ticks) {
      old.ticks?.removeListener(_ticked);
      widget.ticks?.addListener(_ticked);
    }
    if (old.since.isAtSameMomentAs(widget.since)) return;
    _phase = null;
    _reconnected = true;
    _noteOff?.cancel();
    _noteOff = Timer(ConnectedTime.noteFor, () {
      if (mounted) setState(() => _reconnected = false);
    });
    _schedule();
  }

  @override
  void dispose() {
    widget.ticks?.removeListener(_ticked);
    _lifecycle.dispose();
    _tick?.cancel();
    _noteOff?.cancel();
    super.dispose();
  }

  /// The next tick, just past the next whole second of the count: a timer
  /// that fires a little early would otherwise show the same second again,
  /// and one second later skip one.
  void _schedule() {
    _tick?.cancel();
    if (!_shown) return;
    if (_phase != null) {
      _tick = Timer(ConnectedTime.ticksLate, () {
        if (!mounted) return;
        _phase = null;
        setState(_schedule);
      });
      return;
    }
    final into = widget.now().difference(widget.since).inMilliseconds % 1000;
    _tick = Timer(Duration(milliseconds: 1000 - into + 15), () {
      if (!mounted) return;
      setState(_schedule);
    });
  }

  /// A tick: the count shows the second it is in, counted from where in
  /// the second the ticks come, so one that comes up to half a second
  /// early or late shows the next second all the same. One further off
  /// than 0.4 s moves the count to it.
  void _ticked() {
    if (!mounted || !_shown) return;
    final ms = widget.now().difference(widget.since).inMilliseconds;
    final off = _phase == null ? 0 : (ms - _phase!) % 1000;
    if (_phase == null || (off > 400 && off < 600)) _phase = ms % 1000;
    setState(_schedule);
  }

  Duration _elapsed() {
    final d = widget.now().difference(widget.since);
    final phase = _phase;
    if (phase == null || d.isNegative) return d;
    return Duration(seconds: (d.inMilliseconds - phase + 500) ~/ 1000);
  }

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final d = _elapsed();
    final proxy = widget.systemProxy ? tr('home.connected.system_proxy') : tr('home.connected.proxy');
    final mode = widget.short
        ? (widget.tun ? '' : ' · ${widget.systemProxy ? tr('home.connected.system_proxy') : tr('home.connected.proxy_only')}')
        : ' · ${widget.tun ? tr('home.connected.all_apps') : proxy}';
    return AnimatedSwitcher(
      duration: const Duration(milliseconds: 250),
      child: Text.rich(
        key: ValueKey(_reconnected),
        TextSpan(
          children: [
            TextSpan(
              text: formatDuration(d.isNegative ? Duration.zero : d),
              style: figures(15, color: p.text),
            ),
            _reconnected
                ? TextSpan(
                    text: ' · ${tr('home.connected.reconnected')}',
                    style: TextStyle(color: p.okInk),
                  )
                : TextSpan(text: mode),
          ],
        ),
        style: TextStyle(color: p.muted, fontSize: 13.5),
      ),
    );
  }
}

/// The big round button: connects and disconnects, and its rings say how
/// the connection goes.
@visibleForTesting
class ConnectButton extends StatefulWidget {
  final ConnState state;
  final bool enabled;
  final VoidCallback onTap;
  final double size;

  /// Connected, but nothing gets through: yellow rather than the green
  /// that says all is well.
  final bool trouble;

  /// What a press does now («Подключить», «Отключить»…), for a screen
  /// reader and the tooltip.
  final String label;

  /// The tooltip names the keys that do the same (Ctrl+Enter): a computer.
  final bool shortcut;
  const ConnectButton({
    super.key,
    required this.state,
    required this.enabled,
    required this.onTap,
    this.size = 176,
    this.trouble = false,
    this.label = '',
    this.shortcut = false,
  });

  /// How many ripples go out once connected before the rings rest. An
  /// animation draws a frame for every refresh of the screen: one going
  /// for as long as the VPN was on kept an idle window busy all along.
  static const ripples = 3;

  @override
  State<ConnectButton> createState() => _ConnectButtonState();
}

class _ConnectButtonState extends State<ConnectButton> with SingleTickerProviderStateMixin {
  late final AnimationController _anim = AnimationController(vsync: this, duration: const Duration(milliseconds: 2400))..addStatusListener(_rippled);
  bool hover = false;

  int _ripplesLeft = 0;

  static bool _busy(ConnState s) => s == ConnState.connecting || s == ConnState.disconnecting || s == ConnState.noNetwork;

  @override
  void initState() {
    super.initState();
    _animate(null);
  }

  @override
  void didUpdateWidget(ConnectButton old) {
    super.didUpdateWidget(old);
    if (old.state != widget.state) _animate(old.state);
  }

  /// The arc turns for as long as the connection is under way; connected,
  /// a few ripples go out; otherwise nothing moves.
  void _animate(ConnState? was) {
    final s = widget.state;
    if (_busy(s)) {
      _ripplesLeft = 0;
      if (!_anim.isAnimating) _anim.repeat();
    } else if (s == ConnState.connected) {
      if (was == ConnState.connected) return;
      _ripplesLeft = ConnectButton.ripples - 1;
      _anim.forward(from: 0);
    } else {
      _ripplesLeft = 0;
      _anim.stop();
    }
  }

  void _rippled(AnimationStatus status) {
    // At the end of a ripple (t = 1) it has faded out entirely.
    if (status != AnimationStatus.completed || _ripplesLeft <= 0) return;
    _ripplesLeft--;
    _anim.forward(from: 0);
  }

  @override
  void dispose() {
    _anim.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final on = widget.state == ConnState.connected;
    // Waiting for the network turns as connecting does.
    final offline = widget.state == ConnState.noNetwork;
    final busy = widget.state == ConnState.connecting || widget.state == ConnState.disconnecting || offline;
    // A blocked connection is red too: traffic is refused until it is back.
    final failed = widget.state == ConnState.failed || widget.state == ConnState.blocked;
    // Green is through; connected with nothing getting through is yellow.
    final lit = widget.trouble ? warnColor : okColor;
    // The lamp's colour: amber stands by, green is through, yellow waits
    // for the network, red failed. On a light page yellow takes its darker
    // ink, or the ring around the button is hardly seen.
    final lamp = on ? lit : (failed ? errColor : (offline ? p.ink(warnColor) : (widget.enabled || busy ? accent : p.border2)));
    final glyph = on
        ? (widget.trouble ? const Color(0xFF3A2C00) : const Color(0xFF052A1D))
        : (failed ? errColor : (widget.enabled || busy ? p.accentInk : p.dim));
    final button = MouseRegion(
      cursor: widget.enabled ? SystemMouseCursors.click : SystemMouseCursors.basic,
      onEnter: (_) => setState(() => hover = true),
      onExit: (_) => setState(() => hover = false),
      child: GestureDetector(
        onTap: widget.enabled ? widget.onTap : null,
        child: AnimatedBuilder(
          animation: _anim,
          builder: (context, _) => CustomPaint(
            painter: _RingPainter(t: _anim.value, busy: busy, on: on, lamp: lamp, track: p.border, lit: lit),
            child: Padding(
              // Room for the rings around the button.
              padding: EdgeInsets.all(widget.size * .16),
              child: AnimatedScale(
                scale: hover && widget.enabled ? 1.03 : 1,
                duration: const Duration(milliseconds: 200),
                child: AnimatedContainer(
                  duration: const Duration(milliseconds: 350),
                  width: widget.size,
                  height: widget.size,
                  decoration: BoxDecoration(
                    shape: BoxShape.circle,
                    border: Border.all(
                      color: on ? lit : lamp.withValues(alpha: widget.enabled || busy || failed ? .9 : .6),
                      width: on ? 0 : 2.5,
                    ),
                    gradient: RadialGradient(
                      center: const Alignment(0, -.35),
                      radius: .95,
                      colors: on
                          ? (widget.trouble ? const [Color(0xFFF7DE84), Color(0xFFD9AE2E)] : const [Color(0xFF5FE0B2), Color(0xFF2DB585)])
                          : [p.surface2, p.surface],
                    ),
                    boxShadow: [
                      if (on) BoxShadow(color: lit.withValues(alpha: .5), blurRadius: 60, spreadRadius: -8),
                      if (!on && widget.enabled && hover) BoxShadow(color: accent.withValues(alpha: .28), blurRadius: 40, spreadRadius: -6),
                    ],
                  ),
                  child: Icon(Icons.power_settings_new, size: widget.size * .34, color: glyph),
                ),
              ),
            ),
          ),
        ),
      ),
    );
    if (widget.label.isEmpty) return button;
    return Semantics(
      button: true,
      enabled: widget.enabled,
      label: widget.label,
      child: Tooltip(
        message: widget.shortcut ? tr('home.connect_tip', {'action': widget.label}) : widget.label,
        // A screen reader has the label from above.
        excludeFromSemantics: true,
        child: button,
      ),
    );
  }
}

/// The rings around the button: a resting track, a turning amber arc
/// while it connects, and a ripple going out while connected.
class _RingPainter extends CustomPainter {
  final double t;
  final bool busy;
  final bool on;
  final Color lamp;
  final Color track;

  /// The colour of a connection: green, or yellow while nothing gets through.
  final Color lit;
  _RingPainter({required this.t, required this.busy, required this.on, required this.lamp, required this.track, this.lit = okColor});

  @override
  void paint(Canvas canvas, Size size) {
    final c = size.center(Offset.zero);
    final outer = size.width / 2 - 2;
    final inner = size.width / 2 / 1.32 + size.width * .04;
    final rest = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = 1.5;
    canvas.drawCircle(c, outer, rest..color = on ? lit.withValues(alpha: .35) : track);
    canvas.drawCircle(c, inner + (outer - inner) * .45, rest..color = on ? lit.withValues(alpha: .2) : track.withValues(alpha: .6));
    if (busy) {
      final paint = Paint()
        ..color = accent
        ..style = PaintingStyle.stroke
        ..strokeWidth = 3
        ..strokeCap = StrokeCap.round;
      canvas.drawArc(Rect.fromCircle(center: c, radius: outer), t * 2 * pi * 2.6, pi / 2.2, false, paint);
    }
    if (on) {
      final paint = Paint()
        ..color = lit.withValues(alpha: .55 * (1 - t))
        ..style = PaintingStyle.stroke
        ..strokeWidth = 2;
      canvas.drawCircle(c, inner + (outer - inner) * t, paint);
    }
  }

  @override
  bool shouldRepaint(_RingPainter old) => old.t != t || old.busy != busy || old.on != on || old.lamp != lamp || old.track != track || old.lit != lit;
}
