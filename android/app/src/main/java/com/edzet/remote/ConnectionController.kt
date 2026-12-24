package com.edzet.remote

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.os.Handler

internal class ConnectionController(ctx: Context, private val handler: Handler, private val changed: () -> Unit) {
    private val manager = ctx.getSystemService(ConnectivityManager::class.java)
    private var watching = false
    private var network: Network? = null
    private val callback = object : ConnectivityManager.NetworkCallback() {
        override fun onCapabilitiesChanged(n: Network, caps: NetworkCapabilities) {
            if (!watching || network == n) return
            if (!caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) &&
                !caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED)) return
            network = n
            changed()
        }
        override fun onLost(n: Network) {
            if (network == n) network = null
        }
    }
    fun start() {
        if (watching) return
        watching = true
        manager.registerDefaultNetworkCallback(callback, handler)
    }
    fun stop() {
        if (watching) manager.unregisterNetworkCallback(callback)
        watching = false
    }
}

internal fun pairingDelay(attempt: Int): Long? = listOf(1000L, 2500L, 4000L).getOrNull(attempt)
