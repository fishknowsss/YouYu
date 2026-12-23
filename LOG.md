# YouYu 开发与交接

> 仅保留最近版本记录（2.2.0 及以后）。2.0.0–2.0.5 已归档至 [docs/archive/LOG-2.0.md](docs/archive/LOG-2.0.md)，2.1.0–2.1.6 及 2026-12-22 云/下载/官网重构已归档至 [docs/archive/LOG-2.1.md](docs/archive/LOG-2.1.md)。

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

# 2026-12-23，2.2.1 正式发布完成

`v2.2.1` 指向 `270f551f2b6754212738056f006d6bab37be4334`，分支 Validate `51363258874`、主干 Validate `51364884951`（`checks` 59s、`windows-cleanup` 56s、`desktop (windows-latest)` 5m48s、`desktop (macos-15)` 5m51s）、Build Desktop `51366292845`（macOS 2m26s、Windows 3m49s、Ed25519 签名封存 9s）与 Publish GitHub Release `51367412888`（44s）均一次通过。

线上 `v2.2.1` 固定 7 项公开资产（Windows EXE `30,323,712` 字节、Mac DMG `19,083,731` 字节、Mac 更新归档 `23,986,158` 字节、两份 Ed25519 更新描述、Mihomo `v1.19.28` 对应源码 `1,064,993` 字节与 `SHA256SUMS.txt`）已通过云端与本机 `release:verify`、`release:archive`（保留 2.1.6、2.2.0、2.2.1 与 1.x 回退档，同步 `docs/mac/latest-mac-arm64.json`）及 `release:verify:remote` 核验，`https://youyu.fishknowsss.com/` 与 `https://dl.fishknowsss.com/` 边缘缓存已同步就绪。

# 2026-12-23，2.2.1 Windows 更新/卸载根因修复与定制原生安装器

基于 `main`（`34e9ac8`）经 `fix/v2.2.1` 分支推进 `2.2.1`：

- **Windows 目录占用根因彻底治理**：`shortcut_windows.go` 将开始菜单与桌面快捷方式 `WorkingDirectory` 改为安装目录父级（`%LOCALAPPDATA%\Programs`），`main.go` 启动即调用 `install.LeaveInstallDir()`，`process.go` 的 `Launch`/`Relaunch` 同样切至父级目录；`webview_windows.go` 扩展为完整 BFS 等待 `msedgewebview2.exe` 子/孙进程树（覆盖 GPU/renderer/crashpad 孙进程）；新增 `process_tree_windows.go` 在旧版退出前预先捕获其完整子孙进程树（含跨版本升级 `v2.0.5 -> 2.2.1`），`setup_windows.go` 在旧版退出后立即关闭父进程句柄并等待完整子孙树与安装目录进程释放；`rename_windows.go` 重试放宽至 `8s`；新增 `lock_inspect_windows.go` 通过 `rstrtmgr.dll`（只读）在重命名失败时识别并展示具体占用进程名称。
- **安装、更新与卸载零残留收尾**：`install.go` 补 `AfterSuccess` 钩子与 `removeAllWithRetry(scratch)`，自动清理 `.YouYu-legacy-*`、历史 `.YouYu.previous`/`.youyu-*` 临时目录与过期 `%TEMP%\YouYu-update-*`；`uninstall_windows.go` 同步清理 `StartupApproved\Run`、历史暂存目录、更新下载缓存与（勾选清除数据时）`HKCU\Software\118 Studio\YouYu`，并为 PowerShell 5.1 自删除脚本加入防杀毒短暂锁定的有界重试（保留非递归安全边界）。
- **原生定制 Win32 + GDI+ 安装/卸载窗口**：新增跨平台 `ui_layout.go`、纯整数参数 GDI+ 绘图层 `ui_gdiplus_windows.go`（规避 `windows/amd64` 浮点寄存器 ABI 风险，无 GDI+ 时自动降级 GDI）并重构 `ui_shared_windows.go`、`ui_windows.go`、`uninstall_windows.go`：接入 DWM Windows 11 原生圆角、浅/深色标题栏与实时配色同步、`WM_DPICHANGED` 高分屏重算、双缓冲零闪烁渲染、YouYu 品牌紫圆角胶囊缓动进度条（含扫光与翡翠绿/玫瑰红状态切换）、陶瓷质感五态圆角按钮、自绘圆角复选框与无截断错误展示。
- **测试补齐**：`install_test.go`、`location_windows_test.go`（校验快捷方式 `WorkingDirectory` 与父目录一致）、`uninstall_windows_test.go`（Windows 真实 GDI+ 双主题 4 阶段离屏渲染冒烟 + `rstrtmgr.dll` 实调与 `sizeof(RM_PROCESS_INFO)==668` 校验）。

# 2026-12-23，下载边缘节点启用 Workers Caching

在 `cloudflare/youyu-download/wrangler.toml` 启用原生 `[cache] enabled = true` 并补充回归单测，修复 `dl.fishknowsss.com` 因 GitHub Release 302 跳转一次性签名链接导致子请求 `cf.cacheEverything` 0% 命中的问题；无需在 Worker 内存内 `response.clone()` 大文件，支持全局分层缓存与原生 `Range`/`HEAD` 切片。已部署线上（Version ID `8f11b9e9-78e4-438f-8b94-ebbcb527e554`），现网实测 `YouYu-2.2.0-x64.exe`（含 `GET`/`HEAD`/`Range` 与 SHA256 核对）、`YouYu-2.2.0-arm64.dmg`（含冷 `Range` 首包）、`China.mrs` 与 `latest-windows-x64.json` 均命中 `cf-cache-status: HIT`，`/health` 保持 `BYPASS`。

# 2026-12-23，2.2.0 正式发布完成

`v2.2.0` 指向 `54dbbfd476d213dd5482231a1790818f7bc861f0`，主干 Validate `51325902057`（`checks` 54s、`windows-cleanup` 1m21s、`desktop (windows-latest)` 4m49s 含模拟快捷方式 `cmd.Dir = w.dir` 更新回滚验证、`desktop (macos-15)` 5m42s）、Build Desktop `51327052649`（macOS 2m16s、Windows 3m4s、Ed25519 签名封存 12s）与 Publish GitHub Release `51327841267`（32s）均一次通过。

线上 `v2.2.0` 固定 7 项公开资产（Windows EXE `30,350,336` 字节、Mac DMG `19,265,389` 字节、Mac 更新归档 `23,985,918` 字节、两份 Ed25519 更新描述、Mihomo `v1.19.28` 对应源码 `1,064,993` 字节与 `SHA256SUMS.txt`）已通过云端与本机 `release:verify`、`release:archive`（保留 2.1.5、2.1.6、2.2.0 与 1.x 回退档，同步 `docs/mac/latest-mac-arm64.json`）及 `release:verify:remote` 核验。`https://youyu.fishknowsss.com/` 与 GitHub Pages 已同步上线 `v2.2.0`。

# 2026-12-23，2.2.0 界面质感重构、矢量航线地图、国旗渲染、代理升级与 Windows 更新 P0 修复

基于 `main`（`f1415c3`）经 `feat/v2.2.0` 分支完成开发、独立审读、实窗双主题视觉核验与 Windows 自动更新 P0 修复，已快进合入 `main` 并清理临时分支：

- **代理核心与跨层契约**：`mihomo_filter.go` 补全电报群/通知群/防失联/最新网址/导航页/客服/邀请返利/续费等上下文边界过滤且不误杀「香港 TG 专线 01」并原样保留 `🎞`；新增 `user_rules.go` 本地用户自定义规则（`DOMAIN`/`DOMAIN-SUFFIX`/`PROCESS-NAME` 指定 `DIRECT`/`PROXY`/`REJECT`，双规则模式最高优先级，热重载不断开无关连接）；新增 `rule_match.go` 零外网离线规则命中查询（`matchRule`）；新增 `policy_groups.go` 细分策略组切换（智能规则下 `AI`/`开发平台`/`Telegram`/`Discord`/`国际媒体` 独立选点与一键恢复跟随主组，持久化且切主组不覆盖）；同步更新 `src/shared/ipc.ts` 与 `tests/tooling/ipcContract.test.ts`。
- **首页 12 列重构、离线矢量地图与跨平台 SVG 国旗**：重构 `ProHome.tsx` / `HomeNetworkOverview.tsx` 为严格 12 列 7/5 对齐网格（误差 `0.17px`），合并顶栏主控条、消除重复状态/速率与底部 9 块套娃小方框，诊断区无异常默认收起为单行栏；新建 `WorldRouteMap.tsx`（Natural Earth 低多边形太平洋居中矢量陆地 + 40 地区/67 机场 Colo 坐标 + 纯 SVG `<animateMotion>` 往返微型飞机，未连接/隐藏/减弱动态自动静止零开销）；新建 `FlagIcon.tsx`（40 地区离线圆角 SVG 国旗与 `NodeNameWithFlag`，根治国行 macOS 台湾 `☒` 与 Windows 字母回退且保留 `🎞` 不重复）。
- **质感修复与新功能接入**：`UpdateControl.tsx` 加载转圈移入定宽按钮内部消除状态条抖动；收敛设置行内按钮层级；常规/订阅/网络与高级三页底栏像素级齐平且默认窗零滚动；重写 `material.css`/`dark.css` 去除显眼紫白渐变与全站粗黑/粗紫焦点边框并同步 `accessibilityStyles.test.ts`；连接页、测试页、节点页及 `site/demo*` 全面接入一键加规则、规则查询、细分策略组与离线 SVG 国旗。
- **Windows 自动更新 P0 修复**：`setup_windows.go`（`WindowsSetup` 与 `applyWithProgress` 执行重命名/`plan.Apply` 前调用 `leaveInstallDir()` 切换至父目录；`closeRunning` 发送 `--quit-for-setup` 改用父目录）与 `update_windows.go`（`stageUpdate` 设置 `cmd.Dir = os.TempDir()`）根治快捷方式启动后 CWD 自锁与下载清理占用；`setup_classify.go`/`install.go`/`setup_windows.go`/`ui_windows.go` 在 `committed == true` 时透出具体用户可读错误原因并保留原版本/备份提示；`settings.go`/`service.go`/`business.go`/`updates.go` 在 `--finish-install` 通过 `confirmInstallation()` 确认前延迟持久化 `settingsVersion` 升级避免回滚触发 `errNewerProfile`；同步补齐 `transfer_windows_test.go`（`cmd.Dir = w.dir` 继承回归）、`install_test.go`、`service_test.go` 与 `updates_test.go`。
- **本地全量验证**：`typecheck`、`lint`、`vet`、`npm test`（Vitest 40/40 331 用例 + Go 全包）、`test:race`、`YOUYU_VERIFY_APPEARANCE=1 test:window`（明/暗 12 页实窗外观与交互验收）、`test:hibernate`、`site:build`、`validate:repo`、`format:check` 及 Windows amd64 交叉编译（含主程序与 `internal/install`/`internal/biz`/主包测试二进制）全部通过。
