# YouYu 开发与交接

> 仅保留最近版本记录（2.2.2 及以后）。2.0.0–2.0.5 已归档至 [docs/archive/LOG-2.0.md](docs/archive/LOG-2.0.md)，2.1.0–2.1.6 已归档至 [docs/archive/LOG-2.1.md](docs/archive/LOG-2.1.md)，2.2.0–2.2.1 已归档至 [docs/archive/LOG-2.2.md](docs/archive/LOG-2.2.md)。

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

# 2026-12-24，2.2.3 正式发布完成

`v2.2.3` 指向 `e377b48797b549ddf35186a8e6a22d29aa62cbc9`，主干 Validate `51426928181`（`checks` 52s、`windows-cleanup` 1m37s、`desktop (windows-latest)` 4m54s、`desktop (macos-15)` 5m18s）、Build Desktop `51428035094`（macOS 2m35s、Windows 3m25s、Ed25519 签名封存 14s）与 Publish GitHub Release `51428923216`（24s）均一次通过。

线上 `v2.2.3` 固定 7 项公开资产（Windows EXE `30,472,192` 字节、Mac DMG `19,296,909` 字节、Mac 更新归档 `23,986,785` 字节、两份 Ed25519 更新描述、Mihomo `v1.19.28` 对应源码 `1,064,993` 字节与 `SHA256SUMS.txt`）已通过云端与本机 `release:verify`、`release:archive`（保留 2.2.1、2.2.2、2.2.3 与 1.x 回退档，同步 `docs/mac/latest-mac-arm64.json`）及 `release:verify:remote` 核验，`https://youyu.fishknowsss.com/`（含 14 张 `v2.2.3` 截图与哈希防缓存）与 `https://dl.fishknowsss.com/` 边缘缓存已同步就绪。

# 2026-12-24，2.2.3 Windows 高分屏图标、原生主题、代理绕过与双机规范收口

在 Windows 11 x64 本机（`ac16fc8`）与 macOS 主开发机协同完成全链路审查、修复与发布准备：

- **高 DPI 多尺寸原生图标与身份标识**：以 1254px 主图经预乘 Lanczos-3 重制 `icon-windows.ico`（11 档 DPI 帧：`16–256`、无裁边阴影与 macOS 框底）；`native_chrome_windows.go` 启动及跨屏 DPI 变更时通过 `LoadImageW` + `WM_SETICON` 按 `GetSystemMetricsForDpi` 加载 1:1 大小图标，托盘按 `SM_CXSMICON` 预乘缩放并缓存去重；`main.go` 与 `shortcut_windows.go` 对齐进程与快捷方式 `AppUserModelID`（`studio.youyu.proxy`）；`ui_shared_windows.go` 在 `WM_DPICHANGED` 同步刷新安装器图标与建议矩形。
- **原生主题、标题栏与浮窗体验**：`native_chrome_windows.go` / `desktop.go` 同步调用 `mygo.Theme.SetSource` 并同时监听 `mygo.Theme.OnUpdated`，修复浅/深色切换后 Windows 原生标题栏按钮失步及自定义颜色模式不同步；`main.go` 对齐 `TitleBarHeight = 52`，`shell.css` 将简洁视图切换胶囊左置避让窗口控制区，`material.css` 补全 `Segoe UI Variable` / `Microsoft YaHei UI` 字体栈；`desktop_window.go` 为 Windows 通知窗启用 `Panel: true`（`WS_EX_TOOLWINDOW`），`fullscreen_windows.go` 跳过自有通知窗与零面积幽灵窗。
- **代理绕过、虚拟网卡、规则与安装器加固**：`proxy_windows.go` 清除硬编码公网国内域名 `ProxyOverride`，仅保留本地/局域网回环绕过；`service_network.go` / `network_windows.go` 过滤 Hyper-V/WSL/Docker/VMware/Tailscale 等虚拟与隧道网卡并降权非物理接口；`Connections.tsx` 排除 `mihomo`/`mihomo.exe` 一键生成进程规则；`install.go` / `rename_windows.go` 用 `samePath` 与重试删除修复 8.3 短路径 `%TEMP%` 清理失败；`tunwin/client_windows.go` 将提权工作目录移至安装目录父级。
- **双端工具链、规范同步与全量验证**：补齐 `.gitattributes`（LF）与 `sync-site-release.mjs` 换行归一化、`desktop.mjs` 陈旧缓存内核校验、`relay_windows_test.go` 非提权守卫，并在 `AGENTS.md` / `docs/release-packaging.md` 固化跨端提交 `site:build` 门禁与双机发布分工；Windows 11 与 macOS 主开发机均全量通过前端/跨层单测、Go 全包（含活核与竞态）、实窗与休眠校验、交叉编译及 `site:build` / `site:screenshots` 刷新。

# 2026-12-24，2.2.2 正式发布完成

`v2.2.2` 指向 `771ed197b0573d2f5e74cabf2bdc84f39e0c33b2`，主干 Validate `51398541142`（`checks` 1m1s、`windows-cleanup` 1m3s、`desktop (windows-latest)` 6m4s、`desktop (macos-15)` 6m18s）、Build Desktop `51399945549`（macOS 2m28s、Windows 3m55s、Ed25519 签名封存 18s）与 Publish GitHub Release `51401023515`（53s）均一次通过。

线上 `v2.2.2` 固定 7 项公开资产（Windows EXE `30,348,288` 字节、Mac DMG `18,499,211` 字节、Mac 更新归档 `23,985,768` 字节、两份 Ed25519 更新描述、Mihomo `v1.19.28` 对应源码 `1,064,993` 字节与 `SHA256SUMS.txt`）已通过云端与本机 `release:verify`、`release:archive`（保留 2.2.0、2.2.1、2.2.2 与 1.x 回退档，同步 `docs/mac/latest-mac-arm64.json`）及 `release:verify:remote` 核验，`https://youyu.fishknowsss.com/` 与 `https://dl.fishknowsss.com/` 边缘缓存已同步就绪。

# 2026-12-24，2.2.2 Windows 退出死锁根治与僵尸进程回收

基于 `main`（`f06d956`）审查并快进合入 Windows 实机验证分支 `fix/windows-update-exit-lock`（`cab3389`），推进 `2.2.2`：

- **根治 Windows `ExitProcess` 退出死锁**：`webview_exit_windows.go`、`main.go` 与 `platform_other.go` 在 `mygo.App.Run()` 返回后立即于主 STA 线程将自有窗口类（`MyGo*`、`YouYu.*`）的 `GWLP_WNDPROC` 还原为 `DefWindowProcW`、销毁窗口并配对调用 `CoUninitialize()`；`ui_shared_windows.go` 的 `dialogHost.Close()` 同步补齐存活 HWND 卸载与销毁，防止 `ExitProcess` 阶段第三方 TSF IME 回调 Go `WndProc` 触发 `runtime.exitLock` 自死锁。
- **更新器僵尸进程识别回收与同会话提权等待**：`setup_classify.go`、`process_tree_windows.go` 与 `setup_windows.go` 新增 `isDeadlockedExitCandidate` 与 `exitDeadlockTracker`（600ms 持续确认 + `samePath` + 进程出生时间防 PID 复用），仅回收确认卡死在 `ExitProcess` 的非提权僵尸进程；`waitParentExit` 替换自动更新裸等待，`drainRemainingApps` 清理同目录其余普通实例，`closeRunning` 前置回收僵尸避免空锁误触发旧版 `--quit-for-setup`；`findProcessesInDir` 经 `PROCESS_QUERY_LIMITED_INFORMATION` 补齐同会话提权 `YouYu.exe`/`mihomo.exe` 等待且不弱化 `internal/tunwin` 隔离。
- **双端验证**：Windows 实机已通过单测、`TestWindowsInstallLifecycle`、`v2.0.5 -> 修复版` 含 3 枚真实僵尸自动更新及交互直装验证；macOS 侧全量通过 `typecheck`、`lint`、`format:check`、`vet`、`npm test`（Vitest + Go 全包）、`test:worker`、`validate:repo`、`test:race`、`test:payload`、`test:window`、`test:hibernate` 与 Windows amd64 交叉编译校验。
