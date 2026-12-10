# YouYu Mac 纯原生 MyGo 极轻量化与稳定性优化方案

> 创建日期：2026-12-09  
> 适用范围：Apple Silicon Mac 本机版（基于 `MyGo` + `Mihomo`，不影响现有 Windows Electron `src/` 生产代码与发布链）  
> 相关基线文档：[mygo-migration.md](mygo-migration.md) · [mygo-parity.md](mygo-parity.md) · [SECURITY.md](../SECURITY.md) · [AGENTS.md](../AGENTS.md)

---

## 1. 现状实测基线（2026-12-09）

对当前已安装的 `/Applications/YouYu.app`（Mac 1.8.21）进行磁盘体积实测，总占用 **`212 MB`**，组成如下：

| 路径 | 实测大小 | 占比 | 说明 |
| :--- | ---: | ---: | :--- |
| `Contents/Resources/node` | **113 MB** | 53.3% | 随包打包的 Node.js 运行时，仅用于运行 636 KB 的 `business.mjs` |
| `Contents/Resources/mihomo` | **41 MB** | 19.3% | 第 1 份完整 `mihomo-darwin-arm64`（v1.19.28） |
| `Contents/Library/LaunchServices/studio.youyu.mac.tunnel` | **41 MB** | 19.3% | 第 2 份 41 MB 二进制（SMAppService 提权 TUN 服务重复包含内核/运行时） |
| `Contents/MacOS/YouYu` | **11 MB** | 5.2% | 纯原生 MyGo（Go + AppKit/WKWebView）主程序 |
| `Contents/Resources/web` | **2.7 MB** | 1.3% | React / Liquid Glass 前端静态资源 |
| `Contents/Resources/AppIcon.icns` | **920 KB** | 0.4% | 应用图标 |
| `Contents/Resources/business.mjs` | **636 KB** | 0.3% | 打包后的全部业务核心逻辑 |
| `Contents/Resources/youyu-platform` | **160 KB** | 0.1% | macOS 平台网络辅助工具 |
| 其余许可证与签名文件 | **~1.5 MB** | 0.7% | LICENSE / `_CodeSignature` / plist |

### 核心瓶颈诊断

1. **包体冗余达 92%**：纯原生 MyGo 壳体 + Web 前端 + 图标 + 平台助手合计仅 **`14.8 MB`**；高达 **`195 MB`** 全被 `node` 运行时（113 MB）和双份重复的 41 MB 内核/TUN 服务（82 MB）吃掉。
2. **多进程内存叠加**：当前运行时同时常驻 `YouYu (Go)` + `node (business.mjs)` + `mihomo` + `WKWebView (React + WebGL2 Liquid Glass)` 四套运行时，后台挂机常驻内存约 `200 ~ 300 MB`，显著高于单扩展原生客户端（如 Shadowrocket 约 `~80 MB`）。
3. **稳定性最后两块短板**（据 `docs/mygo-migration.md` 验收记录）：
   - 跨物理网卡热切换（Wi-Fi ↔ USB/雷电有线网卡）尚未完成全量实机闭环；
   - 完整合盖深睡眠（Full Sleep → Wake）的 TUN/路由自愈尚未完成实机闭环。
4. **节点测速与 DNS 实战体验可进一步领先**：
   - 传统延迟测试（仅测空包 HTTP 204/CONNECT）无法识别“延迟低但带宽限速至几十 KB/s”或“服务端拦截 `t.co` / DoH”的劣质节点；
   - 域名版 DoH 在网络唤醒/冷启动时存在 Bootstrap 解析回退卡顿风险，IP 直连 DoH 更稳更快。

---

## 2. 量化优化目标

| 指标 | 当前现状 | 优化目标 | 降幅 / 收益 |
| :--- | :--- | :--- | :--- |
| **纯壳体体积（不含内核）** | ~130 MB（含 Node） | **`11 ~ 15 MB`** | **-90%**（轻松低于 30 MB） |
| **离线完整 `.app` 体积（含单份内核）** | **212 MB** | **`28 ~ 35 MB`**（精简内核）或 **`~55 MB`**（官方原版单内核） | **-74% ~ -85%** |
| **后台挂机常驻内存（RSS）** | ~200 ~ 300 MB | **`40 ~ 65 MB`** | **-75%**（低于 Shadowrocket） |
| **主窗口冷/热唤起耗时** | 即时（常驻 WebView） | **`≤ 200 ms`**（按需重建 WKWebView） | 兼顾零后台渲染开销与秒开手感 |
| **安全边界** | SMAppService/XPC 隔离 + SHA256 + 4 DoH | **100% 保持且简化攻击面**（消除 Node 进程与管道 IPC） | 更小攻击面，同等或更高安全性 |
| **实机稳定性** | 同 Wi-Fi 重连 / DarkWake 通过 | **补齐跨物理网卡热切换 + 完整深睡眠恢复** | 达到长期主力代理标准 |

---

## 3. 分阶段架构改造路线图

建议严格按 **Phase 1 → Phase 2 → Phase 3 → Phase 4** 增量推进。每个 Phase 独立可编译、可回归、可实测对比体积与内存，不一次性推倒重来，不触碰 Windows Electron `src/` 生产代码。

---

### Phase 1：消除双份 41 MB 重复内核（立砍 ~38 ~ 41 MB，低风险、见效最快）

**目标**：彻底解决 `Resources/mihomo`（41 MB）与 `Library/LaunchServices/studio.youyu.mac.tunnel`（41 MB）重复占用 82 MB 的问题。

- **改造方案**：
  1. 将 `studio.youyu.mac.tunnel` 瘦身为纯提权协调/启动器（Go 编译 `-ldflags="-s -w" -trimpath` 或原生 Swift，体积 **`< 3 MB`**）。
  2. 保留现有核心安全模型不变：
     - 提权服务仅接受本机授权 XPC 调用，不读取用户订阅或凭据；
     - 启动 TUN 前，强制校验主包 `Contents/Resources/mihomo` 的 **路径归属（App Bundle 内部不可写目录）+ Apple 代码签名 / 固定编译期 SHA256**；
     - 校验通过后由提权服务以受控参数和固定路由策略拉起这唯一一份 `mihomo`，退出时原子清理路由与进程。
- **验收标准**：
  - `/Applications/YouYu.app` 体积从 `212 MB` 降至 **`~170 MB`**；
  - `studio.youyu.mac.tunnel` 体积 `< 4 MB`；
  - 篡改测试中（校验不匹配的内核路径或哈希）提权服务拒绝启动；
  - 真实 TUN 模式（`utun` 建立、路由接管、Wi-Fi 断开重连、停止恢复原路由）验收通过。

---

### Phase 2：内存砍半 + 静态资源瘦身（后台常驻内存直降 80 ~ 150 MB）

**目标**：在不影响交互流畅度的前提下，大幅压低挂机态内存与 CPU 唤醒频率。

- **改造方案**：
  1. **主窗口隐藏后按需释放 WKWebView（菜单栏驻留模式）**：
     - 关闭主窗口或隐藏超过宽限期（如 15 ~ 30 秒，可避免刚关立刻又点开的抖动）后，销毁主窗口 `WKWebView` 及其 WebGL2 / Liquid Glass 渲染进程，仅保留原生 Go 菜单栏常驻进程与运行状态缓存；
     - 再次点击菜单栏图标 / 快捷键 / 双击桌宠时，重建 `WKWebView` 并从 Go 内存快照即时回填状态（目标唤起 `≤ 200 ms`）；
     - 无桌宠配置或关闭桌宠时，确保不初始化任何辅助 WebView。
  2. **Go 运行时内存软上限**：
     - 对主进程和 `mihomo` 子进程注入环境变量：`GOMEMLIMIT=48MiB`、`GOGC=50`（按实测高并发吞吐压测微调，确保不引起吞吐回退或 GC 抖动）。
  3. **Web 静态资源与主二进制瘦身**：
     - 对 `YouYu` Go 主二进制统一启用 `-ldflags="-s -w" -trimpath`；
     - 核查 `Contents/Resources/web`（2.7 MB）中的大体积图集/字体/依赖包，按需转高压缩 WebP 并移除未引用资源。
- **验收标准**：
  - 窗口隐藏 30 秒后，通过 `ps` / `footprint` 实测所有相关进程（不含 Node 前的基线）WebKit 渲染进程内存归零；
  - 连续开关主窗口 10 次无内存泄漏、无白屏闪层、保持明暗主题与窗口尺寸记忆；
  - 既有 28 组原生回归与 `npm run test:mac` 全部通过。

---

### Phase 3：纯原生 MyGo 化 —— 彻底移除 113 MB `node` 运行时（核心里程碑）

**目标**：用 Go 原生实现当前 `business.mjs`（636 KB）的全部业务逻辑，彻底删除 `Contents/Resources/node`（113 MB）、`business.mjs` 及 Go↔Node 私有管道进程管理，使 **纯壳体体积直降到 `11 ~ 15 MB`**、**常驻内存再降 `80 ~ 120 MB`**。

> **架构原则**：Windows Electron 仍保留既有 `src/main/*` 不动；Mac 纯原生 Go 业务包放在独立清晰目录（如 `experiments/mygo-smoke/internal/biz/` 或提升为 `native/mac-core/`），严格对齐 `docs/mygo-parity.json` 契约，不破坏 Windows 构建与测试。

#### 分 4 个子步骤增量迁移（每步均以契约测试验收）

- **Phase 3A：配置存储、订阅拉取与 Mihomo 配置编译**
  - 用 Go 原生实现：设置持久化（`Application Support/YouYu`）、HTTPS-only 订阅拉取、响应体大小上限校验（Proxy Provider ≤ 8 MiB / Rule Provider ≤ 32 MiB）、YAML 解析与安全范围规范化、`buildMihomoConfig` 生成（输出与现有 JS 版逐字段比对）。
  - **顺手升级 DNS 策略**：优先使用**零 Bootstrap 依赖的 IP 直连 DoH**（`https://223.5.5.5/dns-query`、`https://1.12.12.12/dns-query` + 国内 IP 兜底），避免域名版 DoH 在唤醒/冷启动时发生超时回退。
- **Phase 3B：节点调度、真实吞吐体检与 15 项连通性测试**
  - 用 Go 原生 `net/http` + 有界并发（`errgroup` / semaphore）实现现有 15 项连通性测试（Steam、ChatGPT、Claude、Gemini、Flow、PixVerse、Microsoft、Discord、Google、Cloudflare、Turnstile、reCAPTCHA、hCaptcha）+ 出口 IP/归属/策略链回传；
  - **新增两项实战增强**：
    1. 将 `t.co` 短链跳转纳入连通性体检（可一眼发现星链/特殊节点屏蔽短链的问题）；
    2. 为节点管理增加**可选的真实单线程带宽速测**（限时 3~5 秒下载探测），根治“空包延迟低但实际下载只有 30~60 KB/s”的误导问题。
- **Phase 3C：设备认证、流量统计、云端配置同步与定向通知**
  - 用 Go 原生 `crypto/ed25519` + 持久化本地日志实现设备签名、流量增量采样、北京时间自然日基线、崩溃未结清流量恢复、幂等上报 ID、3 分钟节流拉取远端配置及纯文本通知校验（严格维持最长 500 字符纯文本、禁止任何远程命令执行的安全边界）。
- **Phase 3D：系统网络接管、安全修复链、脱敏诊断与更新器**
  - 复用并收拢现有 Go + `youyu-platform` 的系统代理读写/回读校验、安全网络修复链（清理残留代理、DNS 缓存、`cache.db`，绝不重置底层网卡配置）、字段白名单脱敏日志导出（≤ 200 条）与 Ed25519 签名校验更新器。
- **Phase 3 收尾清理**：
  - 切流 `YouYuApi` 全部直连 Go 原生业务层，从 `dist:mac` 打包脚本中移除 `node`（113 MB）、`Node-LICENSE.txt`、`business.mjs` 与 `business_process_*.go`；
  - 完整复跑 `npm run test:mac:product`、`npm run test:mac:all` 及真实订阅隔离实网验收。

- **Phase 3 验收标准**：
  - `/Applications/YouYu.app`（含官方完整单份 Mihomo）从 `170 MB` 降至 **`~55 MB`**（其中纯壳体+前端仅 **`~14 MB`**）；
  - 后台常驻 RSS（含 Mihomo + Go 主进程，主窗口隐藏）稳定在 **`40 ~ 65 MB`**；
  - 进程树中不再存在任何 `node` 进程。

---

### Phase 4：冲刺 `≤ 30 MB` 完整包体 + 补齐 Mac 生产稳定性闭环

#### 4.1 两种 `≤ 30 MB` 交付方案（按分发定位二选一）

| 方案 | 最终 `.app` 体积 | 优点 | 取舍 |
| :--- | :--- | :--- | :--- |
| **路线 A：纯壳体包 + 首次按需安全拉取内核** | **`12 ~ 15 MB`** | 安装包极小、更新壳体秒下秒装；内核与壳体解耦升级 | 首次无网环境无法离线开箱；需沿用 SHA256 清单 + 安全 DoH/镜像拉取 |
| **路线 B：单包内嵌精简编译版 Mihomo** | **`28 ~ 35 MB`** | **100% 离线开箱即用**；依然控制在 ~30 MB 档位（较 212 MB 狂瘦 85%） | 需维护可复现的固定 tag commit 裁剪编译脚本（去符号 `-ldflags="-s -w" -trimpath` + 裁剪冷门协议），并按 GPL-3.0 保留对应源码与校验清单 |

> 注：如果未来进一步追求极客级单二进制，也可评估将 `mihomo` 作为 Go 模块直接内嵌进 `YouYu` 主进程（省去一份 Go runtime，约再省 `4 ~ 6 MB`），但需权衡两点：① `mihomo` 为 GPL-3.0 许可证，静态链接进入主程序会触发 GPL 传染条款（独立子进程调用则是明确的进程边界，且内核崩溃不会连带主 UI 崩溃）；因此**更推荐保持独立精简 `mihomo` 子进程架构**，兼顾开源许可清晰、故障隔离与安全边界。

#### 4.2 补齐 Mac 主力代理最后两项稳定性验收

1. **跨物理网卡热切换闭环**：
   - 监听 `SystemConfiguration` 主接口变更事件（如 Wi-Fi `en0` ↔ USB 千兆网卡 `en9` 拔插）；
   - 确保同一队列串行处理：更新 `mihomo` `interface-name` 绑定或重建 `utun` 路由、刷新新活跃网络服务的系统代理、撤销旧网卡上由 YouYu 写入的代理字段，保证 0 僵尸路由、0 断网残留。
2. **完整合盖深睡眠（Full Sleep → Wake）闭环**：
   - 监听 `NSWorkspaceWillSleepNotification` / `NSWorkspaceDidWakeNotification`（区分 DarkWake 与 FullWake）；
   - 唤醒后执行幂等健康探测：若 `utun` 或本地监听端口异常则单次原子自愈（保留手动停止意图，绝不擅自重启用户主动关闭的代理）；
   - 形成可复查的实机唤醒验收日志并更新至 `docs/mygo-migration.md`。

---

## 4. 安全与工程红线（全程不可违背）

1. **隔离 Windows 生产链**：所有改动仅限 Mac MyGo 架构与构建脚本，不破坏 Windows Electron `src/`、`npm test`、`npm run validate:repo` 及三通道打包规范。
2. **零敏感信息入库**：`resources/default-subscription.txt` 保持为空；所有真实订阅、口令、设备密钥、用户数据均不进入代码、测试夹具、截图或日志。
3. **不削弱现有安全边界**：提权 TUN 服务必须维持“仅本机 XPC + 固定签名/SHA256 内核核验 + 订阅留普通进程”；不暴露控制密钥给 WebView；保留 4 DoH 防污染与严格 TLS 校验；退出/修复必须清理系统代理。
4. **量化回归门禁**：每个 Phase 结束后必须记录以下 4 项实测数字对照表：
   - `.app` 总体积与各子组件 `du -sh`；
   - 后台挂机 60s（主窗口隐藏）与前台打开时的各进程 RSS（`ps` / `footprint`）；
   - `go vet ./...`、`go test -race ./...`、`npm run test:mac:product`、`npm run test:mac:all` 结果；
   - 实网代理转发、系统代理回读恢复、TUN 启停及断网重连验证结果。
