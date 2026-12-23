# YouYu 开发与交接

> 仅保留最近版本记录（2.1.5 及以后）。2.0.0–2.0.5 已归档至 [docs/archive/LOG-2.0.md](docs/archive/LOG-2.0.md)，2.1.0–2.1.1 及 2026-12-22 云/下载/官网重构已归档至 [docs/archive/LOG-2.1.md](docs/archive/LOG-2.1.md)。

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

# 2026-12-23，2.1.6 正式发布完成

`v2.1.6` 指向 `1a40f4c3857152fa7bd97d7c65c8eff4133b07da`，主干 Validate `51259947718`（`checks` 43s、`windows-cleanup` 1m1s、`macos-15` 5m40s、`windows-latest` 6m4s）、Build Desktop `51260973874`（macOS 3m9s、Windows 4m29s、Ed25519 签名封存 26s）与 Publish GitHub Release `51261945751`（25s）均一次通过。

线上 `v2.1.6` 固定 7 项公开资产（Windows EXE `30,278,144` 字节、Mac DMG `19,173,789` 字节、Mac 更新归档 `23,923,873` 字节且含非空 `Liquid-Glass-UI-LICENSE.txt` `112` 字节、两份 Ed25519 更新描述、Mihomo `v1.19.28` 对应源码 `1,064,993` 字节与 `SHA256SUMS.txt`）已通过云端与本机 `release:verify`、`release:archive`（保留 2.1.1、2.1.5、2.1.6 与 1.x 回退档，同步 `docs/mac/latest-mac-arm64.json`）及 `release:verify:remote` 核验。`https://youyu.fishknowsss.com/` 与 GitHub Pages 已同步上线 `v2.1.6`。

# 2026-12-23，2.1.6 macOS 旧版应用内更新兼容修复

基于 `main`（`6e99d75`）经 `fix/v2.1.6-mac-update-compat` 完成紧急修复并合入 `main`：

- **旧版更新器兼容与前向放宽**：`native/mygo/product/runtime.mjs` 在 `stageRuntime` 中写入非空单行兼容说明文件 `Liquid-Glass-UI-LICENSE.txt`（不恢复任何已移除的 `liquid-glass` 代码），使 2.0.0–2.1.1 版 macOS 应用内更新器可完整通过 `required(Mac)` 校验；`native/mygo/internal/bundle/bundle.go` 将必选许可收敛为 `YouYu-LICENSE.txt`、`Mihomo-LICENSE.txt`、`THIRD-PARTY-NOTICES.txt`，并在 `accept()` 中对 `ResourceDir` 下匹配 `^[A-Za-z0-9._-]+-LICENSE\.txt$` 的非空文件放行，同时继续严格拒绝 `default-subscription.txt` 等非白名单文件。
- **回归验证与规则补齐**：`native/mygo/internal/bundle/bundle_test.go` 新增 `TestLegacyMacRequiredPayload`（核验打包产物覆盖全部 24 项 2.0.0–2.1.1 旧版 Mac 必选文件且无旧版拒收项）与 `TestExtractLicenseForwardCompat`（覆盖含/不含占位许可、未来新增 `*-LICENSE.txt` 及非法/空 `.txt` 拒收）；`AGENTS.md` 补充临时分支合入后及时清理规则，并删除本地已合入旧分支。`typecheck`、`lint`、`vet`、`npm test`、`test:payload`、`validate:repo`、`format:check` 及 Windows amd64 交叉编译全部通过。

# 2026-12-23，2.1.5 正式发布完成

`v2.1.5` 指向 `bb8d699175d7dfcc4a8a9e1e5ae5e71b5b63fbbe`，主干 Validate `51134233727`（`checks` 56s、`windows-cleanup` 1m19s、`macos-15` 6m17s、`windows-latest` 6m13s）、Build Desktop `51135760319`（Windows 3m56s、macOS 2m47s、Ed25519 签名封存 30s）与 Publish GitHub Release `51137119515`（41s）均一次通过。

线上 `v2.1.5` 固定 7 项公开资产（Windows EXE `30,277,632` 字节、Mac DMG `19,176,989` 字节、Mac 更新归档 `23,925,931` 字节、两份 Ed25519 更新描述、Mihomo `v1.19.28` 对应源码 `1,064,993` 字节与 `SHA256SUMS.txt`）已通过云端与本机 `release:verify`、`release:archive`（保留 2.1.0–2.1.5 与 1.x 回退档，同步 `docs/mac/latest-mac-arm64.json`）及 `release:verify:remote` 核验。`https://youyu.fishknowsss.com/` 与 GitHub Pages 已同步上线 `v2.1.5`。

# 2026-12-23，2.1.5 核心规则升级、纯原生 CSS 材质替换与跨层契约收口

基于 `main`（`ddc7228`）完成客户端 2.1.5 核心体验升级、WebGL 材质移除、跨层契约门禁与更新日志人话重写（另补修简洁视图零订阅引导的淡出淡入过渡与引导态图标尺寸保持），经独立全量审查与隔离实窗验证通过并合入 `main`：

- **规则集 `.mrs` 升级与 `SystemProxyEnabled` 开放**：切换至 19 项 MetaCubeX `.mrs`（15 `geosite/domain` + 4 `geoip/ipcidr` 带 `no-resolve`），接入可开关的 `Advertising.mrs` 广告拦截（默认开启）并严格排序（自定义 → 私网/LAN/local → Apple/Microsoft/连通性防误杀白名单 → Advertising → 细分策略组 → China 域/IP → Proxy/MATCH）；补齐社区 `fake-ip-filter`；冷启动预热复用单连接池 HTTP/2 Transport、12s 总预算与 3 次边缘熔断并将 `AllocateRuntimePorts` 推迟至预热之后；正式打通 `SystemProxyEnabled`（支持系统代理 / 仅 TUN / 仅本地端口，macOS 仅 TUN 且关系统代理免冗余 `SystemConfiguration` 授权），固定常开开关 `DNSEnhanced`/`SnifferEnabled`/`StrictRouteEnabled` 与 `petWindow` 从可写输入契约收口；修复 `youyu_policy.go` 固定首字段 struct、Windows `RestoreSystemProxy` 逆序恢复与 `writeFileAtomic` 短重试。
- **纯原生 CSS 材质与前端体验**：以纯现代 CSS（`backdrop-filter`、多层高光与 `inset 0.5px` 细棱线）复刻并优化明/暗材质层次，彻底删除 `src/renderer/desktop/liquid-glass/` 与对应许可/构建引用，同步更新 `site/demo-mac*` 与 `site/demo-api.ts`；修复暗色 `--muted`（7.26:1）与 `.route-test-row .is-empty` 对比度，清理零引用死 CSS/TS 与废弃 `ipc.ts` 字段；设置「网络与高级」接入「系统代理」与「广告与追踪拦截」开关；零订阅简洁视图补引导与「保存并连接」；`Connections` 与 `NodeList`（含网格视图）补虚拟化及 `mutationEpoch` 防闪回。
- **原生体验、跨层契约与文档**：修复 `tray_menu.go` 地区正则大小写误匹配并补专线简称；macOS 菜单栏速率改 `U+2007` 定宽 + `NSStatusBarButton` `monospacedDigitSystemFontOfSize` 防抖；清理 `scaleForDPIChange` 并按 6 页与新版设置修复 `motion-check.js`；新增 `tests/tooling/ipcContract.test.ts` 与 `rulesetContract.test.ts` 跨层门禁；归档 2.0.x 历史至 `docs/archive/LOG-2.0.md`，重写 `CHANGELOG.md`（2.1.5、2.1.1、2.1.0–2.0.3）全篇零代码符号与零 AI 黑话并同步 `site:build`。
- **实测对比与全量验证**：19 项 `.mrs` 较 17 项 `.yaml` 磁盘体积 `-93.73%`（`12.30 MiB → 790.0 KiB`），缓存冷启动中位 `3,075.8 ms → 56.4 ms`（54.5×），`GOMEMLIMIT=48MiB GOGC=50` 下稳态 RSS `89.84 MiB → 42.36 MiB`（Go `inuse` `91.84 → 42.75 MiB`）；移除 `liquid-glass/` 后桌面端 JS `-22.9%`（gzip `-26.1%`，`-39.6 KB`），官网演示 JS `-21.3%`（gzip `-24.5%`）。`build:core`、`validate:mihomo`、`typecheck`、`lint`、`vet`、`npm test`（Vitest 40/40 325 用例 + Go 全包）、`test:race`、`YOUYU_VERIFY_APPEARANCE=1 test:window`（12 张明/暗实窗验收）、`test:hibernate`、`site:build`、`validate:repo`、`format:check` 与 Windows amd64 交叉编译全绿。
