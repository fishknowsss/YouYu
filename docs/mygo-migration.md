# YouYu MyGo 迁移

## 2026 年 12 月 12 日的稳定性闭环、交互升级与 Ed25519 签名发布链

在视觉打磨、图标定稿（实体厚框满铺液态玻璃 `E3-A`）与窗口缩放零误差校准基础上，补齐日常高频体验与发布安全闭环：

- **后台静默同步零误报**：分离 `TrafficReporter` 补偿上报与 `wakeRemoteConfig` 唤醒拉取的静默日志通路（`recordBackgroundLog`），未启动代理时偶发直连 `EOF`/超时不再污染 `s.lastError` 触发首页红色「操作失败」；HTTP 客户端禁用陈旧 keep-alive 复用、增加瞬断 `EOF` 自动重连与系统环境代理回退，并在启动/修复/同步成功后自动清除历史错误态。
- **菜单栏状态项与登录项闭环**：状态栏菜单实时展示当前节点延迟与今日上传/下载流量，节点子菜单按实测延迟升序排列并标注 `· 最快`，新增「选最快节点」「立即测速」「打开设置…」「检查更新…」快捷入口；将 `openAtLogin` 纳入菜单摘要并联动主窗唤醒刷新，确保与系统设置登录项状态一致。
- **节点页按延迟排序与最快高亮**：通过 `vite.config.ts` 无侵入接入 `MacNodeControls.tsx`，在节点页顶栏提供「默认 / 按延迟」分段排序（持久化偏好）及绿色「最快」节点胶囊标记，并在 `appearance_check.go` 增加自动化排序断言。
- **Ed25519 签名更新闭环**：私钥仅存宿主机仓库外 `~/.config/youyu/mac-update-ed25519.pem`（`chmod 600`），仓库内仅固化公钥与更新源 `product/update-channel.json`；`package.mjs` 默认注入公钥与更新源，`release-mac.mjs` 自动签名并当场用公钥反验，新增 `product/verify-mac-release.mjs` 独立核验 DMG、更新包、SHA256、Ed25519 签名与 `codesign`。
- **文档与官网同步**：同步更新 `README.md`、`CHANGELOG.md` 与项目主页下载入口（保留 Windows `1.8.4` 发布链与仓库卫生校验全绿）。

## 2026 年 12 月 10 日的产品化、原生交互与跨平台架构推进

在 Phase 1–4 基础上完成分发工程化、交互完善与双端架构演进，并已同步替换 `/Applications/YouYu.app`：

- **清理遗留与纯 Go 故障恢复闭环**：移除废弃的 `product/business.ts`、`product/mac-config.ts` 与旧 `mygo-smoke` 脏产物；将 `product/check-recovery.mjs` 与 `business.go` 升级为纯 Go 进程内故障注入与重启恢复验收（`npm run test:mac:recovery`）。
- **正式 Mac 分发链**：新增 `product/release-mac.mjs`（`npm run dist:mac:release`），基于签名验证后的 `YouYu.app` 生成拖拽安装镜像 `YouYu-<version>-arm64.dmg`（`16.09 MiB`）、`mygo.Updater` 更新包 `YouYu-<version>-arm64-update.tar.gz`（`16.02 MiB`）、支持 Ed25519 签名的 `latest-mac-arm64.json`、`SHA256SUMS-mac.txt`，以及可选 `xcrun notarytool` 公证与装订。
- **原生菜单栏与前端能力透出**：新增 `tray_menu.go`，以零后台轮询的事件驱动方式在 macOS 菜单栏提供实时连接状态摘要、规则/全局/直连模式单选子菜单、自动选优与节点快捷切换子菜单；通过 `vite.config.ts` 无侵入向 Mac 前端接入 `t.co 短链` 连通性诊断与节点真实带宽测速按钮（`MacNodeBandwidth.tsx`），并修复 `TestNodeBandwidth` 测完后自动切回原节点。
- **跨平台 Go 核心解耦**：抽离 `internal/biz/platform.go`（`PlatformAdapter`）+ `platform_darwin.go` + `platform_other.go`，验证 `GOOS=windows GOARCH=amd64 go build ./internal/biz/...` 零报错通过；全渠道坚持内置单份精简内核、开箱即用，不让用户首启下载内核。

## 2026 年 12 月 9 日的纯原生 MyGo 极轻量化与稳定性重构

按 `docs/mac-native-mygo-optimization-plan.md` 完成 Phase 1 → Phase 4 全阶段重构，并已同步替换 `/Applications/YouYu.app`：

- **Phase 1（单份内核与零 TOCTOU 提权校验）**：移除 `studio.youyu.mac.tunnel` 内的 `__DATA,__youyu_core` 41 MB 重复内核，瘦身至 92 KB；启动 TUN 前逐级以 `O_NOFOLLOW` 打开包内 `Contents/Resources/mihomo`，单趟流式写入 root 独占 `0700` 目录并比对编译期固定 SHA256、精确长度与同 Team ID Apple 代码签名，补齐 `SIGTERM` 清理与 `--check-core` 6 项篡改拒绝测试。
- **Phase 2（菜单栏驻留按需休眠与内存上限）**：主窗口隐藏 20 秒宽限期后 `Destroy()` 释放 `WKWebView` 与 WebGL2 渲染进程（唤起重建实测平均 ~109 ms）；通知窗与隐藏状态的桌宠均按需创建/销毁；主进程及普通/特权 `mihomo` 统一注入 `GOMEMLIMIT=48MiB`、`GOGC=50`；补齐窗口角色表并发读写锁与光标远距轮询退避。
- **Phase 3（彻底移除 113 MB Node.js 运行时）**：在 `experiments/mygo-smoke/internal/biz/` 用纯 Go 原生重写全部业务模块（设置、Mihomo 配置编译与零 Bootstrap IP 直连 DoH `223.5.5.5`/`1.12.12.12`、控制器 API、15 项原生 `net/http` 连通性测试 + `t.co` 短链体检 + 可选单线程带宽速测、HMAC 设备签名与北京时间流量统计、云端配置与 500 字纯文本通知校验、脱敏诊断导出），窗口尺寸计算也改为纯 Go；包内彻底移除 `node`（113 MB）、`business.mjs` 与 `metrics.mjs`。
- **Phase 4（精简离线包与稳定性闭环）**：基于官方固定 commit `cbd11db1e13a75d8e680e0fe7742c95be4cba2be` 可复现构建无 `with_gvisor` 精简版 Mihomo（26.89 MiB，TUN 使用 macOS 原生 `stack: system`，100% 保留 SS/SSR/VMess/VLESS/Reality/Trojan/Hysteria/Hysteria2/TUIC/AnyTLS/Snell/WireGuard），并用 `sharp` 压缩前端图片与图标；整包从 `212 MB` 降至 `40.91 MiB`（纯壳体 `14.02 MiB`）。`youyu-platform` 与 `internal/biz` 补齐 `utun` 穿透物理网卡探测、跨物理网卡热切换（`en0` ↔ `en9`）和 `OnSuspend`/`OnResume` 完整深睡眠闭环。
- **验收边界**：依本机正在运行 Shadowrocket 的约束，本轮未触碰宿主机真实系统代理、Wi-Fi 或实机 TUN；全部打包、签名、篡改拒绝、跨网卡、深睡眠、Ed25519 更新、10 次休眠重建、Go 竞态及 28 项原生回归均在隔离环境下通过。

## 2026 年 12 月 6 日的 Mac 本机版 1.8.21

恢复 1.8.11 的五页布局和功能入口。移除后来新增的地图、实时流量图、节点详情与筛选、测试筛选与分段耗时、桌宠的分类与播放控制及工作区偏好。继续使用现有的小鱼悬停、窗口交接、侧栏与分段选中条动效。

## 2026 年 12 月 6 日的 Mac 本机版 1.8.20

以 1.8.11 为视觉基准，恢复专业模式的页头和状态徽标、独立的代理模式切换条、首页双栏与设置三列。首页的运行数据在左栏，三维地图与诊断共用右栏。节点页继续提供二维地图与质量详情，桌宠保持五列五行。本次改动限于 Mac 界面布局和样式。

## 2026 年 12 月 6 日的 Mac 本机版 1.8.18

修复首页和节点页切到三维时的空白帧。二维和三维共用固定地图区域，三维完成首帧后再淡入。地图和节点列表的位置在切换时保持稳定。三维粒子按原生渲染节奏更新，允许动画时仍限制绘制频率。WebView 在后台时直接完成窗口模式交接，避免等待被系统推迟的动画计时器。

原生验收使用隔离窗口，覆盖小白与专业模式双向切换、规则／全局／直连滑动条，以及两页地图来回切换和中断。测试没有使用本机订阅、系统代理或 TUN。

## 2026 年 12 月 6 日的 Mac 本机版 1.8.17

节点提供器按订阅和上游来源使用独立缓存路径。手动同步会刷新运行中的节点，后台同步和手动动作共用一条变更队列。诊断面板归并重复项目并支持仅看异常。

首页和节点页共用二维地图、可旋转的三维地球和可暂停的路线粒子。地图优先使用真实节点名称可识别的地区。代理模式有固定尺寸滑动选中条，节点策略只保留一个入口。桌宠预览使用纯色舞台，倒睡缩略图去掉越位装饰。

## 2026 年 12 月 6 日的 Mac 本机版 1.8.16

重排专业区五页。首页可选故障转移、负载均衡等现有内核策略，观察最近 1／5 分钟的上传和下载速率，并筛选诊断日志。流量速率复用正常状态快照，只保留最近五分钟内的内存样本。

节点页可收藏、筛可用节点和双向按延迟排序。无节点时展示带明确标记且不连接网络的路线演示。测试页可筛选已测试或异常项，显示实测耗时与策略链。桌宠页支持按动作类别浏览和改变播放速度。设置页可以单独调整玻璃渲染、节点默认排序、流量默认时间窗。

## 2026 年 12 月 6 日的 Mac 本机版 1.8.15

原生模式切换按窗口边缘计算动画，WKWebView 确认尺寸稳定后呈现专业页。模式按钮文字在固定位置交叉淡入淡出，保留小鱼在原生缩放前后的淡出和淡入。

专业工作区去掉重复的页名、说明和侧栏竖条。首页集中显示连接状态和代理模式，加入活动连接数与流量占比。节点页面支持搜索、延迟排序和地区筛选。离线地图使用 [Natural Earth 公共领域底图](https://www.naturalearthdata.com/about/terms-of-use/)，按节点名推断地区。测试页显示连接、TLS、首字节和总耗时。桌宠显示动作名并提供播放控制。设置分为订阅配置、网络路由、日志更新，统一使用 12、14、18 三档字号。

## 2026 年 12 月 6 日的 Mac 本机版 1.8.14

未连接的小鱼默认灰色，悬停泛淡紫色，连接成功后使用完整品牌紫。切换窗口大小时保持 WebView 整页比例固定，专业内容在自己的区域内按屏幕适配。模式按钮和通知保持固定边距与尺寸，玻璃在原生弹簧完成后更新。保留小鱼防抖的淡出和淡入，恢复专业模式的侧栏高亮滑动和页面进场。

## 2026 年 12 月 6 日的 Mac 本机版 1.8.13

小白模式未连接时用灰色小鱼，连接后恢复品牌紫。灰色状态悬停时提高对比度，按下反馈和小鱼按钮的命中范围沿用 1.8.12。专业模式的分段控件用底色反馈按下，切换规则、全局、直连或自动选节点时，启停按钮的文字、亮度和位置保持稳定。启停本身有单独的进行中反馈。

## 2026 年 12 月 6 日的 Mac 本机版 1.8.12

小白模式收紧小鱼按钮的命中范围，悬停提亮，按下轻缩。两种模式切换时沿用原有的小鱼淡出和淡入时序。专业模式加强侧栏和下拉选中态的区分度，侧栏和分段控件的高亮跟随当前选项。设置页统一为 24、14、12 三档字号，鼠标打开下拉后可以接着用键盘选择。

## 2026 年 12 月 5 日的 Mac 本机版 1.8.11

小白模式恢复小鱼按钮的悬停和按下反馈，减少动态效果时用明暗变化提示。专业模式版本号恢复侧栏底部居中。代理模式和节点方式恢复紫底白字的选中指示，设置下拉层保留单层边缘，鼠标打开时从触发按钮方向展开。

## 2026 年 12 月 5 日的 Mac 本机版 1.8.10

小白模式恢复独立的小鱼主按钮、原有连接状态图标和纯色背景。顶栏只保留「专业模式」入口。日常打开「应用程序」里的 YouYu。

## 2026 年 12 月 5 日的 Mac 本机版 1.8.9

顶栏和侧栏共用一层窗框，应用标识对齐专业内容区，侧栏只保留导航和版本入口。两种模式共用控件圆角、焦点和明暗配色，小白模式直接显示连接状态。Liquid Glass UI 用于导航和分段选中态、模式切换、连接按钮和主卡片，以及设置下拉、登记和通知。节点列表、运行数据和诊断日志采用实底；玻璃渲染按需加载，在无 WebGL2、减少透明度或高对比度模式下保留可操作的实底控件。

本轮检查包括真实 WKWebView 的明暗主题、模式切换、下拉焦点和 28 项原生回归。测试使用隔离账户或模拟数据。Mac 本机构建仍使用 `npm run dist:mac`，签名包内附 Liquid Glass UI 的 MIT 许可证。

## 2026 年 12 月 3 日的 Mac 本机交付

Mac 1.8.8 已安装在 `/Applications/YouYu.app`，本机构建副本位于 `mac-builds/YouYu.app`。也可以双击 `mac-builds/YouYu.app` 或仓库根目录的“启动 YouYu Mac.command”。首次打开会要求填写姓名和口令。通过菜单栏退出会释放本应用的代理和内核。应用包已包含 Web 前端、业务运行时、平台助手及 Apple Silicon 版 Mihomo，运行时无需仓库、Vite、Go 或用户机器上的 Node。

从源码构建使用 `npm run dist:mac`。打包程序核对固定内核，检查 Node 动态库依赖，签名后在独立账户目录中启动真实 WKWebView。全部通过再替换 `mac-builds/YouYu.app`。缺少内核缓存时先运行 `npm --prefix experiments/mygo-smoke run core:prepare`，该命令包含仓库的网络预检。日常入口 `npm run mac` 打开本机应用。开发界面样例保留在 `npm run dev:mac`。

| 部分 | 当前实现及验收 |
| --- | --- |
| 桌面架构 | MyGo / Go 管理窗口、菜单栏、桌宠、通知、角色权限及签名更新。WKWebView 复用原 React 界面。私有管道连接随包分发的 Node 业务进程，复用已有生产业务模块。Mihomo 独立运行。 |
| 账户与数据 | 持久化在用户的 Application Support/YouYu。登记、设备请求签名、云端订阅、节点、流量存储、诊断脱敏和连通性走真实业务实现。空账户启动、测试账户登记、签名请求、重开和真实代理转发已在隔离数据下验证。生产账户和服务端结算仍待实网验收。 |
| 系统网络 | 自动选择实际端口，按当前网络服务写入和回读 HTTP、HTTPS、SOCKS，保存归属记录并在恢复时尊重用户后改的字段。网络切换由 SystemConfiguration 通知。系统偏好写入与 TUN 需要 macOS 授权。 |
| TUN | 采用签名的 SMAppService 后台服务和 XPC。提升权限的中继只接受本机端口，使用内嵌的固定内核和固定路由。订阅和节点配置留在普通用户进程。已验证内核配置、物理接口绑定、取消授权、建立失败回退和停止协议。已实测独立 utun、公网路由、真实 Wi-Fi 重连和短时 DarkWake 后的联网。跨物理网卡和完整深睡眠尚未验证。 |
| 界面 | 紧凑与专业模式、原生标题栏、明暗主题、键盘焦点和减少动态效果可用。专业页保留侧栏和原布局，运行数字适配小窗口。登记、专业页导航及辅助窗口拒绝业务访问已从签名包验收。 |
| 更新 | 构建时可设置独立 Mac HTTPS 更新清单和 Ed25519 公钥。临时应用中，错误签名未替换原包，正确签名成功升级并重开。本机交付使用 Apple Development 签名。公共更新源、Developer ID 签名及公证尚未上线。 |
| Windows | 保留 Electron 1.8.4 和现行打包发布链。本轮仅交付 [Windows MyGo 实施计划](windows-mygo-plan.md)。 |

1.8.8 实网验收使用临时账户和测试订阅，实际运行安装包的业务服务、Mihomo、系统代理和签名的 TUN 服务。Apple 的 URLSession 指标确认 HTTPS 通过系统代理并返回 200。TUN 开启后公网目标经 utun30，绕过系统代理的 HTTPS 请求仍返回 200，控制器下行计数随之增长。普通代理和 TUN 模式均经历了 Wi-Fi 断开、重连并重新请求，TUN 测试中保留了监听端口。本机当时有一条可用物理上联，因此这些结果限于同一 Wi-Fi 服务的断开重连。

电源日志记录到 DarkWake 和返回 FullWake；短时唤回后 HTTPS、TUN 路由及运行状态可用。内核完整睡眠时间戳未更新，未将深睡眠列为通过。依用户要求结束电源验收。临时唤醒预约已清除，SleepDisabled 恢复为 1，Wi-Fi 开启，Shadowrocket 原配置重连。所有网络服务的代理偏好、有效代理、网络位置、默认路由及公网目标路由均与验收前一致。本轮新注册的 TUN 后台服务已注销，launchd 中已卸载。

1.8.7 将系统唤醒和界面轮询的健康检查放在同一队列。隔离验收验证了原网络重连保留监听端口、切换网络只重新接管一次、并发发现隧道中断只恢复一次，以及手动停止后唤醒仍保持停止。验收使用真实 Mihomo 和模拟的网络、唤醒及隧道事件。后续实机结果见上方的 1.8.8 记录。

1.8.6 修复业务进程提前退出时的恢复入口。签名应用已分别验证首次读取前的正常退出、已登记后进程被终止，并从两个错误页实际点击重新打开。重开后原账户仍可读取。检查入口为 `node experiments/mygo-smoke/product/check-recovery.mjs`。

本机复验入口为 `npm run test:mac:product`（应用内业务进程与真内核）、`node experiments/mygo-smoke/product/check-update.mjs`（临时签名更新）、`npm run test:mac`（界面细节）及 `npm run test:mac:all`（28 组原生回归）。系统网络写入使用隔离替身验证业务成功和失败路径。管理员可另外运行应用内 `youyu-platform verify-preferences` 验证临时偏好文件的实际提交及恢复，该检查不应用到当前网络。

## 2026 年 10 月的开发记录

下面保留当时的实验命令和验收证据。本机日常启动及交付状态以上面的 12 月记录为准。

### 当时的范围与状态

- 开发分支：`mygo`；2026-10-23 已将 `main` 从 `d09aac8` 快进同步至 `d2304b42d392e03b7ce4d418a50b57694f9446b9`，产品版本为 `1.8.4`。
- 目标为 macOS、Windows，带桌宠的标准公开版；公开包不内置私有订阅。
- 复用现有 React 界面、桌宠素材和业务规则；完整功能契约见 [功能保真清单](mygo-parity.md) 与 [机器可检查清单](mygo-parity.json)。
- 已完成深度复查、同步基线与第一阶段补验，第二阶段已接入独立的原生桌面控制器与桥接。未修改生产业务代码、真实代理、云端服务、旧用户身份或订阅；未打安装包、提交、推送或发布。版本变化来自同步 main，没有额外递增版本。

| 阶段 | 验收 | 状态 |
| --- | --- | --- |
| 1. 环境与原生界面基线 | 依赖、Go/MyGo、原版尺寸和缩放、各页面、重载、辅助页面及失败退出 | 本次 21 组真实 WKWebView 检查通过 |
| 2. 桌面能力与桥接 | 按窗口角色接入 YouYuApi；桌宠拖拽、穿透、置顶、托盘、通知生命周期和退出清理 | Mac 自动验收通过；2026-10-24 用户确认已完成手动交互验证；Windows 待验收 |
| 3. 代理与云端业务 | 设置、订阅、节点、Mihomo、系统代理、登记、配置、流量和诊断 | 已接入独立真实内核服务与本地设置，实际代理监听闭环通过；完整业务适配和系统代理待接入 |
| 4. 完整交付 | TUN、旧数据迁移、更新与双平台安装发布，逐项完成保真清单 | 待实现与双平台验收 |

原 Electron Windows 构建与发布流程保留。各完整业务领域在清单中仍为 `pending`；普通界面预览继续使用 `devApi.ts` 模拟数据，第三阶段真实内核使用独立的开发服务与验收命令，避免混报状态。

## 统一启动与验收

以下命令从仓库根目录运行，原生窗口需要本地桌面会话。

```sh
cd /Users/fishknowsss/Documents/MMSS/YouYu

# 首次安装或重新准备依赖
ELECTRON_SKIP_BINARY_DOWNLOAD=1 npm ci --no-audit --no-fund

# 功能、模块和接口清单检查
npm --prefix experiments/mygo-smoke run audit

# 一个命令拉起 Vite 与 MyGo 开发窗口
npm run mac

# macOS Finder 双击启动
# 双击仓库根目录的“启动 YouYu Mac.command”即可，脚本会自动进入仓库并运行同一入口。
```

启动时读取原版 `src/main/windowSizing.ts`；Mac 进入 `380×420` 小白窗口，同时显示独立桌宠，专业模式恢复按屏幕计算的原版尺寸。普通预览不自动弹出演示通知；需要通知样例时显式使用 `notice=warning`。关闭主窗口会隐藏窗口；可双击桌宠、使用托盘“打开窗口”或 Dock 重新打开。用托盘“退出”、应用退出菜单或终端 `Ctrl+C` 结束运行。每次重新使用时运行上述命令，不依赖聊天中遗留的临时进程。

增量原生检查运行 `npm run test:mac`；完整实验检查运行 `npm run test:mac:all`。两条命令都会自行启动并清理 Vite 与原生检查进程。

如果仅预览网页，仍可运行 `npm run dev:ui -- --strictPort`，浏览器地址为：

| 预览 | 地址 |
| --- | --- |
| 小白模式 | `http://127.0.0.1:5173/?demo=readme` |
| 专业模式 | `http://127.0.0.1:5173/?demo=readme&mode=advanced` |
| 桌宠状态 | `http://127.0.0.1:5173/?demo=readme&mode=advanced&page=petPreview` |
| 独立桌宠页面 | `http://127.0.0.1:5173/?view=pet` |

端口 `5173` 已被占用时，先正常结束自己的预览进程。检查器使用 `--strictPort`，不静默换端口，也不复用来源未知的服务。

自动验收由以下命令依次检查清单、实验 TypeScript 类型、Go 行为测试，再自行启动并清理 Vite 和原生检查进程；应在结束开发预览后运行：

```sh
npm --prefix experiments/mygo-smoke run check
```

检查器直接运行 Go 验证进程，原生失败会传递为非零退出码，不经过 `mygo dev` 的失败后继续监听行为。每页的等待和执行上限仍为 15 秒，整个检查进程另有总时限。启动、加载、断言或截图失败均会退出并留下错误，未添加失败重试。

输出位于 `experiments/mygo-smoke/.cache/`：`result.json` 是当前结果，`small-easy.png`、`home.png`、`nodes.png`、`test.png`、`settings.png`、`petPreview.png`、`pet.png`、`notice.png`、`registration.png` 是原生页面截图；第二阶段另有 `native-pet.png`、`native-notice.png`。失败时另存 `failure.png`。缓存、编译产物与 `.mygo/` 绑定均被 Git 忽略。

## 本次验证记录

验证日期：2026-10-23，Apple Silicon Mac，基线 `d2304b4` / `1.8.4`。

| 检查 | 实际结果 |
| --- | --- |
| 源码与 API 清单 | 25 个领域、全部 67 个主进程 TS 文件、31 个主窗口 API 成员；通知 3 项、桌宠 6 项分别核对 |
| 基线变化监测 | 原 src、build、项目规范、打包规范、包信息或 Worker 源码变化时要求重新复查；新模块/API 不会静默漏出清单 |
| 原行为回归 | 14 个测试文件、132 项通过，使用 Vitest 默认文件并行；覆盖窗口权限、尺寸、参数、生命周期、取消、身份、流量、远端配置、Codex 恢复及模拟接口/图集 |
| 原生窗口尺寸 | `480×320`、`720×480`、`900×600`、`960×640`、`1200×800`、受限工作区 `750×500`，分别检查首次加载与重载 |
| 缩放和布局 | 使用原 Windows 尺寸函数；检查 CSS 视口、连接按钮居中与页面裁切；真实主屏的窗口位置单独检查 |
| 原生页面与操作 | 登记页、专业首页、节点、测试、设置、桌宠状态；真实按钮切换五个页面，返回小白并用既有键盘序列重新进入专业模式 |
| 模拟业务交互 | 节点切换更新快照；15 项模拟连通性结果；不发起真实代理操作 |
| 桌宠预览 | 24 个状态逐一选择，确认选中和详情同步；两个图集解码成功 |
| 独立原生页面 | 桌宠 `184×194`、通知 `336×188`；动画推进、通知可见；主窗口以 0.8 缩放重载后辅助页面仍为 1.0 |
| JavaScript 错误 | 启动和交互检查均保留错误及未处理 Promise 捕获；正常运行无捕获错误 |
| 失败能力 | 注入缩放丢失后，捕获 `Clipped CSS viewport: 480x320`，命令退出码为 1；恢复正常配置后 21 组通过 |
| Go 与仓库检查 | `go vet ./...`、`go mod verify`、类型检查、lint、仓库规范与格式检查通过 |
| 原版 Windows CI | 精确基线的 Validate 与 Build Windows 均为 success，链接见保真清单 |

验收脚本使用有效的异步表达式调用 MyGo `Eval`。直接传多语句代码时，框架先尝试表达式编译再回退为函数体，WKWebView 会暴露前一次语法错误；本次修正了检查器的调用方式，没有忽略该错误或修改框架。

第一阶段的 21 组检查保留原模拟桥接；第二阶段新增 7 组检查使用真实 Go 桥接。Windows 上的 MyGo 实机结果尚待相应环境验证。

## 第二阶段实现与验收

布局与组件树沿用原版：主窗口 `App → AppShell → 页面`，桌宠 `PetApp → PetSprite`，通知 `DesktopNoticeApp → UserNoticeBanner`。独立 Vite 插件只在实验入口安装桥接，生产 `src/` 不变。

| 实现 | 职责 |
| --- | --- |
| `bridge.ts`、`vite.config.ts` | 根据 Go 返回的真实角色安装 `window.youyu`；主窗口继续复用 `createDevYouYuApi`，桌宠仅六项、通知仅三项接口；通知确认同步到主窗口的模拟状态。 |
| `desktop.go` | 按 `CallerWindow` / `CallerPage` 鉴权；顺序处理原生操作；透明置顶窗口、拖拽、命中区、托盘、关闭隐藏、通知到期和退出清理。仅允许自身开发来源，拒绝新开页面。 |
| `geometry.go` | 沿用 44 DIP 吸边、18 DIP 贴边姿势和通知位置规则；通知计算与原 TypeScript 函数逐例对照。 |
| `desktop_check.go`、`desktop-check.js` | 在真实 WKWebView 窗口中验证角色权限、原生事件和窗口/通知生命周期。 |
| `interaction.go` | 仅在独立鼠标验收命令下显示底层点击计数窗口，不进入普通预览或产品页面。 |

第二阶段的 7 组原生检查分别覆盖：三个真实角色的权限与接口、未登记窗口拒绝访问、窗口生命周期、通知生命周期、退出清理。包括直接越权调用拒绝、篡改 URL 后角色不变、桌宠事件跨窗送达、关闭主窗口后从桌宠恢复、命中矩形已上报、辅助窗口置顶与独立缩放、旧通知 revision 不误消除新通知、通知已读同步、到期隐藏、退出后 worker 停止并拒绝新任务。总计 28 组。Go 行为测试另覆盖权限、取消、停止、负坐标屏幕与吸边，以及 27 组与 Windows 通知函数的对照。

2026-10-24 用户确认已完成手动交互验证，本阶段按此推进，无需因旧自动化限制重复操作。此前桌面自动化已观察到双击桌宠恢复主窗口、透明区点击到达底层按钮；其拖动事件坐标与系统光标采样不一致的历史诊断保存在 `.cache/interaction-event-mismatch.json`，保留作工具排障证据。

需要排查新出现的鼠标问题时，可按需使用独立入口；它不再是当前推进的前置门禁：

```sh
npm --prefix experiments/mygo-smoke run interact
```

1. 用真实鼠标点击底层按钮左上角色块：桌宠透明区应穿透，底层计数增加。
2. 移到桌宠中央稍停再点击：桌宠应挥手，底层计数不增加。
3. 拖离边缘后松开，再拖到屏幕边缘：核对窗口随鼠标、松开动作与贴边姿势；双击应恢复主窗口。
4. 通过桌宠右键菜单或托盘隐藏、显示、右下贴边与退出；退出后窗口和托盘均应消失。

验收入口只记录 `.cache/interaction.json` 中的测试计数、命中矩形和坐标，不保存桌宠位置；普通预览的位置仅保存在本实验 `.cache/pet-position.json`，不读取或写入原版用户数据。

仍待完成：Windows 实机验收、多屏热插拔与全屏抑制、主进程的长周期贴边睡眠/掉落行为、真实代理状态驱动桌宠、持久通知已读及云端上报。React 中已有的点击、提起、方向动作、松手恢复和环境动画继续复用；主进程未迁移的行为仍按保真清单追踪。

## 第三阶段首批接入：真实 Mihomo 与本地设置

2026-10-24 已接入 `kernel/`、`core.go` 与 `core-config.ts`：Go 管理独立子进程与本地控制接口，配置通过 stdin 交给已有 Windows `buildMihomoConfig` 生成。此次先支持自包含的本地 YAML（内联节点，无远端 provider），持久设置包括本地文件路径与运行模式；控制密钥不暴露给页面，配置和开发设置只写实验缓存。Windows 使用仓库固定的 x64 二进制，macOS arm64 使用同版 `1.19.28` 官方资源。

```sh
# 仅首次准备 Mac arm64 内核；内部先执行项目网络预检，再核对官方资源大小和 SHA256
npm --prefix experiments/mygo-smoke run core:prepare

# 独立真实内核验收，不打开 GUI、不修改系统代理、不接触真实订阅或云端
npm --prefix experiments/mygo-smoke run core:check

# 可选：在原生开发窗口中启用独立 Core.Invoke 开发服务
npm --prefix experiments/mygo-smoke run dev:core
```

Mac 压缩资源为 `15963072` 字节，官方 Release API 摘要 `40cdae2fab4b18df15f40eaa9dc3af70ab3d8be7f77164ae1e5f1af3a2a4fb44`；解压二进制为 `43418754` 字节，SHA256 `55b7286331cb30a54b2564013b02b84a0c280e8b690bd1e5da4b9d4f4ca007ac`。版本、来源、许可证及源码地址记录在 `mihomo-darwin-arm64.json`，产物留在被忽略的 `.cache/runtime/`；正式分发时继续执行原有许可证、源码归档和打包规范。

独立验收实际通过：保存并重新读取本地设置 → 启动真实内核 → 拒绝无认证控制请求 → 切换到 `Loopback B` → 切换运行模式 → 用显式本地代理访问本轮自己启动的 HTTP 服务 → 停止并确认两个监听端口关闭 → 已关闭的 runtime 拒绝再次启动。结果为 `.cache/core-result.json`。新增的三个 Go 测试覆盖设置写入拒绝、启动取消与二进制完整性，竞态检查通过。

`Core.Invoke` 仅允许真实主窗口访问，支持 `snapshot`、`saveSettings`、`start`、`stop`、`selectNode`、`setMode`；普通页面按钮尚未切换到该服务。可在 `dev:core` 的主窗口开发控制台使用下面的接口进行有意的本地调试：

```js
await mygo.call('Core.Invoke', 'saveSettings', {
  settings: { subscriptionPath: '/absolute/path/to/local.yaml', mode: 'rule' }
});
await mygo.call('Core.Invoke', 'start', {});
await mygo.call('Core.Invoke', 'snapshot', {});
await mygo.call('Core.Invoke', 'stop', {});
```

退出会先关闭本实验拥有的 Mihomo 子进程，再清理窗口和托盘。退出清理保留错误并阻止直接关闭；未接入系统代理、TUN、远端订阅刷新、云端身份、流量或生产用户数据。完整 `YouYuApi` 业务适配是下一步，届时再让首页连接按钮读取真实运行状态。

## 顶部拖拽与 Mac 视觉边界

2026-10-24 已恢复顶部拖拽：实验 Vite 的 PostCSS 插件把原 `-webkit-app-region` 对应映射到 MyGo 的 `--app-region`，保留全部 `no-drag` 边界，覆盖经 `@import` 合并的样式。此次不改变窗口组件树、配色、尺寸、Mac 标题栏或系统菜单。定向原生检查确认顶部为 `drag`、正文与按钮为 `no-drag`，同时确认辅助窗口访问新内核服务被拒绝，记录为 `.cache/focused-result.json`。

用户随后确认并授权实施组合方案：专业模式延续 Win 版左右布局；Mac 顶部与侧栏同色，保留原生红黄绿；小白模式缩小窗口，进出专业模式自然展开与收拢。已通过实验层的 `mac-shell.tsx`、`mac-shell.css` 和 `window_motion.go` 落地，原 Windows `src/` 保持不变。

Mac 小白模式默认 `380×420`，顶部提供“专业模式”；专业模式在同一位置提供“小白模式”，首页旧的重复返回按钮在 Mac 隐藏。正文保留原页面组织、紫色主色和品牌素材，材质采用接近实色的浅紫灰表面、细边光和轻阴影。系统菜单保留原生结构，编辑和窗口命令改为中文。

按最新反馈，顶栏不显示“有鱼”，侧栏保留品牌图形及原来的 YouYu／有鱼名称；模式入口暂留右上角。Mac 主窗口改用 `TitleBarHiddenInset` 的系统 `NSToolbar`，并通过 `native_chrome_darwin.go` 在 MyGo 主线程设置 `NSWindowToolbarStyleUnified`。红黄绿继续由 AppKit 原生绘制，保留系统按钮的尺寸、形状和间距，只通过 `TrafficLightPosition` 将整组留白调为左侧 24pt、上侧 19pt。网页顶栏读取对应的 `--mygo-titlebar-height` 和左侧安全区，随页面缩放同步，让红黄绿和右侧模式按钮处于同一条垂直中心线；全屏隐藏原生按钮时保留至少 52px 的操作区。切换原生工具栏样式后恢复原内容尺寸，避免 AppKit 的 frame/content 换算改变专业窗口大小。其他探针窗口、Windows 界面和业务逻辑沿用原实现。

小白模式保持 `380×420` 的当前 SmokeDev 紧凑窗口尺寸；主图标固定为 `146px`，不再通过 transform 或页面 zoom 缩放，按实际顶栏高度上移，使组件相对于整个窗口居中，点击区域不变。Mac 小白图标使用原始透明 PNG，不继承 Win 端的滤镜、drop-shadow 或 hover transform；图标容器允许透明边缘自然绘制，避免默认状态光晕、直边裁切和 hover 后才恢复正常。状态反馈保持原生尺寸，仅在最终布局交接时淡出或淡入。通知位置和窗口尺寸不变。菜单栏使用重新绘制的单色鱿鱼轮廓与双眼：`assets/menubar-template.svg` 是可编辑源文件，`node experiments/mygo-smoke/render-menubar.mjs` 生成白色透明底 SVG 和 36／54px 模板 PNG。MyGo 嵌入 36px PNG、以 18pt 显示，`IconIsTemplate: true` 让 macOS 根据菜单栏背景自动着色。

材质继续参考 [Solid Glass](https://github.com/deeplethe/solid-glass) 的边缘高光、接触阴影与厚度层次，并按 [Apple 材质指南](https://developer.apple.com/design/human-interface-guidelines/materials) 将半透明与静态背景模糊集中用于顶栏、模式按钮和下拉浮层，数据面板保持接近实色。原配色、布局和控件轮廓不变，WebView 内采用 CSS 材质实现。导航和分段选择共用可中途反向的滑动底板，按钮提供即时按压及释放回弹，页面与浮层使用短过渡；不添加持续光效或新的动画库。

`mac-dark.css` 根据真实 `prefers-color-scheme: dark` 自动跟随 macOS；主窗口与独立通知均覆盖深色语义色、硬编码白色表面、状态与滚动条，原紫色保留用于主要操作。系统“减少动态效果”停用新增运动，“减少透明度”或增强对比度时材质改为实色。定向检查通过应用自身的 `Theme.SetSource` 验证真实 WebKit 浅／深模式、标题对比度、选择控件和深色下拉浮层，结束后恢复原外观来源，不修改系统设置。截图为 `.cache/mac-light-home.png`、`.cache/mac-dark-home.png`、`.cache/mac-dark-settings.png`。

模式变化由真实原生窗口尺寸承载，不缩放页面截图。临界阻尼弹簧在每次改变目标时继承当前速度，窗口中心保持稳定，临近屏幕边缘时约束到工作区；收拢时先切换小白布局并立即隐藏图标，原生窗口到达 `380×420` 后再用更长的渐入帧显示；展开时单击模式按钮即开始渐隐，保持小白布局直到窗口接近专业尺寸，再提交专业布局和缩放，避免页面被挤压或在缩放结束时跳变。小白图标不参与任何窗口缩放、页面 zoom 或 transform，使用固定尺寸。两种布局在原生窗口运动期间保持可见，只做最低约 98.5% 的透明度交接，不再对整块内容做 `scale()`，避免深色模式露出底色和边缘抽搐。原生窗口与 WebView 底色使用 `light-dark(#f5f0fb, #1e1a25)`，跟随系统外观，避免重绘时出现浅色闪层。窗口运动期间暂停页面内部的 hover、状态和循环动画，并跳过没有实际尺寸变化的原生 frame 提交，减少重复重排。顶部按钮在过渡中仍可操作并反向切换。“减少动态效果”开启时直接调整窗口尺寸。专业模式会记住本次运行中用户调整后的窗口大小；重新启动仍读取既有屏幕尺寸策略。

本次仅做定向检查：真实 Mac 页面中切换两种模式、采样两次过渡期间的最低可见度、确认尺寸和中心、检查途中反向切换、检查无动画路径及主窗口权限；另有弹簧连续性/几何测试。`.cache/mac-easy.png`、`.cache/mac-advanced.png` 为两种模式截图，`.cache/focused-result.json` 为当前验收结果。原生窗口按钮已操作确认，未重复此前桌宠手动验证或 28 组旧页面回归。

后续验证按增量选择：`check:focused` 只查本次原生窗口改动，`core:check` 只查真实内核；已有 28 组界面检查和用户手动验证不例行重跑。遇到相关新改动或失败时才追加相应检查。

## 工具版本与安装位置

| 工具 | 已核实版本 |
| --- | --- |
| Node.js / npm | `v24.14.1` / `11.11.0` |
| Bun | `1.3.12` |
| Go | `go1.27.3 darwin/arm64` |
| MyGo | `v0.6.3`，由示例 go.mod / go.sum 固定库和 CLI |

Go 安装自 [官方发布列表](https://go.dev/dl/) 的 `go1.27.3.darwin-arm64.tar.gz`，核对大小 `68196737` 及 SHA256：

```text
dd3908cf20959d798c1e06ebe5b72213f0505ce01373b40ce3110975a6cd99c2
```

本机路径为 `~/.local/share/youyu-dev/go1.27.3/go/`；`~/.local/bin/go`、`gofmt` 链接到该目录，未改 shell 配置或系统级 Go。MyGo CLI 安装在 `~/.local/bin/mygo`，示例优先使用固定版本的 `go tool mygo`。

```sh
GOBIN="$HOME/.local/bin" go install github.com/egoist/mygo/cmd/mygo@v0.6.3
go version
go -C experiments/mygo-smoke tool mygo doctor
```

`mygo doctor` 的 Go、Bun 和 WKWebView 检查已通过。NSIS、Windows 签名工具及用于向其他 Mac 分发的 Developer ID 未配置，留在正式交付阶段。

本轮依赖安装跳过 Electron 二进制下载，因此不运行 `npm run test:window` 的 Mac Electron 进程；该检查的 Windows 结果来自精确基线的 Actions。未来准备 Electron/Mihomo 运行时或发布资产时，先按项目要求执行网络预检。

参考：[MyGo 起步](https://mygo.egoist.dev/docs/getting-started)、[前端](https://mygo.egoist.dev/docs/frontend)、[CLI](https://mygo.egoist.dev/docs/cli)。
