import 'dart:math';

import 'package:flutter/foundation.dart' show listEquals;
import 'package:flutter/material.dart';

import '../../api/punycode.dart';
import '../../l10n/strings.dart';
import '../../platform/platform.dart' as platform;
import '../../state/app_state.dart';
import '../theme.dart';
import '../widgets.dart';

/// An address or subnet ("203.0.113.7", "10.8.0.0/16", "2001:db8::/32")
/// rather than a site name.
bool isIpEntry(String v) => RegExp(r'^[0-9.]+(/\d{1,2})?$').hasMatch(v) || (v.contains(':') && RegExp(r'^[0-9a-fA-F:.]+(/\d{1,3})?$').hasMatch(v));

/// Splits what the user typed or pasted into separate entries.
List<String> splitEntries(String input) => input.split(RegExp(r'[\s,;]+')).map((d) => d.trim()).where((d) => d.isNotEmpty).toList();

/// Russian top-level domains, the only names in another script that make
/// sense without a dot: everything under .рф.
const _idnZones = {'рф', 'рус', 'москва', 'онлайн', 'сайт', 'орг', 'дети'};

/// What was typed into a list, sorted: [names] and [ips] to add, the site
/// [taken] from a link, the entries that cannot be added ([bad], as typed)
/// and why, one line each ([errors]).
typedef ListEntries = ({List<String> names, List<String> ips, List<String> taken, List<String> bad, List<String> errors});

/// Sorts what the user typed or pasted. A link copied from the browser
/// gives its site ("https://www.sberbank.ru/ru/person" → "sberbank.ru"); a
/// word that is no address, as «госуслуги», is said so, as is what the
/// service would reject. Without [withIps] every entry is a name.
ListEntries readListEntries(String input, {bool withIps = true}) {
  final names = <String>[], ips = <String>[], taken = <String>[], bad = <String>[], errors = <String>[];
  for (final raw in splitEntries(input)) {
    if (withIps && isIpEntry(raw)) {
      ips.add(raw);
      continue;
    }
    var v = raw;
    var link = false;
    if (v.contains('://') || v.contains('/') || v.contains('?')) {
      final u = Uri.tryParse(v.contains('://') ? v : 'http://$v');
      if (u != null && u.host.isNotEmpty) {
        v = Uri.decodeComponent(u.host);
        link = true;
      }
    }
    v = v.toLowerCase().replaceAll(RegExp(r'^\*?\.+|\.+$'), '');
    // The «www.» of a link is not part of the site: its subdomains go too.
    if (v.startsWith('www.') && v.indexOf('.', 4) > 0) {
      v = v.substring(4);
      link = true;
    }
    if (withIps && isIpEntry(v)) {
      ips.add(v);
      if (link) taken.add(v);
      continue;
    }
    final err = _nameError(raw, v);
    if (err != null) {
      bad.add(raw);
      errors.add(err);
      continue;
    }
    names.add(v);
    if (link) taken.add(v);
  }
  return (names: names, ips: ips, taken: taken, bad: bad, errors: errors);
}

/// Why [v] (typed as [raw]) is no site name, as the service checks it
/// (store.normalizeDomain), or null.
String? _nameError(String raw, String v) {
  if (v.isEmpty) return tr('err.notDomain', {'v': raw});
  final foreign = v.runes.any((r) => r > 0x7f);
  // «госуслуги», «вконтакте»: a word, not an address.
  if (foreign && !v.contains('.') && !_idnZones.contains(v)) return tr('rules.list.err.word', {'v': raw});
  final ascii = foreign ? domainToAscii(v) : v;
  if (ascii.length > 253) return tr('err.notDomain', {'v': raw});
  for (final label in ascii.split('.')) {
    if (label.isEmpty || label.length > 63 || label.startsWith('-') || label.endsWith('-') || !RegExp(r'^[a-z0-9_-]+$').hasMatch(label)) {
      return tr('err.notDomain', {'v': raw});
    }
  }
  return null;
}

/// Sites and addresses in one list: entries that look like addresses go to
/// [ipsKey], the rest to [domainsKey]. The daemon checks and tidies both.
class RuleListPanel extends StatefulWidget {
  final AppState state;
  final String title;
  final String? sub;
  final String? description;
  final String domainsKey;
  final String? ipsKey;
  final String hint;
  final String empty;
  final String removeTip;
  final Color? chipColor;

  /// Without its own panel and title: inside a [Fold] that has them.
  final bool bare;

  /// The phone's form: one field with a round «+», quick-add chips of
  /// popular services ([quick]) and the entries as rows with a cross.
  final bool compact;
  final bool quick;

  const RuleListPanel({
    this.bare = false,
    this.compact = false,
    this.quick = false,
    super.key,
    required this.state,
    required this.title,
    this.sub,
    this.description,
    required this.domainsKey,
    this.ipsKey,
    required this.hint,
    required this.empty,
    required this.removeTip,
    this.chipColor,
  });

  @override
  State<RuleListPanel> createState() => _RuleListPanelState();
}

class _RuleListPanelState extends State<RuleListPanel> {
  final _add = TextEditingController();
  String? _error;

  /// What was made of a link: the site taken from it.
  String? _note;

  AppState get s => widget.state;

  /// An older daemon does not know the address lists and would reject them.
  String? get _ipsKey => widget.ipsKey != null && s.hasSetting(widget.ipsKey!) ? widget.ipsKey : null;

  List<String> _list(String? key) => key == null ? const [] : s.setting<List>(key, const []).cast<String>();

  Future<bool> _save(List<String> domains, List<String> ips) async {
    final ipsKey = _ipsKey;
    final err = await s.updateSettings((x) {
      x['routing'][widget.domainsKey.split('.').last] = domains;
      if (ipsKey != null) x['routing'][ipsKey.split('.').last] = ips;
    });
    if (mounted) setState(() => _error = err);
    return err == null;
  }

  Future<void> _addEntries() async {
    final r = readListEntries(_add.text, withIps: _ipsKey != null);
    if (r.names.isEmpty && r.ips.isEmpty) {
      if (r.errors.isNotEmpty) {
        setState(() {
          _error = r.errors.join('\n');
          _note = null;
        });
      }
      return;
    }
    final domains = _list(widget.domainsKey), addrs = _list(_ipsKey);
    final before = domains.length + addrs.length;
    if (await _save({...domains, ...r.names}.toList(), {...addrs, ...r.ips}.toList())) {
      // What could not be added stays in the field, to be put right.
      _add.text = r.bad.join(', ');
      if (mounted) {
        setState(() {
          _error = r.errors.isEmpty ? null : r.errors.join('\n');
          _note = r.taken.isEmpty ? null : tr('rules.list.taken', {'list': r.taken.map(domainToUnicode).join(', ')});
        });
      }
      final added = _list(widget.domainsKey).length + _list(_ipsKey).length - before;
      if (added > 0) s.toast(tr('rules.list.toast.added', {'n': added}), ToastKind.ok);
    }
  }

  @override
  void dispose() {
    _add.dispose();
    super.dispose();
  }

  bool _svcOn(ServicePreset sp) {
    final domains = _list(widget.domainsKey).toSet(), ips = _list(_ipsKey).toSet();
    return domains.containsAll(sp.domains) && (_ipsKey == null || ips.containsAll(sp.ips));
  }

  /// A popular service in or out of this list in one tap.
  Future<void> _toggleSvc(ServicePreset sp) async {
    final on = _svcOn(sp);
    final domains = _list(widget.domainsKey), ips = _list(_ipsKey);
    final names = sp.domains.toSet(), addrs = sp.ips.toSet();
    final ok = await _save(
      on ? domains.where((d) => !names.contains(d)).toList() : {...domains, ...sp.domains}.toList(),
      _ipsKey == null ? ips : (on ? ips.where((a) => !addrs.contains(a)).toList() : {...ips, ...sp.ips}.toList()),
    );
    if (ok) s.toast(tr(on ? 'rules.svc.toast.off' : 'rules.svc.toast.on', {'name': sp.label}), ToastKind.ok);
  }

  Widget _compact(BuildContext context) {
    final p = context.pal;
    final domains = _list(widget.domainsKey), ips = _list(_ipsKey);
    final c = widget.chipColor ?? accent;
    Widget row(String text, VoidCallback onRemove, {bool ip = false}) => Container(
      margin: const EdgeInsets.only(bottom: 8),
      padding: const EdgeInsets.fromLTRB(14, 2, 4, 2),
      decoration: BoxDecoration(
        color: p.surface,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: p.border),
      ),
      child: Row(
        children: [
          if (ip) ...[Icon(Icons.lan_outlined, size: 14, color: p.muted), const SizedBox(width: 6)],
          Expanded(
            child: Text(
              text,
              overflow: TextOverflow.ellipsis,
              style: const TextStyle(fontSize: 14, fontFamily: monoFont, fontFamilyFallback: monoFallback),
            ),
          ),
          IconButton(
            tooltip: widget.removeTip,
            visualDensity: VisualDensity.compact,
            onPressed: onRemove,
            icon: Icon(Icons.close, size: 18, color: p.dim),
          ),
        ],
      ),
    );
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (widget.description != null) ...[
          Text(widget.description!, style: TextStyle(fontSize: 12, color: p.muted, height: 1.45)),
          const SizedBox(height: 12),
        ],
        Row(
          children: [
            Expanded(
              child: TextField(
                controller: _add,
                onSubmitted: (_) => _addEntries(),
                onChanged: (_) => setState(() {
                  _error = null;
                  _note = null;
                }),
                style: const TextStyle(fontSize: 14, fontFamily: monoFont, fontFamilyFallback: monoFallback),
                decoration: InputDecoration(hintText: widget.hint),
              ),
            ),
            const SizedBox(width: 10),
            Tooltip(
              message: tr('rules.add'),
              child: Material(
                color: accent,
                shape: const CircleBorder(),
                child: InkWell(
                  customBorder: const CircleBorder(),
                  onTap: _addEntries,
                  child: const SizedBox(width: 46, height: 46, child: Icon(Icons.add, color: onAccent)),
                ),
              ),
            ),
          ],
        ),
        if (_note != null)
          Padding(
            padding: const EdgeInsets.only(top: 8),
            child: Text(
              _note!,
              key: const ValueKey('list-taken'),
              style: TextStyle(color: p.ink(okColor), fontSize: 12),
            ),
          ),
        if (_error != null)
          Padding(
            padding: const EdgeInsets.only(top: 8),
            child: Text(
              _error!,
              key: const ValueKey('list-error'),
              style: const TextStyle(color: errColor, fontSize: 12),
            ),
          ),
        if (widget.quick) ...[
          const SizedBox(height: 12),
          Wrap(
            spacing: 6,
            runSpacing: 6,
            children: [
              for (final sp in servicePresets)
                InkWell(
                  borderRadius: BorderRadius.circular(99),
                  onTap: () => _toggleSvc(sp),
                  child: Container(
                    padding: const EdgeInsets.symmetric(horizontal: 11, vertical: 6),
                    decoration: BoxDecoration(
                      color: _svcOn(sp) ? c.withValues(alpha: .16) : p.surface2,
                      borderRadius: BorderRadius.circular(99),
                      border: Border.all(color: _svcOn(sp) ? c : p.border),
                    ),
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        Icon(_svcOn(sp) ? Icons.check : Icons.add, size: 14, color: _svcOn(sp) ? p.text : p.muted),
                        const SizedBox(width: 5),
                        Flexible(
                          child: Text(
                            sp.label,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(fontSize: 12.5, fontWeight: FontWeight.w500, color: _svcOn(sp) ? p.text : p.muted),
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
            ],
          ),
        ],
        const SizedBox(height: 14),
        if (domains.isEmpty && ips.isEmpty)
          Padding(
            padding: const EdgeInsets.symmetric(vertical: 14),
            child: Center(
              child: Text(widget.empty, style: TextStyle(color: p.dim, fontSize: 12)),
            ),
          )
        else ...[
          // Names in other scripts are kept in punycode, shown as typed. A
          // list pasted from elsewhere can hold thousands: the first are shown.
          for (final d in domains.take(_shown)) row(domainToUnicode(d), () => _save(domains.where((x) => x != d).toList(), ips)),
          for (final a in ips.take(max(0, _shown - domains.length))) row(a, () => _save(domains, ips.where((x) => x != a).toList()), ip: true),
          if (domains.length + ips.length > _shown)
            Align(
              alignment: Alignment.centerLeft,
              child: TextButton(
                key: const ValueKey('list-more'),
                onPressed: () => setState(() => _shown += 500),
                child: Text(tr('rules.list.more', {'n': min(domains.length + ips.length - _shown, 500), 'all': domains.length + ips.length - _shown})),
              ),
            ),
        ],
      ],
    );
  }

  /// How many entries are shown: a list pasted from elsewhere can hold
  /// thousands, and two thousand chips took seconds to lay out, at every
  /// notification of the app (the traffic's speed, each second).
  static const shownAtFirst = 150;
  int _shown = shownAtFirst;

  /// The chips as built last, and what they were built from: rebuilt only
  /// when the lists change.
  Widget? _built;
  (List<String>, List<String>, int, String)? _builtFrom;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    // The theme's colours or the text's size.
    _built = null;
  }

  Widget _entries(BuildContext context, List<String> domains, List<String> ips) {
    final from = _builtFrom;
    if (_built != null && from != null && from.$3 == _shown && from.$4 == widget.removeTip && listEquals(from.$1, domains) && listEquals(from.$2, ips)) {
      return _built!;
    }
    final total = domains.length + ips.length;
    final shownDomains = domains.take(_shown).toList();
    final shownIps = ips.take(max(0, _shown - domains.length)).toList();
    final more = total - shownDomains.length - shownIps.length;
    _builtFrom = (domains, ips, _shown, widget.removeTip);
    return _built = Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Wrap(
          spacing: 6,
          runSpacing: 6,
          children: [
            // Names in other scripts are kept in punycode, shown as typed.
            for (final d in shownDomains) _chip(context, domainToUnicode(d), () => _save(domains.where((x) => x != d).toList(), ips)),
            for (final a in shownIps) _chip(context, a, () => _save(domains, ips.where((x) => x != a).toList()), ip: true),
          ],
        ),
        if (more > 0)
          Align(
            alignment: Alignment.centerLeft,
            child: Padding(
              padding: const EdgeInsets.only(top: 8),
              child: TextButton(
                key: const ValueKey('list-more'),
                onPressed: () => setState(() => _shown += 500),
                child: Text(tr('rules.list.more', {'n': min(more, 500), 'all': more})),
              ),
            ),
          ),
      ],
    );
  }

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    if (widget.compact) return _compact(context);
    final compact = isCompact(context);
    final domains = _list(widget.domainsKey), ips = _list(_ipsKey);
    final body = Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (!widget.bare) PanelTitle(widget.title, sub: widget.sub, info: widget.description),
        if (widget.description != null && (!isCompact(context) || widget.bare)) ...[
          Text(widget.description!, style: TextStyle(fontSize: 12, color: p.muted, height: 1.45)),
          const SizedBox(height: 12),
        ],
        Row(
          children: [
            Expanded(
              child: TextField(
                controller: _add,
                onSubmitted: (_) => _addEntries(),
                onChanged: (_) => setState(() {
                  _error = null;
                  _note = null;
                }),
                style: const TextStyle(fontSize: 13, fontFamily: monoFont, fontFamilyFallback: monoFallback),
                decoration: InputDecoration(hintText: widget.hint),
              ),
            ),
            const SizedBox(width: 8),
            // On a phone the button is a «+», leaving the field room for its example.
            Btn(label: compact ? null : tr('rules.add'), icon: Icons.add, tooltip: compact ? tr('rules.add') : null, onPressed: _addEntries),
          ],
        ),
        if (_note != null)
          Padding(
            padding: const EdgeInsets.only(top: 8),
            child: Text(
              _note!,
              key: const ValueKey('list-taken'),
              style: TextStyle(color: p.ink(okColor), fontSize: 12),
            ),
          ),
        if (_error != null)
          Padding(
            padding: const EdgeInsets.only(top: 8),
            child: Text(
              _error!,
              key: const ValueKey('list-error'),
              style: const TextStyle(color: errColor, fontSize: 12),
            ),
          ),
        const SizedBox(height: 12),
        if (domains.isEmpty && ips.isEmpty)
          Padding(
            padding: const EdgeInsets.symmetric(vertical: 14),
            child: Center(
              child: Text(widget.empty, style: TextStyle(color: p.dim, fontSize: 12)),
            ),
          )
        else
          _entries(context, domains, ips),
      ],
    );
    return widget.bare ? body : Panel(child: body);
  }

  Widget _chip(BuildContext context, String text, VoidCallback onRemove, {bool ip = false}) {
    final p = context.pal;
    final c = widget.chipColor;
    return Container(
      padding: EdgeInsets.fromLTRB(ip ? 8 : 10, 4, 4, 4),
      decoration: BoxDecoration(
        color: c == null ? p.surface2 : c.withValues(alpha: .08),
        borderRadius: BorderRadius.circular(8),
        border: Border.all(color: c == null ? p.border : c.withValues(alpha: .35)),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (ip) ...[Icon(Icons.lan_outlined, size: 13, color: p.muted), const SizedBox(width: 5)],
          Text(
            text,
            style: const TextStyle(fontSize: 13, fontFamily: monoFont, fontFamilyFallback: monoFallback),
          ),
          const SizedBox(width: 2),
          Tooltip(
            message: widget.removeTip,
            child: InkWell(
              borderRadius: BorderRadius.circular(6),
              onTap: onRemove,
              child: Padding(
                padding: const EdgeInsets.all(4),
                child: Icon(Icons.close, size: 14, color: p.dim),
              ),
            ),
          ),
        ],
      ),
    );
  }
}

/// A popular service that is blocked or unavailable in Russia, as the lists
/// it needs to go through the VPN.
class ServicePreset {
  final String name;
  final IconData icon;
  final List<String> domains;
  final List<String> ips;
  final List<String> apps;

  /// The dictionary key of the name shown, for a name that is not a brand
  /// alone; [name] stays the id.
  final String? nameKey;
  const ServicePreset(this.name, this.icon, {required this.domains, this.ips = const [], this.apps = const [], this.nameKey});

  /// The name as shown to the user.
  String get label => nameKey == null ? name : tr(nameKey!);

  /// [apps] as this system names its programs: on Linux without ".exe"
  /// (Discord runs as …/Discord, and is matched by its path); Android picks
  /// the apps in the VPN in a list of its own.
  List<String> get localApps => presetApps(apps, linux: platform.isLinux, android: platform.isAndroid);
}

/// Programs named as on Windows ("Discord.exe"), as [linux] or [android]
/// names them; see [ServicePreset.localApps].
List<String> presetApps(List<String> apps, {required bool linux, required bool android}) => android
    ? const []
    : linux
    ? [for (final a in apps) a.replaceFirst(RegExp(r'\.exe$', caseSensitive: false), '')]
    : apps;

const servicePresets = [
  ServicePreset(
    'YouTube',
    Icons.smart_display_outlined,
    domains: [
      'youtube.com',
      'youtu.be',
      'googlevideo.com',
      'ytimg.com',
      'ggpht.com',
      'youtube-nocookie.com',
      'youtubei.googleapis.com',
      'yt3.googleusercontent.com',
    ],
  ),
  ServicePreset(
    'Instagram и Facebook',
    Icons.photo_camera_outlined,
    domains: ['instagram.com', 'cdninstagram.com', 'facebook.com', 'fbcdn.net', 'fb.com', 'fbsbx.com', 'facebook.net'],
    nameKey: 'rules.svc.instagram_facebook',
  ),
  // Telegram connects to its servers by address, so the addresses matter
  // more than the names. From core.telegram.org/resources/cidr.txt.
  ServicePreset(
    'Telegram',
    Icons.send_outlined,
    domains: ['telegram.org', 't.me', 'telegram.me', 'telesco.pe', 'telegra.ph', 'tdesktop.com'],
    ips: [
      '91.108.4.0/22',
      '91.108.8.0/22',
      '91.108.12.0/22',
      '91.108.16.0/22',
      '91.108.20.0/22',
      '91.108.56.0/22',
      '91.105.192.0/23',
      '149.154.160.0/20',
      '185.76.151.0/24',
      '2001:b28:f23c::/48',
      '2001:b28:f23d::/48',
      '2001:b28:f23f::/48',
      '2001:67c:4e8::/48',
      '2a0a:f280::/32',
    ],
  ),
  // Voice chats go to servers by address, so the app itself is listed too.
  ServicePreset(
    'Discord',
    Icons.headset_mic_outlined,
    domains: ['discord.com', 'discord.gg', 'discordapp.com', 'discordapp.net', 'discord.media', 'discordcdn.com', 'discord.dev'],
    apps: ['Discord.exe'],
  ),
  ServicePreset('WhatsApp', Icons.chat_outlined, domains: ['whatsapp.com', 'whatsapp.net', 'wa.me']),
  ServicePreset('X (Twitter)', Icons.alternate_email, domains: ['x.com', 'twitter.com', 'twimg.com', 't.co']),
  ServicePreset('ChatGPT', Icons.auto_awesome_outlined, domains: ['openai.com', 'chatgpt.com', 'oaistatic.com', 'oaiusercontent.com']),
  ServicePreset('Claude', Icons.auto_awesome_outlined, domains: ['claude.ai', 'claude.com', 'anthropic.com']),
  ServicePreset('Spotify', Icons.music_note_outlined, domains: ['spotify.com', 'scdn.co', 'spotifycdn.com', 'spotify.design']),
];

/// One click puts a whole service through the VPN in the "only selected"
/// mode, or takes it out again.
class ServicePresetsPanel extends StatelessWidget {
  final AppState state;

  /// Without its own panel: inside «Всегда через VPN», under a small title.
  final bool bare;
  const ServicePresetsPanel({super.key, required this.state, this.bare = false});

  List<String> _list(String key) => state.setting<List>('routing.$key', const []).cast<String>();

  bool _on(ServicePreset sp) {
    final domains = _list('proxy_domains').toSet(), ips = _list('proxy_ips').toSet();
    final apps = _list('proxy_apps').map((a) => a.toLowerCase()).toSet();
    return domains.containsAll(sp.domains) && ips.containsAll(sp.ips) && apps.containsAll(sp.localApps.map((a) => a.toLowerCase()));
  }

  Future<void> _toggle(ServicePreset sp) async {
    final on = _on(sp);
    final err = await state.updateSettings((x) {
      final r = x['routing'] as Map;
      List<String> edit(String key, List<String> preset, {bool fold = false}) {
        final cur = (r[key] as List? ?? const []).cast<String>();
        bool inPreset(String v) => preset.any((p) => fold ? p.toLowerCase() == v.toLowerCase() : p == v);
        return on
            ? cur.where((v) => !inPreset(v)).toList()
            : [...cur, ...preset.where((p) => !cur.any((v) => fold ? v.toLowerCase() == p.toLowerCase() : v == p))];
      }

      r['proxy_domains'] = edit('proxy_domains', sp.domains);
      r['proxy_ips'] = edit('proxy_ips', sp.ips);
      r['proxy_apps'] = edit('proxy_apps', sp.localApps, fold: true);
    });
    if (err == null) state.toast(tr(on ? 'rules.svc.toast.off' : 'rules.svc.toast.on', {'name': sp.label}), ToastKind.ok);
  }

  @override
  Widget build(BuildContext context) {
    final p = context.pal;
    final body = Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (bare) SectionLabel(tr('rules.svc.title')) else PanelTitle(tr('rules.svc.title'), sub: tr('rules.svc.sub')),
        Wrap(
          spacing: 8,
          runSpacing: 8,
          children: [
            for (final sp in servicePresets)
              Builder(
                builder: (context) {
                  final on = _on(sp);
                  return Tooltip(
                    message: [...sp.domains, if (sp.ips.isNotEmpty) tr('rules.svc.addresses'), ...sp.localApps].join(', '),
                    waitDuration: const Duration(milliseconds: 600),
                    child: InkWell(
                      borderRadius: BorderRadius.circular(10),
                      onTap: () => _toggle(sp),
                      child: AnimatedContainer(
                        duration: const Duration(milliseconds: 150),
                        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
                        decoration: BoxDecoration(
                          color: on ? accent.withValues(alpha: .16) : p.surface2,
                          borderRadius: BorderRadius.circular(99),
                          border: Border.all(color: on ? accent : p.border),
                        ),
                        child: Row(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            Icon(on ? Icons.check_circle : sp.icon, size: 16, color: on ? p.accentInk : p.muted),
                            const SizedBox(width: 7),
                            Text(
                              sp.label,
                              style: TextStyle(fontSize: 13, fontWeight: FontWeight.w500, color: on ? p.text : p.muted),
                            ),
                          ],
                        ),
                      ),
                    ),
                  );
                },
              ),
          ],
        ),
      ],
    );
    return bare ? body : Panel(child: body);
  }
}
