package dev.mygo

import android.app.Notification
import android.content.ComponentName
import android.os.Build
import android.service.notification.NotificationListenerService
import android.service.notification.StatusBarNotification

/**
 * 通知使用权监听器（参照 SmsForwarder NotificationService）：
 * 当 ROM 的「验证码安全保护 / 通知类短信」拦截短信广播与短信库时，系统「短信」App 自己仍会在通知栏弹通知。
 * 用户授予「通知读取/通知使用权」后，本服务由系统托管绑定（App 后台被划掉也可被系统拉起），
 * 读取系统短信 App 的通知标题与正文发给 Go Broker 提取验证码。
 *
 * 与 SmsBridgePlugin 的 BroadcastReceiver / 收件箱轮询共用 Broker + 5 分钟正文去重，三路互补不重复。
 */
class SmsNotifyListener : NotificationListenerService() {

    companion object {
        private val KNOWN_SMS_PACKAGES = setOf(
            "com.android.mms", "com.google.android.apps.messaging",
            "com.coloros.mms", "com.oplus.mms", "com.oneplus.mms", "com.realme.mms", "com.heytap.mms",
            "com.miui.mms", "com.xiaomi.sms", "com.android.mms.service",
            "com.huawei.mms", "com.hihonor.mms",
            "com.vivo.mms", "com.vivo.message", "com.bbk.mms",
            "com.meizu.mms", "com.samsung.android.messaging",
            "com.zte.mms", "com.lenovo.mms", "com.smartisanos.mms"
        )

        fun isSmsAppPackage(pkg: String, ownPackage: String): Boolean {
            if (pkg.isBlank() || pkg == ownPackage) return false
            val p = pkg.lowercase()
            if (p in KNOWN_SMS_PACKAGES) return true
            return p.contains("mms") || p.contains("messaging")
        }
    }

    override fun onListenerConnected() {
        super.onListenerConnected()
    }

    override fun onListenerDisconnected() {
        // SmsForwarder 同款：监听被 ROM 断开时主动请求系统重新绑定
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.N) {
            runCatching { requestRebind(ComponentName(this, SmsNotifyListener::class.java)) }
        }
    }

    override fun onNotificationPosted(sbn: StatusBarNotification?) {
        val pkg = sbn?.packageName ?: return
        if (!isSmsAppPackage(pkg, applicationContext.packageName)) return
        val n: Notification = sbn.notification ?: return
        val ex = n.extras ?: return
        val title = ex.getCharSequence(Notification.EXTRA_TITLE)?.toString()?.trim().orEmpty()
        var text = ex.getCharSequence(Notification.EXTRA_BIG_TEXT)?.toString()?.trim().orEmpty()
        if (text.isEmpty()) text = ex.getCharSequence(Notification.EXTRA_TEXT)?.toString()?.trim().orEmpty()
        if (text.isEmpty() && n.tickerText != null) text = n.tickerText.toString()
        if (text.isEmpty()) return
        // 拼接标题让「验证码」关键词上下文更容易匹配；Go 侧 ExtractCode 也会做数字兜底提取
        val combined = if (title.isNotEmpty()) "$title $text" else text
        PluginHost.emit("smsbridge", "sms", mapOf(
            "text" to combined,
            "sender" to pkg,
            "via" to "notification",
            "ts" to System.currentTimeMillis()
        ))
    }
}
