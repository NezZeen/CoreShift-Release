package dev.coreshift.coreshift

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Intent
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.net.ConnectivityManager
import android.net.IpPrefix
import android.net.VpnService
import android.os.Build
import android.os.ParcelFileDescriptor
import dev.coreshift.mobile.Mobile
import dev.coreshift.mobile.TunConfig
import java.net.InetAddress
import java.net.InetSocketAddress
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit

/**
 * The VPN: Android routes every app but CoreShift itself into its TUN, which
 * the engine's TUN layer (sing-box, in this process) reads. CoreShift stays
 * outside, so the cores it runs reach their servers directly.
 */
class CoreShiftVpnService : VpnService() {
    private var tun: ParcelFileDescriptor? = null

    /** Whose connections the TUN takes (see [allowsConnection]), set with the TUN. */
    @Volatile
    private var owners: Owners? = null

    /**
     * The apps the VPN is for, as Android's uids: [allowed] when only some
     * apps use it, otherwise every app but [disallowed]. [dns] is the TUN's
     * resolver, which the system's own resolver (netd) asks for the apps.
     */
    private class Owners(val allowed: Set<Int>?, val disallowed: Set<Int>, val dns: InetAddress)

    @Volatile
    private var foreground = false

    /** What the notification shows now, so one that would not change is not posted again. */
    private var shown: List<Any>? = null

    // Made once: each one is a call into Android.
    private val openApp by lazy {
        PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
    }
    private val disconnect by lazy {
        PendingIntent.getService(
            this, 1, Intent(this, CoreShiftVpnService::class.java).setAction(ACTION_DISCONNECT), PendingIntent.FLAG_IMMUTABLE,
        )
    }

    override fun onCreate() {
        super.onCreate()
        instance = this
        ready.countDown()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == ACTION_DISCONNECT) {
            // From the notification: the engine closes the TUN itself.
            Thread { Mobile.disconnect("notification") }.start()
            return START_NOT_STICKY
        }
        showNotification()
        return START_NOT_STICKY
    }

    /** Builds the VPN and returns the TUN's descriptor, owned by this service. */
    @Synchronized
    fun establish(cfg: TunConfig): Int {
        tun?.close()
        val b = Builder()
            .setSession("CoreShift")
            .setMtu(cfg.mtu)
        owners = applyAppFilter(b, cfg)
        val (addr4, len4) = splitPrefix(cfg.address4)
        b.addAddress(addr4, len4).addRoute("0.0.0.0", 0)
        if (cfg.address6.isNotEmpty()) {
            val (addr6, len6) = splitPrefix(cfg.address6)
            b.addAddress(addr6, len6).addRoute("::", 0)
        }
        excludeLocalNetwork(b, cfg)
        b.addDnsServer(cfg.dns)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) b.setMetered(false)
        b.setConfigureIntent(openApp)
        val pfd = b.establish() ?: throw IllegalStateException("VPN permission is not granted")
        tun = pfd
        showNotification()
        return pfd.fd
    }

    /** Stops the service if no VPN was built, as after a failed autostart. */
    @Synchronized
    fun stopIfIdle() {
        // Waiting for a network keeps the service, and with it the engine's
        // process, until the connection is made or cancelled; so does the
        // proxy without the VPN while it is on.
        if (tun == null && VpnStatus.state != "no-network" && !(VpnStatus.proxyOnly && VpnStatus.active)) shutdown()
    }

    /**
     * Which apps use the VPN. CoreShift itself never does: its cores reach
     * their servers directly. Android takes either allowed apps or
     * disallowed ones, not both, and skips none: an app that is no longer
     * installed would throw, so each is added on its own. Returns the same
     * choice as uids, for [allowsConnection].
     */
    private fun applyAppFilter(b: Builder, cfg: TunConfig): Owners {
        fun lines(s: String) = s.split('\n').map { it.trim() }.filter { it.isNotEmpty() && it != packageName }
        fun uid(app: String) = try {
            packageManager.getApplicationInfo(app, 0).uid
        } catch (_: PackageManager.NameNotFoundException) {
            null
        }
        val dns = InetAddress.getByName(cfg.dns)
        var added = 0
        val allowed = mutableSetOf<Int>()
        for (app in lines(cfg.allowedApps)) {
            try {
                b.addAllowedApplication(app)
                added++
                uid(app)?.let { allowed.add(it) }
            } catch (_: PackageManager.NameNotFoundException) {
            }
        }
        // None of the chosen apps is installed: with no allowed app every
        // app, CoreShift too, would be in the VPN.
        if (added > 0) return Owners(allowed, emptySet(), dns)
        val disallowed = mutableSetOf(applicationInfo.uid)
        b.addDisallowedApplication(packageName)
        for (app in lines(cfg.disallowedApps)) {
            try {
                b.addDisallowedApplication(app)
                uid(app)?.let { disallowed.add(it) }
            } catch (_: PackageManager.NameNotFoundException) {
            }
        }
        return Owners(null, disallowed, dns)
    }

    /**
     * Whether a connection the TUN got may go through the tunnel: whether
     * the app that made it is one the VPN is for. Android routes only those
     * into the TUN, but an app left out can still bind its socket to the
     * TUN's interface (SO_BINDTODEVICE) and so reach the server, which
     * tells it the VPN's address. Android 10 and later name a connection's
     * app (getConnectionOwnerUid); one it cannot name is refused, as Android
     * names only the apps of this VPN to it. The system's resolver (netd)
     * asks the TUN's DNS for the apps, under its own uid. Earlier Android
     * cannot tell, and every connection goes.
     */
    fun allowsConnection(protocol: Int, source: String, sourcePort: Int, destination: String, destinationPort: Int): Boolean {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) return true
        val o = owners ?: return false
        val uid = try {
            val to = InetAddress.getByName(destination)
            val owner = getSystemService(ConnectivityManager::class.java).getConnectionOwnerUid(
                protocol, InetSocketAddress(InetAddress.getByName(source), sourcePort), InetSocketAddress(to, destinationPort),
            )
            if ((owner == ROOT_UID || owner == DNS_UID) && destinationPort == 53 && to == o.dns) return true
            owner
        } catch (_: Exception) {
            return false
        }
        if (uid < 0) return false
        return o.allowed?.contains(uid) ?: (uid !in o.disallowed)
    }

    /**
     * Keeps the local network out of the VPN (Android 13 and later can), so
     * a printer, a NAS or the router's page is reached by the device's own
     * routes. Earlier versions route it into the TUN, which sends it direct.
     * A range Android does not take is skipped on its own.
     */
    private fun excludeLocalNetwork(b: Builder, cfg: TunConfig) {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) return
        for (line in cfg.excludeRoutes.split('\n').map { it.trim() }.filter { it.isNotEmpty() }) {
            try {
                val (addr, len) = splitPrefix(line)
                b.excludeRoute(IpPrefix(InetAddress.getByName(addr), len))
            } catch (_: Exception) {
            }
        }
    }

    /** Closes the TUN and stops the service. */
    @Synchronized
    fun shutdown() {
        tun?.close()
        tun = null
        owners = null
        foreground = false
        stopForeground(STOP_FOREGROUND_REMOVE)
        stopSelf()
    }

    override fun onRevoke() {
        // Another VPN app took over, or the user turned CoreShift off in the
        // system settings.
        Thread { Mobile.revoked() }.start()
    }

    override fun onDestroy() {
        synchronized(this) {
            tun?.close()
            tun = null
        }
        if (instance === this) {
            instance = null
            ready = CountDownLatch(1)
        }
        super.onDestroy()
    }

    private fun splitPrefix(p: String): Pair<String, Int> {
        val i = p.lastIndexOf('/')
        return p.substring(0, i) to p.substring(i + 1).toInt()
    }

    /** Puts the service in the foreground with the connection's notification. */
    private fun showNotification() {
        val nm = getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(
            NotificationChannel(CHANNEL, "VPN", NotificationManager.IMPORTANCE_LOW).apply {
                description = Tr.t("CoreShift подключён", "CoreShift is connected")
                setShowBadge(false)
            },
        )
        val n = buildNotification()
        synchronized(this) { shown = content() }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            startForeground(NOTIFICATION_ID, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
        } else {
            startForeground(NOTIFICATION_ID, n)
        }
        foreground = true
    }

    /**
     * Shows the engine's latest state and speed in the notification, unless
     * it would look the same: an idle connection's speed stays 0 for long.
     */
    fun refreshNotification() {
        if (!foreground) return
        synchronized(this) {
            val now = content()
            if (now == shown) return
            shown = now
        }
        getSystemService(NotificationManager::class.java).notify(NOTIFICATION_ID, buildNotification())
    }

    /** What [buildNotification] shows, to compare. */
    private fun content(): List<Any> {
        val s = VpnStatus
        return listOf(tun != null, s.state, s.node, s.since, VpnStatus.formatRate(s.down), VpnStatus.formatRate(s.up))
    }

    /**
     * As Happ has it: the server, the time connected and the speed, and a
     * button to disconnect.
     */
    private fun buildNotification(): Notification {
        val s = VpnStatus
        val b = Notification.Builder(this, CHANNEL)
            .setSmallIcon(R.drawable.ic_stat_vpn)
            .setContentIntent(openApp)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setCategory(Notification.CATEGORY_SERVICE)
            .addAction(Notification.Action.Builder(null, Tr.t("Отключить", "Disconnect"), disconnect).build())
        if (tun == null && s.proxyOnly && s.state == "connected") {
            // No VPN: apps set to the proxy go through it, the others do not.
            b.setContentTitle(s.node.ifEmpty { "CoreShift" })
                .setContentText(Tr.t("Прокси", "Proxy") + " 127.0.0.1:$PROXY_PORT    ↓ ${VpnStatus.formatRate(s.down)}    ↑ ${VpnStatus.formatRate(s.up)}")
                .setSubText(Tr.t("Прокси без VPN", "Proxy without VPN"))
            if (s.since > 0) b.setWhen(s.since).setUsesChronometer(true).setShowWhen(true)
        } else if (tun != null && s.state == "connected") {
            b.setContentTitle(s.node.ifEmpty { "CoreShift" })
                .setContentText("↓ ${VpnStatus.formatRate(s.down)}    ↑ ${VpnStatus.formatRate(s.up)}")
                .setSubText(Tr.t("Подключено", "Connected"))
            if (s.since > 0) b.setWhen(s.since).setUsesChronometer(true).setShowWhen(true)
        } else if (s.state == "blocked") {
            // The VPN is kept up with traffic refused, so nothing leaks while it reconnects.
            b.setContentTitle(Tr.t("Трафик заблокирован", "Traffic blocked"))
                .setContentText(Tr.t("Нет связи с VPN, переподключаюсь", "No connection to the VPN, reconnecting"))
                .setSubText(s.node.ifEmpty { "CoreShift" })
                .setShowWhen(false)
        } else if (s.state == "no-network") {
            b.setContentTitle(Tr.t("Нет сети", "No network"))
                .setContentText(
                    if (tun != null) Tr.t("VPN продолжит работу, когда сеть вернётся", "The VPN goes on once the network is back") else Tr.t("Подключусь, когда появится сеть", "Connecting once there is a network"),
                )
                .setSubText(s.node.ifEmpty { "CoreShift" })
                .setShowWhen(false)
        } else {
            b.setContentTitle(if (s.state == "disconnecting") Tr.t("Отключение…", "Disconnecting…") else Tr.t("Подключение…", "Connecting…"))
                .setContentText(if (s.proxyOnly) Tr.t("Прокси без VPN", "Proxy without VPN") + " · ${s.node.ifEmpty { "CoreShift" }}" else s.node.ifEmpty { "CoreShift" })
                .setShowWhen(false)
        }
        return b.build()
    }

    companion object {
        private const val CHANNEL = "vpn"
        private const val NOTIFICATION_ID = 1
        private const val ACTION_DISCONNECT = "dev.coreshift.DISCONNECT"
        /** Started before the engine connects: at boot, from the tile. */
        const val ACTION_CONNECTING = "dev.coreshift.CONNECTING"

        /** Started for the proxy without the VPN: no TUN, only the engine kept alive. */
        const val ACTION_PROXY = "dev.coreshift.PROXY"

        /** The system resolver's uids: root, and netd's own on newer Android (AID_DNS). */
        private const val ROOT_UID = 0
        private const val DNS_UID = 1051

        /** The engine's proxy port (core.DefaultListen). */
        const val PROXY_PORT = 17890

        @Volatile
        private var instance: CoreShiftVpnService? = null

        @Volatile
        private var ready = CountDownLatch(1)

        fun current(): CoreShiftVpnService? = instance

        /** Waits for the service started by startForegroundService. */
        fun awaitInstance(timeout: Long, unit: TimeUnit): CoreShiftVpnService? {
            instance?.let { return it }
            ready.await(timeout, unit)
            return instance
        }
    }
}
