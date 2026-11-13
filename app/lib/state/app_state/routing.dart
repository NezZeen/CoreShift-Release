part of '../app_state.dart';

/// What the routing settings amount to, for the warnings of the rules page
/// and the home page.
extension AppStateRouting on AppState {
  /// «Только выбранное» with nothing chosen: no site, address, program or
  /// rule of the user's own goes through the VPN, so while «Все приложения
  /// через VPN» is on every connection goes direct (engine: tunlayer's
  /// route ends with the direct outbound in Selective mode).
  bool get selectedNothing => hasSetting('routing.mode') && setting('routing.mode', 'all') == 'selected' && setting('tun', true) == true && nothingThroughVpn;

  /// No site, address, program or rule of the user's own is listed to go
  /// through the VPN: what «Только выбранное» would send there is nothing.
  bool get nothingThroughVpn {
    bool any(String path) => setting<List>(path, const []).isNotEmpty;
    if (any('routing.proxy_domains') || any('routing.proxy_ips') || any('routing.proxy_apps')) return false;
    return !setting<List>('routing.rules', const []).any((r) => r is Map && r['action'] == 'proxy');
  }

  /// How many entries of the «без VPN» lists the «Только выбранное» mode
  /// leaves aside: they are kept, and work again in «Всё через VPN».
  int get directEntries =>
      ['routing.direct_domains', 'routing.direct_ips', 'routing.direct_apps'].fold(0, (n, path) => n + setting<List>(path, const []).length);
}
