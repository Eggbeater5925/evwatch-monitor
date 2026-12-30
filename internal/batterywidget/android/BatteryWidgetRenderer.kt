package dev.mygo

import android.app.PendingIntent
import android.appwidget.AppWidgetManager
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.view.View
import android.widget.RemoteViews
import org.json.JSONObject
import java.io.File
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import kotlin.math.abs
import kotlin.math.roundToInt

/**
 * Renders evwatch battery widgets from the payload pushed by Go.
 * Wide 4x2 card shows up to three batteries (all configured sources); compact
 * 2x2 and lock-sized widgets show one battery bound per widget.
 */
internal object BatteryWidgetRenderer {
    const val DATA_FILE = "evwatch_widget.json"
    const val BINDINGS_FILE = "evwatch_widget_bindings.json"
    const val WIDE_BINDINGS_FILE = "evwatch_widget_wide_bindings.json"
    const val ACTION_MIUI_UPDATE = "miui.appwidget.action.APPWIDGET_UPDATE"

    private class WideColumn(val col: Int, val name: Int, val big: Int, val progress: Int, val sub: Int, val detail: Int)

    private val wideColumns = arrayOf(
        WideColumn(R.id.w1_col, R.id.w1_name, R.id.w1_big, R.id.w1_progress, R.id.w1_sub, R.id.w1_detail),
        WideColumn(R.id.w2_col, R.id.w2_name, R.id.w2_big, R.id.w2_progress, R.id.w2_sub, R.id.w2_detail),
        WideColumn(R.id.w3_col, R.id.w3_name, R.id.w3_big, R.id.w3_progress, R.id.w3_sub, R.id.w3_detail),
    )

    private fun batteryProgress(b: JSONObject?): Int {
        if (b == null || !b.optBoolean("available", false)) return 0
        if (b.optBoolean("hasSoc", false)) {
            return b.optDouble("soc", 0.0).roundToInt().coerceIn(0, 100)
        }
        val volt = b.optDouble("volt", 0.0)
        return when {
            volt <= 0.0 -> 0
            volt >= 66.0 -> 75
            volt >= 60.0 -> 50
            else -> 25
        }
    }

    private fun readPayload(ctx: Context): JSONObject? {
        return try {
            val f = File(ctx.filesDir, DATA_FILE)
            if (!f.exists()) return null
            JSONObject(f.readText(Charsets.UTF_8))
        } catch (_: Throwable) {
            null
        }
    }

    fun loadPayload(ctx: Context): JSONObject? = readPayload(ctx)

    private fun readBindings(ctx: Context): JSONObject {
        return try {
            val f = File(ctx.filesDir, BINDINGS_FILE)
            if (f.exists()) JSONObject(f.readText(Charsets.UTF_8)) else JSONObject()
        } catch (_: Throwable) {
            JSONObject()
        }
    }

    fun bindingFor(ctx: Context, widgetId: Int): String = readBindings(ctx).optString(widgetId.toString(), "")

    fun setBinding(ctx: Context, widgetId: Int, batteryId: String) {
        val bindings = readBindings(ctx)
        if (batteryId.isEmpty()) bindings.remove(widgetId.toString()) else bindings.put(widgetId.toString(), batteryId)
        try {
            val tmp = File(ctx.filesDir, BINDINGS_FILE + ".tmp")
            tmp.writeText(bindings.toString(), Charsets.UTF_8)
            val dst = File(ctx.filesDir, BINDINGS_FILE)
            if (!tmp.renameTo(dst)) {
                dst.writeText(bindings.toString(), Charsets.UTF_8)
                tmp.delete()
            }
        } catch (_: Throwable) {
        }
    }

    private fun readWideBindings(ctx: Context): JSONObject {
        return try {
            val f = File(ctx.filesDir, WIDE_BINDINGS_FILE)
            if (f.exists()) JSONObject(f.readText(Charsets.UTF_8)) else JSONObject()
        } catch (_: Throwable) {
            JSONObject()
        }
    }

    fun wideBindingFor(ctx: Context, widgetId: Int): List<String> {
        val arr = readWideBindings(ctx).optJSONArray(widgetId.toString()) ?: return emptyList()
        val out = ArrayList<String>()
        for (i in 0 until arr.length()) {
            val id = arr.optString(i, "")
            if (id.isNotEmpty()) out.add(id)
        }
        return out
    }

    fun setWideBinding(ctx: Context, widgetId: Int, batteryIds: List<String>) {
        val bindings = readWideBindings(ctx)
        val arr = org.json.JSONArray()
        for (id in batteryIds.take(3)) arr.put(id)
        bindings.put(widgetId.toString(), arr)
        try {
            val tmp = File(ctx.filesDir, WIDE_BINDINGS_FILE + ".tmp")
            tmp.writeText(bindings.toString(), Charsets.UTF_8)
            val dst = File(ctx.filesDir, WIDE_BINDINGS_FILE)
            if (!tmp.renameTo(dst)) {
                dst.writeText(bindings.toString(), Charsets.UTF_8)
                tmp.delete()
            }
        } catch (_: Throwable) {
        }
    }

    private fun pickBattery(payload: JSONObject?, selected: String, boundId: String): JSONObject? {
        val arr = payload?.optJSONArray("batteries") ?: return null
        if (arr.length() == 0) return null
        var first: JSONObject? = null
        var wanted: JSONObject? = null
        var fallback: JSONObject? = null
        for (i in 0 until arr.length()) {
            val o = arr.optJSONObject(i) ?: continue
            if (first == null) first = o
            val id = o.optString("id")
            if (boundId.isNotEmpty() && id == boundId) wanted = o
            if (selected.isNotEmpty() && id == selected) fallback = o
        }
        return wanted ?: fallback ?: first
    }

    private fun fmt(v: Double, decimals: Int): String =
        String.format(Locale.US, "%.${decimals}f", v)

    private fun timeText(payload: JSONObject?): String {
        val ts = payload?.optLong("updatedAt", 0L) ?: 0L
        if (ts <= 0L) return ""
        val text = "更新于 " + SimpleDateFormat("HH:mm", Locale.getDefault()).format(Date(ts * 1000L))
        if (System.currentTimeMillis() - ts * 1000L > 30 * 60 * 1000L) return "$text · 数据较旧"
        return text
    }

    private fun setLaunchClick(ctx: Context, rv: RemoteViews) {
        val launch = ctx.packageManager.getLaunchIntentForPackage(ctx.packageName) ?: return
        launch.flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
        val pi = PendingIntent.getActivity(
            ctx, 0, launch,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )
        rv.setOnClickPendingIntent(R.id.widget_root, pi)
    }

    private fun setBatteryClick(ctx: Context, rv: RemoteViews, viewId: Int, batteryId: String, requestCode: Int) {
        val intent = if (batteryId.isNotEmpty()) {
            Intent(Intent.ACTION_VIEW, Uri.parse("evwatch://battery?id=" + Uri.encode(batteryId))).apply {
                setPackage(ctx.packageName)
                flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
            }
        } else {
            ctx.packageManager.getLaunchIntentForPackage(ctx.packageName)?.apply {
                flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
            } ?: return
        }
        val pi = PendingIntent.getActivity(
            ctx, requestCode, intent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )
        rv.setOnClickPendingIntent(viewId, pi)
    }

    private fun setPickClick(ctx: Context, rv: RemoteViews, widgetId: Int) {
        if (widgetId == AppWidgetManager.INVALID_APPWIDGET_ID) return
        val cfg = Intent(ctx, BatteryWidgetConfigActivity::class.java).apply {
            putExtra(AppWidgetManager.EXTRA_APPWIDGET_ID, widgetId)
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP)
        }
        val pickPi = PendingIntent.getActivity(
            ctx, 1000 + widgetId, cfg,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )
        rv.setOnClickPendingIntent(R.id.widget_pick, pickPi)
    }

    private fun batteryBig(b: JSONObject): String {
        if (!b.optBoolean("available", false)) return "—"
        if (b.optBoolean("hasSoc", false)) return "${b.optDouble("soc", 0.0).roundToInt()}%"
        return fmt(b.optDouble("volt", 0.0), 1) + "V"
    }

    private fun batteryDetail(b: JSONObject): String {
        if (!b.optBoolean("available", false)) return "暂无数据"
        if (b.optBoolean("hasSoc", false)) {
            return fmt(abs(b.optDouble("current", 0.0)), 2) + " A · " + b.optString("status", "")
        }
        return b.optString("status", "")
    }

    private fun bigColorRes(b: JSONObject?): Int {
        if (b == null || !b.optBoolean("available", false)) return R.color.evwatch_widget_muted
        if (b.optString("status", "").contains("离线")) return R.color.evwatch_widget_muted
        if (b.optBoolean("charging", false)) return R.color.evwatch_widget_green
        return R.color.evwatch_widget_text
    }

    // Wide 4x2: multi-battery overview (up to 3 configured batteries).
    private fun buildWide(ctx: Context, payload: JSONObject?, widgetId: Int): RemoteViews {
        val rv = RemoteViews(ctx.packageName, R.layout.evwatch_widget_wide)
        setLaunchClick(ctx, rv)
        setPickClick(ctx, rv, widgetId)
        rv.setTextViewText(R.id.widget_title, "evwatch 电池状态")
        rv.setTextViewText(R.id.widget_time, timeText(payload))
        val arr = payload?.optJSONArray("batteries")
        val chosen = ArrayList<JSONObject>()
        if (arr != null) {
            val wanted = wideBindingFor(ctx, widgetId)
            if (wanted.isNotEmpty()) {
                for (id in wanted) {
                    for (i in 0 until arr.length()) {
                        val o = arr.optJSONObject(i) ?: continue
                        if (o.optString("id") == id) { chosen.add(o); break }
                    }
                }
            }
            if (chosen.isEmpty()) {
                for (i in 0 until minOf(3, arr.length())) arr.optJSONObject(i)?.let { chosen.add(it) }
            }
        }
        val count = chosen.size
        if (count == 0) {
            val col = wideColumns[0]
            rv.setViewVisibility(col.col, View.VISIBLE)
            rv.setTextViewText(col.name, "暂无数据")
            rv.setTextViewText(col.big, "—")
            rv.setTextViewText(col.sub, "打开 evwatch 刷新")
            rv.setTextViewText(col.detail, "")
            rv.setTextColor(col.big, ctx.getColor(R.color.evwatch_widget_muted))
            rv.setProgressBar(col.progress, 100, 0, false)
            for (i in 1 until wideColumns.size) rv.setViewVisibility(wideColumns[i].col, View.GONE)
            return rv
        }
        for (i in wideColumns.indices) {
            val col = wideColumns[i]
            val b = if (i < count) chosen.getOrNull(i) else null
            if (b == null) {
                rv.setViewVisibility(col.col, View.GONE)
                continue
            }
            rv.setViewVisibility(col.col, View.VISIBLE)
            val name = b.optString("name", "").ifBlank { b.optString("sourceName", "电池") }
            rv.setTextViewText(col.name, name)
            rv.setTextViewText(col.big, batteryBig(b))
            rv.setTextViewText(col.sub, b.optString("sourceName", ""))
            rv.setTextViewText(col.detail, batteryDetail(b))
            rv.setTextColor(col.big, ctx.getColor(bigColorRes(b)))
            rv.setProgressBar(col.progress, 100, batteryProgress(b), false)
            setBatteryClick(ctx, rv, col.col, b.optString("id", ""), 3000 + widgetId * 10 + i)
        }
        return rv
    }

    // Compact 2x2: one battery, optionally bound per widget instance.
    private fun buildCompact(ctx: Context, payload: JSONObject?, widgetId: Int): RemoteViews {
        val rv = RemoteViews(ctx.packageName, R.layout.evwatch_widget_compact)
        setLaunchClick(ctx, rv)
        setPickClick(ctx, rv, widgetId)
        val selected = payload?.optString("selected", "") ?: ""
        val boundId = if (widgetId != AppWidgetManager.INVALID_APPWIDGET_ID) bindingFor(ctx, widgetId) else ""
        val b = pickBattery(payload, selected, boundId)
        val available = b?.optBoolean("available", false) ?: false
        val hasSoc = b?.optBoolean("hasSoc", false) ?: false
        val soc = b?.optDouble("soc", 0.0) ?: 0.0
        val volt = b?.optDouble("volt", 0.0) ?: 0.0
        val current = b?.optDouble("current", 0.0) ?: 0.0
        val status = b?.optString("status", "") ?: ""
        val source = b?.optString("sourceName", "") ?: ""
        val title = b?.optString("name", "")?.ifBlank { b.optString("sourceName", "电池状态") } ?: "电池状态"

        val big: String
        val compactLabel: String
        val voltText: String
        val detail: String
        if (b == null || !available) {
            big = "—"
            compactLabel = "暂无数据"
            voltText = ""
            detail = "打开 evwatch 刷新"
        } else if (hasSoc) {
            big = "${soc.roundToInt()}%"
            compactLabel = "电量 · " + source
            voltText = fmt(volt, 2) + " V"
            detail = fmt(abs(current), 2) + " A · " + status
        } else {
            big = fmt(volt, 1) + "V"
            compactLabel = "电压 · " + source
            voltText = status
            detail = "台铃电压策略"
        }
        rv.setTextViewText(R.id.widget_title, title)
        rv.setTextViewText(R.id.widget_big, big)
        rv.setTextViewText(R.id.widget_big_label, compactLabel)
        rv.setTextViewText(R.id.widget_volt, voltText)
        rv.setTextViewText(R.id.widget_detail, detail)
        rv.setTextViewText(R.id.widget_time, timeText(payload))
        rv.setTextColor(R.id.widget_big, ctx.getColor(bigColorRes(b)))
        rv.setProgressBar(R.id.widget_progress, 100, batteryProgress(b), false)
        setBatteryClick(ctx, rv, R.id.widget_root, b?.optString("id", "") ?: "", 2000 + widgetId)
        return rv
    }

    private fun build(ctx: Context, payload: JSONObject?, wide: Boolean, widgetId: Int): RemoteViews {
        return if (wide) buildWide(ctx, payload, widgetId) else buildCompact(ctx, payload, widgetId)
    }

    fun countWidgets(ctx: Context): Int {
        val mgr = AppWidgetManager.getInstance(ctx)
        return mgr.getAppWidgetIds(ComponentName(ctx, BatteryWidgetWideProvider::class.java)).size +
            mgr.getAppWidgetIds(ComponentName(ctx, BatteryWidgetCompactProvider::class.java)).size
    }

    fun updateAll(ctx: Context) {
        val mgr = AppWidgetManager.getInstance(ctx)
        val payload = readPayload(ctx)
        val wideIds = mgr.getAppWidgetIds(ComponentName(ctx, BatteryWidgetWideProvider::class.java))
        for (id in wideIds) mgr.updateAppWidget(id, buildWide(ctx, payload, id))
        val compactIds = mgr.getAppWidgetIds(ComponentName(ctx, BatteryWidgetCompactProvider::class.java))
        for (id in compactIds) mgr.updateAppWidget(id, buildCompact(ctx, payload, id))
    }

    fun updateOne(ctx: Context, widgetId: Int) {
        val mgr = AppWidgetManager.getInstance(ctx)
        val info = mgr.getAppWidgetInfo(widgetId) ?: return
        val wide = info.provider.className.endsWith("BatteryWidgetWideProvider")
        mgr.updateAppWidget(widgetId, build(ctx, readPayload(ctx), wide, widgetId))
    }
}

class BatteryWidgetWideProvider : android.appwidget.AppWidgetProvider() {
    override fun onUpdate(context: Context, appWidgetManager: AppWidgetManager, appWidgetIds: IntArray) {
        BatteryWidgetRenderer.updateAll(context)
    }

    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action == BatteryWidgetRenderer.ACTION_MIUI_UPDATE) {
            BatteryWidgetRenderer.updateAll(context)
            return
        }
        super.onReceive(context, intent)
    }
}

class BatteryWidgetCompactProvider : android.appwidget.AppWidgetProvider() {
    override fun onUpdate(context: Context, appWidgetManager: AppWidgetManager, appWidgetIds: IntArray) {
        BatteryWidgetRenderer.updateAll(context)
    }

    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action == BatteryWidgetRenderer.ACTION_MIUI_UPDATE) {
            BatteryWidgetRenderer.updateAll(context)
            return
        }
        super.onReceive(context, intent)
    }
}
