# xiaoha-battery-monitor

**小哈智电（哈啰换电）电量监控 · 非官方**

> 用 Python 轮询哈啰「小哈智电」换电电池的电量/充电状态，变化时推送到钉钉。
> 附带完整协议分析：加密方式、签名算法、接口字段、充电状态机。
> 另附六个独立工具：**铁塔充电桩「电池停了就掐掉桩」**（见下文）、
> **麦希充充电桩功率监控**（`pile_watch.py`）—— 盯「这一单到底有没有在充」，
> 计费了但功率为 0 会立刻告警；**荟铭充电桩监听 + 充满自动停**（`huiming_watch.py`）；
> **充电啦充电桩监听 + 实时数据**（`chargeland_watch.py`，首 60 分钟免服务费、额定 1200W）；
> **雷风充电桩监听 + 自动结束**（`lfcharge_watch.py`，不要 token、只认 userId，电费 0.8 元/度 + 功率档服务费）；
> 以及 **台铃（TAILG）整车电压判充**（`tailg_watch.py`，接口只给电压，靠曲线自标定）。
> 详见 [麦希充-接口分析.md](麦希充-接口分析.md)、[荟铭-接口分析.md](荟铭-接口分析.md)、[充电啦-接口分析.md](充电啦-接口分析.md) 与 [雷风-接口分析.md](雷风-接口分析.md)。

**⚠️ 请先读免责声明，再往下看。**

---

## ⚠️ 免责声明

1. **仅限本人账号、本人电池/订单。** 本项目不含任何绕过登录、批量获取他人数据、破解付费功能的能力，也不接受这类 PR。
2. **协议信息来自对公开客户端（微信小程序）的静态分析**，用于学习 HTTP 协议设计与自己数据的自动化。
   小程序的著作权归上海哈啰普惠科技有限公司 / 深圳北电云（麦希充）所有。
3. 本仓库**不包含**：小程序安装包（`.wxapkg`）、反编译出的业务源码、原始抓包文件、任何真实账号凭据或个人信息。示例配置里的 token / ticket / 手机号 / webhook 全是占位符。
4. 接口随时可能变更或失效；高频请求可能触发风控。**使用风险自负**，作者不对账号被封、数据错误、设备损坏负责。
5. 请勿用于商业用途，请勿公开传播他人的登录凭据。
6. 本项目是**个人自用工具**：不对外提供服务、不收取费用、不处理他人数据。
   所有请求都只针对本人的账号、本人的电池与本人的充电订单。

如果你不接受以上任一条，请不要使用本项目。

---

## 它能做什么

- **定时取电量**：`batteryLife` + 充电状态 + 实时电流/电压/温度/单体电压
- **充电里程碑推送**：80% / 90% / 充满 / 充电结束，各一条，不刷屏
- **预计充满时间**：按剩余容量 ÷ 当前电流估算（接口没有这个字段，算法还原自客户端行为）
- **低电量提醒**：非充电状态才提醒，回到阈值+5% 才复位
- **骑行记录**：车启动（放电电流 ≤ -2A，待机 -0.1A 不算）记下电量与时间；车关闭（静默 10 分钟无放电，或确认开始充电）时推一条本次行驶汇总——起止时刻、行驶时长、电量消耗（SOC 百分点 / 剩余容量 Ah / 约多少度）
- **自适应轮询**：有电流/充电时 30s，静置时 90~300s（电池自己也是 20 分钟才上报一次）
- **登录态自动续期**：短信验证码登录（可配合 iPhone 快捷指令 + iCloud 文件自动取码）
- **推送通道**：钉钉机器人（关键词/加签都支持）、企业微信机器人
- **常驻运行**：macOS launchd，开机自启、崩溃重启、日志 + 心跳
- **铁塔充电桩「电池停了就掐掉桩」**（独立工具，`xiaoha/tower.py`）：桩会继续吃服务费，所以以电池端为准提前结束
- **麦希充充电桩「计费了但没充上电」告警**（独立工具，`xiaoha/pile_watch.py`）：功率 0W 还在计费就立刻推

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

骑行记录默认开启（`evwatch/battery_watch.py`），状态落在 `data/.ride_state.json`，重启续算：
- `--ride-current 2.0`：电流 ≤ -2.0A 视为车启动（放电；充电为正、待机 -0.17A 不算）
- `--ride-silence 600`：连续 600s 没有放电（或充电状态确认）视为车关闭（默认 600，即容忍 10 分钟内的停顿）
- `--no-ride`：关闭骑行记录

## 常驻运行（macOS）

```bash
bash deploy/install.sh                        # 装成 launchd 服务（开机自启）
bash deploy/install.sh --relogin 13800138000  # 顺带开启登录态自动续期
bash deploy/install.sh --interval 180         # 改轮询间隔
bash deploy/install.sh --tower                # 另装一个「铁塔自动结束」服务（独立进程）
bash deploy/install.sh --tower --dry-run      # 同上，但只判定不停（先观察一单）
bash deploy/install.sh --tower --status       # 看铁塔服务的状态
bash deploy/install.sh --tower --uninstall    # 只卸铁塔服务
bash deploy/install.sh --status               # 状态 + 最近 5 行日志
bash deploy/install.sh --fg                   # 前台跑（Ctrl+C 停）
bash deploy/install.sh --uninstall

# 充电桩（独立服务 com.xiaoha.pile，与上面并存，互不影响）
bash deploy/install.sh --pile                 # 装成独立服务
bash deploy/install.sh --pile --status        # 状态 + token 取得时间
bash deploy/install.sh --pile --fg            # 前台跑
bash deploy/install.sh --pile --uninstall     # 停掉移除
```

> 电量监控和铁塔自动结束是**两个独立服务**（`com.xiaoha.battery` / `com.xiaoha.tower`），
> 互不牵连：电量推送挂了不影响结束桩，铁塔 token 过期也不影响电量监控。
> 铁塔那个只在**有桩侧订单时**才去读哈啰电池状态，空闲时只是每 2 分钟查一次桩，几乎不耗请求。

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

## 铁塔充电桩：电池停了就掐掉桩（可选）

电池插在**中国铁塔充电桩**上充电时，桩只按时长收费。桩自己的「充满自停」靠不住 ——
**电池 BMS 已经报「不在充电」了，桩还在继续计时吃服务费**（实测多吃近一小时）。
所以这一节做的事是：盯**电池端**（哈啰 BMS）的状态，电池一停就调 `endCharge` 把桩侧订单结束。

```bash
cp tower_session.example.json tower_session.json   # 填入抓包里的 Authorization
python3 xiaoha/tower.py status                     # 在充吗？充到哪了
python3 xiaoha/tower.py sim                        # 离线看判定过程（不需要登录态）
python3 xiaoha/tower.py watch --dry-run            # 只判不停，先观察一单
python3 xiaoha/tower.py watch --no-push            # 真跑，但不发推送
python3 xiaoha/tower.py watch                      # 真跑：电池停 → 结束桩 → 推送
python3 xiaoha/tower.py stop                       # 人工立刻结束当前这单
```

**判据：电池端说了算**

| 判据 | 说明 |
|---|---|
| `chargeStatus` 1→0/-1 | 电池 BMS 从「充电中」变成「未充电/已断电」，连续 2 次 → 停 |
| `batteryLife` = 100% 且电池电流≈0 | BMS 报满且只在浮充（`--full-current` 默认 0.5A） |
| 桩侧电流跌落 | 仅兜底（电池数据拿不到时），跌到峰值 25% 以下连续 2 次 |

几道防误杀：开充 3 分钟内不判（`--warmup-min`）、**必须先见过 chargeStatus=1**（否则刚插上
status 本来就是 0）、同一份电池缓存（`reportTime` 没前进）不重复计数。

> 为什么不用桩侧电流当主判据：桩的 `current` 是桩自己算的，电池停了它照样显示在充、
> 照样按小时计费 —— 这正是要解决的问题本身。

**桩侧三个「看起来有、其实没有」的字段**（2026-10-23 实盘核对，三处都踩过）

| 返回字段 | 实测 | 影响 |
|---|---|---|
| `isReadCurrent` | `false` | 桩**不上报「实时电流」**（只上报功率），`current` 是 `power/220` 的换算值。小程序据此隐藏「实时电流」那一行，但**「实时功率」照常显示**（截图实测 1.192kW = `power` 1192.4）。所以功率可用、电流不能当独立证据 |
| `isDisplayDegree` | `false` | 桩**没上报充电度数**，`chargingDegree` 恒为 `0`。别再显示「0.00 度」，结算以桩侧账单为准 |
| `plugNum` 前缀 | 实测是 `DTMFxxxxxxxxx`，不是抓包里的 `HBLF...` | 别按前缀做任何判断，只管把它当不透明 ID 传回接口 |

桩侧真正可信的是 `power`（实测功率）、`currentTime - startTime`（已充时长）、`costMoney`（已扣）、
`chargeType` 和 `paymentMoney`（预扣）。实测那一刻：桩报 1192.4W，电池端 66.98V×16.99A≈1.14kW
—— 两边自洽（差在 AC/DC 与效率），说明功率确实是量出来的。

**止损：再占一小时不值就提前收**（`--smart-stop`，默认开）

这个站的服务费**按小时**收，而且**随功率档位阶梯**（扫码接口 `newCostTemplate` 里就是这个）：

| 功率档 | 服务费 | 电费 |
|---|---|---|
| 0–100W | 0.45 元/时 | |
| 100–200W | 0.50 元/时 | |
| 200–300W | 0.55 元/时 | 0.69 元/度 |
| 300–500W | 0.60 元/时 | （全天平段） |
| 500–800W | 0.65 元/时 | |
| 800–1000W | 0.80 元/时 | |
| 1000–1200W | 1.00 元/时 | |
| ≥1200W | 1.20 元/时 | |

实测 1.19kW：服务费 1.00 + 电费 0.82 = **1.82 元/时**，与账单速率 1.80 元/时吻合，服务费占 55%
—— 比电费还贵，这就是「末端不值」的根源：CV 段掉到 600W 时，一小时只涨几个点却仍要付 ~1.06 元
（0.5 元/%），而中段只要 0.05 元/%。

**计费形态要分开**：有的桩实时按分钟结算（本站实测就是：60 分钟整点没有跳变，
`costMinute=2`），有的桩按 30 / 60 分钟整段收费。两者的最优策略相反：

- **实时计费**：每一分钟都在花钱 → 随时按「元/%」判断值不值
- **整段计费**：段内已经付过钱，**继续充是免费的** → 段内别停，只在**临近边界**时算跨段账

工具会自动识别：`costMoney` 长时间不动、然后在 30 或 60 分钟处一次性跳一整段 → 判为整段计费。
也可以手动指定 `--billing-unit 30` / `60`；识别不出就按实时计费处理。

判据（每轮都算，全部成立才停）：

- SOC ≥ `--min-soc`（默认 95，低于它绝不停）
- 实时计费：外推 `--lookahead-min`（默认 60）分钟，预计涨不到 `--min-gain`（默认 2 个点），
  **或** 每 1% 要花超 `--max-per-pct`（默认 0.15 元/%，中段实测约 0.05）
- 整段计费：只在离边界 `--pre-stop`（默认 5）分钟内判断，拿「下一整段的费用 ÷ 这一段能充进的点数」
  比阈值
- 已充 ≥ `--smart-min-minutes`（默认 30），避免刚上桩误判
- 已满电就交给判据 ①（电池报停）

关掉用 `--no-smart-stop`。日志每轮会打印估值，方便你确认它算得对不对：

```
20:31:59  · 估值：接下来 60 分钟预计 +36.3%（约 ¥1.65，0.05 元/%）
```

**登录态：抓包优先，短信兜底**

铁塔的 JWT `exp` 约半年，**一份抓包能用很久**；但它是**单点登录**，手机上再开一次小程序就会被挤掉
（`code=303 账号已在其他设备登录`）。所以按这个优先级来：

```bash
# ① 首选：从最近一份抓包里抠 Authorization（先验证再写入，失效不会覆盖现有登录态）
python3 xiaoha/tower_login.py use-capture

# ①' iPhone 上抓包更顺手：存到 iCloud/xiaoha/tower_token.txt，Mac 自动接
python3 xiaoha/tower_login.py token-inbox          # 只看
python3 xiaoha/tower_login.py token-inbox --apply  # 验证通过后写入
python3 xiaoha/tower.py watch                      # 跑着的时候会自动热替换，不用重启

# ② 兜底：短信登录（验证码默认从 iCloud 快捷指令转发的文件里取）
python3 xiaoha/tower_login.py relogin --mobile 13800138000
python3 xiaoha/tower_login.py icloud-setup        # 生成手机端快捷指令配置说明

# ③ 体检
python3 xiaoha/tower_login.py whoami              # token 还剩多久、接口认不认
```

> ⚠️ **两个文件名都是固定的，不能随手起**（都在 `iCloud/xiaoha/` 里，目录还放着说明文件）：
> 验证码 → `verify_code.txt`，token → `tower_token.txt`。旧版快捷指令写别的名字时，
> 脚本才会退回「扫目录里最新的文件」，并且跳过 token 文件和说明文件。

> ⚠️ **token 要和 deviceId 配对**：同一个 token 换一个 `deviceId` 请求头，服务端直接回
> `303`。所以 iPhone 上存 token 时别只复制 `Authorization` —— 用 Proxyman 的
> **「Copy as cURL」** 整段存下来最稳（`deviceId` 和 `Authorization` 都在里面），
> 脚本会一起解析、一起热替换。

`watch` 默认就带兜底：遇到 `303` 会自己发码续期（半小时最多一次），拿到新 token 继续盯；
取不到码（快捷指令没配好）就只告警。要关掉用 `--no-relogin`。

> **`use-capture` 和短信兜底不冲突**：它只改 `authorization` / `device_id`，不会动
> `mobile` / `open_id`；如果 session 里缺这两项，它会顺手从抓包里补（手机号 +
> `miniProgramOpenId`），所以「先抓包、被挤了再自动短信」这条链路是通的。

> 登录后**别再开手机小程序**，否则又会被挤下线 —— 单会话。

顺带：客户端确实有「充满自停」选项（`chargeType=0`，预扣站点 `fullStopMoney`），
`start --full` 也能开，但它的「满」由桩判断、判得晚，别指望它。

## 麦希充充电桩：计费了但没充上电（可选）

电动车插在**麦希充充电桩**上充一晚，人不在现场，最容易出的事是：桩已经计费了，
但充电器没插好 / 被拔掉 / 电池不接负载 —— 到点一看，钱花了，一度电没充上。

这一节盯的就是这个。充电桩接口不给你 SOC，但给**实时功率**：功率长期 0W 而订单还在跑，
立刻推一条。

- **充电单监控**：实时功率、已充时长、用电量、金额
- **「计费了但没充上电」告警**：功率持续 0W 超过 3 分钟就推。真没接负载、还是桩的计量坏了，
  会先用电池日志区分（12-02 实测：桩报 0W 但在正常充电，误报过）
- **结束原因全解析**：28 条字典，13 条故障类单独标「异常结束」，不和「充满自停」混
- **结算核对**：`totalPrice` 是**先用后付的担保额度**、`realPrice` 才是实扣；
  实扣>0 但计费 0 度、或实扣超过额度时才提醒（0 度 0 元不算亏钱）
- **同一套推送**：复用钉钉/企业微信配置，独立进程、独立 CSV、独立状态文件

```bash
cp pile.example.json pile.json                 # 填 token：抓 checkPhoneNumber 响应里的 data.token
python3 xiaoha/pile_watch.py ping              # 验 token + 最近一单
python3 xiaoha/pile_watch.py sim               # 离线看判满逻辑（不联网不发消息）
python3 xiaoha/pile_watch.py status            # 现在在不在充
python3 xiaoha/pile_watch.py watch --dry-run   # 真轮询但只打印，不推送
python3 xiaoha/pile_watch.py watch --interval 300 --interval-active 60 \
    --max-hours 8 --max-money 10               # 到点/到额自动结束
```

**它只监听、不发起充电。** 判满三档：桩报「充满自停」→ 功率从有载掉到空载持续 10 分钟
→ `--max-hours` / `--max-money` 兜底；命中就调 `stopOrder` 结束计费。
`--no-auto-stop` 可以退回纯监听。
（开始充电没做：最后一步是微信支付分确认，要输支付密码，脚本做不到。）

**token 会自动续**（JWT，`exp` 写死 7 天）：手机号只在 `session.json` 里存一处（`"mobile": "13800138000"`，电池监控本来就要填），`pile.json` 不需要再写一遍，
`watch` 遇到失效就会自己重登。

```bash
python3 xiaoha/pile_watch.py login                     # 读 session.json 的 mobile
python3 xiaoha/pile_watch.py login --phone 13800138000  # 临时覆盖（不会写入任何文件）
python3 xiaoha/pile_watch.py status                      # 现在在不在充
python3 xiaoha/pile_watch.py stop --confirm              # 手动远程结束（不加 --confirm 只试运行）
```

`login` 用的是小程序自己的登录接口（手机号直接换 token，**没有验证码**，见分析文档 §7 P0），
所以它只认你自己写在配置里的号码。

接口细节、计费模型、安全问题见 **[麦希充-接口分析.md](麦希充-接口分析.md)**。

## 荟铭充电桩：监听 + 充满自动停（可选）

另一个充电平台（`wx.szhuilaidian.com`，深圳市荟铭科技）。和麦希充的定位一样：
**只监听、判满、远程结束**，不发起充电。

它比麦希充多给两样东西：**实时功率**（实测 790W）和**已充电量**（0.145 度），
所以判满主要靠功率，不用只靠时长兜底。

```bash
cp huiming.example.json huiming.json          # 填 token：profile 响应里的 data.userinfo.token
python3 xiaoha/huiming_watch.py ping          # 验 token + 账号 + 在不在充
python3 xiaoha/huiming_watch.py status        # 当前这一单：功率/电量/金额/时长
python3 xiaoha/huiming_watch.py sim           # 离线演示判满，不联网
python3 xiaoha/huiming_watch.py watch --dry-run
python3 xiaoha/huiming_watch.py watch --interval-active 60
```

- **判满**：SOC ≥ `--soc-cap`（默认 **95%**，直接读 `battery.csv`）→ 或功率从峰值降 10% 持续 2 分钟
  → 或购买时长剩 60 秒；命中就调 `closeCharge`，3 秒后复查状态
- **服务费按小时收**：`小时价 × (分钟 − 2.5)/60`，6 单误差 ≤0.01 元；
  公示表里那个「元/度」其实是元/小时。整点不跳档，所以 `--hour-guard` 默认关
- `--no-auto-stop` 退回纯监听；细节见 **[荟铭-充电策略.md](荟铭-充电策略.md)**
- **token 是 UUID，没有 exp，也没有登录接口** —— 失效只能重新抓包：

```bash
python3 xiaoha/huiming_watch.py settoken "<profile 响应里的 data.userinfo.token>"
bash deploy/install.sh --huiming --restart     # 这个进程不热加载，改完要重启
```

注意：这家的 `orders_money` 在充电中一直是 0.00，结束后才结算，
所以进度推送里的金额显示 ¥0.00 是正常的。接口细节、计费模型见
**[荟铭-接口分析.md](荟铭-接口分析.md)**。

## 充电啦充电桩：监听 + 实时数据 + 自动结束（可选）

第三家充电平台（`wx.chargeland.cn`）。它比前两家给得全：**实时功率 / 电量 / 费用**、
**开始充电**、**结束充电** 都有。

```bash
cp examples/chargeland.example.json config/chargeland.json   # 填 token / openid / unionid
python3 evwatch/chargeland_watch.py ping          # 验 token + 余额 + 在不在充
python3 evwatch/chargeland_watch.py status        # 在充带实时数据；不在看最近一单
python3 evwatch/chargeland_watch.py fee           # 费用拆分：电费 / 服务费 / 合计
python3 evwatch/chargeland_watch.py sim           # 离线看消息文案
python3 evwatch/chargeland_watch.py stop          # 试运行；加 --confirm 才真的停
python3 evwatch/chargeland_watch.py watch --interval 300 --interval-active 60
```

- **计费**：电费 **1.3 元/度** + 服务费按功率档（**0.5 / 0.7 / 0.8 / 1.0 / 1.4 元/小时**，
  按「元/小时」不是元/度）、**首 60 分钟免服务费**（15/17 分钟两单服务费 0，63 分钟那单收 1.4）
- **桩额定 1200W**：三单 1287~1291W 全部 `充电过流` 被掐断（`stopReason=11`）——
  功率到 1200W 会推一条提醒降电流
- **自动停**：`--soc-cap 100`（读 `data/battery.csv`）/ `--max-minutes` / `--max-cost`；
  `--no-auto-stop` 退回纯监听
- **token**：10 天 JWT（`wxtoken` 头）；`login` 用 `openid/unionid` + `session.json` 的 `mobile`
  可自动续期；`settoken` 手动贴一份
- **没有验证码**的登录接口，且实测**服务端不验 JWT 签名**（详见分析文档）

接口细节、计费验证与安全问题见 **[充电啦-接口分析.md](充电啦-接口分析.md)**。

## 雷风充电桩：监听 + 实时数据 + 自动结束（可选）

第四家充电平台（`user.lfcharge.com`，微信小程序「户外充电」）。**最省心的一家：不需要 token**，
所有接口只认 `userId`（抓包 137 个请求的 token 字段全是空字符串），配一次永久有效。

```bash
cp examples/lfcharge.example.json config/lfcharge.json   # 填 user_id / open_id / device_qr_no
python3 evwatch/lfcharge_watch.py ping          # 验 userId + 余额 + 在不在充 + 站点费率
python3 evwatch/lfcharge_watch.py status        # 在充带实时数据；不在看最近一单
python3 evwatch/lfcharge_watch.py fee           # 费用拆分 + 模型反算
python3 evwatch/lfcharge_watch.py sim           # 离线看消息文案
python3 evwatch/lfcharge_watch.py stop          # 试运行；加 --confirm 才真的停
python3 evwatch/lfcharge_watch.py watch --interval 300 --interval-active 60
```

- **计费**：电费 **0.8 元/度** + 服务费按功率档（**0.2 / 0.45 / 0.65 / 0.8 / 1.6 / 2.3 元/小时**，
  0-40 / 41-200 / 201-400 / 401-600 / 601-1000 / 1001-1500W），**没有免费时长**
- **按秒计费**：服务费 = 档位小时价 × 实际秒数 / 3600，合计**四舍五入到 0.1 元**
  （6 笔实测订单全部吻合到 0.01 元）
- **预付 + 多退少补**：`payMoney` 是预付，`actualMoney` 才是实扣
- **自动停**：`--soc-cap 100`（读 `data/battery.csv`）/ `--max-minutes` / `--max-cost`；
  `--no-auto-stop` 退回纯监听；停止走 `StopReChargeService`（`taskNo` = 订单号 P 开头）
- **开始充电不接入**：`RechargeService_new` 的 data 是 AES 密文，在小程序里点一下就行
- ⚠️ 平台侧安全缺陷：**userId 即凭证**（token 传空也能停充），详见分析文档

接口细节、计费验证与安全问题见 **[雷风-接口分析.md](雷风-接口分析.md)**。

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

麦希充（充电桩，明文接口）：

| 项目 | 结论 |
|---|---|
| 报文 | 明文 `application/x-www-form-urlencoded`，无加密无签名 |
| 身份 | 表单里的 `token`；响应 `tokenState: 200` 表示有效 |
| 进行中判定 | **`endType == "00"`**（别只看 `endTime`，列表接口不返回它，会误判成"充电中"） |
| 结束原因 | 28 条字典；列表给代码 `0c`，详情给中文「没接负载」，比较前先归一 |
| 价格 | **电费 0.680 元/度 + 服务费 0.700 元/时**（实测，`getServiceFeeInfo` 拆分；`timePrice 1.108` 是展示价） |
| 响应结构 | `getPersonalInfo` 摊在顶层，其余塞在 `data` —— 合并后才统一 |
| token | JWT，签发 + 7 天到期；失效时 `code` 仍为 0，要看 `tokenState`（201=失效） |
| 续期 | `checkPhoneNumber?phoneNumber=` 直接换新 token（无验证码），`watch` 里填 `phone` 即自动重登 |
| 在充判定 | `getUsingOrderList` 有单 + `getOrderStatus` 不等于 `801`（801=已结束） |
| 停 | `stopOrder` 全自动（自动判满 / 手动） |
| 开 | **不做**：`createCreditPayOrder` 之后要微信支付分确认（输密码），脚本做不到 |
| 判满 | 桩报充满自停 / 功率「有载→空载」持续 N 分钟 / 时长金额上限；功率判据必须先见过 ≥20W |

完整的字段表、报文样例、踩坑记录见 **[小哈智电-接口分析.md](小哈智电-接口分析.md)**；
麦希充的接口、计费模型与安全问题见 **[麦希充-接口分析.md](麦希充-接口分析.md)**。

## 目录结构

```
xiaoha/
  xh_crypto.py      加解密 / 签名 / 抓包解析
  net.py            代理与 TLS 自动探测（解决 launchd 无代理环境的问题）
  notify.py         钉钉 + 企业微信推送（两个 watcher 共用）
  csvsink.py        追加写 CSV + inode 守卫（文件被外部替换时自动重开）
  battery_watch.py  主程序：轮询 / 充电状态机 / 推送 / CSV
  login.py          短信登录与自动续期
  tower.py          铁塔充电：以电池端为准结束桩侧计费 / 自动结束 / 推送
  tower_login.py    铁塔短信登录：换一份新的 Authorization（JWT）
  dump_all.py       批量解密抓包 → JSON
  selftest.py       自检：离线测试向量 +（有抓包时）真实数据校验
  pile.py           麦希充充电桩：接口封装 / 价格解析 / 结束原因字典
  pile_watch.py     充电桩主程序：功率轮询 / 「没充上电」告警 / 推送 / CSV
  huiming.py        荟铭充电桩：接口封装（form-urlencoded，成功码 code==1）
  huiming_watch.py  荟铭充电桩主程序：实时功率 / 电量 / 判满 / closeCharge
  charge_state.py   电压判充：只用无量纲量（回落 / 峰值比 / 窗口抬升），不写死伏特
  tailg.py          台铃（TAILG）整车：接口只给一路电压
  tailg_watch.py    台铃主程序：电压曲线判「在充 / 到顶 / 充满」+ 每块电池自标定峰值
deploy/
  install.sh        launchd 安装脚本（--tower / --pile / --huiming 切换目标）

```

## 常见问题

**日志一片空白？**
Python 输出到文件是块缓冲，本项目已开行缓冲并加了启动横幅 + 每 10 分钟心跳。
如果还是空，看 `logs/watch.err.log`。

**后台服务一条请求都不成功，报 `SSL: CERTIFICATE_VERIFY_FAILED`？**
launchd 不继承 shell 的代理设置，Python 也不读 macOS 系统代理。`net.py` 现在是**直连优先**：
哈啰和铁塔都是国内域名，直连最干净；代理会把证书链换成它自己的 CA，Python 反而验不过
（本机实测 9091 就是这样）。直连不通才会依次试 7890/1087/6152/9091/9090 和 shell 里的
`HTTPS_PROXY`；全都失败才降级为不校验 TLS（日志有醒目警告，`XIAOHA_TLS_STRICT=1` 可禁止）。
要强制走代理就设 `XIAOHA_PROXY=http://127.0.0.1:7890`。

**后台服务隔一阵就 `[Errno 60] Operation timed out`，日志里「尝试过」那串一直不变？**
`net.py` 以前会把「当时那个代理端口」缓存住，Clash 一重启端口变了，旧缓存就永远超时。
现在缓存出口失败会自动丢弃并重新探测（发码/登录这类不幂等的 POST 除外，不会重复发短信）。

**改完配置怎么让它生效？**
`launchctl kickstart -k gui/501/com.xiaoha.battery` 能让**代码改动**生效（重启进程）；
但**plist 本身变了**（换解释器/参数/环境变量）必须 `bootout` + `bootstrap` 重新读配置。

**装完服务后 `--status` 显示「已配置，但还没加载」？**
配置（plist）写好了但没注册到 launchd。在「终端」里 `bash deploy/install.sh --start`
（或 `launchctl bootstrap gui/501 <plist>`）即可；`--start` 幂等，已在跑就直接返回。

**微信里明明有刷新按钮，为什么我的数据还是旧的？**
小程序的"刷新"就是 `battery.last` + `waitBatteryLifeCmdResultFlag`，它只是请服务端下发查询指令；
**电池休眠时不应答，服务端返回缓存**。静置时电池大约 20 分钟才上报一次，这是电池侧决定的。

**PC 微信打开小程序提示"版本过低"？**
请求里的 `appVersion` 取的是微信客户端版本（手机是 8.x，PC 是 4.x），被判定过旧。
与本项目无关，本项目固定 `8.0.79`。

**`tower.py` 报 `code=303 账号已在其他设备登录`？**
不是 token 过期，是单点登录被挤下：手机上又开了一次铁塔小程序。重新抓一次
`Authorization`（任一 `charge-api.chinatowercom.cn` 请求头里的 `Bearer` 后面那串）填进
`tower_session.json` 即可，`status` 会先告诉你这份还有多久到期。

**`battery.csv` 以前会莫名停写？**
已修。2026-10-23 实际发生过一次：外部进程把 `battery.csv` 换成了同名新文件，进程的 fd 还指向
已被 unlink 的旧 inode，于是心跳、日志、状态机全正常，CSV 却静默丢了 9 小时 44 分数据。
现在 `csvsink.py` 每次写之前比一次 inode，被替换就重开并推一条告警。

**用 Excel 打开 `reportTime` 列显示成 `1.79E+12`？**
那是毫秒时间戳，Excel 自动转科学计数法。文件里的值是完整的（写入前已 `int()` 化），
要看时间就在 Excel 里把该列设为「数值、0 位小数」，或改用 Numbers/`csvlook`。

## 许可

MIT（见 [LICENSE](LICENSE)）。免责声明是本许可的一部分。
