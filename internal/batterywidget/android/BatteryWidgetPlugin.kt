package dev.mygo

import android.appwidget.AppWidgetManager
import android.content.ComponentName
import android.content.Context
import android.os.Build
import org.json.JSONObject
import java.io.File

class BatteryWidgetPlugin : MyGoPlugin {
    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        when (method) {
            "update" -> {
                val ctx = PluginHost.context
                val file = File(ctx.filesDir, BatteryWidgetRenderer.DATA_FILE)
                val tmp = File(ctx.filesDir, BatteryWidgetRenderer.DATA_FILE + ".tmp")
                tmp.writeText(args.toString(), Charsets.UTF_8)
                if (!tmp.renameTo(file)) {
                    file.writeText(args.toString(), Charsets.UTF_8)
                    tmp.delete()
                }
                BatteryWidgetRenderer.updateAll(ctx)
                reply.success(
                    JSONObject()
                        .put("widgets", BatteryWidgetRenderer.countWidgets(ctx))
                        .put("brand", Build.BRAND ?: "")
                        .put("manufacturer", Build.MANUFACTURER ?: "")
                )
            }
            "status" -> {
                val ctx = PluginHost.context
                reply.success(
                    JSONObject()
                        .put("widgets", BatteryWidgetRenderer.countWidgets(ctx))
                        .put("brand", Build.BRAND ?: "")
                        .put("manufacturer", Build.MANUFACTURER ?: "")
                )
            }
            else -> reply.failure(PluginFailure("NoMethod", method))
        }
    }
}
