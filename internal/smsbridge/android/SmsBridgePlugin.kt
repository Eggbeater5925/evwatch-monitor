package dev.mygo

import android.Manifest
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.app.Activity
import android.content.ComponentName
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.PowerManager
import android.provider.Settings
import android.provider.Telephony
import org.json.JSONObject

/** 本机短信直读插件（仅 Android 打进 APK）：
 *  1) BroadcastReceiver 实时收 SMS_RECEIVED → emit("sms") 给 Go Broker；
 *  2) readInbox 读取收件箱补漏（防后台系统拦截广播时漏掉验证码）。
 */
class SmsBridgePlugin : MyGoPlugin {
    private val permReceive = Manifest.permission.RECEIVE_SMS
    private val permRead = Manifest.permission.READ_SMS

    private var receiver: BroadcastReceiver? = null

    private fun hasPerm(p: String): Boolean =
        PluginHost.context.checkSelfPermission(p) == PackageManager.PERMISSION_GRANTED

    private fun granted(): Boolean = hasPerm(permReceive) && hasPerm(permRead)

    private fun notifAccessEnabled(): Boolean {
        val ctx = PluginHost.context
        val enabled = Settings.Secure.getString(ctx.contentResolver, "enabled_notification_listeners") ?: return false
        for (flat in enabled.split(":")) {
            val cn = ComponentName.unflattenFromString(flat) ?: continue
            if (cn.packageName == ctx.packageName) return true
        }
        return false
    }

    private fun batteryWhitelisted(): Boolean {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.M) return true
        val pm = PluginHost.context.getSystemService(Context.POWER_SERVICE) as? PowerManager ?: return false
        return pm.isIgnoringBatteryOptimizations(PluginHost.context.packageName)
    }

    private fun statusMap(): Map<String, Any> = mapOf(
        "receive" to hasPerm(permReceive),
        "read" to hasPerm(permRead),
        "granted" to granted(),
        "listening" to (receiver != null || notifAccessEnabled()),
        "notifAccess" to notifAccessEnabled(),
        "batteryOpt" to batteryWhitelisted(),
        "brand" to (Build.BRAND ?: ""),
        "manufacturer" to (Build.MANUFACTURER ?: ""),
        "model" to (Build.MODEL ?: "")
    )

    private fun startSafe(i: Intent): Boolean {
        return try {
            val a: Activity? = PluginHost.activity
            if (a != null) {
                a.startActivity(i)
            } else {
                i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                PluginHost.context.startActivity(i)
            }
            true
        } catch (e: Exception) {
            false
        }
    }

    private fun openAppDetailsSettings(): Boolean {
        val ctx = PluginHost.context
        return startSafe(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:" + ctx.packageName)))
    }

    // 参照 SmsForwarder 的各品牌自启动 Activity 候选列表，逐个尝试失败再降级应用详情页
    private fun autostartCandidates(brand: String, manu: String): List<String> {
        val b = (brand + " " + manu).lowercase()
        return when {
            b.contains("xiaomi") || b.contains("redmi") -> listOf(
                "com.miui.securitycenter/com.miui.permcenter.autostart.AutoStartManagementActivity",
                "com.miui.securitycenter"
            )
            b.contains("oppo") || b.contains("realme") || b.contains("oneplus") || b.contains("oplus") -> listOf(
                "com.coloros.safecenter/.permission.startup.StartupAppListActivity",
                "com.coloros.safecenter/.startupapp.StartupAppListActivity",
                "com.coloros.safecenter/com.coloros.permission.startup.StartupAppListActivity",
                "com.coloros.oppoguardelf/com.coloros.powermanager.fuelgauge.PowerUsageModelActivity",
                "com.coloros.oppoguardelf/com.coloros.powermanager.fuelgaue.PowerUsageModelActivity",
                "com.oppo.safe/.permission.startup.StartupAppListActivity",
                "com.coloros.safecenter/com.coloros.privacypermissionsentry.PermissionTopActivity",
                "com.coloros.safecenter", "com.oppo.safe", "com.coloros.oppoguardelf",
                "com.oneplus.security/.chainlaunch.view.ChainLaunchAppListActivity", "com.oneplus.security"
            )
            b.contains("huawei") || b.contains("honor") -> listOf(
                "com.huawei.systemmanager/.startupmgr.ui.StartupNormalAppListActivity",
                "com.huawei.systemmanager/.appcontrol.activity.StartupAppControlActivity",
                "com.huawei.systemmanager"
            )
            b.contains("vivo") || b.contains("iqoo") -> listOf(
                "com.iqoo.secure/.ui.phoneoptimize.BgStartUpManager",
                "com.vivo.permissionmanager/.activity.BgStartUpManagerActivity",
                "com.vivo.permissionmanager", "com.iqoo.secure"
            )
            b.contains("samsung") -> listOf(
                "com.samsung.android.sm_cn/com.samsung.android.sm.ui.ram.AutoRunActivity",
                "com.samsung.android.sm/com.samsung.android.sm.ui.ram.AutoRunActivity",
                "com.samsung.android.sm_cn"
            )
            b.contains("meizu") -> listOf("com.meizu.safe/.permission.SmartBGActivity", "com.meizu.safe")
            else -> emptyList()
        }
    }

    private fun openAutostart(): String {
        val brand = Build.BRAND ?: ""
        val manu = Build.MANUFACTURER ?: ""
        for (c in autostartCandidates(brand, manu)) {
            val cn = ComponentName.unflattenFromString(c) ?: continue
            val i = Intent().setComponent(cn).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            if (startSafe(i)) return c
        }
        openAppDetailsSettings()
        return "app_details"
    }

    private fun doStart(): Map<String, Any> {
        if (!granted()) return statusMap()
        if (receiver == null) {
            val r = object : BroadcastReceiver() {
                override fun onReceive(ctx: Context, intent: Intent) {
                    if (intent.action != Telephony.Sms.Intents.SMS_RECEIVED_ACTION) return
                    val msgs: Array<android.telephony.SmsMessage>? = runCatching { Telephony.Sms.Intents.getMessagesFromIntent(intent) }.getOrNull()
                    if (msgs == null || msgs.isEmpty()) return
                    val from = msgs.getOrNull(0)?.displayOriginatingAddress ?: ""
                    // 长短信分片合并成一整段
                    val sb = StringBuilder()
                    for (m in msgs) {
                        val body = m?.messageBody
                        if (!body.isNullOrEmpty()) sb.append(body)
                    }
                    val text = sb.toString()
                    if (text.isNotBlank()) {
                        PluginHost.emit("smsbridge", "sms", mapOf(
                            "text" to text,
                            "sender" to from,
                            "ts" to System.currentTimeMillis()
                        ))
                    }
                }
            }
            val filter = IntentFilter(Telephony.Sms.Intents.SMS_RECEIVED_ACTION)
            val ctx = PluginHost.context
            try {
                if (Build.VERSION.SDK_INT >= 33) {
                    ctx.registerReceiver(r, filter, Context.RECEIVER_EXPORTED)
                } else {
                    @Suppress("DEPRECATION")
                    ctx.registerReceiver(r, filter)
                }
                receiver = r
            } catch (e: Exception) {
                PluginHost.emit("smsbridge", "error", mapOf("message" to (e.message ?: "register failed")))
            }
        }
        return statusMap()
    }

    private fun doStop(): Map<String, Any> {
        val r = receiver
        if (r != null) {
            runCatching { PluginHost.context.unregisterReceiver(r) }
            receiver = null
        }
        return statusMap()
    }

    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        when (method) {
            "status" -> reply.success(statusMap())
            "start" -> reply.success(doStart())
            "stop" -> reply.success(doStop())
            "requestPermission" -> {
                PluginHost.requestPermissions(arrayOf(permReceive, permRead)) { ok ->
                    if (ok) {
                        doStart()
                        reply.success(statusMap())
                    } else {
                        // 即便只拿到部分权限，也尝试启动监听或后续 readInbox
                        doStart()
                        reply.success(statusMap())
                    }
                }
            }
            "openNotificationSettings" -> {
                val ok = startSafe(Intent(Settings.ACTION_NOTIFICATION_LISTENER_SETTINGS))
                if (!ok) openAppDetailsSettings()
                reply.success(mapOf("opened" to (if (ok) "notification_settings" else "app_details")))
            }
            "requestBatteryWhitelist" -> {
                if (batteryWhitelisted()) {
                    reply.success(mapOf("already" to true, "opened" to "already"))
                } else {
                    val ctx = PluginHost.context
                    val ok = startSafe(Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:" + ctx.packageName)))
                    if (!ok) startSafe(Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS))
                    reply.success(mapOf("already" to false, "opened" to (if (ok) "system_dialog" else "battery_list")))
                }
            }
            "openAutostart" -> {
                reply.success(mapOf("opened" to openAutostart()))
            }
            "openAppDetails" -> {
                openAppDetailsSettings()
                reply.success(mapOf("ok" to true))
            }
            "openSettings" -> {
                val ctx = PluginHost.context
                val from = PluginHost.activity ?: ctx
                val i = Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:" + ctx.packageName))
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                try {
                    from.startActivity(i)
                    reply.success(null)
                } catch (e: Exception) {
                    reply.failure(PluginFailure("Settings", e.message ?: "open settings failed"))
                }
            }
            "readInbox" -> {
                val since = args.optLong("since", 0L)
                if (!hasPerm(permRead)) {
                    reply.failure(PluginFailure("Permission", "READ_SMS 未授权"))
                    return
                }
                try {
                    val list = ArrayList<String>()
                    val cursor = PluginHost.context.contentResolver.query(
                        Telephony.Sms.Inbox.CONTENT_URI,
                        arrayOf(Telephony.Sms.Inbox.BODY),
                        Telephony.Sms.Inbox.DATE + " >= ?",
                        arrayOf(since.toString()),
                        Telephony.Sms.Inbox.DATE + " DESC"
                    )
                    cursor?.use { c ->
                        val idx = c.getColumnIndex(Telephony.Sms.Inbox.BODY)
                        while (c.moveToNext() && list.size < 60) {
                            if (idx >= 0) {
                                val b = c.getString(idx)
                                if (!b.isNullOrBlank()) list.add(b)
                            }
                        }
                    }
                    reply.success(mapOf("texts" to list))
                } catch (e: SecurityException) {
                    reply.failure(PluginFailure("Permission", e.message ?: "READ_SMS denied"))
                } catch (e: Exception) {
                    reply.failure(PluginFailure("Inbox", e.message ?: "query inbox failed"))
                }
            }
            else -> reply.failure(PluginFailure("NoMethod", method))
        }
    }
}
