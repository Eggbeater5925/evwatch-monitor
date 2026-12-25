package dev.mygo

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import android.provider.Settings
import org.json.JSONObject

class ChargingLivePlugin : MyGoPlugin {
    companion object {
        private const val CHANNEL_ID = "evwatch_charging_live"
        private const val NOTIF_ID = 202601
    }

    private val nm get() = PluginHost.context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager

    private fun ensureChannel() {
        if (Build.VERSION.SDK_INT >= 26) {
            if (nm.getNotificationChannel(CHANNEL_ID) == null) {
                val ch = NotificationChannel(CHANNEL_ID, "充电实时进度", NotificationManager.IMPORTANCE_DEFAULT).apply {
                    description = "电动车充电期间显示实时电量与功率进度"
                    setSound(null, null)
                    enableVibration(false)
                    setShowBadge(false)
                }
                nm.createNotificationChannel(ch)
            }
        }
    }

    private fun hasPostPermission(): Boolean {
        if (Build.VERSION.SDK_INT < 33) return true
        return PluginHost.context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED
    }

    private fun canPromote(): Boolean {
        return if (Build.VERSION.SDK_INT >= 36) {
            nm.canPostPromotedNotifications()
        } else {
            false
        }
    }

    private fun showUpdate(args: JSONObject) {
        val ctx = PluginHost.context
        ensureChannel()
        val title = args.optString("title", "evwatch 充电中")
        val body = args.optString("body", "")
        val shortText = args.optString("shortText", "")
        val percent = args.optInt("percent", -1)

        val builder = if (Build.VERSION.SDK_INT >= 26) {
            Notification.Builder(ctx, CHANNEL_ID)
        } else {
            @Suppress("DEPRECATION")
            Notification.Builder(ctx)
        }

        val launchIntent = ctx.packageManager.getLaunchIntentForPackage(ctx.packageName)
        if (launchIntent != null) {
            launchIntent.flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
            val pi = PendingIntent.getActivity(
                ctx, 0, launchIntent,
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
            )
            builder.setContentIntent(pi)
        }

        builder.setSmallIcon(ctx.applicationInfo.icon)
            .setContentTitle(title)
            .setContentText(body)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setCategory(Notification.CATEGORY_PROGRESS)

        if (Build.VERSION.SDK_INT >= 36) {
            if (shortText.isNotEmpty()) {
                builder.setShortCriticalText(shortText)
            }
            try {
                builder.javaClass.getMethod("setRequestPromotedOngoing", Boolean::class.javaPrimitiveType)
                    .invoke(builder, true)
            } catch (_: Throwable) {
                val extras = android.os.Bundle()
                extras.putBoolean("android.requestPromotedOngoing", true)
                builder.addExtras(extras)
            }
            if (percent in 0..100) {
                val style = Notification.ProgressStyle()
                    .setProgress(percent)
                    .setStyledByProgress(true)
                builder.setStyle(style)
            }
        } else if (percent in 0..100) {
            builder.setProgress(100, percent, false)
        }

        nm.notify(NOTIF_ID, builder.build())
    }

    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        when (method) {
            "update" -> {
                if (!hasPostPermission() && Build.VERSION.SDK_INT >= 33) {
                    PluginHost.requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS)) { granted ->
                        if (!granted) {
                            reply.failure(PluginFailure("Denied", "notification permission denied"))
                            return@requestPermissions
                        }
                        showUpdate(args)
                        reply.success(JSONObject().put("sdk", Build.VERSION.SDK_INT).put("canPromote", canPromote()))
                    }
                    return
                }
                showUpdate(args)
                reply.success(JSONObject().put("sdk", Build.VERSION.SDK_INT).put("canPromote", canPromote()))
            }
            "clear" -> {
                nm.cancel(NOTIF_ID)
                reply.success(null)
            }
            "status" -> {
                reply.success(
                    JSONObject()
                        .put("sdk", Build.VERSION.SDK_INT)
                        .put("canPromote", canPromote())
                        .put("granted", hasPostPermission())
                )
            }
            "openSettings" -> {
                val ctx = PluginHost.context
                val primary = if (Build.VERSION.SDK_INT >= 36) {
                    Intent(Settings.ACTION_APP_NOTIFICATION_PROMOTION_SETTINGS).apply {
                        putExtra(Settings.EXTRA_APP_PACKAGE, ctx.packageName)
                        addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                    }
                } else {
                    Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).apply {
                        putExtra(Settings.EXTRA_APP_PACKAGE, ctx.packageName)
                        addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                    }
                }
                try {
                    ctx.startActivity(primary)
                } catch (_: Throwable) {
                    val fallback = Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).apply {
                        putExtra(Settings.EXTRA_APP_PACKAGE, ctx.packageName)
                        addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                    }
                    ctx.startActivity(fallback)
                }
                reply.success(null)
            }
            else -> reply.failure(PluginFailure("NoMethod", method))
        }
    }
}
