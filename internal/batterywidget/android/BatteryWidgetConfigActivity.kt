package dev.mygo

import android.app.Activity
import android.appwidget.AppWidgetManager
import android.content.Intent
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.os.Bundle
import android.view.Gravity
import android.widget.Button
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast
import org.json.JSONArray
import org.json.JSONObject
import java.util.Locale

/**
 * Per-widget battery picker. Compact widgets bind one battery (or follow the
 * dashboard); wide 4x2 widgets select 1-3 batteries. Launched when adding a
 * widget (APPWIDGET_CONFIGURE) or from the widget's "切换" / "选择" control.
 */
class BatteryWidgetConfigActivity : Activity() {
    private var widgetId = AppWidgetManager.INVALID_APPWIDGET_ID
    private var isWide = false
    private var density = 1f
    private val selected = mutableSetOf<String>()
    private var wideOptions: List<Pair<String, JSONObject>> = emptyList()
    private lateinit var wideList: LinearLayout

    private fun dp(v: Int): Int = (v * density + 0.5f).toInt()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setResult(RESULT_CANCELED)
        widgetId = intent.getIntExtra(AppWidgetManager.EXTRA_APPWIDGET_ID, AppWidgetManager.INVALID_APPWIDGET_ID)
        if (widgetId == AppWidgetManager.INVALID_APPWIDGET_ID) {
            finish()
            return
        }
        density = resources.displayMetrics.density
        isWide = try {
            val info = AppWidgetManager.getInstance(this).getAppWidgetInfo(widgetId)
            info?.provider?.className?.endsWith("BatteryWidgetWideProvider") == true
        } catch (_: Throwable) {
            false
        }

        val root = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setBackgroundColor(Color.parseColor("#0B1220"))
            setPadding(dp(20), dp(24), dp(20), dp(20))
        }
        root.addView(TextView(this).apply {
            text = if (isWide) "选择宽卡片展示的电池（1–3 块）" else "选择这个小组件显示的电池"
            textSize = 20f
            setTextColor(Color.parseColor("#F8FAFC"))
            setTypeface(typeface, Typeface.BOLD)
        })
        root.addView(TextView(this).apply {
            text = if (isWide) {
                "可勾选 1–3 块电池；点卡片右上角「选择」可随时修改。"
            } else {
                "每个小卡片可以独立绑定一块电池；也可以跟随仪表盘当前查看的电池。"
            }
            textSize = 12f
            setTextColor(Color.parseColor("#94A3B8"))
            setPadding(0, dp(6), 0, dp(14))
        })

        val payload = BatteryWidgetRenderer.loadPayload(this)
        val arr = payload?.optJSONArray("batteries")
        if (isWide) {
            buildWide(root, arr)
        } else {
            buildCompact(root, arr)
        }

        root.addView(Button(this).apply {
            text = "取消"
            isAllCaps = false
            textSize = 15f
            setTextColor(Color.parseColor("#CBD5E1"))
            background = GradientDrawable().apply {
                cornerRadius = dp(12).toFloat()
                setColor(Color.parseColor("#1E293B"))
            }
            setOnClickListener { finish() }
            val lp = LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT)
            lp.topMargin = dp(16)
            layoutParams = lp
        })

        val scroll = ScrollView(this).apply { addView(root) }
        // targetSdk 36 enforces edge-to-edge: keep content clear of the status
        // bar and gesture navigation bar with the real system-bar insets.
        scroll.setOnApplyWindowInsetsListener { v, insets ->
            v.setPadding(0, insets.systemWindowInsetTop, 0, insets.systemWindowInsetBottom)
            insets
        }
        setContentView(scroll)
        scroll.requestApplyInsets()
    }

    private fun batteryMetric(o: JSONObject): String {
        if (!o.optBoolean("available", false)) return "暂无数据（打开 evwatch 刷新）"
        if (o.optBoolean("hasSoc", false)) {
            return String.format(
                Locale.US, "SOC %.0f%% · %.2f V · %s",
                o.optDouble("soc", 0.0), o.optDouble("volt", 0.0), o.optString("status", "")
            )
        }
        return String.format(Locale.US, "%.2f V · %s", o.optDouble("volt", 0.0), o.optString("status", ""))
    }

    private fun buildWide(root: LinearLayout, arr: JSONArray?) {
        val opts = ArrayList<Pair<String, JSONObject>>()
        if (arr != null) {
            for (i in 0 until arr.length()) {
                val o = arr.optJSONObject(i) ?: continue
                val id = o.optString("id", "")
                if (id.isNotEmpty()) opts.add(id to o)
            }
        }
        wideOptions = opts
        if (opts.isEmpty()) {
            root.addView(TextView(this).apply {
                text = "还没有电池数据，请先打开 evwatch 刷新一次后再回来设置。"
                textSize = 13f
                setTextColor(Color.parseColor("#F59E0B"))
                setPadding(0, dp(10), 0, dp(10))
            })
            return
        }
        val valid = opts.map { it.first }
        val saved = BatteryWidgetRenderer.wideBindingFor(this, widgetId)
        if (saved.isNotEmpty()) {
            for (id in saved) if (valid.contains(id) && selected.size < 3) selected.add(id)
        }
        if (selected.isEmpty()) selected.addAll(valid.take(3))

        wideList = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        root.addView(wideList)
        renderWideOptions()
    }

    private fun renderWideOptions() {
        wideList.removeAllViews()
        for ((id, o) in wideOptions) {
            val checked = selected.contains(id)
            val name = o.optString("name", "").ifBlank { o.optString("sourceName", "电池") }
            val source = o.optString("sourceName", "")
            val text = (if (checked) "✓  " else "○  ") + name + "\n" + source + " · " + batteryMetric(o)
            val b = Button(this).apply {
                this.text = text
                isAllCaps = false
                textSize = 14f
                gravity = Gravity.START or Gravity.CENTER_VERTICAL
                setTextColor(Color.parseColor("#F8FAFC"))
                setLineSpacing(dp(2).toFloat(), 1f)
                setPadding(dp(14), dp(11), dp(14), dp(11))
                background = GradientDrawable().apply {
                    cornerRadius = dp(14).toFloat()
                    setColor(Color.parseColor(if (checked) "#1D3A6B" else "#122033"))
                    setStroke(dp(1), Color.parseColor(if (checked) "#60A5FA" else "#1E3A5F"))
                }
                setOnClickListener { toggleWide(id) }
            }
            val lp = LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT)
            lp.bottomMargin = dp(10)
            b.layoutParams = lp
            wideList.addView(b)
        }
        val save = Button(this).apply {
            text = "保存选择（已选 ${selected.size}/3）"
            isAllCaps = false
            textSize = 15f
            setTextColor(Color.parseColor("#FFFFFF"))
            background = GradientDrawable().apply {
                cornerRadius = dp(12).toFloat()
                setColor(Color.parseColor(if (selected.isEmpty()) "#334155" else "#2563EB"))
            }
            setOnClickListener { applyWideChoice() }
        }
        val lp = LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT)
        lp.topMargin = dp(6)
        save.layoutParams = lp
        wideList.addView(save)
    }

    private fun toggleWide(id: String) {
        if (selected.contains(id)) {
            selected.remove(id)
        } else {
            if (selected.size >= 3) {
                Toast.makeText(this, "最多选择 3 块电池", Toast.LENGTH_SHORT).show()
                return
            }
            selected.add(id)
        }
        renderWideOptions()
    }

    private fun applyWideChoice() {
        val ordered = wideOptions.map { it.first }.filter { selected.contains(it) }.take(3)
        if (ordered.isEmpty()) {
            Toast.makeText(this, "至少选择 1 块电池", Toast.LENGTH_SHORT).show()
            return
        }
        BatteryWidgetRenderer.setWideBinding(this, widgetId, ordered)
        BatteryWidgetRenderer.updateOne(this, widgetId)
        BatteryWidgetRenderer.updateAll(this)
        Toast.makeText(this, "已更新宽卡片电池", Toast.LENGTH_SHORT).show()
        setResult(RESULT_OK, Intent().putExtra(AppWidgetManager.EXTRA_APPWIDGET_ID, widgetId))
        finish()
    }

    private fun buildCompact(root: LinearLayout, arr: JSONArray?) {
        val bound = BatteryWidgetRenderer.bindingFor(this, widgetId)
        addOption(root, "跟随仪表盘当前查看的电池", "自动随看板切换", bound.isEmpty()) { applyChoice("") }
        if (arr != null && arr.length() > 0) {
            for (i in 0 until arr.length()) {
                val o = arr.optJSONObject(i) ?: continue
                val id = o.optString("id", "")
                if (id.isEmpty()) continue
                val name = o.optString("name", "").ifBlank { o.optString("sourceName", "电池") }
                val source = o.optString("sourceName", "")
                addOption(root, name, "$source · ${batteryMetric(o)}", bound == id) { applyChoice(id) }
            }
        } else {
            root.addView(TextView(this).apply {
                text = "还没有电池数据，请先打开 evwatch 刷新一次后再回来设置。"
                textSize = 13f
                setTextColor(Color.parseColor("#F59E0B"))
                setPadding(0, dp(10), 0, dp(10))
            })
        }
    }

    private fun addOption(
        root: LinearLayout,
        title: String,
        subtitle: String,
        selectedNow: Boolean,
        onClick: () -> Unit,
    ) {
        val text = title + (if (selectedNow) "  ✓ 当前" else "") + "\n" + subtitle
        val b = Button(this).apply {
            this.text = text
            isAllCaps = false
            textSize = 14f
            gravity = Gravity.START or Gravity.CENTER_VERTICAL
            setTextColor(Color.parseColor("#F8FAFC"))
            setLineSpacing(dp(2).toFloat(), 1f)
            setPadding(dp(14), dp(11), dp(14), dp(11))
            background = GradientDrawable().apply {
                cornerRadius = dp(14).toFloat()
                setColor(Color.parseColor(if (selectedNow) "#1D3A6B" else "#122033"))
                setStroke(dp(1), Color.parseColor(if (selectedNow) "#60A5FA" else "#1E3A5F"))
            }
            setOnClickListener { onClick() }
        }
        val lp = LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT)
        lp.bottomMargin = dp(10)
        b.layoutParams = lp
        root.addView(b)
    }

    private fun applyChoice(batteryId: String) {
        BatteryWidgetRenderer.setBinding(this, widgetId, batteryId)
        BatteryWidgetRenderer.updateOne(this, widgetId)
        BatteryWidgetRenderer.updateAll(this)
        Toast.makeText(this, "已更新小组件电池", Toast.LENGTH_SHORT).show()
        setResult(RESULT_OK, Intent().putExtra(AppWidgetManager.EXTRA_APPWIDGET_ID, widgetId))
        finish()
    }
}
