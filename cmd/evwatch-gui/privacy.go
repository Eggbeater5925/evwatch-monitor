package main

import (
	"regexp"
	"strings"
)

// 脱敏（防截图泄露）：默认开启。有备注名的账号/电池一律优先展示别名；
// 手机号、电池编号、token 只在没有别名或输入框等必要位置出现，且默认掩码/圆点。

var (
	rePhone   = regexp.MustCompile(`1[3-9]\d{9}`)
	reLongID  = regexp.MustCompile(`\b\d{10,}\b`)
	reTokenID = regexp.MustCompile(`[A-Za-z0-9_\-]{28,}`)
)

// maskPhoneShort 只保留后 4 位，前面全打星（如 "*** **** 8000"）。
func maskPhoneShort(m string) string {
	r := []rune(strings.TrimSpace(m))
	if len(r) == 0 {
		return "未记录"
	}
	if len(r) < 5 {
		return strings.Repeat("*", len(r))
	}
	return "*** **** " + string(r[len(r)-4:])
}

// maskSerial 电池编号等长编号：只露末 3 位。
func maskSerial(no string) string {
	r := []rune(strings.TrimSpace(no))
	if len(r) <= 3 {
		return strings.Repeat("*", len(r))
	}
	return "******" + string(r[len(r)-3:])
}

// redactSensitiveText 用于日志和错误回显：把手机号、长数字编号、长 token 串一律打码。
func redactSensitiveText(s string) string {
	s = rePhone.ReplaceAllStringFunc(s, maskPhoneShort)
	s = reLongID.ReplaceAllStringFunc(s, maskSerial)
	s = reTokenID.ReplaceAllStringFunc(s, func(string) string { return "******" })
	return s
}

// 注意：以下两个方法在 view 的响应式闭包里调用时用 .Get()，切「脱敏」开关会立即重绘。
func (a *app) dispMobile(m string) string {
	if a.privacyOn.Get() {
		return maskPhoneShort(m)
	}
	return mobileOrDash(m)
}
