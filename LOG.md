# YouYu 开发与交接

> 仅保留最近版本记录（2.3.0 及以后）。2.0.0–2.0.5 已归档至 [docs/archive/LOG-2.0.md](docs/archive/LOG-2.0.md)，2.1.0–2.1.6 已归档至 [docs/archive/LOG-2.1.md](docs/archive/LOG-2.1.md)，2.2.0–2.2.3 已归档至 [docs/archive/LOG-2.2.md](docs/archive/LOG-2.2.md)。

# 2026-12-24，全流程无损提速（阶段一）

- **本地预检、增量构建缓存与并发截图**：新增并行预检脚本 [verify-local.mjs](scripts/verify-local.mjs)（`npm run check:fast` / `npm run check:local`），热态 11 项全并发门禁实测 9.03s；`runtime.mjs` 与 `package.mjs` 在非正式发版构建下按输入 SHA256 缓存 `web/`、`youyu-platform`、`AppIcon.icns` 与 `studio.youyu.mac.tunnel`（二次增量 `npm run build` 实测 1.35s，`test:window:ci` 19.69s）；`desktop.mjs` 的 `test:go` 动态发现 `youyucheck` 包不再重跑全量 `internal/*`；`capture-site-screenshots.mjs` 改 6 页 CDP 并发 + 异步多核 `cwebp`（14+1 张全量截图 8.86s）。
- **Go 活核测试并行化与打包测试去重**：在 `MihomoProcess` 上增加实例级 `customDelayTargets` 消除全局切片写入竞态，为 `internal/biz` 30 个隔离活核与慢用例补上 `t.Parallel()`；`internal/pet` 测试复用单次只读 WebP 解码并并行执行（Mac CI `-race` 从 24.7s 降至 13.0s，本机 6.39s）；`internal/bundle` 新增 `PackLevel` 供测试路径用 `gzip.BestSpeed` 保持正式包 `BestCompression` 不变（`test:payload` Mac CI 从 16.1s 降至 1.32s，本机 2.58s；`TestMacInstallLifecycle` 本机 5.92s）。
- **CI 并行拆路与发版重叠门控**：`validate.yml` 新增 `plan` 路径分流（纯文档/官网/Worker 变更仅跑 `checks`）、并行 `checks`，并将 Mac/Windows 拆分为 `core` / `window` / `dist` 各 3 路零依赖并发（吸收原 `windows-cleanup`）；`build-desktop.yml` 将 `Validate` 核验移至与干净 `build` 并行的无密钥 `validate-gate`，全绿后才放行 `assemble` 接触签名密钥。分支实测 `Validate 51554215928` 全 8 路一次通过（总耗时 4m05s，Mac 关键路径由 6m37s 降至 3m14s）。

# 2026-12-24，2.3.6 正式发布

`v2.3.6` 指向 `8e9fd65f91d5601c95799378cb9d843182e9d561`。主干 Validate `51543588162`（静态 48s、Windows 清理 1m6s、Windows 原生 4m31s、Mac 原生 6m37s）、Build Desktop `51544749541`（Windows 3m45s、Mac 3m10s、签名封存 12s）、Publish GitHub Release `51545510806`（32s）均通过。已合入并删除本次修复分支。

GitHub 最新正式版公开 7 项资产。下载后通过签名、6 项摘要、远端与边缘更新描述核验。`release-archive/2.3.6` 与下载目录逐文件一致，按约定保留 2.3.0、2.3.5、2.3.6。旧版 Mac 更新入口已由归档脚本同步，版本、大小、摘要、下载链接和签名均与正式包匹配。

# 2026-12-24，2.3.6 连接恢复、订阅清理与首页采样

- 以 `f5c89b3` 为基线。简洁视图已有订阅走普通启动，首次添加才提交地址。恢复未完成时两种视图和托盘均重试停止。后台启动与修复重启按同一操作锁执行，Windows 静默恢复只复用已认证的现有会话。
- macOS 记录原本停用的代理地址写回中间态和等待应用的偏好。仅明确拒绝权限时走备用路径，写入前重读并保留手动改动，修复前只读核对归属。系统代理部分接管失败时用独立超时回退。
- 套餐缓存失败保留待写状态，关闭时重试。订阅编辑和删除在提交成功后清理旧源文件，保留共享来源与运行中配置。停机末次流量采样有两次独立机会。
- 首页可见时按秒读取累计量，按实际时间显示最近 60 秒。持久化统计仍按原周期。5,000 条模拟连接的首页预览返回 24 条和总数，跨窗口数据从 592,849 降至 2,925 字节。Go 端仍须读取内核完整连接列表。
- 本地通过类型、格式、静态检查、Go 双构建标签测试、362 项 Vitest、126 项 Worker、竞态、打包内容、Windows amd64 三个测试包交叉编译与 vet、官网构建、14 张截图与仓库检查。隔离实窗通过设置迁移、启动取消、转发回滚、明暗外观与 10 轮休眠，末次独立休眠平均 148ms。未操作日常系统代理、登录项、已安装应用，未触发真实提权。

# 2026-12-24，CI 提速分支验证

- 基线为 `54fb192` 的 Validate `51533174065`，Windows 517s、Mac 444s，其中内核构建 139s / 102s。Validate 仅在精确命中时复用内核，照常校验原件、对应源码和回环测试。正式发版关闭跨任务缓存，保留按尝试封存及签名隔离。
- Mac 签名后摘要与原件不同，旧脚本会跳过活核用例。现核对原件记录、源码和打包后实际摘要，竞态检查缺核即失败。云端 Mac 在 3 秒时若可见文档已有首帧进展，可在本轮重开 5 秒内复查同一窗口。仍要求文档 3 秒内完成绘制并恢复原生可见状态。
- 首轮分支 Validate `51535105374` 的 Mac 在首个动画帧后超时，文档时钟仅 1689ms。补充两次动画帧间的进度识别，并在内核校验后立即保存缓存，避免 GUI 失败导致下轮重编。
- 本机 `npm run test:window:ci` 实测 24.8s，包含设置与迁移用例、全屏与最大化、损坏流量恢复和 10 轮休眠。正式发版耗时需下次真实标签验证。
- 分支提交 `a747952` 的 Validate `51536628329`（Windows 命中、Mac 冷构建）用时 8 分 24 秒，`51538037331`（双端命中）用时 5 分 30 秒。两次均通过，双端命中时各自的内核恢复、预检和校验合计 15 秒。

# 2026-12-24，2.3.5 正式发布完成

`v2.3.5` 指向 `54fb192e6be90af22be9a7c095a64aed29e1f385`，主干 Validate `51533174065`（`checks` 42s、`windows-cleanup` 1m23s、`desktop (macos-15)` 7m24s、`desktop (windows-latest)` 8m37s）、Build Desktop `51534645065`（macOS 3m7s、Windows 4m20s、Ed25519 签名封存 10s）与 Publish GitHub Release `51535460933`（39s）均一次通过。

线上 `v2.3.5` 固定 7 项公开资产（Windows EXE `32,923,136` 字节、Mac DMG `19,598,499` 字节、Mac 更新归档 `24,362,377` 字节、两份 Ed25519 更新描述、Mihomo `v1.19.28` 对应源码 `1,064,993` 字节与 `SHA256SUMS.txt`）已通过云端与本机 `release:verify`、`release:archive`（保留 2.2.3、2.3.0、2.3.5 与 1.x 回退档，同步 `docs/mac/latest-mac-arm64.json`）及 `release:verify:remote` 核验，`https://youyu.fishknowsss.com/`（含 14 张 `v2.3.5` 双主题截图与演示页）与 `https://dl.fishknowsss.com/` 边缘缓存已同步就绪。

# 2026-12-24，2.3.5 macOS 免弹窗代理、节点记忆、套餐持久化、界面精调与托盘重构

基于 `main`（`b8865ee`）经 `feature/v2.3.5-overhaul`（含 `f308a34` 900×600 1:1 原生清晰窗修复）并行完成 4 大模块合入与实机验收：

- **macOS 零弹窗系统代理与双端托盘**：`product/platform.swift` 默认改走硬编码 `/usr/sbin/networksetup`（覆盖 HTTP/HTTPS/SOCKS/PAC/自动发现）+ 只读 `SCPreferences` 服务名解析与回读核验，完整保留 `ownership.plist` 与 `restoreFields`；权限不足时优雅降级 `SCPreferences`，且 `restore`/`rebind`/`resume` 严格禁止交互弹窗；新增 `verify-networksetup` 与 `platform_darwin_test.go` 隔离单测。`tray_menu.go` 同步精简双端托盘（移除「复制终端代理命令」「移到右下角」、「切换节点」首项改「自动节点」、「设置…」移至「检查更新…」下方、「打开界面」移至「退出 YouYu」上方）。
- **节点记忆、套餐持久化与设置契约**：修复 `service_dispatch.go` 未连接/异常分支硬编码回退自动策略的 bug，启动与重启忠实恢复 `SelectedNode`；全端文案统一「自动节点」并经 `legacyAutoTarget = "自动选择"` 兼容旧订阅；新增 `subscription-userinfo.json`（按订阅源 SHA-256 摘要索引）持久化云端与本地单/多订阅套餐配额；跨层契约新增 `desktopPetEnabled`（默认开启，与桌面进程双向防回环同步）、`delayTestTarget`（`auto`/`gstatic`/`cloudflare`）、`delayTestTimeoutMs`（`1500`/`2000`/`3000`/`5000`）与 `resetSettings`（仅重置常规/外观/网络/桌宠偏好，绝不清空订阅/收藏/规则/节点/流量/云绑定）。
- **首页、节点、连接、测试与设置重构**：`ProHome` 放大顶栏模式分段控件、压低地图与吞吐占比并重做定宽 Y/X 坐标轴、升级今日/累计双维上下行可视化，订阅区锁定 `74px` 固定高度、进度条反转实心表示剩余流量并按到期周期日均预算柔和三档着色；`NavIcon` 节点图标换为地球经纬线、`NodeSelect` 去套餐显示并将延迟/带宽统一为等尺寸线性双图标按钮、`TestPage` 未测改 `-` 且单行重测改无外框旋转刷新图标；`Connections` 顶部合并「活动连接 | 自定义规则」双子标签并移除 `NetworkTab` 重复规则区；`GeneralTab` 新增桌面宠物开关与原生 `<dialog>` 二次确认「恢复推荐默认」。
- **规范同步与全量验证**：同步更新 `AGENTS.md` 固化 v2.3.5 架构红线与本地 Agent 交接清单；本地全量通过 `typecheck`、`lint`、`format:check`、`vet`、`npm test`（Vitest 41 文件 359 用例 + Go 全包）、`test:worker`（126/126）、Windows amd64 交叉编译/vet、`test:race`、`test:payload`、`YOUYU_VERIFY_APPEARANCE=1 test:window`（900×600 明暗全页实窗验收）、`test:hibernate`（10 轮平均 173ms）、`site:build`、`site:screenshots` 与 `validate:repo`。

# 2026-12-24，2.3.0 正式发布完成

`v2.3.0` 指向 `ea9ea7d52f1e9a8586a0b9fca8370d2436c23f56`，主干 Validate `51479873012`（`checks` 58s、`windows-cleanup` 1m25s、`desktop (windows-latest)` 7m11s、`desktop (macos-15)` 7m46s）、Build Desktop `51481197712`（Windows 4m26s、macOS 4m33s、Ed25519 签名封存 14s）与 Publish GitHub Release `51482090465`（39s）均一次通过。

线上 `v2.3.0` 固定 7 项公开资产（Windows EXE `32,906,752` 字节、Mac DMG `19,334,264` 字节、Mac 更新归档 `24,319,579` 字节、两份 Ed25519 更新描述、Mihomo `v1.19.28` 对应源码 `1,064,993` 字节与 `SHA256SUMS.txt`）已通过云端与本机 `release:verify`、`release:archive`（保留 2.2.2、2.2.3、2.3.0 与 1.x 回退档，同步 `docs/mac/latest-mac-arm64.json`）及 `release:verify:remote` 核验，`https://youyu.fishknowsss.com/`（含 14 张 `v2.3.0` 截图与 `InterVariable.woff2` 交互演示）与 `https://dl.fishknowsss.com/` 边缘缓存已同步就绪。

# 2026-12-24，2.3.0 内部 UI 深度统一、离线双端字体与冗余功能清理

基于 `main`（`2ec3e6d`）经 `feature/v2.3-ui-overhaul` 分支并行完成 5 大模块开发、实窗视觉核验与快进合入：

- **设计系统、6 页底边齐平与离线 OFL 双端字体**：移除 `.workspace.fill-space` 底部 `22px` 占位并将桌宠网格改为 `padding: 0 1px`，实现 6 页底边像素级齐平（885×590 全页 `bottom: 574px`、零溢出）；在 `tokens.css` / `material.css` 建立同心圆角阶梯（`16/12/8/6/999px`）、`< 1.5dppx` `1px` 低透边框与 `>= 1.5dppx` `0.5px` 细棱线分层以及统一细圆角滚动条；内置离线 `InterVariable.woff2`（344 KB，OFL）与 Windows 专用 `YouYuSansSC.woff2`（源自 Noto Sans SC Variable v2.004，2.07 MB，8,000 常用简繁字 + `400..700` 连续字重，通过 `virtual:youyu-platform-fonts` 仅随 Windows 构建打包），补齐 SIL OFL 1.1 声明与 `bundle_test.go` `.woff2` 校验，保持旧版 Mac 2.0.0–2.1.1 更新白名单兼容。
- **彻底清理策略组选点与离线规则查询**：删除 `policy_groups.go`、`rule_match.go` 并全链路清理 Go/IPC/Controller/演示/测试中的 `selectGroupNode`、`policyGroups`、`PolicyGroupView`、`GroupSelections`、`matchRule`、`RuleMatchResult`；完整保留 `.mrs` 智能分流、`userRules`、`ProxyNode.Delay` `omitzero`、`internal/tunwin`、7 连击云服务开关及旧版 `settings.json` 平滑反序列化兼容。
- **专业视图首页深度重构**：顶栏精简为当前节点/模式/启停三块并去除 `.power-dot` 与状态胶囊，补齐启动/自动启动平滑加载与连接成功微反馈；`WorldRouteMap.tsx` 升级为基于本地锚点与出口坐标的自适应 `viewBox` 平滑缩放并降低中段高度占比；实时吞吐补齐定宽 Y 轴标尺与 `-60s/-30s/现在` X 轴；升级订阅套餐可视化通栏（无数据时零留白收起）与 `最常`/`最长` 节点使用；活动连接与诊断改为原位上弹毛玻璃覆盖层（零重排、支持点击外部与 `Esc` 收起），修复 `@media (max-width: 720px)` 在桌面缩放窗下的误触问题。
- **节点、连接、测试与设置精细对齐**：节点页移除策略组栏、搜索框左置、无框左置收藏星、悬浮轻提示 `.node-inline-toast` 与副栏 `自动选点`；连接页 4 项操作升级为统一 `16×16` 描边 SVG 图标按钮；测试页移除规则查询栏回归纯粹 15 站点单屏测试；`UpdateControl.tsx` 下载进度与速率内嵌左侧容器底槽（右侧按钮 `0.0px` 位移），4 个设置分页全量对齐零多余滚动。
- **本地全量验证**：`typecheck`、`lint`、`format:check`、`vet`、`npm test`（Vitest 41 文件 351 用例 + Go 全包）、`test:worker`（126/126）、Windows amd64 交叉编译/vet、`test:race`、`test:payload`、`YOUYU_VERIFY_APPEARANCE=1 test:window`（明暗 12 页实窗验收）、`test:hibernate`（10 轮平均 155ms）、`site:build`、`site:screenshots` 与 `validate:repo` 全部通过。
