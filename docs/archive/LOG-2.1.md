# YouYu 2.1.0–2.1.6 开发与发布归档

> 本文件归档 2.1.0、2.1.1、2.1.5、2.1.6 及 2026-12-22 云服务/下载代理/官网重构记录；最近版本见根级 [LOG.md](../../LOG.md)。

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

# 2026-12-22，云服务、下载代理、官网演示与 CI 发布链深度重构上线

基于 `v2.1.1` 后基线（`336fb55`）经 `refactor/cloud-download-site` 分支完成全量重构并快进合入 `main`（`b488702345d586b5073ac5f765edcd4c80c18e45`），客户端版本保持 `2.1.1`，未改动 `src/renderer`，`native/mygo` 仅更新 `internal/biz/traffic.go:56` 过时注释。独立安全与 Diff 复核查出并闭环修复 3 项 P1（管理后台局部登录失败残留令牌/DOM、在途写请求锁定后回写 DOM 与空令牌 403、`verifyEdgeMirror` 命中 60 秒边缘缓存）与多项 P2 后签发 PASS；本地全量校验与主干 GitHub `Validate` `51108749739`（`checks` 45s、`windows-cleanup` 1m1s、`desktop (macos-15)` 6m31s、`desktop (windows-latest)` 6m43s）全部通过。

- **`youyu-traffic` 后端与 D1 迁移**：关闭 `workers_dev = false` 并开启 `[observability] enabled = true`；抽取只读 `assertNotRateLimited`，`requireAdmin` 前置限流 + SHA-256/`crypto.subtle.timingSafeEqual`，`verifyDeviceRequest` 消除合法请求 2 次 D1 写入并补单 IP 聚合闸；`activate` 第 4 条 `UPDATE devices` 补 `status = 'active'` 守卫与唯一冲突 409 转换；订阅 URL 校验与 Go 对齐（剥离 `#fragment`、拒 userinfo 与反斜杠、统一 8192 上限）；`POST /api/config` 将 `completed_at` 合并至 `response_json` 原子提交并在读写/抢占过滤 `expires_at > now`；流量周期汇总改为完整上海自然日读 `traffic_daily` + 首尾边界读 `traffic_reports` 混合聚合（支持季付/年付 >90 天不丢账）；批量通知改分块 `env.DB.batch()` 将 200 用户往返压至 ≤25 次；补 `getUserTraffic` 404、`mergeAdminUser` 保留 `can_edit_managed_config_override`、`cleanupExpiredData` 清理 `traffic_anomalies` 与 `traffic_report_dedup` 轻量容量估算；3,949 行 `src/index.ts` 按领域拆分并接入 `wrangler types`。`migrations/apply.mjs` 改单条 SQLite PRAGMA 联查 + `schema_migrations` 登记表，修复旧迁移默认周期倒挂并对齐 `schema.sql` `payload_hash` 可空性。
- **管理后台工程化与视觉合规**：将 `adminScript.ts` / `adminStyles.ts` 还原为独立 `src/admin/app.client.js` 与 `src/admin/app.css`（Wrangler `[[rules]]` Text 模块 + Node `textModuleHook.mjs`），纳入 `tsconfig.admin.json`（`typecheck:worker`）、ESLint 与 Prettier；修复首次登录单探 `/api/admin/config` 后再并发其余 4 路、局部登录失败原子清理、主动“锁定”按钮与 401/403 彻底擦除令牌/状态/敏感 DOM 及在途请求隔离、`mergeUsers` 仅 `CONFIG_CONFLICT` 弹冲突选择、清理死 DOM 查询并统一北京时间（UTC+8）标注与显示；移除圆角容器单边粗边框与外紫晕焦点，改用内嵌非紫晕 `:focus-visible`（含 `textarea` 与 `forced-colors` 回退）。
- **`youyu-download`、官网、文档与 CI**：`youyu-download` 开启 `[observability]`，两处上游 `fetch` 补 `try/catch`（受控 502 `no-store`）、透传 `416`、不可变 Release 资产恒定 `cacheEverything: true`、全路径拒绝 query 串，保留 17 项 `.yaml` 白名单并新增 19 项 MetaCubeX `.mrs` 白名单与 `stale-while-revalidate` / `stale-if-error` 头。官网移除 `site-pages.mjs` 误杀 2.x 更新日志正则，拆分 `site/demo.tsx` 与 `showcase.js` 的 `scene`/`operation` 通道，修正 `demo-api.ts` `GEOIP,CN` → `RULE-SET,China`，`docs/_headers` 区分主站 `frame-ancestors 'none'` 与 `/demo/*` `frame-ancestors 'self'`，`sync-site-release.mjs` 补 PNG `?v=` 哈希与确定性 `sitemap.xml` `<lastmod>`，`<head>` 同步脚本 + CSS Grid `order` 消除 Windows CTA 首屏跳位并增强未签名首次放行提示，删除 7 张孤儿旧 PNG；同步更新 `README.md`、`.github/SECURITY.md` 与 `cloudflare/youyu-traffic/README.md`。CI 扩展 ESLint 覆盖 `cloudflare/*/src/**/*.ts`，`validate.yml` 补全 `timeout-minutes`，`build-desktop.yml`/`check-mac-tunnel.yml` 改用 `any(.workflow_runs[]; ...)`，`publish-github-release.yml` 支持 `main` 推进后按祖先与 semver 校验 tag，新增受控 `deploy-download.yml` / `deploy-site.yml`，`verify-remote-release.mjs` 扩展 `dl.fishknowsss.com` 边缘镜像收敛校验（含字节比对与 75s 重试预算）并补全单测。
- **生产部署与公网核验**：线上 D1 执行 `--remote --check` → `--remote --dry-run` → `--remote --apply` → `--remote --check` 零回填采纳 15 条既有迁移并创建 `schema_migrations`；依次部署 `youyu-traffic`（版本 `1e8ede1f-12ca-4282-8390-3fffe1438ca3`）、`youyu-download`（版本 `2bf87918-e1e2-4021-a269-3d9715b33a82`）与 `youyu-site`（版本 `6abbcfd1-fc64-477a-8808-12d9718c4435`）。公网实测 `youyu-api.fishknowsss.com/`、`app.css`/`app.js` 正常（200），`dl.fishknowsss.com` `/latest/latest-mac-arm64.json`、`/rulesets/China.yaml`（含 SWR 头）、`/rulesets/China.mrs`（`application/octet-stream` 532,882B）正常且 query 参数返回 404，`youyu.fishknowsss.com/` 返回 `frame-ancestors 'none'`、`/demo/` 返回 `frame-ancestors 'self'`（200），`npm run release:verify:remote` 全项核验通过（7 资产、6 SHA256 及 `dl.fishknowsss.com` 边缘镜像一致）。

# 2026-12-22，2.1.1 正式发布完成

`v2.1.1` 指向 `11ffc62f4e319eef90127fdca37f6be535596d83`，主干 Validate `51085330998`（`checks` 58s、`windows-cleanup` 58s、`desktop (windows-latest)` 5m17s、`desktop (macos-15)` 5m30s）、Build Desktop `51086727561`（4m4s，Windows 3m36s、macOS 1m48s、Ed25519 签名封存 12s）与 Publish GitHub Release `51087860654`（23s）均全部通过。

线上 `v2.1.1` 固定 7 项公开资产（Windows EXE `30,308,352` 字节、Mac DMG `19,239,833` 字节、Mac 更新归档 `23,959,014` 字节、两份 Ed25519 更新描述、Mihomo `v1.19.28` 对应源码 `1,064,890` 字节与 `SHA256SUMS.txt`）已通过云端与本机 `release:verify`、`release:archive`（保留 2.0.5–2.1.1 与 1.x 回退档，默认同步 `docs/mac/latest-mac-arm64.json`）及 `release:verify:remote` 核验。`https://youyu.fishknowsss.com/` 与 GitHub Pages 已同步上线 `v2.1.1`。

# 2026-12-22，2.1.1 客户端安全止血与稳定性修复

目标版本 `2.1.1`，围绕客户端安全止血、双端原生提权边界、规则引擎防 Exit 78、自动更新与安装卸载闭环、以及前端状态机健壮性完成系统性修复：

- **Go 核心与内核安全**：修复 `saveSubscriptionProfile` 解锁重跑误报“订阅不存在”与 `deleteSubscriptionProfile` 锁外拉取/错误透传；`ruleset` 模式丢弃外部 `rule-providers` 并重排规则优先级补齐私网直连，`subscription` 模式落地 `scopeRuleProviders`、禁用外部 `type: file`/`header` 与 `sub-rules` 悬空引用清洗；引入 `netip.Addr` + `safeSubscriptionDialContext` + 严格重定向校验拦截全段非公网地址，同时区分直连 DNS Fake-IP/污染与硬拦截以支持公网域名回退本地代理；`sanitizeNoticeNodes` 补 `DIRECT` 兜底并清除硬编码节点名、`mergeGroupsByName` 改精确大小写并消歧内联节点冲突、`steamAccelDomains` 改 `+.` 前缀；`resources/mihomo/tunnel/youyu_health.go` 按叶节点 4 槽环聚合失败并在同叶/同组成功时清理；修复 `strict` `/region` 剔除续试、`CurrentSettings` 云叠加、`acceptCloudLocked` 自动重选点、删除 HTTP 400 `"requestId"` 误重发、macOS TUN `TryLock`+节流、`stopLocked` 先取消在途采样再短超时 `Flush`、`tryCheckTunnelHealth` 接入 `withOperation`、Windows `AllowLan + CustomMixedPort` 通配与回环遮蔽校验、以及含空格用户名路径与导出拨号目标/公网 IP 脱敏。
- **双端原生、提权 TUN、更新与安装卸载**：Windows `tunwin` 落地 SY/BA 专属 `privateWorkDir()` 单遍流式校验 SHA-256 与私有目录执行，接入统一 `biz.OwnsTunnelTarget`，修复 `closeLocked` 超时失步与 `cleanupResources` 统一释放 JobObject，新增标准账户 `TokenElevationType` 预检（严守同用户 SID 校验）；macOS TUN `Client.m` 用 `os_unfair_lock` + 完成标志位 + 无锁 `YYTunnelClose()` / `ctx` `AfterFunc` 消除 20s 超时 ARC 竞态与退出阻塞，`Service.m` 补齐 `DNSPort`、`dns-hijack`、同包 `mihomo` 路径与端口核验、以及 `livenessPipe` + `DISPATCH_PROC_EXIT` + `YOUYU_PARENT_PIPE=1`（`youyu_parent_darwin.go` 独立 fd 3）双层看门狗且不触发健康干预；Windows 安装器改为单实例 `--quit-for-setup` 优先 + 旧版 `NormalPIDs` 降级兼容与跨会话 `AccessDenied` 防误判；卸载器延后 `pending.Commit()` 并同步清理 `%LOCALAPPDATA%\YouYu`；`install.go` 先移走 `.previous` 再删并采用完整 `bundle.Inventory`；`updates.go` 将 `installUpdate` 升级为独立应用级异步任务，`update.go` 补全 `DialContext`/镜像子预算/断流损坏验签与死代理全路径回退；修复托盘忙时误报“已是最新版本”及双端 `Cmd/Ctrl+W` 遵循 `shouldQuitOnMainClose()`。
- **前端状态机与交互安全网**：废除 `isActionErrorMessage` 与 11 处中文 `busyLabel` 状态机比对，改用结构化 `OperationKind` + `ActionMessage` 并优先透传 Go 原生中文更新错误；`acknowledgeUserNotice` 移出单槽 `operationRunner` 与 `liveBusiness` 主流并加 revision 守卫；修复遮罩期间对 `AppShell` 与 `DesktopTitlebar` 均传入 `inert` 并暂停快捷键；统一 `hasActiveSubscriptionSource` 对齐后端、修复手动节点误判与孤儿配置死锁、连通性缓存键纳入 `activeSubscriptionId`、`CloudForms` 对齐 80/512 上限；`business.ts` 乱序写统一置 `dirty = true`；新增 `SubscriptionTab` 行内删除确认与焦点管理、保护订阅/端口/云端草稿；`engine.ts` 修复 `webglcontextlost` 清理与移除无效 `body` observer，Windows 端同步启用 `deferGlassUntilShown`。

# 2026-12-22，2.1.0 正式发布完成

`v2.1.0` 指向 `aec7014e12c9ffd2dccd9c29aa191aec4834149a`，主干 Validate `50926129484`（`checks` 41s、`windows-cleanup` 1m18s、`macos-15` 5m21s、`windows-latest` 6m37s）、Build Desktop `50927367636`（4m5s，双端打包与 Ed25519 签名封装）与 Publish GitHub Release `50928122668`（22s）均一次通过。

线上 `v2.1.0` 固定 7 项公开资产（Windows EXE `30,088,192` 字节、Mac DMG `19,006,018` 字节、Mac 更新归档 `23,902,060` 字节、两份 Ed25519 更新描述、Mihomo `v1.19.28` 对应源码 `1,063,006` 字节与 `SHA256SUMS.txt`）已通过本机与云端 `release:verify`、`release:archive`（保留 2.0.4–2.1.0 与 1.x 回退档，默认同步 `docs/mac/latest-mac-arm64.json`）及 `release:verify:remote` 核验。`cloudflare/youyu-download`（`dl.fishknowsss.com`）已上线 `/rulesets/` 17 项规则集边缘白名单并生效 `v2.1.0` 资产与 `/latest/` 更新源；`https://youyu.fishknowsss.com/` 与 GitHub Pages 已同步上线 `v2.1.0` 官网、新版交互演示与 14 张明暗 Retina 截图。

# 2026-12-22，2.1.0 双端体验升级、核心代理增强与设置重构

目标版本 `2.1.0`，基于 `v2.0.5` 主干完成双端原生细节、核心代理能力、设置页重构、模块拆分与官网演示同步：

- **Windows 专项体验**：
  - 矢量重绘 64×64 高分屏抗锯齿托盘图标（`tray-windows.png` / `tray-windows-disconnected.png` 及对应 SVG 源），兼顾深浅任务栏对比度与连接态识别。
  - `native_chrome_windows.go` 补全 Windows 11 DWM 圆角（`DWMWA_WINDOW_CORNER_PREFERENCE`）、暗色标题栏跟随系统/应用偏好同步（`DWMWA_USE_IMMERSIVE_DARK_MODE` 20/19）及跨 DPI 显示器拖动尺寸/最小帧校正；托盘左键单击/双击支持 260ms 去抖直切主窗。
  - `internal/install` 抽离共享 Win32 对话框层并将 `Uninstall()` 升级为与安装器一致的原生界面，新增默认不勾选的「同时清除本地订阅与配置数据」选项（`Lstat` + 重解析点校验，仅清理 `UserConfigDir\YouYu`）。
  - **Windows TUN 提权安全评估与会话复用**：由于 YouYu 无商业代码签名且安装于每用户可写 `%LOCALAPPDATA%`，注册持久 `LocalSystem` SCM 服务指向该路径会引入本地提权（LPE）风险，移至管理员目录又会破坏非提权更新与卸载；因此将 `internal/tunwin` 升级为应用生命周期内帧式多命令可复用已认证会话（`opStart`/`opStop`），每次启动均重验父进程、固定路径 `mihomo.exe` SHA256 防篡改读锁与回环端口归属，减少反复 UAC 弹窗且退出即零残留关闭。
- **macOS 菜单栏、托盘、快捷键与规则集冷启动加速**：
  - `tray_menu.go` / `desktop.go` / `window_motion.go` / `native_chrome_darwin.go` 新增 macOS 菜单栏「仅图标 / 实时速率 / 地区短标」无重建增量更新、双端托盘 TUN 复选开关与收藏置顶 + 地区二级菜单、统一原生快捷键（`Cmd/Ctrl+,`、`Cmd/Ctrl+W`、`Cmd/Ctrl+R`、`Cmd/Ctrl+1–6`）、关闭行为配置、开机自启双向同步与启动自动连接。
  - `cloudflare/youyu-download` 新增 `/rulesets/<filename>` 严格 17 项白名单边缘缓存；`mihomo_rules.go` 实现冷启动并发预热（直连 `dl.fishknowsss.com` 失败自动回退 GitHub Raw）。
- **核心代理能力、设置重构与代码拆分**：
  - 将 1,241 行的 `mihomo_config.go` 拆分为 `mihomo_config.go`、`mihomo_dns.go`、`mihomo_rules.go`、`mihomo_filter.go`。
  - 设置架构升至 v7（平滑迁移单订阅），新增多订阅 CRUD、`Subscription-Userinfo` 流量/到期解析、单节点链接（`ss/vmess/vless/trojan/hysteria2` 等）粘贴导入、按需 `/connections` 实时连接与规则命中查看器（切走/隐藏零后台轮询）、节点星标收藏、切节点定向清理非 `DIRECT` 代理组长连接、解锁局域网共享（展示局域网 IPv4 + 端口）与自定义监听端口（含冲突校验）。
  - 设置页全面重构为「常规」「订阅」「网络与高级」零滚动分段布局，并将云服务彻底统一至连点版本号 7 次后动态出现的「云服务」专属标签（移除旧独立模态框，默认关闭零请求）。
