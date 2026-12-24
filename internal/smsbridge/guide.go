package smsbridge

import (
	"strings"
)

// 品牌专属说明（纯函数，Mac 上可单测）。参考 SmsForwarder 的品牌设置项与官方 FAQ。
func normBrand(brand, manu string) string {
	b := strings.ToLower(brand + " " + manu)
	switch {
	case strings.Contains(b, "oppo") || strings.Contains(b, "oneplus") || strings.Contains(b, "realme") || strings.Contains(b, "oplus"):
		return "oppo"
	case strings.Contains(b, "xiaomi") || strings.Contains(b, "redmi"):
		return "xiaomi"
	case strings.Contains(b, "huawei") || strings.Contains(b, "honor"):
		return "huawei"
	case strings.Contains(b, "vivo") || strings.Contains(b, "iqoo"):
		return "vivo"
	case strings.Contains(b, "samsung"):
		return "samsung"
	default:
		return "other"
	}
}

// OTPGuide 说明「直接读短信」路径下如何放开验证码读取限制（不想关验证码保护就走通知使用权即可）。
func OTPGuide(brand, manu string) string {
	switch normBrand(brand, manu) {
	case "oppo":
		return "OPPO/一加/realme（ColorOS）：若用直读短信方式，需在 设置 → 密码与安全（或隐私/安全守护）→ 找到「验证码安全保护」→ 关闭「禁止第三方应用读取验证码」。不愿意关这个开关的话，只用上方第①步「通知读取」即可，无需关闭！"
	case "xiaomi":
		return "小米/Redmi（MIUI/澎湃）：验证码属于「通知类短信」，需进 手机管家/安全中心 → 应用权限管理 → evwatch → 短信相关权限勾「通知类短信·始终允许」；若仍被拦，再检查 设置 → 密码与安全 → 验证码安全保护 是否关闭。不想关权限就用上方通知读取。"
	case "huawei":
		return "华为/荣耀：通知类验证码常被「信息保护/纯净模式」保护，可在 设置 → 隐私 → 权限管理 允许短信权限，或检查 信息 App 设置里的「验证码安全保护/信息保护」。不开启短信权限也可直接用上方通知读取。"
	case "vivo":
		return "vivo/iQOO：在 设置 → 应用与权限 → 应用权限管理 → evwatch → 信息 设为允许，并检查 i管家 → 权限管理 中是否限制读取验证码。不开放就用上方通知读取。"
	case "samsung":
		return "三星 One UI：授予短信权限即可；注意电池策略不要把 App 放进深度休眠。"
	default:
		return "若你的系统默认拦截第三方 App 读验证码，推荐直接用上方「通知读取」（只需允许读通知栏里短信 App 的通知，不用改任何系统安全开关）。"
	}
}

// KeepAliveTip 对应品牌防杀后台的具体点击路径（参照 SmsForwarder 保活文档）。
func KeepAliveTip(brand, manu string) string {
	switch normBrand(brand, manu) {
	case "oppo":
		return "OPPO/一加：自启动开启 + 电池耗电管理允许后台运行，且必须在「最近任务」下拉本 App 卡片加锁（只加白名单不加锁仍容易被清后台）。"
	case "xiaomi":
		return "小米/Redmi：自启动允许 + 省电策略选「无限制」，并在最近任务下拉卡片加锁。"
	case "huawei":
		return "华为/荣耀：应用启动管理改「手动管理」，自启动、关联启动、后台活动三项全开。"
	case "vivo":
		return "vivo/iQOO：自启动管理允许 + 电池后台耗电管理设为「允许后台高耗电」。"
	case "samsung":
		return "三星：电池 → 后台使用限制，把 App 移出「深度休眠/休眠应用」并加入「永不休眠」。"
	default:
		return "建议把 App 加入电池优化白名单，并在系统自启动/后台管理里允许后台运行、最近任务加锁。"
	}
}
