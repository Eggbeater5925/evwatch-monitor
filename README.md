# xiaoha-battery-monitor

**小哈智电（哈啰换电）电量监控 · 非官方**

> 用 Python 轮询哈啰「小哈智电」换电电池的电量/充电状态，变化时推送到钉钉。
> 附带完整协议分析：加密方式、签名算法、接口字段、充电状态机。

**⚠️ 请先读免责声明，再往下看。**

---

## ⚠️ 免责声明

1. **仅限本人账号、本人电池。** 本项目不含任何绕过登录、批量获取他人数据、破解付费功能的能力，也不接受这类 PR。
2. **协议信息来自对公开客户端（微信小程序）的静态分析**，用于学习 HTTP 协议设计与自己数据的自动化。小程序的著作权归上海哈啰普惠科技有限公司所有。
3. 本仓库**不包含**：小程序安装包（`.wxapkg`）、反编译出的业务源码、原始抓包文件、任何真实账号凭据或个人信息。示例配置里的 token / ticket / 手机号 / webhook 全是占位符。
4. 接口随时可能变更或失效；高频请求可能触发风控。**使用风险自负**，作者不对账号被封、数据错误、设备损坏负责。
5. 请勿用于商业用途，请勿公开传播他人的登录凭据。

如果你不接受以上任一条，请不要使用本项目。

---

## 它能做什么

- **定时取电量**：`batteryLife` + 充电状态 + 实时电流/电压/温度/单体电压
- **充电里程碑推送**：80% / 90% / 充满 / 充电结束，各一条，不刷屏
- **预计充满时间**：按剩余容量 ÷ 当前电流估算（接口没有这个字段，算法还原自客户端行为）
- **低电量提醒**：非充电状态才提醒，回到阈值+5% 才复位
- **自适应轮询**：有电流/充电时 30s，静置时 90~300s（电池自己也是 20 分钟才上报一次）
- **登录态自动续期**：短信验证码登录（可配合 iPhone 快捷指令 + iCloud 文件自动取码）
- **推送通道**：钉钉机器人（关键词/加签都支持）、企业微信机器人
- **常驻运行**：macOS launchd，开机自启、崩溃重启、日志 + 心跳

## 快速开始

```bash
git clone <this-repo> && cd xiaoha-power-monitor
python3 -m pip install -i https://pypi.tuna.tsinghua.edu.cn/simple pycryptodome
```

### 1. 拿一份登录态

`session.json` 里需要 `token` 和 `ticket`。获取方式（任选）：

- **抓包**：手机连代理（Proxyman/Charles/mitmproxy），打开小程序，在
  `api.hellobike.com` 的 `user.account.weixinEasyLogin`（一键登录）或
  `user.account.weixinMobileLogin` 响应里取 `token` / `ticket`。
- **短信登录**：`python3 xiaoha/login.py relogin --mobile 13800138000`，输入收到的 4 位验证码，
  会自动写入 `session.json`（不会保存密码）。

```bash
cp session.example.json session.json
# 编辑 session.json：填入 token / ticket（和可选 dingtalk_webhook）
```

### 2. 验证

```bash
python3 xiaoha/battery_watch.py ping     # 登录态 + 名下电池
python3 xiaoha/battery_watch.py once     # 一份完整快照
```

### 3. 开跑

```bash
python3 xiaoha/battery_watch.py watch --interval 90 --low 20
```

## 常驻运行（macOS）

```bash
bash deploy/install.sh                        # 装成 launchd 服务（开机自启）
bash deploy/install.sh --relogin 13800138000  # 顺带开启登录态自动续期
bash deploy/install.sh --interval 180         # 改轮询间隔
bash deploy/install.sh --status               # 状态 + 最近 5 行日志
bash deploy/install.sh --fg                   # 前台跑（Ctrl+C 停）
bash deploy/install.sh --uninstall
```

> Linux/NAS 同理，把 launchd 换成 cron/systemd/`docker run --restart=always` 即可。

**合盖会暂停**：launchd 进程在系统睡眠时冻结。要 7×24 就得用常开机器，或 `--fg`（自带
`caffeinate` 阻止睡眠）。

## 通知配置

钉钉机器人的安全设置建议选「自定义关键词」，填 **电池**（本项目所有文案都含这两个字，
`notify.py` 也会在缺失时自动补前缀）。若用「加签」，把密钥填 `dingtalk_secret`。

```json
{
  "dingtalk_webhook": "https://oapi.dingtalk.com/robot/send?access_token=YOUR_TOKEN",
  "dingtalk_secret": "SEC..."
}
```

## 登录态自动续期

`token` 长期不变，**会过期的是 `ticket`**（实测已连续有效 4 小时以上，真实上限未知）。失效时接口返回 `code=103`。

```bash
# 手动续（最简单，一次一条短信）
python3 xiaoha/login.py relogin --mobile 13800138000

# 全自动续（iPhone 快捷指令把验证码写进 iCloud）
python3 xiaoha/login.py icloud-setup     # 建目录 + 生成配置说明
python3 xiaoha/login.py relogin --mobile 13800138000 \
  --code-dir "$HOME/Library/Mobile Documents/com~apple~CloudDocs/xiaoha"
```

续期频率取决于 ticket 真实寿命（实测 ≥4 小时），比预想低得多；但发码接口有频控，
**别把它当心跳**——确认 `ping` 报 103 了再续。

## 技术要点

| 项目 | 结论 |
|---|---|
| 报文加密 | AES-128-CBC / PKCS7，key = iv = `0199bec97dfa5e0d`（仅 `pro` 环境；`dev/fat/uat/pre` 用弱 key `1234567890123456`） |
| 签名 | `HmacSHA1(明文 + timestamp + nonce, "386a09ea946d46f1b4ca3b4e3df8de45")`，40 位 hex，签的是**明文** |
| 请求头 | `chaos: true`、`x-chaos-env: pro-1.1.3-beta.1`、`systemCode: LB64`、`signature`、`timestamp`、`nonce` |
| 登录接口（明文，无签名） | `api.hellobike.com/api?user.account.sendCodeV2` / `weixinMobileLogin` |
| 电量 | `swp.li.user.battery.last` → `batteryLife` |
| 电气参数 | `swp.li.user.battery.status` → `voltage` / `current` / `environmentTemperature` / `cellVoltageList` |
| 健康度 | `swp.li.user.battery.detail` → `soh` / `remainCapacity` / `endurance` / `chargeCount` |
| `chargeStatus` | `1` 充电中 / `-1` 已断电 / `0` 未充电（`last` 里是字符串，`detail` 里是数字，比较前先 `str()`） |

完整的字段表、报文样例、踩坑记录见 **[小哈智电-接口分析.md](小哈智电-接口分析.md)**。

## 目录结构

```
xiaoha/
  xh_crypto.py      加解密 / 签名 / 抓包解析
  net.py            代理与 TLS 自动探测（解决 launchd 无代理环境的问题）
  battery_watch.py  主程序：轮询 / 充电状态机 / 推送 / CSV
  notify.py         钉钉 + 企业微信推送
  login.py          短信登录与自动续期
  dump_all.py       批量解密抓包 → JSON
  selftest.py       自检：离线测试向量 +（有抓包时）真实数据校验
deploy/install.sh   launchd 安装脚本
```

## 常见问题

**日志一片空白？**
Python 输出到文件是块缓冲，本项目已开行缓冲并加了启动横幅 + 每 10 分钟心跳。
如果还是空，看 `logs/watch.err.log`。

**后台服务一条请求都不成功，报 `SSL: CERTIFICATE_VERIFY_FAILED`？**
launchd 不继承 shell 的代理设置，Python 也不读 macOS 系统代理。`net.py` 会自动探测
`环境变量 → 系统代理 → 7890/1087/6152/9090 → 直连`；全都不通时会降级为不校验 TLS，
日志里有醒目警告（设 `XIAOHA_TLS_STRICT=1` 可禁止降级）。

**微信里明明有刷新按钮，为什么我的数据还是旧的？**
小程序的"刷新"就是 `battery.last` + `waitBatteryLifeCmdResultFlag`，它只是请服务端下发查询指令；
**电池休眠时不应答，服务端返回缓存**。静置时电池大约 20 分钟才上报一次，这是电池侧决定的。

**PC 微信打开小程序提示"版本过低"？**
请求里的 `appVersion` 取的是微信客户端版本（手机是 8.x，PC 是 4.x），被判定过旧。
与本项目无关，本项目固定 `8.0.79`。

## 许可

MIT（见 [LICENSE](LICENSE)）。免责声明是本许可的一部分。
