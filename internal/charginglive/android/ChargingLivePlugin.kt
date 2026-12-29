package dev.mygo

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.graphics.Path
import android.graphics.RectF
import android.graphics.drawable.Icon
import android.os.Build
import android.provider.Settings
import org.json.JSONObject

class ChargingLivePlugin : MyGoPlugin {
    companion object {
        private const val CHANNEL_ID = "evwatch_charging_live"
        private const val NOTIF_ID = 202601
        private const val COLOR_EMERALD = 0xFF38D980.toInt()
        private const val COLOR_TEAL = 0xFF2DD4BF.toInt()
        private const val COLOR_BADGE_BG = 0xFF10221A.toInt()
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

    private fun boltPath(cx: Float, cy: Float, scale: Float): Path {
        // Crisp 24x24-normalized lightning bolt centered at (cx, cy).
        return Path().apply {
            moveTo(cx + 1.5f * scale, cy - 10.5f * scale)
            lineTo(cx - 7.0f * scale, cy + 1.0f * scale)
            lineTo(cx - 0.8f * scale, cy + 1.0f * scale)
            lineTo(cx - 2.2f * scale, cy + 10.5f * scale)
            lineTo(cx + 7.0f * scale, cy - 1.2f * scale)
            lineTo(cx + 0.8f * scale, cy - 1.2f * scale)
            close()
        }
    }

    private fun buildBoltSmallIcon(): Icon {
        val size = 72
        val bmp = Bitmap.createBitmap(size, size, Bitmap.Config.ARGB_8888)
        val canvas = Canvas(bmp)
        val paint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
            color = Color.WHITE
            style = Paint.Style.FILL
        }
        canvas.drawPath(boltPath(size / 2f, size / 2f, 2.7f), paint)
        return Icon.createWithBitmap(bmp)
    }

    private fun buildLargeProgressIcon(percent: Int): Icon {
        val size = 128
        val bmp = Bitmap.createBitmap(size, size, Bitmap.Config.ARGB_8888)
        val canvas = Canvas(bmp)

        val bgPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
            color = COLOR_BADGE_BG
            style = Paint.Style.FILL
        }
        val bgRect = RectF(0f, 0f, size.toFloat(), size.toFloat())
        canvas.drawRoundRect(bgRect, 32f, 32f, bgPaint)

        val ringInset = 22f
        val ringRect = RectF(ringInset, ringInset, size - ringInset, size - ringInset)
        val trackPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
            color = 0x3D38D980
            style = Paint.Style.STROKE
            strokeWidth = 9f
        }
        canvas.drawOval(ringRect, trackPaint)

        val clamped = percent.coerceIn(0, 100)
        val sweep = if (percent >= 0) clamped * 3.6f else 360f
        val arcPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
            color = if (clamped >= 80) COLOR_TEAL else COLOR_EMERALD
            style = Paint.Style.STROKE
            strokeWidth = 9f
            strokeCap = Paint.Cap.ROUND
        }
        canvas.drawArc(ringRect, -90f, sweep, false, arcPaint)

        val boltPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
            color = COLOR_EMERALD
            style = Paint.Style.FILL
        }
        canvas.drawPath(boltPath(size / 2f, size / 2f, 2.3f), boltPaint)
        return Icon.createWithBitmap(bmp)
    }

    private fun buildTrackerIcon(): Icon {
        val size = 64
        val bmp = Bitmap.createBitmap(size, size, Bitmap.Config.ARGB_8888)
        val canvas = Canvas(bmp)

        val fillPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
            color = COLOR_EMERALD
            style = Paint.Style.FILL
        }
        canvas.drawCircle(size / 2f, size / 2f, size / 2f - 1f, fillPaint)

        val boltPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
            color = Color.WHITE
            style = Paint.Style.FILL
        }
        canvas.drawPath(boltPath(size / 2f, size / 2f, 1.85f), boltPaint)
        return Icon.createWithBitmap(bmp)
    }

    private fun isHyperOS(): Boolean {
        val brand = (Build.BRAND ?: "").lowercase()
        val mfr = (Build.MANUFACTURER ?: "").lowercase()
        if (brand in setOf("xiaomi", "redmi", "poco") || mfr in setOf("xiaomi", "redmi", "poco")) {
            return true
        }
        return try {
            val sp = Class.forName("android.os.SystemProperties")
            val get = sp.getMethod("get", String::class.java, String::class.java)
            val v = get.invoke(null, "ro.miui.ui.version.name", "") as? String
            v != null && v.isNotEmpty()
        } catch (_: Throwable) {
            false
        }
    }

    private fun splitBody(body: String): Pair<String, String> {
        val parts = body.split("·").map { it.trim() }.filter { it.isNotEmpty() }
        val metrics = mutableListOf<String>()
        val details = mutableListOf<String>()
        for (part in parts) {
            val upper = part.uppercase()
            val isMetric = (upper.endsWith("V") || upper.endsWith("A") || upper.endsWith("W")) &&
                part.firstOrNull()?.isDigit() == true
            if (isMetric) metrics.add(part) else details.add(part)
        }
        val metricsText = if (metrics.isNotEmpty()) metrics.joinToString(" · ") else body
        val detailText = if (metrics.isNotEmpty()) details.joinToString(" · ") else ""
        return Pair(metricsText, detailText)
    }

    private fun showUpdate(args: JSONObject) {
        val ctx = PluginHost.context
        ensureChannel()
        val rawTitle = args.optString("title", "evwatch 充电中")
        val body = args.optString("body", "")
        val shortText = args.optString("shortText", "")
        val percent = args.optInt("percent", -1)
        val title = if (percent in 0..100) rawTitle.replace(" · 充电中 ", " · ") else rawTitle
        val (metricsText, detailText) = splitBody(body)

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

        builder.setSmallIcon(buildBoltSmallIcon())
            .setLargeIcon(buildLargeProgressIcon(percent))
            .setColor(COLOR_EMERALD)
            .setContentTitle(title)
            .setContentText(metricsText)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setCategory(Notification.CATEGORY_PROGRESS)

        if (detailText.isNotEmpty()) {
            builder.setSubText(detailText)
        }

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
                    .setProgressTrackerIcon(buildTrackerIcon())
                // HyperOS 背屏（Display 1）对自定义 Segment 着色存在兼容问题会回退成黑条，
                // 因此仅对 ColorOS / 非小米系统启用单段翠绿着色。
                if (!isHyperOS()) {
                    val barColor = if (percent >= 80) COLOR_TEAL else COLOR_EMERALD
                    style.setProgressSegments(
                        listOf(
                            Notification.ProgressStyle.Segment(100).setColor(barColor)
                        )
                    )
                }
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
