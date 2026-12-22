# YouYu 2.0 开发与交接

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

# 2026-12-21，2.0.5 正式发布完成

`v2.0.5` 指向 `ffe5c51fbcfe0b3d03bc14b689534b6a5b65d04a`，主干 Validate `50839497745`（`checks` 40s、`windows-cleanup` 1m7s、`macos-15` 5m42s、`windows-latest` 6m0s）、Build Desktop `50840783993`（4m53s，零审批直出双端签名产物）与 Publish GitHub Release `50841986414`（26s）全部一次通过。

线上 `v2.0.5` 固定 7 项公开资产（Windows EXE `29,929,984` 字节、Mac DMG `19,170,039` 字节、Mac 更新归档 `23,814,786` 字节、两份 Ed25519 更新描述、Mihomo `v1.19.28` 对应源码与 `SHA256SUMS.txt`）已通过云端与本机 `release:verify`、`release:archive`（保留 2.0.3–2.0.5 与 1.x 回退档，默认同步 `docs/mac/latest-mac-arm64.json`）及 `release:verify:remote` 核验。实测 `https://dl.fishknowsss.com/` 下载 `v2.0.5` Win EXE `4.43 MB/s`、Mac DMG `5.09 MB/s`，SHA256 与原件逐字节一致；`https://youyu.fishknowsss.com/` 与 GitHub Pages 已同步上线 `v2.0.5`。

# 2026-12-21，2.0.5 Windows 安装更新修复、图标更新与安装器重构

- **Windows 安装与更新根因修复**：`bundle.ReadProduct` 替代对既有目录的严苛全文件白名单检查，容忍 `desktop.ini`、`YouYu.exe.WebView2` 等额外文件及跨版本清单差异；`Plan.Apply` 自动清理半删残留的 `.YouYu.previous` 并增加 `renamePath`（3.5s 退避重试应对 Defender/Explorer 瞬时文件锁）；`moveLegacyAside` 自动清理空目录/元数据目录，将 1.x 或缺少 `YouYu.exe` 的残留目录原子移出备份并支持失败回滚；`process.Start` 回传自动更新子进程明确错误原因，`stageUpdate` 超时放宽至 60s。
- **Windows 新图标与原生安装界面**：用 `app-icon-mac.png` 重新生成 16–256px 7 档 `native/mygo/assets/icon-windows.ico`；新增 `ui_windows.go`（DPI 自适应 Win32 原生安装窗口 + `windows.manifest` ComCtl32 v6 视觉样式 + 自动安全退出运行中 `YouYu.exe` + 实时进度条 + 桌面快捷方式选项 + 一键重试）；开始菜单快捷方式统一为 `YouYu.lnk` 并清理旧 `YouYu 2.lnk`，注册后调用 `SHChangeNotify` 刷新图标缓存。
- **纯边缘缓存下载源**：彻底移除 `cloudflare/youyu-download` R2 预留代码与文档，新增 `/latest/latest-(windows-x64|mac-arm64).json` 加速并重新部署 `dl.fishknowsss.com`；客户端 `internal/update` 检查更新与下载均优先走 `dl.fishknowsss.com`，失败自动回退 GitHub Release。

# 2026-12-21，官网与安装包下载加速上线

- **下载加速域 `https://dl.fishknowsss.com/`**：新增 `cloudflare/youyu-download` 独立 Worker（白名单仅放行官方 Release 资产与 `/latest/` 更新描述、零拷贝流式转发、`Accept-Encoding: identity`、支持 `HTTP/2 206` 断点续传与 Cloudflare 边缘缓存）。实测下载 `v2.0.4` Mac DMG（`24,019,153` 字节）4.3s / `5.59 MB/s`、Win EXE（`30,537,728` 字节）5.86s / `5.21 MB/s`，SHA256 与发布原件逐字节一致。后续发版自动生效、无需人工同步。
- **主官网 `https://youyu.fishknowsss.com/`**：通过 `cloudflare/youyu-site`（Cloudflare Workers Static Assets + `docs/_headers` 强缓存）上线，官网主下载链接与 `README.md` 切至 `dl.fishknowsss.com` 并保留 GitHub Release 备用源。客户端 `internal/update` 同步支持下载优先走 `dl.fishknowsss.com`、失败自动回退 GitHub Release，验签与 SHA256 逻辑不变。
- **安装包体积优化**：macOS DMG 打包格式切换为 `ULMO`（LZMA，实测体积从 23.03 MB 降至 17.93 MB，-22.1%），`bundle.Pack` 提升至 `gzip.BestCompression`（下个版本自动生效）。

# 2026-12-21，2.0.4 正式发布完成

`v2.0.4` 指向 `2aafe1711a78dd16e9fed2c0cd909e1126eb1873`，主干 Validate `50822824624`（`checks` 42s、`windows-cleanup` 1m10s、`windows-latest` 5m21s、`macos-15` 5m40s）、Build Desktop `50824090454`（零人工审批全程 4m22s，Mac 2m20s、Windows 2m30s、Ed25519 签名封存 37s）及 Publish GitHub Release `50825012505`（37s）均一次通过。

线上 `v2.0.4` Release 已公开为最新稳定版（`2026-12-21T14:42:52Z`），固定 7 项公开资产（Windows EXE `30,537,728` 字节、Mac DMG `24,019,153` 字节、Mac 更新归档 `24,364,417` 字节、两份 Ed25519 更新描述、Mihomo `v1.19.28` 对应源码与 `SHA256SUMS.txt`）已由云端与本机 `release:verify`、`release:archive`（保留 2.0.2–2.0.4 与 1.x 回退档，默认同步 `docs/mac/latest-mac-arm64.json` 至 `2.0.4`）及 `release:verify:remote` 核验通过。GitHub Pages 已上线 `v2.0.4` 官网、新版节点/测试交互演示与 12 张浅深色截图。

# 2026-12-21，2.0.4 节点/测试页升级、核心拆分与发布流程精简

目标版本 `2.0.4`，围绕“代码面向 Agent、软件面向用户”完成四项改动：

- **节点页与测试页升级**：节点页新增地区自动分组筛选条、列表/网格视图切换（基于容器内 `auto-fill` 网格，默认宽双列、宽窗三列及以上）和全部测速进度条；测试页新增分类筛选与一键复制诊断摘要，修复列间距并清除浅色模式选中行单边粗色条。同步扩充 `site/demo-api.ts` 多地区演示节点与增量测速回调。
- **核心文件拆分与去冗余**：`Home.tsx` 拆为 `Home.tsx` / `EasyHome.tsx` / `ProHome.tsx`；`service.go` 拆出 `service_network.go` / `service_subscription.go` / `service_dispatch.go`；`traffic.go` 拆出 `traffic_reporter.go` / `traffic_tracker.go`；`desktop.go` 拆出 `desktop_window.go`。移除 `native/mygo/audit.mjs` 与 `native/mygo/testdata/acceptance.json`，精简 `tests/tooling/publication.test.mjs`、`AGENTS.md` 与 `docs/release-packaging.md`。
- **更新源同步与发布流程精简**：`scripts/archive-release.mjs` 默认同步 `docs/mac/latest-mac-arm64.json`；4 个 GitHub Environment 切换为 `v2.*` 通配策略并移除手动审批阻塞；`validate.yml` 抽离 `ubuntu-latest` `checks` 任务，双端去掉重复静态检查与重复装包验证，`build-desktop.yml` 仅保留发版产物验证与签名封装。

# 2026-12-21，2.0.3 正式发布完成

`v2.0.3` 已指向 `7c096d1f661f47882b09a5ede781d743567a6a8c`，与发布前通过双端校验的主干提交完全一致。主干 Validate `50703999751`（Windows、macOS、PowerShell 5.1）、Build Desktop `50704991960` 第 2 次尝试（macOS DMG 挂载与更新回退、Windows 安装替换与回退、`desktop-update` Ed25519 签名封装）及 Publish GitHub Release `50708398609` 均成功。

线上 `v2.0.3` Release 已公开为最新稳定版（`2026-12-21T01:35:47Z`），固定 7 项资产（Windows EXE `30,547,968` 字节、Mac DMG `24,450,942` 字节、Mac 更新归档 `24,360,969` 字节、两份 Ed25519 更新描述、Mihomo `v1.19.28` 对应源码与 `SHA256SUMS.txt`）已由云端与本机独立 `npm run release:verify:remote`（`1.13 MB/s`）及 `npm run release:verify`、`npm run release:archive`（保留 2.0.1–2.0.3 与 1.x 回退档）复核通过。GitHub Pages（`50703997599`）已上线 `v2.0.3` 官网、新交互演示与 12 张浅深色截图，页面下载链接与线上 Release 一致。2.0.0–2.0.2 支持应用内更新至 2.0.3，Windows 1.x 首次迁移保留手动安装包边界。

# 2026-12-21，2.0.3 专业首页视觉重构、工程收尾与发布准备

目标版本为 `2.0.3`，基于主干干净基线完成专业首页重构、工程收尾与文档截图更新：

- **专业首页重构与可视化升级**：采用三层零滚动均衡布局（顶栏 62px 单行主控 + 40px 代理模式条 + 162px 等高路径/网络双卡 + 底部扩容运行数据与诊断双区），在默认桌面尺寸（885×590）下消除所有内部滚动条与裁切。升级「连接路径」为 48×12 点阵地理底图与带方向呼吸感的动态贝塞尔路由弧，按探测区域锚定出口并联动连接/切换/正常/失败态；充实「网络信息」为出口 IP、区域/Colo、DNS、接管方式四项与真实采样驱动的实时吞吐微波形及 4 格延迟质量条；「运行数据」重组为 3 行零滚动结构并新增今日收发比例条，同步扩大「诊断」面板纵深。同步更新 `site/` 交互演示、`npm run site:build` 与实窗零溢出检查，并通过真实 macOS 明暗外观复核。
- **工程收尾与精简**：统一 `cloud_http.go`（总预算 15s，存在回退代理时直连上限 8s）与 `subscription.go`（总预算 12s，存在系统代理回退时直连上限 6s，严格低于 15s 启动上限）超时预算，消除 45s 串联与 22s/15s 倒挂，并在回退与单次拉取路径统一 `CloseIdleConnections()` 回收临时 HTTP Transport；拆分并简化 `CloudPanel.tsx` / `CloudForms.tsx`；小幅润色 `tray_menu.go` 状态与节点文案。
- **截图与文档同步**：按 2.0.3 新界面重拍 6 页明暗共 12 张 1800×1200 Retina 截图（`docs/screenshots/mac/*.webp`），统一 `README.md` 与官网的“简洁视图 / 专业视图”文案并精简重复区块，保留 7 项公开 Release 资产结构及 Windows 1.x 手动迁移边界。

# 2026-12-21，官网与首页信息层级修订

当前实现提交为 `8160015`，GitHub Pages 已从同次提交部署。官网模式切换器改为按自身容器绑定状态，修复简洁视图与专业视图滑槽不移动的问题。演示窗口按缩放后的内容高度计算舞台高度，分页内容可在自定义滚动容器中完整查看，并使用 `scrollbar-color`、`scrollbar-width` 和 WebKit 回退样式。平台色条保持移除。

桌面首页增加连接阶段状态、上行与下行速率、出口 IP、区域、DNS 和轻量 2D 代理路径图。路径图是随连接探测结果更新的语义示意，不伪装成精确地理定位。流量速率由 MyGo 共享服务层计算，macOS 与 Windows 共用同一数据模型。简洁模式和专业模式的公开文案已统一，启动按钮在启动、停止、连接异常和已连接状态下显示不同反馈，键盘焦点改为控件内侧的 `focus-visible` 轮廓，不再使用紫色外圈。

本轮本地类型、Go 业务测试、前端测试、站点构建、仓库校验、窗口交付验收均通过。GitHub Actions `50658980981` 第 2 次尝试的 macOS、Windows 和清理任务全部通过。Dependabot 历史作者已从默认分支改写为维护者身份并强推，GitHub contributors API 当前只返回 `fishknowsss`。旧 release 标签保留，避免破坏既有版本入口。

# 2026-12-20，2.0.2 正式发布完成

`v2.0.2` 已指向 `ecc0d4ab9dacfa532cb478d5a8f59c3803dc6733`，与发布前通过的 main 提交一致。Validate `50545298437`、Build Desktop `50547140470` 第 5 次尝试和 Publish GitHub Release `50549411193` 均成功。Build Desktop 同次产物完成 macOS Apple Silicon 分发验收、Windows x64 安装替换回滚和产品进程验收，汇总目录通过 `release:verify` 与 `release:archive`。

线上 `v2.0.2` Release 已公开为最新稳定版，固定七个资产、两份签名更新描述和六项 SHA256 清单均由 `npm run release:verify:remote` 复核通过。README、官网和 CHANGELOG 均已同步到 2.0.2。2.0.0 与 2.0.1 的应用内更新入口已指向 2.0.2，macOS 1.8.21 保留直接迁移路径，Windows 1.x 首次迁移仍使用 2.0.2 安装器。

# 2026-12-20，2.0.2 Windows 安装与开机启动修复

当前候选版本为 `2.0.2`，前一提交 `01de855` 已通过 GitHub Validate `50543922046`，macOS 与 Windows 原生任务均成功。针对 Windows 从 1.x 退出后运行 2.0.1 安装器提示“未能完成安装”的实机反馈，安装器现在先确认所有 `YouYu.exe` 已退出，识别同一路径中的旧 Electron 目录后将整目录原子移到隐藏备份，再安装 MyGo。安装失败会把旧目录恢复到原位置，成功后保留备份以便手动回退。旧版目录之外的用户数据仍由迁移逻辑独立处理。

托盘“登录时启动”关闭动作会先移除当前 2.x Run 项，再删除经过 SID、登录触发器、可执行文件和 `--hidden` 参数验证的 YouYu 1.x 计划任务及旧 Run 项。无法确认归属的登录项保持原样并提示用户，不会触碰其他程序。Linux 与 macOS 使用空实现保持共享菜单代码可编译。

本地检查包含 `npm run test:go`、`npm run typecheck`、`npm run lint`、Windows amd64 交叉编译和安装包测试编译。远端 Windows 原生 Validate 已通过，当前待做是 2.0.2 精确提交的 Validate、Build Desktop、发布和远端七文件核验。

## 2026-12-20，2.0.1 后续体验修复与验收

当前 main 基线为 `27a3058`，已发布的 v2.0.1 标签保持不变。本轮修复不改写正式标签，作为下一次版本候选。

- 订阅首启和运行中刷新会先尝试直连，失败后读取 macOS SystemConfiguration 或 Windows WinINET 中已经存在的 HTTP 代理，再通过该代理重试。新增回环代理单测，验证直连失败后成功读取订阅。
- macOS 首次成功解密设备密钥后在云服务目录写入 0600 的 `device-key.bin`。后续重启优先读取本地缓存，避免因 ad hoc 更新导致钥匙串应用身份变化而重复弹出密码框。现有本机 v2 档案已保留原件并完成缓存种子。
- 设置页在云服务开启时显示外层同步状态和同步按钮。版本号胶囊不再抢占键盘焦点，桌面全局焦点改为控件内侧的当前文字轮廓，不再使用紫色外圈和光晕。
- 菜单栏和 Windows 托盘按连接状态切换实心与半透明图标，提示文本同步显示已连接或未连接。
- README 已恢复六个页面的浅色和深色共十二张截图。官网重新构建并更新演示索引。
- `npm run typecheck`、`npm run test:go`、Swift helper 编译、`npm run test:product`、Windows amd64 交叉编译均通过。产品验收覆盖真实登记协议与 HMAC、订阅同步、Mihomo 启停、节点切换、代理转发、切网和唤醒恢复、诊断、重开、Mac 分发回退和安装生命周期。
- 仍有一项平台边界需要如实保留。macOS 修改系统代理属于 SystemConfiguration 特权操作，第一次接管系统代理仍可能需要系统授权。当前改动避免后台恢复和已有缓存路径重复申请，无法在 ad hoc 签名下伪造系统权限或保证跨版本永不提示。TUN 未开启并不代表系统代理不需要授权，二者是两个独立开关。
- Release 页面中的两个 `latest-*.json` 是 2.0.0 及旧 Mac 兼容更新入口，Mac update tar 是同一应用的自动更新载荷，SHA256 清单由发布校验链使用。它们不是可删除的产品安装包。若只保留 DMG、EXE 和 source，现有 2.0.0 将失去应用内更新入口，需要另行迁移更新服务并保留旧入口。
- Windows 1.x 的旧 Electron/NSIS 更新协议仍无法安全接收 MyGo 安装包，2.0.1 不发桥接伪装包。Windows 首次迁移使用 EXE，之后 2.x 由应用内更新接续。
- GitHub 仓库的 Dependabot security updates 已在仓库设置中关闭，避免后续自动 PR 继续新增 bot contributor。历史 `dependabot[bot]` 贡献仍会保留，因为删除它需要重写公开 Git 历史。安全扫描仍保持开启，依赖升级改由维护者手动审查和提交。

## 2026-12-20，2.0.1 正式发布准备

基线 `00a4aa44baf36f66a5430df84d325d0aaec5e81c`，目标版本 `2.0.1`。本轮将沿用同一份已通过双端 Validate 的客户端改动，更新发布说明、官网和 README，执行新的 main Validate、tag Build Desktop、远端七文件核验和应用内更新兼容测试。2.0.0 Release、标签和旧档案保持不变。Windows 1.x 的旧 Electron 更新通道只能接收旧格式安装器，2.0.1 不会伪装成旧格式。Mac 1.8.21 使用同一 Ed25519 摘要兼容格式，可在发布后单独更新兼容 feed 并验证。


## 2026-12-19，2.0.0 后的官网和客户端修订

基线 main 0d38c17，分支 fix/desktop-and-site。目标是修复线上演示丢失主窗样式、简化导航与仓库、避免每次启停都新建授权、识别长时间无首包的连接并精简菜单。公开下载仍为 v2.0.0，不替换原包。

- 官网与桌面共用 mainWindowStyles.ts。合并下载、指南和更新记录，原网址只保留书签兼容入口。README 双栏图来自 Chrome 中的 2.0 演示夹具。Chrome 1440 和 390 宽度检查了六个场景、快速反向切换、外观跟随及手动覆盖、旧指南链接、桌宠和移动端缩放。改动前线上 HTML 与本地一致。GitHub About 和主题已更新回读。根目录减少六项，保留第三方许可的包内文件名。
- mac-v1.8.21 的有权账号可在设置保存时提交修改。2.0 保留云服务内的编辑和同步，设置页区分托管与本地。菜单按运行状态显示启停或重试，桌宠用独立短菜单，手选节点置顶。macOS 非特权辅助程序在私有管道生命周期内复用系统授权，后台重连与切网不主动请求新权限，取消后保留恢复记录。
- macOS 27.2 实验中，严格模式下的域名规则未触发进程识别，补查后在本机仍可能看不到来源。未知进程限本机 HTTP CONNECT 到 chatgpt.com、ws.chatgpt.com、api.openai.com 的 443 端口。两次采样核对连接、未变化的小额上传、零下载、超时与冷却。已收到数据的连接不干预。此路径在进程不可见时也可能覆盖其他应用到这三个地址的握手。无请求重放。Codex 日志有超时与连接重置，未能关联具体请求。
- Apple Silicon、Go 1.27.3、Node 24。npm run build:core、validate:mihomo、build、site:build、validate:repo、typecheck、lint、vet、npm test 通过，含 286 个前端与工具链用例、两套 Go 测试、25 种出站和混合订阅。真实内核配合本地 CONNECT 夹具，TestLiveOpenAIWaitingSample 在旧路径失败，新路径通过。相关 go test -race 通过，Swift 隔离偏好事务、授权管道复用和取消、产品隔离联调通过。本地旧生成文件 native/mygo/.mygo/smoke.ts 导致格式检查报错，未修改该忽略文件。git checkout-index 导出的干净树 npm run format:check 通过。
- 双端实窗及 Windows 安装检查以同一提交的 Validate 为准。个人设备授权弹窗次数、真实网络接管和长期 ChatGPT 会话待验。未改机器网络、登录项、生产 Worker、稳定标签或更新源。
- 补测 37f5d54 的 Mac 内核。在库外用 go test -overlay 扩展 TestLiveOpenAIWaitingSample，本地上游吞掉第一次 TLS 握手，10.12 秒后客户端收到 EOF，确认 DNS 清理完成。应用发起第二次 CONNECT，经回环 TLS 收到预期回复，总共两次连接。
- [首次 Validate](https://github.com/fishknowsss/YouYu/actions/runs/50408824523) 的 Mac 和独立 Windows PowerShell 5.1 通过。Windows 受限令牌下首装 7455 ms，第二次 629 ms，回退通过。卸载等待 11.53 秒未启动，应用保留。实窗首轮重开建窗 6 ms 后仍未显示，取不到文档，WebView2 退出也报错。相同产物原令牌安装、卸载和产品重开通过，无法确认两个故障是否同源。区分卸载就绪超时与创建失败，测量卸载交接耗时，慢窗口复用已有探测标明阶段，保留原时限、并行度与所有断言。

## 2026-12-18，2.0.0 双端正式发布

[PR #32](https://github.com/fishknowsss/YouYu/pull/32) 合入后的正式构建与公开标签 v2.0.0 指向 `efc36588518531acf6a46914cf0922e6f64c4e79`。两条临时修复分支已核对并清理。官网同步在此提交之后合入，正式标签和发布文件保持不变。

- [主线 Validate](https://github.com/fishknowsss/YouYu/actions/runs/50291739097) 首次通过 Windows、macOS 和 PowerShell 5.1 三项。两端真实内核校验 25 种出站、混合订阅、首次加载与更新。两端各重开窗口 10 次，托管 Windows 平均 210 ms、最慢 387 ms，托管 Mac 平均 2629 ms、最慢 2910 ms。以上为虚拟机数据。
- [第一次构建](https://github.com/fishknowsss/YouYu/actions/runs/50293372115) 在 hdiutil 制作 DMG 时报告 Resource busy，未进入提权步骤。换全新 GitHub macos-15 临时机，从相同提交执行完整 [Check Mac TUN](https://github.com/fishknowsss/YouYu/actions/runs/50293916426) 通过。测试调用端使用与本次应用构建逐字节相同的服务和内核。普通用户经授权的临时系统服务完成双向 XPC、启动、状态、utun 路由和本地 SOCKS5 数据往返，随后停止、卸载、确认服务消失和路由还原。未在个人机器上提权。该测试和标签构建为相同提交的两次独立构建。
- [Build Desktop 50294298413](https://github.com/fishknowsss/YouYu/actions/runs/50294298413) 第 1 次尝试全部通过。Windows 安装、原位替换、启动失败还原、自动交接失败恢复、卸载和实窗通过。两种令牌下 GUI 与 WebView2 四次首关自然退出 274、263、266、278 ms。Mac 分发 DMG 挂载启动、失败回退与更新归档替换通过。Windows 无商业代码签名，Mac 本地签名与强化运行时，无公证。更新签名采用项目 Ed25519 密钥。
- 唯一交付来源为 [Actions 附件 17224209488](https://github.com/fishknowsss/YouYu/actions/runs/50294298413/artifacts/17224209488)，名称 `desktop-v2.0.0-efc36588518531acf6a46914cf0922e6f64c4e79-1`，ZIP 80318945 字节，SHA256 `fbaa6e0762976e2a057eefcdde7c07d3ae3272553bc8cd22a7069a4bbb45538d`。Mac 下载原件，校验 ZIP 后按原名提取七个文件，`npm run release:verify`、`shasum -a 256 -c SHA256SUMS.txt`、`npm run release:archive`、`diff -qr release release-archive/2.0.0` 通过。另核对 DMG 和归档内应用签名、版本、服务摘要与 CDHash、隔离内核及对应源码的清单和构建脚本。Windows EXE 30478848 字节，Mac DMG 24409721 字节。
- 经用户最终确认，[Publish GitHub Release](https://github.com/fishknowsss/YouYu/actions/runs/50301941474) 于北京时间 21:12:11 发布 [v2.0.0](https://github.com/fishknowsss/YouYu/releases/tag/v2.0.0) 并设为最新稳定版，Release ID 487914334。首台托管机在上传前查询 GitHub 元数据连续收到 403，未创建草稿。确认原附件和签名无误后，在新托管机从头执行原发布任务，预检 7.29 MB/s，发布和远端验证通过。构建仍为 50294298413 第 1 次尝试，没有重新签名。两处元数据查询原来没有传递工作流令牌，本次官网同步一并修正后续版本的查询并补回归测试。不改变下载门槛。
- Mac 独立执行 `npm run release:verify:remote`，预检 0.79 MB/s，从公开地址下载全部七个附件。名称、地址、长度、GitHub 摘要、六项 SHA256、Ed25519 签名、清单原文和发布说明均与归档或确认稿一致。用本次源码的 internal/update 客户端分别访问两端 latest 入口，2.0.0 不重复提示，以较低版本号模拟检查后下载 EXE 和 Mac 更新归档，内容与归档相同。未运行旧客户端升级，未安装到个人设备。
- 官网、README 和更新说明按 site/published.json 的统一版本 2.0.0 生成。从 1.x 手动升级，保留旧 Mac 更新描述及旧 Windows 资产，不部署 Worker。合入后主线、GitHub Pages 及公网逐项复核结果见本次官网同步 PR。
- 仍未验证浏览器下载后的首次系统放行、个人设备管理员弹窗、真实用户旧档案与凭据、系统代理和登录、Windows UAC 与 TUN 驱动、混合 DPI 拔屏、物理休眠切网和断电。可能遇到首次放行或授权失败、窗口还原或网络恢复差异。不把这些项目记作通过，不重复安排人工验收。保留 1.x 原应用和档案，以便回退。

## 2026-12-18，订阅节点首次加载与连接就绪

[PR #31](https://github.com/fishknowsss/YouYu/pull/31) 双端检查通过，合并提交 `246502e1618424bd3ccc747a823b3cab514afe4d` 的[主线检查](https://github.com/fishknowsss/YouYu/actions/runs/50288467275) 中 Mac 分发包与无提权身份预检、Windows PowerShell 5.1 通过。Windows TestLiveConditionalRefresh 在启动后读到 0 个节点，该提交不打标签，独立 TUN 实测留给修复后的主线。

fix/provider-readiness 从该提交接续。macOS 27.2、Go 1.27.5、Mihomo 1.19.28，原回环夹具在 Mac 连续 60 次未复现，首个节点列表延迟 250 ms 后原内核首屏为 0 个节点，选中 COMPATIBLE。监听刚创建时只放行内核自身流量。将原提示移至初次节点和规则加载结束、进入 OnRunning 之后，避免过早恢复手选和接管系统代理。下载较慢的订阅可能需要更久才能连接，原 15 秒启动上限、取消、端口归属及认证检查不变。延迟只加在测试服务器，启动结果仍须立即包含唯一节点和正确选择。

`npm run build:core`、`npm run validate:mihomo`、`npm run build`、Mac 隔离应用内核配合 `go -C native/mygo test -tags youyucheck -race -count=1 -v ./internal/biz` 通过。25 种出站、混合配置、无效节点拒绝、延迟首载、条件刷新、外部列表更新及真实内核下载恢复均通过，无跳过。对应源码 SHA256 为 `1bb1f73b2d4b13ec2aa59234f9dcf409c8cc53ab7375aeb41567946336526e87`。双端与 TUN 提权结果按合入后的提交独立核对。

## 2026-12-18，Mac TUN 测试调用端身份

[PR #30](https://github.com/fishknowsss/YouYu/pull/30) 修订后合入 `c3bcb67e795aa6abed5faf652f4b939ebcde68ab`。[主线 Validate](https://github.com/fishknowsss/YouYu/actions/runs/50281217712) 双端和 Windows PowerShell 5.1 通过，Windows 普通安装就绪用时 5344 ms，退出 258 ms。分发安装包两次退出分别为 251、255 ms。Mac 磁盘映像启动与失败回退通过。

经用户授权在 GitHub 一次性 Mac 上单独验收提权 TUN。[首次运行](https://github.com/fishknowsss/YouYu/actions/runs/50286359864) 在授权前因服务身份不匹配退出，未测试流量。fix/mac-tun-check 从该提交接续。macOS 本机用 Go 1.27.5 对同一份分发服务和内核做无提权对照，原 `-X main.…` 传参复现失败。测试入口占用 main 包，实际被测变量属于模块导入路径。改用 go list 取得包路径后，`RUNNER_TEMP="$(mktemp -d)" bash scripts/prepare-mac-tunnel-test.sh` 通过，核对服务和内核字节、服务 SHA256、标识与 CDHash。匿名 XPC 双向拒绝测试、授权脚本隔离检查、带 youyuhosted 的 vet 和仓库检查通过。两条工作流共用无提权预检，系统服务和路由仅在获授权的独立工作流中操作。未修改正式程序或放宽校验，真实隧道以修订后的主线验收为准。个人机器的管理员弹窗和真实网络仍未测。

## 2026-12-18，Windows 首装就绪信号

[PR #29 检查通过](https://github.com/fishknowsss/YouYu/actions/runs/50273005222)，[合入后的主线](https://github.com/fishknowsss/YouYu/actions/runs/50274984620) `ec842c186d2c2fee46cdc8b6531b9ecfdc7c645b` 不能作为候选。Mac 与 PowerShell 通过，普通权限 Windows 首次安装 25 秒未收到就绪消息，含 1.5 秒退出清理共 26.51 秒。后续独立实窗和原令牌安装通过。原记录无法证明是浏览器创建、读取状态还是等待首帧所致。

fix/windows-install-ready 从该主线接续。`a6200c8e21ec8b4ee1ca52111599b2bf9a8ad062` 修正独立复现的首帧竞态。改前首个图标被替换后，绘制事件仍可误报旧页面就绪，原事件不来时新图标也无人监听。现在在图片首次赋源前声明标记，替换后只接受当前图标。安装超时记录最后一次慢启动探测的固定阶段，不记录页面内容。保留实际绘制、安装启动 25 秒、全流程 45 秒和退出 5 秒约束。Mac 上旧代码新增反例失败，修改后 8 项首帧测试、类型、lint、vet、Windows 应用与安装测试交叉编译、官网和仓库校验通过。未将本地反例直接认定为托管机超时的唯一根因。后续以新提交的双端实测为准。

[PR #30 首轮](https://github.com/fishknowsss/YouYu/actions/runs/50277074737) 首次安装、Mac 和 PowerShell 通过，Windows 专业模式休眠后重开失败。129 ms 已挂载并载入图标，178 ms 已完成第二次帧回调，2989 ms 仍未报告绘制。首版修正错误地要求图标在 AppShell 内，实际专业标题栏与 AppShell 并列，小白电源图标才在 AppShell 内。按真实结构修订测试后有 2 项失败。改为核对同一 React 根下的当前内容与图标，8 项全部通过。未改变超时、重开次数和绘制门槛。

## 2026-12-18，Mac 系统隧道独立验收入口

[PR #28](https://github.com/fishknowsss/YouYu/pull/28) 已合并至 `b3c77301f7dc9b767f37bb550fb0dec63c2b071f`，与已验收的分支文件树相同。[首次双端 Validate](https://github.com/fishknowsss/YouYu/actions/runs/50269953959) 通过，Mac 真实分发格式的 DMG 启动、失败回滚与更新归档替换通过，Windows 安装包两次关窗至 GUI 与 WebView2 退出均 265 ms。Mac 本地核验磁盘映像、展开归档、应用包、许可及声明一致，另用临时进程路径检查隔离内核替换与同尺寸篡改拒绝。[合并后主线检查](https://github.com/fishknowsss/YouYu/actions/runs/50272280829) 以 GitHub 对应提交的最终结果为准。

feature/mac-tun-check 只补充手动工作流、独立测试程序与文档。工作流不随推送、PR、合并或打标签启动，须另获授权。已在非特权临时目录复验构建步骤、XPC 调用端签名、服务和内核字节一致、普通 Mac 执行拒绝、内存回环应答和无关目标拒绝，go vet -tags youyuhosted 通过。系统提权、实际隧道、路由恢复和系统弹窗未验。普通 Validate 无论是否成功都不能替代该项。

## 2026-12-18，免费开源交付与 Mac TUN

分支 release/2.0.0，回退点为 [PR #27 主线](https://github.com/fishknowsss/YouYu/actions/runs/50154149557) `7896e535fdb6145d93bc4785e42bef86027685ec`。Mac 统一负责双端交付。以下决定取代历史记录中要求商业签名、公证或提供 PFX、P12、P8 的部分。

- `d839508` 将个人署名统一为 Fishknowsss。2.0 起自有代码和文档用 GPL-3.0-only，原创美术用 CC BY-SA 4.0，保留第三方声明与旧版许可。旧工作室名只用于读取 Windows 旧注册表，防止丢失原设备关联。
- `d143f2d` 取消证书构建。Validate 预先构建并验证实际分发格式。Windows 核实内核、应用、安装器均无 Authenticode 签名，Mac 核实本地签名和强化运行时。双端更新仍必须验 Ed25519 和 SHA256，同一次 Build Desktop 生成七个文件。官网和 README 仍下载 1.8.7 与 1.8.21。
- 复核 Mac 1.8.21 现有安装及更新归档。归档 SHA256 匹配旧更新描述，主程序、服务和内核为同团队 Apple Development 签名。原 SMAppService 及 XPC 使用团队身份，直接换成本地签名会拒绝授权。
- `2f19055311ba1d99d45d5e4db2b483c5c1d4b39b` 保留独立特权服务、XPC、固定回环转发、断开清理。授权由用户主动触发，按本次应用 CDHash 在系统启动周期内加载，重启或换版后按需重新授权。服务不注册开机项，不接受外部路径、命令、订阅或配置。双向校验标识及代码哈希，限制控制台用户，核对服务 SHA256，逐字节校验隔离内核后才运行。当前用户会话唤醒、切网和恢复不能请求新授权。
- M5 Pro、macOS 27.2、Go 1.27.5、Node 24。npm run dist:desktop 已生成本地 DMG 与更新归档，未上传。npm run build、test:payload、验收包配合 node product/check.mjs、go test -race -run '^TestTunnelIdentity$'、vet、typecheck、lint、12 项交付测试、site:build、validate:repo 通过。原生匿名 XPC 拒绝错误的主程序和服务身份，隔离脚本拒绝不符的服务摘要。五种内核篡改、真实内核回环、模拟授权取消与切网唤醒通过。未在个人设备上提权、加载服务或接管网络。
- 双端 Validate 与安装回退结果见本分支 PR。系统管理员弹窗、实际提权后的 TUN、浏览器下载后的系统安全提示、特殊硬件、休眠与真实系统代理仍须区分记录。未打标签、未发布、未切换更新源。

## 2026-12-18，Windows 连续端口冲突

[PR #27 首轮](https://github.com/fishknowsss/YouYu/actions/runs/50148995830) 对应 `0935db65131561d78889aa08960d6252d318587e`。双端冷缓存构建和协议校验通过，Mac 重开 10 次平均 2271 ms、最慢 2501 ms，图标在主界面出现时或其后 1 ms 已加载。Windows PowerShell 通过，普通 Go 测试 TestWindowsRuntimePortsBlockedUDP 失败，TCP 与 UDP 各选 16 次仍未配成，未记录具体占用者。

`b6058b95ee8829c26caa9f1462d7b842155368dc` 在 Windows 连续两个方向配对冲突后，交替使用分散的动态端口和系统选号，保留总共 32 个候选。混合代理、DNS 均须实绑同号 TCP 和 UDP，控制器仍由系统单独分配 TCP。释放全部预留后才移交，内核监听归属检查未变。Mac 选号路径不变。

本机用真实回环套接字在每个系统候选的另一协议上制造冲突，改前耗尽 32 个候选，改后 `go test -race -count=100 -run '^TestRuntimePortsBothSequencesBlocked$' ./internal/biz` 通过。真实内核的 Mac 端口归属、两项混合订阅和下载恢复竞态检查、Windows 测试交叉编译及 vet 通过。后续原生结果与精确主线提交见 [PR #27](https://github.com/fishknowsss/YouYu/pull/27)。仍缺正式签名及公证身份，不发布。

## 2026-12-18，双端缓存与原生首帧

[PR #26 双端通过](https://github.com/fishknowsss/YouYu/actions/runs/50142558028)，[合并后主线](https://github.com/fishknowsss/YouYu/actions/runs/50144619524) `f3060e368d5de205679af827c4b2cb72a4706b70` 未通过，不能作为签名候选。分支 `fix/desktop-startup` 以该提交为回退点。

- Windows 已通过 GitHub CDN 预检并命中旧 Go 缓存，另从 Go 模块代理下载 Mieru v3.34.0 时 TLS 握手超时。`2dfc365` 让 Validate 和 Build Desktop 一并用内核清单与桌面 go.sum 生成缓存键。首次填充仍须联网，保留原有来源、哈希、预检与超时，未添加重试。
- Mac 第三次重开等待首帧超时。主界面在文档计时 445 ms 挂载，499 ms 进入动画帧，1701 ms 仍未显示。`7c8786b4d3162bd71ca41773b08cb5144d22d84c` 在等待原生角色与数据期间预加载主窗图标，原生慢启动探测也要等同一帧确认，避免仅有 DOM 时提前显示。保留 WebView2 元素绘制、WebKit 解码和两帧、原生 3 秒和连续 10 次重开。仅验收包采集分段耗时。
- M5 Pro 解锁后，隔离档案配合 `YOUYU_VERIFY_HIBERNATE=1 YOUYU_MAIN_HIBERNATE_MS=150 YOUYU_VERIFY_DELIVERY=1 YOUYU_VERIFY_EXPANDED=1 YOUYU_VERIFY_APPEARANCE=1` 运行 `-verify-window`。改前重开平均 128 ms、最慢 139 ms，改后平均 130 ms、最慢 136 ms，本机未见显著提速。专业最小 885×590、小白 380×420，全屏、最大化、重载、明暗、焦点、云服务、内核恢复与 4 次桌宠释放通过。随后只修正验收日志从标题栏查找图标的位置。开发与验收包网页一致，14 项相关测试、typecheck、lint、vet 和 test:payload 通过。双端作业与精确合并提交由 Mac 在本次 PR 补记，正式签名凭据、硬件和真实系统项目仍待验。未打标签、未发布。

## 2026-12-18，Mac 主窗首帧复验

[PR #26 第三轮](https://github.com/fishknowsss/YouYu/actions/runs/50140104296) 对应 `24b0e540f4070464192abd30b2a373926808b6a1`。两端内核及混合订阅通过，Windows 两项作业通过，普通令牌首次安装启动 10264 ms，WebView2 退出 247 ms。Mac 重建第一窗 53 ms，文档内 516 ms 已有主界面，634 ms 进入动画帧，1612 ms 仍未显示，超出原生等待期限。页面可见，单靠置顶不能解决。

`9bd65cc98dff9f6ee24cba63a69c1c3a00cbbe9e` 先解码可见的标题栏或电源图标，保留两次帧回调和主窗就绪校验，原生确认后再加载玻璃着色器。基础样式正常显示，组件树和最小尺寸不变。保留 3 秒等待和连续十轮重开，另在专业模式检查装饰画布确实挂载，遵循系统辅助设置。54 项相关测试、类型、lint、vet、官网、仓库和开发包安装回退均通过。锁屏下未再尝试前台互动，双端结果和精确主线提交以 [PR #26](https://github.com/fishknowsss/YouYu/pull/26) 的后续记录为准。仍缺正式签名和公证凭据，未发布。

## 2026-12-18，WireGuard 首包时序

[PR #26 第二轮](https://github.com/fishknowsss/YouYu/actions/runs/50138010507) 对应 `ca79dd77493b6fd3b8d5c9432a09d58453d8b4f6`。Windows 两个作业通过，PowerShell 5.1 检查用时 35.67 秒。普通令牌首装主窗 18678 ms 就绪，其中创建 WebView2 后等待 16473 ms，同包覆盖 517 ms。两次自然退出分别 240 / 243 ms。冷启动仍有超时风险，不能据一次通过把问题都归因于 PowerShell。

Mac 在内核构建时首次 UDP 收发超时。本机将最后创建的节点作为首发方立即发送单个包，也能复现。该版本的用户态栈启动只向缓冲通道提交事件，WireGuard 发送线程会丢弃尚未启动的对端队列。`1b7202639d049f2d540b88aadd8cb0cb32e97479` 通过现有构建脚本在配置完成后同步调用本地用户态设备的 Up，启动出错直接返回。不等待公网对端，不操作系统 TUN。测试用最后创建的节点立即发包，保留单次发送和 5 秒限时。

- Mac 从新生成的对应源码运行 `go test -tags with_gvisor -trimpath -count=120 -failfast -run '^TestYouYuWireGuard$' ./config` 全部通过，另加 `-race -count=5` 通过。内核 41,375,874 字节，SHA256 `1f5a8c98ab0f430d2d82bed37f7c623fb39c6c4a0c50dc92eab18dc6c8b62797`。对应源码 SHA256 `d53265f447336e7b722bdf7119508d6275c0ae60e62d05c126be21c3ad807214`。
- 两种混合订阅用应用内核执行竞态检测通过，25 种出站、故意无效节点、归档往返、临时签名升级、只读 DMG 启动与失败回退通过。验收程序与开发包网页一致。本机仍锁屏，交互验收以本 PR 和合入后精确 main 的原生作业为准，双端完整证据由 Mac 记入 [PR #26](https://github.com/fishknowsss/YouYu/pull/26)。正式签名材料与真实系统测试边界见下节。

## 2026-12-18，隔离 Windows 卸载进程与桌面验收

[PR #26](https://github.com/fishknowsss/YouYu/pull/26) 的[首次验证](https://github.com/fishknowsss/YouYu/actions/runs/50133954523) 对应 `55a8c957b1caa42444e5403c11514becd24b252d`。两端内核及混合订阅通过，对应源码摘要与下节一致。Windows 内核 45,893,632 字节。Mac 十轮重开通过，创建后等首帧和页面检查，整轮平均 2673 ms、最慢 3067 ms，接近时限，保留风险。Mac 开发包安装和失败回退通过。

Windows 普通令牌安装约半秒进入 GUI 启动，25 秒内未收到就绪消息，独立验收窗也超时。原令牌两次安装时 WebView2 分别 247 / 240 ms 自然退出。三次运行中紧邻首装的 Windows PowerShell 测试耗时 23 / 37 / 54 秒，不能据此直接认定根因。把同一组真实 5.1 与映射文件自删除测试移到独立 Windows 作业并行执行，保留普通和原令牌安装、覆盖、回退及实窗，全部作业仍须通过。工作流测试 6 项通过。以本 PR 及后续精确 main 的实际结果记录候选，不使用旧失败提交。

## 2026-12-18，恢复客户端协议与双端交付复验

由 Mac 统一主导，分支 `fix/mihomo-compatibility`，回退点为 [PR #25](https://github.com/fishknowsss/YouYu/pull/25) 合并提交 `c82d9256e765a541f3b7c6e38d4b3a2248094639`。[PR 双端通过](https://github.com/fishknowsss/YouYu/actions/runs/50128080852)，[合并后双端失败](https://github.com/fishknowsss/YouYu/actions/runs/50131454456)。不把该提交作为正式签名候选。后续须以新 PR 和合并后精确 main 的 Validate 双端均通过为准，完整 SHA 和运行链接记入该 PR。

- `64eed2830ca6ffb9c62728572e174ad66ce713b2`。旧内核在 Mac 拒绝 HTTP 分别与 WireGuard、Tailscale、SSH 混合的配置。上游 v1.19.28 固定提交和压缩包摘要未变。按上游恢复 `with_gvisor`，保留全部 25 种出站类型，撤销对 7 个出站实现的删除。只裁剪 12 个服务端监听，保留本机转发、原有 TUN 默认栈、启动认证、测速、故障恢复与下载换路。修复原始及 Base64 链接列表中 Mieru 和 SOCKS5H 导致整份被拒的问题，补齐上游 Hysteria 2 Realm 别名。此处的 WireGuard 与 Tailscale 以 Mihomo 节点配置验证，不宣称支持任意分享链接。
- M5 Pro、macOS 27.2、Go 1.27.5。执行 `npm run build:core` 和 `npm run validate:mihomo`，CDN 预检 1.42 MB/s。两端 Validate 和正式构建均校验上游出站解析器摘要、配置样例与解析分支一一对应，测试全部出站共存、HTTP 与 WireGuard 及 Tailscale 混合、无效节点仍须报错。两枚临时密钥、两个本机 UDP 回环端口完成用户态 WireGuard 双向通信，无系统隧道。Mac 未签内核从 28,410,098 增至 41,375,858 字节，SHA256 `76db1c5dce1d1a0e2c978c466c407e49ceee3f25e9d034156e71bed9f0155605`。对应源码归档 SHA256 `7a7b2d8d1cea204c5d3e541b907200bd46626f9c158913197a7d631095076164`。
- `npm run build` 后用应用内核执行 `go -C native/mygo test -race -count=1 -v ./internal/biz` 86 项通过，另补跑链接列表、混合订阅和提供方相关竞态测试。HTTP、WireGuard、Tailscale、SSH 同组启动和热更新保留全部节点及手选，HTTP 回环传输成功。未连接真实 Tailscale 账号或外部协议服务。`test:payload`、`test:mac:suite` 通过，覆盖本机服务、挂载开发 DMG、原位替换、临时签名升级及失败回退。开发与验收网页一致。锁屏期间本机实窗未收到首帧，保留为未通过。未操作真实网络和档案。
- `89f5c446f04af1bac5efaac1a13df8b48a8e1868`。主线检查 Mac 第二次重开窗口创建 55 ms，等待首帧超时。Windows 普通令牌安装第一轮超时，独立实窗停留在读取状态，随后原令牌两轮 WebView2 退出 240 / 253 ms。保留失败，补充验收程序文档、挂载和帧时间，不增加正式程序工作。安装启动按正式的 25 秒约束，仍须满足 45 秒总时长和 5 秒退出检查。Mac 本地 vet、Windows 验收交叉编译和 vet 通过。
- 四个受保护环境已设定，更新密钥已核对并加密配置。缺 Windows 代码签名身份、Developer ID Application 和 Apple 公证凭据。未推版本标签、未正式签名公证、未发布、未切换官网和更新源。下方硬件和高风险事项仍未验，仅在集中授权时处理。

## 2026-12-18，云服务弹窗与后续交付

[PR #25 上次双端检查](https://github.com/fishknowsss/YouYu/actions/runs/50125654814) 对应 `a934ee9f15eb6b4d7c514390d6de82c19e6e7f1e`。两端安装、覆盖替换和失败回退通过，Mac 重开十轮最慢 2466 ms。本次在同一 PR 补充界面修复和长期协作约定。通过并合入后仍需在 `fix/mihomo-compatibility` 恢复内核客户端协议，完成双端复验后再锁定 2.0 候选。本 PR 不单独打标签。

- Mac 实窗复现启用、登记、账号、设备与配置弹窗的玻璃画布多出右侧 8 px、下方 10 px。仅限制装饰层绘制范围。短窗口让字段与标签并排，长内容保留正常滚动。原生验收覆盖以上五种状态和切换用户。M5 Pro 以隔离显示参数检查 480×320 和 450×300，再用正常尺寸 885×590 复验。实际最小尺寸仍为 885×590，沿用 1.8.21 的按显示器计算规则。
- 正常构建与验收网页一致。明暗外观、焦点、全屏、桌宠、五页、十次重开通过，平均 124 ms、最慢 133 ms。相关前端与工具测试 49 项通过。同步官网演示资源，下载地址保持原版。

## 2026-12-18，双端分发文件自动验收

沿用 [PR #25](https://github.com/fishknowsss/YouYu/pull/25) 和 `codex/windows-webview2-cold-exit`。本节与下列验收代码同一提交。主线回退点 `87b97de727d452baa1e5ac262087808de4756dd4`。由 Mac 跟踪 PR 和合并后的检查，结果及精确候选 SHA 记入 PR。后续以对应的 Build Desktop 运行和尝试号为准，Windows 无需重复接手。

- [仅补文档的上一轮](https://github.com/fishknowsss/YouYu/actions/runs/50122865573) Windows 通过，Mac 全屏通过，第二次休眠重开超时。此前托管机十轮平均 2462 ms，旧日志无法区分阻塞阶段。原验收窗口保持置顶以免遮挡导致 WebKit 暂停绘制，重建时遗漏了该设置。现在仅为验收重建窗恢复这一条件，并记录创建、可见与页面检查耗时。仍需在原 3 秒等待内通过可见、透明度、页面、焦点与脚本错误检查，连续十轮，不重试。M5 Pro 本机重新验收平均 127 ms，最慢 134 ms。无法据此断言托管机原始超时的唯一原因。
- Mac 的 `npm run test:mac:suite` 保留临时签名跨版本测试，另从只读挂载的 DMG 复制应用并真实启动，故意阻塞临时档案，核对失败后恢复原文件，再由同版本更新包完成替换并验证窗口、签名和主程序字节。开发包通过。Build Desktop 直接使用本次公证 DMG 与更新包，加验 Gatekeeper 与票据，禁止回落到开发包。
- Windows 安装验收新增同包覆盖安装成功路径，以打开的文件句柄提前固定文件身份，再验证失败回退。保留 5 秒退出检查。普通令牌加验桌宠，签名构建也检查同一安装器内嵌内容、启动与重开、登录参数、托盘和运行器原有令牌。Mac 交叉编译与 vet、工具链 35 项、lint、格式及仓库检查通过。签名包实测不能由开发包结果替代。
- 签名和发布环境按精确标签或 main 限制并要求所有者审批。正式签名、公证、跨版本真实迁移和线上下载仍未验。混合 DPI、拔屏和实际断电需对应硬件，窗口定位及异常恢复尚有残余风险。托管令牌无法证明真实 UAC 交互。实际代理、凭据、登录项、TUN、驱动或 XPC、物理休眠切网涉及系统状态，隔离替身只能验证软件路径。按发布前风险决策集中处理，不重复派发人工任务。未经最终确认不发布或切换下载地址。

## 2026-12-18，Mac 统一接管 2.0 签名与发布准备

[PR #25](https://github.com/fishknowsss/YouYu/pull/25) 从 `codex/windows-webview2-cold-exit` 的 `6799164001f51e60ceabfea88776de37eabe9d4e` 接手。[该提交的双端 Validate](https://github.com/fishknowsss/YouYu/actions/runs/50113146981) 首次通过。主线回退点为 `87b97de727d452baa1e5ac262087808de4756dd4`。本次仅补充未发布说明和交接记录。以本 PR 合并后通过双端 Validate 的精确 main 提交为候选，完整 SHA 和检查链接记在 PR。下方历史交接按当时状态保留，Windows 不再逐次接开发包。

- 审查确认首次关窗尽早回写，保留从 WM_CLOSE 开始的 5 秒验收标准。主程序退出另留 10 秒自然收尾，超时保留占用记录。端口冲突换选号协议只在 Windows 生效。Windows 实机证据见下文，托管机首装两组 WebView2 分别在 296 / 236 ms 退出。
- M5 Pro、macOS 27.2、Go 1.27.5。运行 `npm run validate:mihomo`、`npm run build`，开发与验收包网页文件一致。隔离档案 `-verify-window` 通过明暗五页、焦点、全屏及最大化切换、断核恢复和四轮桌宠释放。十轮主窗重开平均 120 ms，最慢 138 ms。以构建内核执行 `go -C native/mygo test -race -count=1 -v ./internal/biz`，85 项通过，含 GitHub 下载恢复回环。标准 CDN 预检通过。服务与临时签名安装回退、vet、工具链 34 项、官网与仓库检查通过。
- 版本和锁文件均为 2.0.0。只在隔离副本切换版本、更新记录和 README，`site:build` 与 `site:check` 通过，两处网页及 README 只指向同一版本的 EXE、DMG。正式下载仍是 Windows 1.8.7 和 macOS 1.8.21。上线前使用实际发布日期，按[发布清单](docs/release-packaging.md)核对同次构建的七个文件。
- 仍待正式签名、公证和真实包验收。获准并备齐材料后，双端固定同一标签、运行和尝试号，核对哈希后集中验证安装、1.x 迁移、更新和失败回退、冷启动与退出。Windows 加验混合 DPI、拔屏、桌宠与 WebView2，Mac 加验 Gatekeeper 和旧版兼容更新。真实凭据、代理、登录项、提权、TUN、驱动或 XPC、休眠切网及断电恢复均未在本候选验证，另获授权后安排。正式 Release、官网及旧 Mac 更新源切换等最终确认。

## 2026-12-18，Windows 内核端口配对

[PR #25](https://github.com/fishknowsss/YouYu/pull/25) 分支 `codex/windows-webview2-cold-exit`。本条与端口修复同一提交，用 `git log -1 --format=%H --diff-filter=A -- native/mygo/internal/biz/ports_windows_test.go` 定位。回退点 `0208eb3ce318d65e0001a5fe3a1780089f0f7ba1`。Windows 和 macOS 的 Validate 均通过后由 Mac 复核合并，再锁定合并后的 main 提交。

- [上轮 Windows](https://github.com/fishknowsss/YouYu/actions/runs/50091952052/job/154440221592) 四项测试在分配端口时报错。此前连续让 TCP 选端口，同号 UDP 不可用时会耗尽 32 个候选。隔离回环实绑复现了 32 次冲突，此时让 UDP 选号仍能找到可用组合。运行器未记录具体占用者。
- Windows 配对冲突后改由另一种协议选号。混合代理和 DNS 都要实际绑定同号 TCP 和 UDP，控制器单独绑定 TCP，三个端口互异。保留 32 个候选的总上限、内核监听归属校验、默认并行和全部时限。macOS 仍由 TCP 选号。
- Windows 11 x64、Go 1.27.5、内置 Mihomo 1.19.28。新增 `TestWindowsRuntimePorts` 系列覆盖连续冲突、双向耗尽及中途失败释放。用临时 Go overlay 占用 TCP 所选端口的同号 UDP，原四项带 `youyucheck` 的测试均通过。另跑七项竞态测试、`YOUYU_TEST_COVERAGE=1 npm run test:go` 两套完整测试、`npm run vet` 和隔离实窗检查，均通过。未调整系统代理、TUN、驱动或日用连接。

## 2026-12-17，Windows 全新档案首次关窗回托盘

[PR #25](https://github.com/fishknowsss/YouYu/pull/25) 分支 `codex/windows-webview2-cold-exit`，已验代码 `be4cc576c3f7f47dac5153c7b48aa9cfacb0ab49`，上轮提交 `06881205a2cd09ee268eb4aef5c85801f7f32e20`。由 Mac 接续复核和合并，基线 `87b97de727d452baa1e5ac262087808de4756dd4`。

- [上轮 Windows](https://github.com/fishknowsss/YouYu/actions/runs/50088123744/job/154426695689) 两组安装后退出均通过。另有新档案手动启动后关窗回托盘，窗口 1612 ms 销毁，5 秒仍有两个浏览器进程。本机按下节方法在手动启动的真实窗口关窗前阻塞首次偏好写入 4 秒，实际 1524 ms 才开始写，5 秒同样剩两个进程，5561 ms 自然结束。运行器的具体阻塞源没有留存。
- 全新浏览器目录的首次关窗与安装后首次关窗一样立即开始释放，已有档案与重开的窗口仍保留 1.5 秒缓冲。测试结束也走正常退出，超时保留仍在写入的隔离档案。相同 4 秒阻塞下，写入在 58 ms 开始，4123 ms 释放，JSON 完整，重开后 1830 ms 释放。正常 `test:product` 手动、登录、隐藏启动首次释放 347 / 401 / 383 ms，`test:install` 首装退出 290 ms，更新保护和回退通过。另验 5.4 秒与 14 秒阻塞均在第 5 秒判失败，前者浏览器先退，后者在主程序结束后继续保护档案，写完后 637 ms 重开。相关竞态测试、`vet` 及 `validate:repo` 通过。
- [同轮 macOS](https://github.com/fishknowsss/YouYu/actions/runs/50088123744/job/154426694944) 两档尺寸通过，切到小白模式前等待进入全屏超时。现有日志无法区分 `OnEnterFullScreen` 事件与 `IsFullScreen()` 状态，Mac 可在测试桌面按原 3 秒条件分开观测，Windows 未改全屏逻辑。

## 2026-12-17，Windows 超时后保护 WebView2 档案

[PR #25](https://github.com/fishknowsss/YouYu/pull/25) 分支 `codex/windows-webview2-cold-exit`，已验代码 `c9d6602ddc57181d17fcfba233bae7b7cf644997`，上轮回退点 `4e56577c1bf125a82d7e1f3c0d468bdaa5d84add`，基线 `87b97de727d452baa1e5ac262087808de4756dd4`。由 Mac 复核并合并，双端以合并后的同一 main 提交验收。

- 上轮让验收时限也决定了主程序何时交出档案。隔离阻塞写入 5.4 秒时，主程序在 5013 ms 退出，浏览器在 5462 ms 退出。现在从 WM_CLOSE 起 5 秒仍判超时。正式退出时主程序另用最多 10 秒等待自己的浏览器，给更新器原有的 15 秒交接预留时间。
- 建窗前在浏览器目录外记录主程序 PID 和创建时间。到期仍在写入或无法确认退出时保留记录，主程序结束。启动、安装、自动更新和卸载重新检查原进程和浏览器，仍占用则停止操作，释放后自动清除空记录。不终止浏览器、不删档案、不留轮询进程。若浏览器持续卡死，用户可保存工作后重启 Windows。
- Windows 11 26100 x64，WebView2 159.0.4402.55，Go 1.27.5。用 `go test -overlay` 临时扩展安装夹具，在 WM_CLOSE 前仅对隔离档案的 `Default/Preferences` 获取一级机会锁，等待写入请求后延迟释放，产品程序保持原样。4 秒组 4067 ms 通过。5.4 秒组在 5 秒判失败，浏览器和主程序于 5461 / 5474 ms 自然退出。14 秒组同样判失败，主程序 10063 ms 退出，重开、覆盖预检和卸载被挡住，文件与登记保留。浏览器 14058 ms 自然退出，直接重开 646 ms，重新关窗 295 ms。三组回写文件均已更新且 JSON 有效。
- `npm run test:install` 首次关窗浏览器 268 ms、主程序 281 ms，自动更新在档案占用时中止于替换前，释放后回退和重开通过。`test:product` 手动、登录、隐藏启动及 `test:window` 交付、展开、休眠十轮和桌宠四轮通过。已补超时、占用、进程号复用和异常记录回归，相关竞态测试、PowerShell 5.1 独立进程、`vet` 与 `validate:repo` 通过。

## 2026-12-17，Windows 实窗档案隔离复核

[PR #25](https://github.com/fishknowsss/YouYu/pull/25) 的 `codex/windows-webview2-cold-exit`，已验代码 `b74cb5b550c72899c61b5e2d28519422d0e36715`，回退点 `87b97de727d452baa1e5ac262087808de4756dd4`，由 Mac 收口。

- [首轮 Windows](https://github.com/fishknowsss/YouYu/actions/runs/50029664356/job/154223843456) 两组首装 315 / 234 ms，均先退浏览器。实窗首页卡在原生桥接初始化，退出时浏览器仍在运行。[Mac](https://github.com/fishknowsss/YouYu/actions/runs/50029664356/job/154223844063) 第八次重开超时。保留原有首屏、重开和退出时限。
- 实测 MyGo 直接加载运行时会写入 LOCALAPPDATA 下的 YouYu Check/WebView2，单设 WEBVIEW2_USER_DATA_FOLDER 的目标为空。Windows 实窗进程现在将两个位置统一指向本轮独立临时目录，确认成功退出后清理，浏览器超时会使验收失败。按 CI 打开交付、展开和休眠检查运行 `npm run test:window`，运行中确认缓存落在新目录，退出后残留目录为零，内核恢复及十轮重开通过。另用隔离写入阻塞 4 秒和 5.4 秒，分别按期通过和按期报错，两次在自然释放后核验偏好文件均已更新且 JSON 完整。

## 2026-12-17，Windows 安装后 WebView2 先于主程序退出

分支 `codex/windows-webview2-cold-exit`，已验代码 `06761c0a913457b254e0d5b9025a1f69eefc6cc9`，回退点 `87b97de727d452baa1e5ac262087808de4756dd4`。前一提交 `648f5deb3c47a750bd2908c909d7be240b7f2072` 解决关窗计时，以下单独验证浏览器晚退。Mac 通过本分支 PR 复核并合并，合并后以同一 main 的双端 Validate 为准。未改 macOS 退出策略。

- 关窗销毁控制器时，浏览器仍会写入偏好和会话数据。旧主程序在 1527 ms 退出，WebView2 到 1679 ms 才退出。单实例锁已提前释放，安装器也可能把主程序退出当成可接手信号。
- Windows 11 24H2、WebView2 159.0.4402.55、Go 1.27.5。对 `TestWindowsInstallLifecycle` 使用临时 Go overlay，仅在空白测试档案为 WebView2 的 `Default/Preferences` 建立空 JSON。关窗时取得文件机会锁，等浏览器请求写入后延迟 4 秒释放。旧程序在 1520 ms 退出，5 秒报 `GUI=0 WebView2=258`。它复现了[历史失败](https://github.com/fishknowsss/YouYu/actions/runs/50014477669/job/154172035087)的状态，原运行没有记录阻塞源。相同夹具修复后浏览器 4057 ms、主程序 4069 ms 退出。阻塞 5.4 秒仍在第 5 秒判失败。
- 安装或升级后的首个主窗关闭即开始回写。正常启动及重开保留 1.5 秒缓冲。Windows 最终退出只检查一次本进程的浏览器，核对父子关系、映像和创建时间，按原截止时间等自然退出再交接。未终止浏览器或更改系统策略。安装验收核对两个进程的系统退出时间、正常退出码及 WM_CLOSE 起 5 秒总时限，任一不满足即失败。
- `npm run build` 后运行 `npm run test:install` 对应的安装用例，独立档案首装挂载 5973 ms，浏览器 268 ms、主程序 281 ms，合计 283 ms。受限令牌合计 280 ms。安装后立即重开、故障回退、卸载保留档案、定向竞态检查、`npm run vet` 和 `npm run validate:repo` 通过。

## 2026-12-17，Windows 首次关窗复查

本地分支 `codex/windows-webview2-cold-exit`，基线和回退点为 [PR #24 合并提交](https://github.com/fishknowsss/YouYu/commit/87b97de727d452baa1e5ac262087808de4756dd4) `87b97de727d452baa1e5ac262087808de4756dd4`。Windows 11 24H2 26100.4061 x64、WebView2 159.0.4402.55、Go 1.27.5。以下本地改动由 Mac 统一收口。

- [52d8644 的首装故障](https://github.com/fishknowsss/YouYu/actions/runs/50014477669/job/154172035087)在主程序退出后仍有浏览器锁档。旧虚拟 HTTP 入口配合仅限测试浏览器的回环代理阻塞可复现 `GUI=0 WebView2=258`，本地文件入口在连接和 TLS 握手阻塞下分别 1670、1678 ms 退出。临时延迟首屏加载 25 秒，挂载 30544 ms，启动按 25 秒上限判失败，退出 1673 ms。慢启动本身不足以解释该次超时。[合并后 Windows 任务](https://github.com/fishknowsss/YouYu/actions/runs/50024998028/job/154207806951)首装退出 1941 ms，沿用运行器权限为 1700 ms，均为基线结果。
- 另查出 Windows 关闭事件排队和隐藏耗时曾叠加在 1500 ms 重开缓冲之前。用临时 Go overlay 在 `d.main.Hide()` 前延迟 3600 ms，运行 `YOUYU_RUN_PRODUCT=1` 下的 `go -C native/mygo test -count=1 -v -run '^TestWindowsProductProcess$/^login$' .`。旧测试从隐藏后计时，实耗 5452 ms 却报 1795 ms。改从发出 WM_CLOSE 计 5 秒后旧程序失败，剩 6 个 WebView2 进程。Windows 现从收到关闭事件计算缓冲，重复关闭不延长等待，同样夹具 3989 ms 自然释放。安装超时仍判失败，清理临时档案前先等待已跟踪的浏览器退出。
- 移除夹具，`npm run build`、`test:payload`、`test:install` 通过。普通首装 5976 ms，关窗到窗口销毁、GUI 退出、浏览器退出为 1517、1521、1680 ms。受限令牌首装退出 1671 ms。覆盖冲突、回退和卸载保护通过。`YOUYU_SAMPLE_PET=1` 下 `test:product` 五次释放 1814～1861 ms。开启扩展、外观和休眠检查的 `test:window` 通过，含键盘、真实内核恢复、桌宠释放四轮、主窗及本地存储重建十轮。定向 Go 竞态检查、`npm run vet`、`npm run validate:repo` 通过。保留 5 秒门槛，后续以含补丁的 Windows 冷机检查核对主程序退出后浏览器的耗时。

## 2026-12-17，Mac 接管与 2.0 候选验收

[PR #23](https://github.com/fishknowsss/YouYu/pull/23) 已合并，主线回退点为 `4e3bc20c4798979effba1f580a00c07a5ed12609`。[合并后的双端 Validate](https://github.com/fishknowsss/YouYu/actions/runs/50001353286) 通过。[Dependabot #103](https://github.com/fishknowsss/YouYu/security/dependabot/103) 随 Vite 7.3.8 自动转为 fixed，未手动忽略。

从 `codex/github-release-recovery` 的 `9fe2f1e84301310ed2a1a3e31b1219565ebb18d8` 接手。Mac 实窗代码为 `230b2134e1bba1b456eb6b2bd956308b0514aef4`，后续加强首帧及安装验收，沿用安装器原有 25 秒启动上限。两端只验 [PR #24](https://github.com/fishknowsss/YouYu/pull/24) 合并生成、且 [main 双端 Validate](https://github.com/fishknowsss/YouYu/actions/workflows/validate.yml?query=branch%3Amain) 通过的同一提交。完整 SHA 和运行链接由 Mac 在 PR 说明及交接消息中确认，验收期间不滚动跟随 main。下方各阶段记录按当时状态保留。

- Mac 已验真实内核回环慢下载、备用失败回退、手选接管和原节点失效恢复，公网仅执行标准 CDN 预检。明暗五页、窗口切换、焦点、断核重连与临时签名升级回退通过，证据见文末。
- Windows 收到候选后，先用同一提交的打包内核跑 `TestLiveReleaseRecovery`，用全新临时档案跑 `npm run test:install` 并回传首装分段耗时、自然退出与回退结果，再补混合 DPI、拔屏及跨屏桌宠。获准后补实际登录、手动 UAC 允许与取消、真实代理和凭据、TUN 及驱动、休眠切网和断电恢复。仅反馈实测与阻塞，代码由 Mac 统一收口。
- Mac 真实钥匙串迁移、登录项、代理、TUN / XPC、睡眠唤醒与切网仍待授权。双端复核资源与长稳记录。真实签名、公证、Gatekeeper、正式包升级和回退均未验。
- 发布阻塞。只读核对时仓库只有 GitHub Pages 环境，未见[发布规范](docs/release-packaging.md)要求的 `windows-x64`、`mac-arm64`、`desktop-update`、`desktop-release`，仓库级亦未见对应的签名机密及变量。先在受保护环境补齐签名、公证和更新凭据，验证权限与审批。正式构建、标签、统一 Release、更新源与官网切换另获授权，下载仍为 Windows 1.8.7 和 Mac 1.8.21。

## 2026-12-17，GitHub 下载恢复与双端 2.0 发布清单

Mac 接手 `codex/github-release-recovery`，实测代码 `1c8ca4f3003dbbeaf9985efb17c2f50fefaf1619`，后续仅更新本记录。基线及回退点为 [PR #23](https://github.com/fishknowsss/YouYu/pull/23) 的 `72ea7d37d3893db27b4dc6ce7a0d9c2cd3f674a3`，交接时 [该 PR 的 Validate](https://github.com/fishknowsss/YouYu/actions/runs/49994867815) 已通过，尚未合入。新分支包含其历史。Windows 交出共享代码，等 Mac 指定候选提交后只补实机验收。

- 复现与目标。Windows 11 24H2 x64，Go 1.27.5，Mihomo 1.19.28。原 `npm run release:network:preflight` 经过日用 1.x 自动节点，约 34 秒只收到 0.6～0.8 MiB，连续三次未完成。该线路能连接，原有连续拨号失败判断无法识别。日用版改为手选后原预检连过三次，本轮未写入日用配置。保持 2 MiB、单次 35 秒、最低 64 KiB/s 和原重试次数。
- 双端共用内置规则、规则模式和自动选点时，沿用已有流量采样。只对 `release-assets.githubusercontent.com` 的同一 TCP 连接连续有进度且持续低速时，按原分组与地区策略为后续连接选路。保留旧连接和主节点。下载专组连续三次拨号失败退回原线路，手动选点也恢复跟随，选择不落盘。不会接管下载器的重试，备用节点的实际带宽仍取决于网络。未运行新版或未经过它的流量不受益。
- Windows 隔离实测。`npm run build:core` 遇到 Windows 占用刚执行的内核时，改用哈希相同的未执行副本原子替换，预检、内核测试、`validate:mihomo`、`build`、`test:window`、`vet` 及仓库校验通过。以构建后的 resources 为 `YOUYU_MIHOMO_DIR` 跑 `go -C native/mygo test -race -count=1 ./internal/biz`，95 项通过。`TestLiveReleaseRecovery` 用两个回环网关和真实内核，约 20 秒切换，原传输完整，GitHub 主站与 Copilot 沿用主节点，候选越组被拒，拨号失败回退与手选接管通过。
- 真实 CDN 补验。临时夹具只给隔离测试版首条线路限速 24 KiB/s，两路均经本机原代理，TLS 透传。首轮预检通过，因先多一次连接，夹具的单次慢连接断言失败。原样复跑，2.71 秒发起限速连接，37.73 秒原脚本重试走备用，0.08 MB/s 完成，其他域名换路 0 次。常规构建预检 0.10 MB/s。临时联网夹具不入库，仓库回归只用回环。

### 交付顺序

1. Mac 先处理 #23 并复核 Dependabot #103。保护本地改动，核对新分支完整 SHA，按差异接入，避免重复引入 #23。运行 `npm ci`、`npm run build:core`、`npm run validate:mihomo` 和 `npm run build`，用打包内核复验下载恢复及 Mac 原生回归。新 PR 双端 Validate 通过后由 Mac 合并。分支推送不会触发该检查。
2. Mac 指定同一份候选代码，双方在本记录补齐实测与阻塞。Windows 剩余混合 DPI、拔屏和跨屏桌宠、实际登录与手动 UAC 允许和取消、真实代理及凭据、TUN 与驱动、休眠切网和断电恢复。Mac 对照下方“Mac 实机验收清单”复核窗口、迁移、钥匙串、代理、TUN / XPC、登录与唤醒。双方核对安装回退、资源与长稳记录。真实系统操作单独获准，缺设备或授权保留待验。
3. 按 [发布规范](docs/release-packaging.md) 核对两端版本、说明和站点，运行 `site:build` 与 `validate:repo`。发布前实机项完成，经授权且精确 main 提交 Validate 全绿，才对同一提交推 `v2.0.0`。Build Desktop 同一运行同一尝试产出双端签名包、更新描述、对应源码和校验清单。核验 Windows 签名、Mac 公证与 Gatekeeper、双端正式升级和回退，执行 `release:verify`、`release:archive`。任何阻塞未清不发布。
4. 获准后由 Mac 手动执行 Publish GitHub Release，单一 Release 共七个文件。通过 `release:verify:remote` 后按授权同步 README、CHANGELOG 与官网，核对线上两端下载和更新路径，保留 1.x 回退档案。旧 Mac 更新源另行授权。以标签、提交、构建运行、Release 链接和双端验收结果记录结案。

## 2026-12-17，Windows WebView2 退出修复及 Vite 安全更新交接

交接分支 `codex/windows-webview2-natural-exit`，最新实测代码提交 `324e5ad9b2b1ef3920eafeec67b779a9ab237a9c`，后续仅更新本记录。WebView2 修复提交 `5e3f37ed2043fc42b85fef2399826a99221ae232`，Vite 升级前回退点 `005b0c368fce287b264c169602b59c1c01ffb730`，分支基线为 `main` 的 `dc4876898208c0624a964d5591917c62d69f2d4d`。请 Mac 核对分支，执行 `npm ci`，复核共享构建与 macOS 窗口加载，确认 PR 双端 Validate 通过后合并并复查 Dependabot #103。Windows 等待反馈，发布前继续完成余项。

- [Dependabot #103](https://github.com/fishknowsss/YouYu/security/dependabot/103) 涉及对外开放的 Vite 开发服务器。原有开发依赖 7.3.7 已升级至 [7.3.8](https://github.com/advisories/GHSA-p4f5-76q4-ffq7)，其余锁定版本不变。本机检查时无 Vite 开发服务及 5173 监听，项目仍只绑定回环地址。合并前 GitHub 默认分支仍使用旧版。
- Windows 重新安装后核对 Vite CLI 和依赖树均为 7.3.8。`npm audit` 报告 0 个已知漏洞，类型检查、230 个渲染层测试、仓库校验通过。GitHub CDN 预检超时，本次使用上轮已核验的完整本地开发内核缓存，通过原有源码与哈希检查，未重新编译内核。`npm run build` 通过，7 个前端文件与上轮验收版 SHA-256 全部相同。`npm run test:install` 首次退出 1690 ms，回退和卸载保留档案通过。开启展开、外观和休眠检查的 `npm run test:window` 通过，含主窗重建 10 轮及桌宠释放 4 轮。

### WebView2 修复与首次验收

Windows 11 专业版 24H2 26100.4061 x64，WebView2 159.0.4402.55，Go 1.27.5，MyGo 0.6.3，Mihomo 1.19.28。普通权限，独立档案、真实窗口和内核，回环夹具。验收仍从 WM_CLOSE 发出起计 5 秒，包含隐藏、销毁和进程退出。

- 复现与定位。原安装测试首次关窗超时，`GUI=0 WebView2=258`。极简窗口首次使用 MyGo 虚拟网址约 8 秒退出，重用档案和直接打开本地文件约 1.76 秒。保持前端文件逐字节相同，旧宿主导航到 `http://mygo.localhost/` 时浏览器比 GUI 晚退 6399 ms，新宿主读本地文件只晚 139 ms，关窗起共 1673 ms。网络记录仅在前者观察到 SmartScreen 导航信誉请求。已定位应用侧触发条件，尚不能断言 WebView2 内部具体等待哪项工作。
- Windows 主窗和通知直接加载包内 `resources/web/index.html`，只允许宿主打开入口及重载，拦截网页发起的跨页导航。Vite 在 Windows 构建相对路径、单个传统脚本和样式，使用锁文件中已有的 parse5 处理 HTML 标签。保留原 CSP、系统安全检查和 macOS 加载方式。已撤掉超时终止逻辑，不干预浏览器落盘。旧开发版虚拟网址的节点排序偏好留在原存储，新入口首次可能需重新选择。未迁移或删除旧浏览器数据。
- `npm run build` 后，以基线原样编译的 `TestWindowsInstallLifecycle` 连跑 5 个新档案，首次关闭到 GUI、浏览器退出分别为 1695、1676、1707、1677、1684 ms，5 次浏览器退出码均为 0。首轮首次挂载 5912 ms，其中 5118 ms 发生在 WebView2 进程创建前，其余四轮挂载 845～909 ms。新增浏览器退出码检查后 `npm run test:install` 为 1679 ms，覆盖安装、失败回退、旧宿主重启和卸载保留档案通过。
- `YOUYU_USE_BUILT=1 YOUYU_SAMPLE_PET=1 npm run test:product` 普通、重开、登录参数和隐藏启动回收分别为 1795、1790、1793、1791 ms，单独桌宠无浏览器进程。`YOUYU_VERIFY_EXPANDED=1 YOUYU_VERIFY_HIBERNATE=1 YOUYU_VERIFY_APPEARANCE=1 npm run test:window` 验证主窗销毁重建 10 轮均能读回上轮写入，桌宠释放 4 轮，重载、权限、模式切换、键盘和真实内核恢复通过。独立实窗补验中文、空格、井号与百分号路径、阻止跳转其他文件、两窗交替关闭、新进程读取上次写入、新旧来源存储隔离，均通过。离线依赖安装、两种 Go vet、桌面竞态测试、定向格式与 ESLint、`npm run validate:repo` 通过。
- 本轮未操作日用版、系统代理、TUN、驱动或电源，未提权。此前已验独立开始菜单与登录项登记清除、跨权限唤窗及同版开发包交替覆盖回退。真实登录、手动 UAC 流程、混合 DPI 与拔屏、真实代理与凭据、TUN、休眠切网断电、正式签名升级与回退仍待验。

## 2026-12-17，Mac 收尾与合并验收

Mac 恢复主导。[PR #21](https://github.com/fishknowsss/YouYu/pull/21) 的开发分支为 `codex/youyu-2-mygo`，目标为 `main`，采用合并前的 `f29a91dd33e6651bbf4159dc906b887b2d5aaf9b` 作为主线回退点。Windows 交接 `4dace1f3c5c2dc0d5a3e236cc26e280913c133a1` 已只快进同步，[该提交双端 Validate](https://github.com/fishknowsss/YouYu/actions/runs/49941094219) 首次通过。最终合并提交与对应的 [main 检查](https://github.com/fishknowsss/YouYu/actions/workflows/validate.yml?query=branch%3Amain) 以 PR 和 GitHub 记录为准。下文按历史阶段保留。开发分支保留，不打标签或发版。

- 复核 `951922d`。Windows 按实际可见图标的绘制事件确认主窗就绪，隐藏侧栏图标不会提前触发。错误页、关闭取消、无 Element Timing 的回退和原生超时恢复仍有效。Mac 沿用图片解码和两次帧回调。未发现阻塞合并的问题。
- M5 Pro、macOS 27.2、Go 1.27.3。运行 `vitest run tests/renderer/desktopFirstPaint.test.ts`，5 项通过。用本次 Vite 构建和原生 Go overlay、独立 HOME 仅采样测试窗口。浅色、深色各冷启一次、销毁重建三次，8/8 首个可见画面都有图标和模式按钮，无白闪或默认按钮框选，桌宠首帧透明。重建至首帧 115 至 138 ms。未操作日用程序或真实系统设置。
- Windows 发布前仍未验，由 Windows 补齐混合 DPI 双屏、拔屏和跨屏桌宠，真实开始菜单、登录项、UAC 允许与取消、混合权限唤窗及更新，真实代理与凭据、TUN 及驱动、休眠切网与断电恢复、正式签名升级和回退。以上保留为发布前验收项，本次合并不以其为前提。涉及真实系统配置、提权、驱动和正式签名另获授权。

## 2026-12-17，Windows 首帧修复复验通过，交还 Mac

`codex/youyu-2-mygo` 的修复提交为 `951922d006292c30108877e90cb4f622fadc2b39`，回退点为 `b8145a2293de1f840cd1d43ec924c973a4c19419`。本次交接提交仅更新 LOG.md。Mac 继续主导，按 [PR #21](https://github.com/fishknowsss/YouYu/pull/21) 最新头提交核对双平台 Validate、复核剩余验收并负责最终合并。Windows 停止改动。未合并、发布或部署。

Windows 11 专业版 24H2 26100.4061 x64，单屏 1920×1080，100%，WebView2 159.0.4402.55，Go 1.27.5，Mihomo 1.19.28。普通权限，独立档案、临时登记和回环服务。

- 原版小白模式冷启动和重建 6/6 先露空窗。关闭桌宠组从可见窗口轮廓到图标约 169、91、73 ms。目标是首个可辨画面包含图标和模式按钮，保持初始焦点、提前关闭和安装确认行为。仅等待图片解码和两次动画帧仍会早于 WebView2 实际显示。最终保留原生开窗流程，Windows 用 Element Timing 观察小白连接图标或专业标题栏图标，收到绘制通知再报告就绪。保留错误页、无此能力时的绘制等待和既有超时恢复。
- `npm run build` 后在单色底窗前打开实际开发包，按 PID 和主窗客户区逐帧采样，核对底色首次改变前后的图像。桌宠关、开各用一份新档案，每组冷启一次，关闭至窗口销毁再唤回两次。6/6 首个可见画面已有图标和按钮，无空窗或自动框选，Tab 依次贴合模式按钮和图标。另用键盘切到专业模式，重建首帧已有标题、导航和正文。
- `YOUYU_USE_BUILT=1` 下运行 `npm run test:product`（含 `YOUYU_SAMPLE_PET=1`）。普通冷启 605 ms，重开 424 ms。登录标记启动时无 WebView2，首次唤窗 576 ms，立即关窗后 1789 ms 回收，全部计时样本最慢 1796 ms。单独桌宠仅一个进程。`npm run test:window` 打开 `YOUYU_VERIFY_EXPANDED`、`YOUYU_VERIFY_APPEARANCE` 和 `YOUYU_VERIFY_HIBERNATE` 后通过明暗、全屏与最大化切换、重载、真实内核断开重连、桌宠释放四轮、主窗重建十轮。小白和专业内容尺寸为 380×420、900×600，重建平均 157 ms，最慢 384 ms。
- `npm run test:install` 主窗就绪 822 ms，关闭至 GUI 和 WebView2 退出 1667 ms。安装确认、启动失败回退、原文件与登记恢复、旧宿主重启、卸载保留档案通过。前端首帧和错误边界 9 项、类型、相关文件 lint 和格式、官网构建无差异及仓库检查通过。
- 上述回退点另验过含中文和空格的 161 字符路径、临时快捷方式、两个 2.0.0 开发包覆盖安装、桌宠透明命中与同屏全屏避让。控制 TCP、混合 TCP、DNS UDP 分别占用均未误连，重试后真实回环转发成功。强制结束隔离宿主后内核 8 ms 退出，无残留监听。其余项目未重复。
- 待验混合 DPI 双屏、拔屏及跨屏桌宠。真实开始菜单、登录项、UAC 允许与取消、混合权限唤窗及更新、真实代理和凭据、TUN 及驱动、物理休眠切网断电、正式签名升级回退留给获授权的专用环境。此轮未在 Mac 实机复验。

## 2026-12-17，Mac 主导，等待 Windows 实机反馈

沿用 `codex/youyu-2-mygo` 和指向 `main` 的[草稿 PR #21](https://github.com/fishknowsss/YouYu/pull/21)。Mac 继续主导共享开发，暂停改动等待 Windows 实机反馈。Windows 先保护本机工作区，核实 origin 指向 fishknowsss/YouYu，按交接消息的完整 SHA 只快进同步。下方 Windows 旧交接仅代表当时的状态。

- 最新代码 `ca2b3cbd9f66600e88a07edf09a9b0f0c54b38c0`。Mac 首帧与初始焦点已实测。Windows 默认普通启动，也支持右键“以管理员身份运行”。安装、更新和卸载沿用当前用户，不再要求切换权限。交接提交及双端 Validate 结果见 [PR #21](https://github.com/fishknowsss/YouYu/pull/21/checks)。前一回退点 `c93d99b` 的[双平台 Validate](https://github.com/fishknowsss/YouYu/actions/runs/49885882654) 已通过。Windows 交出点 `e12ed39`，保留 `main` 的 `f29a91d`、`v1.8.7` 和 `mac-v1.8.21`。下表列出各回退点的完整提交。
- M5 Pro 已验明暗五页、双屏、全屏、原生桌宠、通知、内容进程恢复、真实内核转发与退出、旧账本往返、临时签名升级回退和三小时回环。macOS 15 托管机复核小屏全屏还原。Windows 托管机采用普通权限和已有管理员权限两种方式，在独立临时目录验证实窗、安装、升级失败回退和卸载。详见文末。

Windows 补验三项。使用临时目录和回环夹具，反馈系统版本、缩放、步骤及脱敏实测结果。

1. `4c4a6c3`、`1d2fdb4`、`89ccf6a`、`9212e42`、`666aa52`。隔离安装到含空格的长路径，检查开始菜单、双击不请求提权及回退。登录启动标记后首次唤窗立即关闭，记录冷启动耗时和 WebView2 是否在 5 秒内回收。另获授权后检查右键以管理员身份运行、UAC 取消和允许、两种权限交替唤窗，确认无需手动切换权限即可连接和安装更新。
2. `269cadf`、`0ea2b22`、`cc0a120`、`bd49f6a`、`ca2b3cb`。观察首启与重建是否闪白或自动框选，按 Tab 核对焦点贴合控件和图标。混合 DPI 双屏间拖动后拔屏，切换全屏、最大化和两种模式，核对位置、最小尺寸、桌宠透明区命中及避让。
3. `ba277fd`。端口占用时不误连，断核后能重连，结束测试宿主不遗留内核。Windows 仍用作业对象，`b331a55` 的生命周期管道仅用于 Mac。另获授权后在专用机测试物理休眠、切网和断电，确认手改代理不被覆盖、恢复失败可重试。

托管验证只沿用测试机已有权限或降为普通权限，不主动提权。真实系统代理、登录项、UAC、TUN、XPC、系统凭据、签名安装与正式更新需另获授权。保持未合并、未发版、未部署，稳定版和生产配置不变。

## Windows 阶段收尾，Mac 经 GitHub 接手（2026-12-16）

接续 [fishknowsss/YouYu 的 codex/youyu-2-mygo 分支](https://github.com/fishknowsss/YouYu/tree/codex/youyu-2-mygo)。Windows 已完成本轮隔离验收，停止新增开发和性能优化，等待 Mac 反馈。2.0 尚未通过双端正式交付验收。下方历史记录中的本地分支、未推送和离线包说明仅反映当时状态。

| 交接对象 | 本轮状态 |
| --- | --- |
| Windows 收尾 | 两端共用 MyGo、Go 业务和 React 界面。Windows 原生实现、迁移、回退、四项修复和两项指定回归已在下述范围内验证。Windows 负责后续 Windows 实机验收和共享问题修复 |
| Mac 接手 | 在同一分支完成 Apple Silicon 原生构建与适配，对照稳定版核对视觉和交互，优先复跑下表场景。实机结果、偏差和需要 Windows 协作的事项写回本文件 |
| 接续提交 | 交接前的验收记录为 `f1c69044f0a70a17d752e1dc48fe592df76ad63c`。紧随其后的本次交接提交仅修改 AGENTS.md 与 LOG.md。以交接消息中核实的 40 位提交号核对 GitHub 分支，勿退回前一提交 |
| 保留基线 | `main` 与 `origin/main` 均为 `f29a91dd33e6651bbf4159dc906b887b2d5aaf9b`。原标签 `v1.8.7` 指向 `feabb25a1bed8a4bb1d4bf23eb60b2d8697b8bdb`，`mac-v1.8.21` 指向 `2318556d326b0c1e575cba4b1c5c3bb50f80bf97`。保留原安装包及旧用户档案 |

### Windows 已完成的修复和回归

故障复现基线为 `2f35e5e`。以下均使用隔离档案和回环服务，涉及转发的路径使用真实 Mihomo。自动切换计时从同组第三次最终 TCP 失败到新 HTTP 请求读完正确响应，不含故障累积时间及公网延迟。

| 验收项 | 状态 | 通过条件 |
| --- | --- | --- |
| 1 小白模式停止时换订阅启动 | 通过，含重开档案、内核与窗口 | 无效地址、下载失败后保留原订阅、模式、策略和选点，重启后真实转发可用 |
| 2 已连接时开启云服务 | 通过，两种失败均已验证窗口、授权与转发 | 匹配缓存的订阅返回 503 或无效内容时明确失败，不能误报已同步，原本地授权与连接保持可用 |
| 3 登记后无匹配缓存且云配置不可用 | 通过，真实窗口操作和内核均已验证 | 提示明确，由用户选择停用云服务后继续本地使用，不静默绕过托管规则 |
| 4 本机流量主档损坏或缺失 | 通过，含损坏与缺失时窗口启动、增量一致性、原件留存及无法恢复时的原生提示 | 区分首次使用，保留异常原件，从可靠备份恢复且增量不丢不重，无法安全恢复时给出可执行提示 |
| 指定回归 | 两项真实内核和窗口均通过 | 运行中订阅失败回滚、同内容更换地址，使用隔离数据、回环服务、真实内核和 Windows 窗口 |
| 自动切换恢复耗时 | 通过，9.710 秒降至 12 / 11 / 35 毫秒，达到 3 秒目标，已停止优化 | 从满足故障条件到新请求成功，真实内核和回环目标，不主动 Flush 或刷新。存在明显等待才改并对比，保留防误切、手选优先、健康长连接及低空闲开销 |
| Windows 端到端 | 隔离验收通过，实体环境与正式签名部分待验 | 按 AGENTS.md 核对启动、窗口、连接恢复、数据、安装更新与回退、资源和长稳，区分真实系统与隔离适配 |
| Mac 实机 | 待 Mac 接手 | Windows 仅完成 Darwin arm64 内核和 Go 层交叉构建检查。Swift、Objective-C、原生链接、实际界面与权限待实机验证 |

本次授权仅允许将上述开发分支推送至 GitHub。保持 main、标签、稳定版下载和生产环境不变，不合并、不发布、不部署。未授权接管真实系统网络、操作用户档案、提权或签发正式版本。

### Windows 验收与剩余风险

本轮产品代码基线 d5ce166，Windows 更新交接用例截至 1f929c0。其后仅更新验收和接续记录。详细复现与各次构建的范围见本日志末尾。已通过仅指下列隔离条件。

| 项目 | 状态 | 实测范围或待办 |
| --- | --- | --- |
| 普通程序与窗口 | 通过 | Windows x64 单屏。普通入口、登录参数与第二实例、窗口最小尺寸和重载、两种模式、五个页面、键盘、授权入口、明暗、辅助窗权限、隐藏释放、桌宠显示和关闭。历史版本另实测过窗口崩溃恢复、透明区命中与拖动 |
| 核心网络与恢复 | 隔离通过 | 单份真实内核，回环转发、错误内容、503、取消、端口冲突、退出恢复、自动选点、手选覆盖、健康连接保留。隔离 HKCU 的代理归属、恢复失败仍保留内核、断网和重绑事件、调用休眠唤醒处理均通过。端口冲突按当前超时返回，见下文 |
| 迁移与可选云服务 | 隔离通过 | 旧版多通道、订阅和档案迁移、旧程序占用、身份保护、停止与继续、用量与待报编号、缺失和损坏恢复、停用取消。已核对停用时取消在途请求以及本机用量与账号分账。云端为回环夹具，未接生产账号 |
| 安装、更新和回退 | 隔离通过，正式链路阻塞 | 未签名开发 GUI 与临时目录、快捷方式和注册项，安装、运行冲突、升级交接失败、回退重开和卸载。回环 TLS 用测试密钥分开验签，未跑正式证书或生产更新通道 |
| 启动、内存、CPU 和稳定性 | 已实测，保留观察项 | 见本次开发包、普通程序及后台样本。冷启动偶发长等待及首次唤窗即关闭后 WebView2 回收慢仍需在签名构建观察。当前内核 3 小时回环转发 721 / 721 成功，平均工作集合计 65.95 MiB，无 WebView2 留驻。内核句柄从 188 升至 199，保留观察 |
| 物理场景 | 待验 | 多屏混合 DPI、全屏切换与屏幕移除、整机睡眠唤醒、真实切网、断电与持续长时负载需专用设备或窗口。模拟事件和交叉编译不算通过 |
| 受限操作 | 阻塞 | 需获准使用隔离 Windows 测试机才能接管真实 WinINET、登录项、UAC、TUN 和驱动，覆盖用户拒绝、断电恢复及与旧稳定版来回切换。签名、生产更新与远端工作流须另获授权 |

### Mac 从 GitHub 接续

先在 Mac 的 YouYu 仓库确认 origin 指向 `fishknowsss/YouYu`，保护本机改动、未跟踪文件及私有资料。只取开发分支，不依赖 Windows 本机的 .cache、离线包或私有订阅。检查远端提交和最后一笔文档变更。

```sh
git status --short --branch
branch=codex/youyu-2-mygo
git fetch --no-tags --no-prune --no-recurse-submodules origin "refs/heads/${branch}:refs/remotes/origin/${branch}"
git ls-remote --exit-code origin "refs/heads/$branch"
git rev-parse "refs/remotes/origin/$branch"
git show -1 --format='%H %P' --name-only "origin/$branch"
git branch -vv --list "$branch"
```

确认输出的提交与交接消息一致，父提交为 `f1c6904`，工作区干净后继续。若远端已前进，先核对新增提交和最新交接记录。仅当本机没有同名分支时执行下列命令。

```sh
git switch --no-overwrite-ignore --track -c "$branch" "origin/$branch"
git rev-parse HEAD
git status --short --branch
```

已有同名分支时，先用 `git rev-list --left-right --count "$branch...origin/$branch"` 比较本地独有和远端独有提交。两数均为零可直接切到该分支。仅落后时只快进该开发分支。本地有独有提交或文件冲突时先保留差异并协调，不重置、不覆盖、不动 main。切换后再次核对 HEAD。

### Mac 实机验收清单

1. 使用 Apple Silicon、macOS 14 或以上、Xcode 命令行工具、Node 24 和 Go 1.27.5。核对依赖及精简内核来源，执行下方命令。`npm run dev` 会读取实际资料，请使用验收入口。在实机核对 Swift、Objective-C、AppKit、WKWebView 和原生辅助进程。与 Windows 共享同一份 Go 业务、React 组件及测试。
2. 对照 `mac-v1.8.21` 的小白和专业模式，逐页核对尺寸、布局、玻璃材质、明暗、缩放、动画及减少动态效果。验证专业模式左下角连点版本号 7 次是唯一管理入口，外部没有同步按钮，云订阅失败时不误报，托管配置不可用时须明确停用云服务才转本机连接。确认通知、菜单栏、快捷键、全屏和 Spaces、桌宠跨屏与关闭释放。
3. 使用隔离档案复跑本阶段四项修复、两项订阅回归和自动切换自然计时。检查旧 Mac 订阅和钥匙串身份、待报批次以及本地增量在迁移、回退、重入后不丢不重。确认未授权时不创建真实凭据，不访问云端，保留更新能力。
4. 仅在获准的专用环境核验登录项、系统代理多网络服务、真实权限拒绝与允许、TUN / XPC、切网、睡眠唤醒及异常恢复。测试临时签名的更新、拒绝和回退后，再独立验收 Developer ID、公证、Gatekeeper、安装与签名包升级。记录包体、启动、主窗及后台进程树、桌宠开关、CPU 和长稳。
5. 在本文件顶部更新当前状态，末尾记录提交、机型、系统版本、命令、实测结果、阻塞和复现步骤。共享问题附脱敏证据和影响范围，先与 Windows 确认分工。本次授权不延伸到后续推送、合并或线上操作。

### Mac 隔离验收命令

按顺序执行。首次构建精简内核会自行预检网络。竞态测试生成普通应用，真实窗口测试生成验收应用，最后的 Mac 套件复用两者。

```sh
npm ci
go -C native/mygo mod download
go -C native/mygo mod verify
npm run build:core
npm run validate:mihomo
npm run test:race
YOUYU_TEST_COVERAGE=1 npm test
npm run test:payload
YOUYU_USE_BUILT=1 YOUYU_VERIFY_DELIVERY=1 YOUYU_VERIFY_HIBERNATE=1 npm run test:window
YOUYU_USE_BUILT=1 npm run test:mac:suite
```

窗口用例可另选 YOUYU_VERIFY_DELIVERY=missing 复核缺失主档，YOUYU_VERIFY_LARGE_NODES=1 覆盖 4096 节点。验收版 -verify-live-network 会改系统网络，本次未获授权，不运行。

## 2026-12-16，Windows PC 启动

- 同步前 main 工作区干净。git fetch 后核对合并基线和新增路径，使用仅快进且禁止覆盖忽略文件的方式，从 feabb25 前进 18 个提交到 f29a91dd33e6651bbf4159dc906b887b2d5aaf9b。远端只有 main。当前开发分支 codex/youyu-2-mygo，仅在本地。未推送、未发布、未修改生产。
- 已核对回退点。Windows v1.8.7 指向 feabb25，mac-v1.8.21 指向 2318556。后者的 native/mygo 与同步后的 main 一致。稳定包、下载及生产更新源在 2.0 验收前保持可用。
- 本机有 WebView2 158.0.4370.61 和 Node 24.14.0。系统 PATH 未含 Go，使用官方大小及 SHA256 验证后的 Go 1.27.5，解压到忽略的 .cache/go，本机命令在当前进程 PATH 前加该目录下的 bin。基线 go -C native/mygo test ./... 通过三个包。修复 audit.mjs 路径分隔符后，原清单覆盖 25 个领域、67 个 Windows 主进程文件、32 项主窗 API。基线 validate:repo、validate:mihomo 和 MyGo 前端类型检查通过。
- 旧 Windows 依赖 Electron，Mac 已在 MyGo 进程内使用 Go。原生目录还有早期模拟内核、仅 Darwin 启用的样式和切窗、按源文件文本替换 React 的构建逻辑，以及在非 Mac 平台空缺的系统适配。登记检查涉及首屏、内核启动、测速、订阅刷新、云配置及上报。已开始按产品要求拆分。

## 决策与交接

- 长期只用 main。MyGo + Go + React 共用业务、界面、数据模型和测试。保留 Windows 的网络恢复、权限、可回退更新等特性，按 Mac 产品布局、玻璃材质、动效和交互统一实现。退役 Electron、产品内 Node.js、过渡实现和重复文档。每端只带一份可离线启动的精简内核。
- 云服务默认关闭。专业模式侧栏底部版本号连点 7 次打开唯一管理弹窗。登记、身份和设备、同步、流量上报、通知都在该模块内管理。关闭时本机配置和统计独立，更新不受影响。新旧档案隔离，旧身份、订阅、历史累计和待报批次须验证导入、重入和回退。
- 2.0 统一版本和 Release。只交付 Windows x64、macOS Apple Silicon 两个全功能空订阅版本，废止 in、no 和私有双包。桌宠开关替代独立通道，关闭须释放资源。中间开发以运行原生程序和测试为主。
- Windows 负责公共实现与 Windows 原生适配，Mac 负责原生差异、逐页视觉和实机回归。每次交接先核对提交与可用文件。此工作区未推送前，另一台机器无法从 GitHub 取得这些改动。

## 验收账本

| 项目 | 实测或待验 |
| --- | --- |
| 共享实现、功能保真 | 核对两端业务与窗口权限，对照原 25 项领域，验证移除过渡代码后的真实行为 |
| 云服务与数据 | 验证关闭时零云请求、停用取消、旧身份与本机数据隔离、配置归属、批次确认、异常恢复和回退 |
| Windows | 实测 WebView2、DPI、辅助窗口、托盘、内核、网络与原生权限边界，区分隔离测试与系统接管 |
| Mac | Apple Silicon 上复核 WKWebView、视觉、菜单栏、钥匙串、登录项、系统代理、TUN、睡眠唤醒、签名升级和回退 |
| 交付 | 安装、更新、失败回退、验签、哈希、单内核及空订阅检查。实测两端包体、启动、内存、CPU、休眠和长稳。正式发布需单独授权 |

## 2026-12-16，Windows 首轮实测

- 将 Mac 的主窗、导航、材质、按钮、节点排序与测速、桌宠、深色样式迁入 src/renderer/desktop 和已有 React 页面，保留 Windows 的节点筛选。桌面与官网不再按源码字符串改写 React。根 package.json 使用开发版 2.0.0，官网发布快照独立指向已发布的两端稳定版。
- 主程序去掉启动登记。云模块独立偏好、会话、后台周期、身份缓存、上报账本，关闭时使用本机设置和本机统计。更新独立。真实 WebView2 的 node native/mygo/product/windows.mjs check 已通过小白首屏、主窗权限、切换模式、版本号连点、开关和登记、五页、更新及焦点。登记与同步只访问隔离本机服务。hibernate 检查 10 次重开，平均 142 ms，最长 265 ms。这是隐藏释放，尚未验证真实系统睡眠。
- Windows 接入 DPAPI、WinINET 代理字段恢复、网络路由监听和作业对象。go -C native/mygo vet ./... 通过。Go 1.27.5 配 MinGW 16.2 的 go -C native/mygo test -race -count=1 ./internal/biz 通过。Windows 用独立临时注册表键覆盖原值缺失、类型保留、用户接管与重试，不触发系统代理。杀死测试父进程后子进程退出，网络通知处理器释放，DPAPI 加解密和损坏保护通过。
- 固定 Mihomo v1.19.28 源码及 SHA256，沿用 Mac 精简规则在 Windows x64 构建。原内核 47,898,112 B，精简后 31,889,408 B。两次独立测试的启动含配置校验分别为 331 ms、639 ms，后者含运行时哈希检查，单次数据不能用于判断性能优劣。将 YOUYU_MIHOMO_DIR 指向 native/mygo/.cache/windows/resources 的绝对路径并运行 go -C native/mygo test -count=1 -v -run Windows ./internal/biz。真实内核仅走回环订阅与 HTTP，节点切换、控制器拒绝未授权请求、调用睡眠与唤醒处理、恢复失败保持连接、重试退出均通过。
- 下步核对旧用户迁移、切换身份与流量重放，继续退休临时实现和历史渠道。Windows 真实代理接管、提权 TUN、系统睡眠、正式安装更新和 Mac 实机仍待验。当前无发布动作。

## 2026-12-16，旧数据隔离与真实进程

- 4e6cb97 是本地首个共享界面与原生运行检查点。移除早期模拟内核、预览启动器和重写 React 的入口。正式构建不编译验收命令及测试用服务。旧版几何策略保留为 Windows v1.8.7 参照向量。前端模拟接口仅供官网体验和测试。
- 首次运行在独立 v2 目录原子导入，保留旧档原件。覆盖旧设置、设备标识、身份、受保护的待验证凭据、节点、桌宠、统计与待报批次。Go 普通测试、youyucheck 构建测试和竞态测试通过。迁移测试覆盖重入、历史数据、日志去重、损坏、未来格式和落盘失败。停用能取消正在执行的云请求，账号数据不覆盖本地设置。未操作使用中的旧客户端或用户数据。
- Windows x64 运行 node native/mygo/product/windows.mjs build 后，设置 YOUYU_RUN_PRODUCT=1，执行 go -C native/mygo test -count=1 -v -run "^TestWindowsProductProcess$" .。新临时档案、桌宠关闭、未连接，按进程树取样，CPU 按一个逻辑核为 100%，工作集相加会重复计算共享页。30 秒前台样本主窗 396 × 429，377 ms 可见，7 进程，工作集合计 399.8 MiB，私有提交 231.5 MiB，CPU 1.15%。隐藏 30 秒剩主进程，46.5 MiB、60.2 MiB、0.00%，二次启动 313 ms 唤回。测试将隐藏释放等待设为 300 ms。该轮强制退出后的 WebView 档案清理失败。改为先关闭窗口、实测最后一个 WebView 消失再退出，3 秒复测完整通过，首次 376 ms、唤回 314 ms，两次释放分别 647、643 ms。早期三次只剩系统临时目录下的 WebView 缓存，自动审核阻止清理。未触碰实际用户档案。短样本不能代表长稳。
- Windows 验收版 hibernate 的 10 轮重开平均 129 ms，最长 264 ms。前端旧 renderer 和 shared 测试 192 通过、27 失败，集中在原登记门禁、设置、更新及状态提示。后续按新入口迁移断言并补齐交互回归。另须解决运行中更换订阅、失败保留可用配置及取消启动。

## 2026-12-16，订阅事务和云模块交互

- 6001554 后在新服务重现并修复启动取消仍运行校验、停机刷新假成功、缓存早于内核验证写入、旧账号无待报记录却无法切换。停机刷新用真实内核校验但不启用网络，运行时向已认证控制器提交验证后的新配置。保留同一代理端口及所有权，保存失败恢复旧配置。只有启动可用先前验证的缓存。仅导入与本地地址或同一身份相符的旧缓存，拒绝无效订阅、降级重定向与超限响应。退出取消无请求编号的登记和后台作业。
- Windows 真实精简内核测试扩展到停机刷新、运行中替换节点、无效订阅、模拟保存失败、杀死专属子进程、代理记录回收、回环服务 503 后使用最近缓存。期间用真实 HTTP 转发确认可用。带 YOUYU_MIHOMO_DIR 执行 go -C native/mygo vet ./... 与 go -C native/mygo test -race -count=1 ./... 均通过。未改系统代理。
- 云弹窗切换时保留页面和草稿，禁用背景焦点，错误留在表单。两种模式统一软件更新动作及状态。node native/mygo/product/windows.mjs check 再次通过，含真实 WebView2 模态焦点、登记、停用及返回焦点。Vitest 默认并行 run tests/renderer tests/shared 通过 31 文件 220 测试。原生前端类型检查通过。全仓类型检查还有 3 条旧 Electron 主进程和 preload 不符合新契约，待退役，不补第二套接口。
- 下一步补齐 Windows 原生托盘、全屏避让、通知、TUN、故障恢复及更新交接，按旧 25 个领域建双端回归清单。未完成正式安装、实际系统接管或 Apple Silicon 实机验收。

## 2026-12-16，原生托盘、桌宠和通知

- 基于 37df504。恢复 Windows 品牌托盘、左键唤回和实际端口的 PowerShell 复制命令。使用 Windows 窗口与 DWM 边界判断桌宠同屏前台全屏，排除系统桌面、普通最大化及覆盖层，连续两次解除才恢复。手动隐藏销毁窗口并移除计时、命中区域和拖拽状态。Windows 通知跟随桌宠所在显示器，Mac 保持主屏右下角。
- 通知由 Go 根据当前已启用的身份推送，主窗休眠后依然可更新，移除了让渲染进程自行提交通知内容的权限。实际 WebView2 验证后台通知显示、停用清空、伪造通知被拒、4 次桌宠重建和释放、10 次主窗重开，平均 115 ms，最长 120 ms。命令 node native/mygo/product/windows.mjs hibernate。Go vet、带实核的 race 和 youyucheck 测试通过。全屏只完成几何、抖动、手动隐藏和桌面只读调用验证，多屏游戏、跨 DPI 与真实点击待测。
- 继续移植 Windows TUN。精简内核中的 github.com/metacubex/sing-tun v0.4.21 在 amd64 编译时嵌入驱动。核对 [Windows 管道权限](https://learn.microsoft.com/en-us/windows/win32/ipc/named-pipe-security-and-access-rights)、[服务端进程标识](https://learn.microsoft.com/en-us/windows/win32/api/winbase/nf-winbase-getnamedpipeserverprocessid) 和 [ShellExecuteEx 进程句柄](https://learn.microsoft.com/en-us/windows/win32/api/shellapi/ns-shellapi-shellexecuteinfow)。当前不执行真实提权或系统路由接管。

## 2026-12-16，Windows TUN 和启动恢复

- 基于 78f9d3a。Windows 主进程要求普通用户。仅开启 TUN 时通过同一程序请求按会话授权。主进程与辅助进程双向验证本机管道、程序、进程、会话及用户。只接收固定长度的进程号和端口，验证监听归属，锁定精简内核并校验摘要。中继使用固定配置，复用同一份内核文件。断开、父进程退出和异常回收由管道与 Job 处理。启动失败现在显示原生提示，路径和凭据不进入用户提示。
- 普通权限子进程实测握手、错误进程拒绝、取消与退出检测。真实内核验证 TUN 配置语法和监听归属，在授权边界模拟拒绝，原进程、端口、配置和 HTTP 转发保持可用，无额外订阅下载。未申请 UAC、未加载驱动或变更机器路由，尚须在隔离 Windows 实机实测允许、拒绝和断电恢复。带离线内核的 Go vet、race、test -tags youyucheck 通过。再次执行 windows.mjs hibernate，桌宠 4 轮、主窗 10 轮全部通过，重开平均 112 ms，最长 120 ms。
- 后续改用共享契约和行为用例核对 25 个旧版功能领域，优先清退 Electron 产品路径、重复分发脚本和多通道配置。修复、登录项、更新和回退须单独核验。

## 2026-12-16，双端功能清单和接口收口

- 基于 4e56297。把原 Windows 25 个领域及稳定标签对照转入 native/mygo/testdata/acceptance.json，保留原清单的精确 Git 引用。node native/mygo/audit.mjs 当前校验 53 个 Go 文件、35 项主窗 API 及通知、桌宠子集。清单只说明归类，不代表功能验收。
- 主窗入口按允许列表校验，拒绝重复或未知字段、无效请求编号、越界坐标、地址及带宽时长。云配置与本地设置分离。带宽测速纳入类型契约。更新进度合并后只推送主窗。去掉无桌宠组件和重复控件，专业设置沿用 Mac 分段布局，修复键盘焦点和全局按键冲突。前端默认并行 30 文件 218 测试通过。Go vet 和真实内核 race 通过。真实窗口 hibernate 桌宠 4 轮、主窗 10 轮，平均 116 ms、最长 119 ms。
- 旧主进程退役前已执行 Windows PowerShell 5.1 的 windowsPowerShell、updateInstallerLauncher 专项共 29 项通过。随后默认并行 npm test 共 119 文件 1159 项通过。此为删除旧 Electron 通道表和主程序前的过渡快照，仅用于对照。其后真实更新与回退须用 2.0 操作系统进程和签名更新重新验证。

## 2026-12-16，退役旧运行时与统一工程

- 基于 c87d6ef。移除 1.x 主程序、预加载、Electron 依赖和打包器、旧 PowerShell 安装器、C# 全屏探针、in / no / 团队打包命令、未使用的桌宠素材包及过渡入口。保留真实界面图集、品牌源图和平台图标。21 份历史发布摘要均有 CHANGELOG 条目，原文件可从 v1.8.7 取回。旧档案、安装包、回退标签和本地私有文件均未改动。提交后还要重写遗留发布门禁，旧标签流程此时不可用。
- npm ci 安装 275 个开发包。Node 仅参与开发、构建及隔离测试。程序包仅含 Go 应用、React 静态资源、平台文件和单份精简内核。将固定来源提升为两端清单，额外按固定顺序归档实际编译源码，带裁剪后的解析器、构建脚本及说明。经预检后 npm run build:core、validate:mihomo，Windows 精简内核与前次 SHA256 相同，31,889,408 字节。对应源码 SHA256 86cf164bab544a5293bad29fca6cc5f69c5f69935e3aa544235357f3e5d0ccf3。移除 47,898,112 字节的旧预编译副本。旧 1.x 清单仅保留在历史提交。
- 修正 Codex 恢复的进程名匹配，Windows 限 codex.exe，Mac 限 codex。对指定域名、初始 TCP 字节数、8 秒无回应、两次采样、目标消失与 30 秒冷却加入测试。按内核 hub/route/cache.go 核对 DNS 与 Fake IP 的区别。隔离控制器实测先重新采样再只关闭目标连接，最后清 DNS，真实精简内核也接受此操作。
- 根目录 npm test 38 文件 252 项及 Go 普通、youyucheck 通过。另增发布信息和工作流 3 项单测通过。npm run test:race、vet、typecheck、lint、format:check、test:coverage、validate:repo 通过。关键前端语句覆盖率 81.76%，分支 77.92%。Worker 本地 98 项、类型和 dry-run 通过。Go 两种构建的 internal/biz 测试二进制均能从 Windows 交叉编译到 darwin/arm64。无 cgo 的完整跨编译缺少 Objective-C tunnelCall，不伪造系统能力。Mac 请运行 Validate 双端流程中的 macOS 命令，实测 Swift、TUN、签名、窗口和恢复。
- 6 分钟 Windows 隔离进程采样，桌宠关闭、未连接，启动 5758 ms。前台 180 秒 7 进程，工作集 410.8 MiB、私有提交 231.9 MiB、CPU 0.37% 单核。隐藏 180 秒只剩主进程，分别为 47.2 MiB、60.0 MiB、0.00%。唤回 383 ms，释放 637 和 641 ms。新建档案复测相同程序 3 次，进程创建 33 ms、迁移完成 54 ms、可见 384 / 380 / 382 ms。之后另一次重建首启可见 5732 ms，其中 Windows 创建进程占 5323 ms，迁移 21 ms。未确定具体系统原因，不把重复启动当首次启动。无真实睡眠、长期稳定性或正式签名包数据。
- 官网从已发布记录生成两份下载入口，未切换到开发版。npm run site:build 后在本地 Chromium 检查 1600×900、1366×768、768×1024、390×844、320×640。页面无横向溢出、脚本及 HTTP 错误，主题、嵌入式节点/测试/设置切换、双击和触摸长按唤出桌宠、收回、下载入口均通过。未访问生产业务或部署。
- 下一阶段按当前用户独立安装 Windows 2.x，继续完善原生网络修复与云端热更新，统一签名 Release、自动更新、失败重开及回退。真实提权、系统接管、生产签名和发布仍未执行。

## 2026-12-16，更新性能约束与桌面数据流

- 基于 29c7df6。按用户补充，避免过度校验。业务状态改为按事件刷新，取消可见主窗每 4 秒的全量轮询。复用现有 10 秒流量采样，仅向可见主窗推送汇总，节点变化才触发全量刷新。托盘优先使用业务返回值，不再为更新字段重编解码整份快照。释放窗口只请求一次内存回收。前端计时测试覆盖连续 60 秒无额外请求、合并通知与隐藏恢复。
- 256 个节点的 YAML 从最多三次解析减到一次，生成 Mihomo 可读的 JSON，特殊非字符串键保留 YAML。Windows i5-14600KF，BenchmarkInlineSubscription 固定 50 次，原 6.564 ms、7,204,519 B、58,460 次分配，现 1.602 ms、990,292 B、16,308 次分配。只代表解析加生成。相同配置刷新跳过校验进程、全内核重读和重复缓存写入，已验证订阅可以直接交真实内核启动，实际可用才接管代理。TestWindowsMihomoLoopback 隔离回环启动 179 ms、相同内容刷新含快照 1.507 ms，授权拒绝、配置失败回退、断网恢复及端口所有权通过。保留新订阅、进程启动及提权处必要的检查。
- Windows 真实窗口，桌宠关闭、未连接，前台和隐藏各 120 秒。进程创建 5309 ms，窗口可见 5721 ms，首次进程创建耗时未解决。前台 7 进程，工作集之和 393.4 MiB、私有提交 225.9 MiB、CPU 0.43% 单核。测试隐藏等待 300 ms，640 ms 后无 WebView2 子进程，工作集 46.6 MiB、私有提交 59.3 MiB、CPU 0.00%，重开 339 ms。采样时间和系统负载不同，不能认定前台 CPU 已下降。该采样在订阅处理优化前开始，未连接代理。
- 新增共享安装内容清单与压缩、解压。构建时核对平台、版本、入口、单份精简内核、来源、网页资源、许可及无订阅。解压中直接核对目录结构，不在用户启动时逐文件验哈希。npm run test:payload 在 Windows 上用真实开发程序完成往返，压缩内容 20,618,485 B，不是分发包体。Mac 待实测。

## 2026-12-16，安装、更新和首次隐藏

- 基于 b38399e。共享 Go 更新客户端只使用公开软件通道，无登记依赖。按签名绑定目标、版本、下载地址、大小与摘要，一次下载同时写盘和计算摘要。仅分发构建注入公钥，普通开发版本不请求更新。双目标临时 Ed25519 密钥与本机 TLS 测试通过，未连生产。已实现下载后预展开、网络清理、父进程退出、同盘替换、主窗挂载确认、启动失败回退。恢复连接延迟到界面可用，原版回退也能识别记录。涉及重新提权的 TUN 保留手动连接。
- Windows 使用当前用户目录、独立卸载项、原生开始菜单快捷方式和 asInvoker 图标及版本资源。原生机制参考 [Windows 快捷方式](https://learn.microsoft.com/en-us/windows/win32/shell/links) 和 [IPersistFile](https://learn.microsoft.com/en-us/windows/win32/api/objidl/nf-objidl-ipersistfile-save)。卸载程序实测不能直接删除正在执行的映像。改为原生移动应用文件，只在卸载时启动一次系统 Windows PowerShell 5.1，持有父进程句柄，退出后删除这一份运行文件和空目录，不枚举其他文件。去除所有大小写的两个继承模块变量。实际 5.1 污染环境及临时副本测试通过，Actions 单独通过 cmd 运行。应用启动、安装和更新不依赖 PowerShell。
- 首装测试最初直接终止程序导致 WebView2 临时文件被占用。自动审批拒绝清理 %TEMP%\yi-3419236092，理由为 blocked by policy，未改用其他方式清理。改为关闭实窗，等待实际浏览器退出，再结束该测试程序的消息循环。压测用强制 150 ms 在新资料目录立即关闭会让后台浏览器继续约 6 秒，窗口和渲染进程先退出。按 [WebView2 进程事件](https://learn.microsoft.com/en-us/microsoft-edge/webview2/concepts/process-related-events) 区分窗口销毁和浏览器退出。正式隐藏等待从 20 秒降至 1.5 秒，只有验收模式会读压测参数。补上动画进行中失去隐藏计时的问题。启动即关，仍在原 5 秒预算内，第一次关闭后 1773 / 1780 ms 确认 WebView2 进程退出。
- npm run test:install 以实际 Windows 开发程序和临时目录、快捷方式、HKCU 临时键验证，包含单实例、已运行冲突、无法打开资料时还原同一文件、保护未知文件、保留旧资料，以及替换成可自测的卸载映像后清理程序文件。首次新未签名进程看到 6313 ms 就绪，随后相同文件 601 / 604 ms。未操作真实用户的卸载、登录项或代理。npm test 默认并行 39 文件 256 项及 Go 两组通过，npm run vet 通过。Darwin ARM64 下业务、安装、更新及清单包交叉构建通过，系统原生验收待 Mac。完整外层安装包、生产签名和自动升级链路未验收。
- 接续需统一分发构建、签名描述、两端产物归档与远端核验，替换 1.x 专属 CI。保留 1.x 的只读资产核验。

## 2026-12-16，共用发布链与构建开销

- 基于 630e205。将独立 Mac 包、旧 Windows 通道和自动发布工作流换成按精确 main 提交及标签触发的 Build Desktop，加人工授权的 Publish GitHub Release。Windows 签内核、应用、安装器三个目标。Mac 使用 Developer ID 和时间戳，按 [Apple 公证流程](https://developer.apple.com/documentation/security/customizing-the-notarization-workflow)提交磁盘映像，再核对应用与磁盘票据。两个产品构建注入同一公钥。归档和远端核验使用同一清单，旧 Windows 11 文件、旧 Mac 更新描述及用户历史私有产物保留。更新流程见 docs/release-packaging.md。
- 发布清单按流读取一次，复用结果生成 SHA256 和 Ed25519 描述，兼容旧 Mac 摘要签名。固定七个公开文件。归档只核对实际暂存的副本。两个平台在每次构建只启动一次 go list 获取许可证，内核分块读取，未签副本复用已核对的摘要。Windows 本机同一段 stageRuntime 加 recordProduct 开发构建，单次 332 ms、Node 峰值 142.4 MiB 变为 103 ms、51.6 MiB，只代表该步骤。
- 一次 Windows 开发安装器样本 25,179,136 B，未签名，无更新公钥，版本资源 2.0.0。TestWindowsInstallLifecycle 确认含一份精确的 20,897,434 B 载荷，使用其中的字节运行隔离安装、真实界面、启动失败还原和卸载。新程序首次就绪 5763 ms，首次关闭后 1784 ms 浏览器退出。修正应答后安装父进程抢先退出导致的缓存残留风险。自动审批拒绝移除该未签名样本，原因仅为 blocked by policy，保留在忽略目录 .cache/setup-measure-3vTfhQ，不可分发。未在用户目录执行安装器。
- 本机 actionlint v1.7.12、工具链 32 项、类型、脚本 lint、仓库及官网版本检查通过。七个文件用临时密钥和本机夹具测试，含错密钥、描述错位和混包。正式证书、密钥、公证、真实双机升级、旧版自动更新、远端构建与发布未验证。Mac 原生构建、签名后压缩和 TUN 要实机回归。未切换稳定链接，未改生产。

## 2026-12-16，正在运行的内核与空闲开销

- 基于 b794707。云端描述与配置生效分开。只有订阅、规则来源和自定义规则影响实际路由。新配置先交正在运行的 Mihomo，成功后再提交账号缓存。失败保留上次可用配置。相同内容不写盘、不推送全量变化。编辑权限、时间、通知与名称变更无需重启。退出云服务优先恢复已验证的本地订阅，绝不保留上一身份的路由。身份交接先封存并上报原账号用量，登记过渡区间只记本地账，避免错报。缺少可用本地订阅或恢复失败时停止旧连接。
- TestLiveCloudTransitions 使用 Windows 的真实精简 Mihomo、回环配置/登记服务及隔离的系统接管接口。首次登记、重复同步、错误订阅、实际新增 DOMAIN 规则、断网返回本机订阅，进程和端口不变，未重复申请系统接管。重复响应无磁盘替换，往返约 0.51 ms，仅代表本机。未进行真实 TUN、外部账号或生产请求。
- 设置只在首次读取解析，成功写入才更换内存值。复用平台原子写入，省去每次多余目录和文件操作。字节计数每次采样持久化。无流量时仅合并节点在线时长，每分钟写入，休眠、停止、切换及退出会保存，意外断电可能丢失最近不足一分钟的空闲时长。对未变的账本跳过写盘。Windows i5-14600KF，go test -run ^$ -bench 'LocalSnapshot|IdleLedger' -benchtime=180x。未连接快照 41.902 µs、2818 B、47 次分配降至 0.303 µs、336 B、2 次，空闲账本每次 1.295 ms、2695 B、23 次降至 0.200 ms、306 B、4 次。包含真实内核的 internal/biz 全包 -race 通过。

## 2026-12-16，按需启动和运行时采样

- 基于 30a3afd。用正式入口及 MyGo 登录参数启动隔离 Windows 开发程序，沿用关闭桌宠的旧资料。首次打开前仅运行托盘和独立更新调度。3 秒启动样本从 7 个进程（6 个 WebView）、工作集 366.6 MiB、私有内存 223.2 MiB、CPU 3.12% 降到 1 个进程、0 个 WebView、25.9 MiB、54.0 MiB、0.52%。首次打开由 54 ms 变为 377 ms。关闭后约 1.8 秒无 WebView。未改实际登录项，短样本只表示启动阶段。
- 同次 npm run test:product 的普通启动测得进程创建花费 5278 ms，旧资料迁入完成 5299 ms，首次可见 5627 ms，窗口 396×429，隐藏后工作集 47.1 MiB、私有内存 60.2 MiB，重新打开 300 ms。新编译的未签名程序启动大半延时发生在进入应用前。正式签名和冷启动分布仍待测。
- 清除旧的服务探活、假崩溃和 DOM 点击轮询。托盘或菜单栏直接通知 React 切到专业设置。npm run test:window 实窗加载本机回环订阅，启动精简 Mihomo，确实结束其子进程后显示已停止，重连成功，菜单操作打开设置。系统代理写入及外网隔离。桌宠、通知和主窗权限仍分离。
- 本地控制器已用独立客户端，补上启动应答读取和意外退出时的连接回收。日常选点使用内置 Mihomo 的 /group，只有需要展示的节点快照取完整数据，多组共享节点仅过滤一次。托盘复用菜单，流量变化只更新一行，隐藏时不计算节点使用排行。Windows 真实内核，两层选择器和 256 个本地直连目标，go test -run ^$ -bench LiveController -benchtime=120x，当前节点平均 4.189 ms、357458 B 降至 0.362 ms、35557 B，完整快照 5.954 ms、569443 B 降至 5.117 ms、226358 B。内核回环、云切换、托盘和空闲账本定向测试通过。
- 复核发现 macOS 的代理按网络服务生效，单独重绑内核不能接管新服务。需补齐跨网卡的原生交接，在隔离偏好中验证。旧 Mac 更新检查还引用已退役的机制，替换后才可交给实机验收。

## 2026-12-16，按窗口加载与网络服务交接

- 基于 0aff52b。Go 先确定真实窗口角色，再加载相应 React 页面。保留 Mac 布局、动效和组件，桌宠不再导入主窗、云服务和控制面板。开发构建按 Vite 本地未压缩资源计，桌宠首批 JS 与 CSS 合计约 359 KB 降至 236 KB，不含图片。复核分块时发现浅色变量可能晚于暗色覆盖，已将共享材质的深浅变量合在同一张样式表，主窗的深色细节在外壳样式之后加载。
- 在 Windows 运行 npm run test:hibernate，一次构建完成首启、私有入口、主窗和辅助窗权限、真实内核意外退出与重连，桌宠销毁与重建 4 轮，主窗口休眠重开 10 轮平均 117 ms、最长 135 ms。这里的验收程序使用 150 ms 休眠等待并保留同一应用进程。npm test 默认并行 40 文件 257 项及 Go 两种构建通过，lint、validate:repo、actionlint 通过。持续集成复用前序本机产物，主窗和休眠合跑，Mac 服务复用验收二进制。
- 普通唤醒以 DNS 缓存清理应答复用控制器健康检查。Windows TUN 由退出事件触发恢复，不在每次取快照检查。Mac 的代理按服务生效，补充了变化时对新旧服务的一次系统提交，先保留两边的恢复记录，后台不请求新授权。唤醒发现已授权的隧道丢失时优先只恢复隧道，保持主内核和端口不变。Windows 实际内核隔离测试通过，在隔离的系统接口中验证同一监听器继续服务。
- Mac 接续项目为 npm run test:product 及 npm run test:hibernate。旧的更新测试使用已移除的更新源和进程批量终止，已换成仅测试编译的 TestMacInstallLifecycle。用临时 HOME、测试签名和副本覆盖验签、真实安装通信、错误数据目录触发回退及主窗口确认。Mac 的业务包普通和验收标记只在这里交叉编译通过。Swift、AppKit、系统偏好交接、签名与实机唤醒、临时应用更新等仍需实际 Apple Silicon 运行，不能当作已验证。

## 2026-12-16，旧身份续用和云服务关闭

- 基于 f6975b8。关闭时先终止在途请求和后台工作，即使云偏好或最后一笔待报流量暂时写不进磁盘也停止云业务。保留待写内容，下一次本地检查点重试。偏好未持久化时提示仅本次关闭。没有确认的身份不会启动同步与上报定时器，同一份状态读数复用于设备、配置权限与流量显示。
- 旧档案在首次启用时迁入本机密钥保护。Windows 用 DPAPI，Mac 用登录钥匙串，已加密记录解锁失败不替换原密钥。设备签名密钥按会话解锁一次，多次流量写盘复用密文。原版和未启用时的旧格式副本仍需保护。旧的待验证账号只向界面提供姓名及设备名，由本人重新输口令，保护未确认流量的归属。
- 临时档案实测 Windows DPAPI 初次转换、重新解锁、计量后密文不变、密钥丢失不覆盖。go test -race -count=1 ./internal/biz 含隔离的内核、云切换、写盘失败和迁移通过。appBehavior 36 项、typecheck、lint 通过。Mac 普通与验收业务包交叉编译通过，登录钥匙串及旧身份实机迁移待 Mac。原始旧档案不反写，未生成批次的旧流量在手工跨版本反复上报时有重复风险，需处理。

## 2026-12-16，桌宠播放和官网演示性能

- 基于 029b41b。保留 Mac 的动作顺序、帧率和 6×4 预览，复用每种动作的帧表，逐帧只写精灵图横坐标。React Profiler 与受控时钟复现待机 8 次换帧由 9 次提交降至首帧 1 次。静态预览、隐藏、减少动态效果时不循环播放，停靠时去掉无意义的整点唤醒。Windows 原生全屏隐藏单独通知桌宠。按移动与缩放事件更新位置，避免每次鼠标探测都跨线程读窗口边界。
- npm run test:hibernate 实际 Windows WebView2 及内核通过，桌宠销毁重开 4 轮，主窗 10 轮平均 128 ms、最长 222 ms。之后将桌宠 6 个接口从主窗和网站模拟业务中分离，由各自宿主传给 PetApp。新窗口权限的 Go 测试、键盘、隐藏及全屏状态等前端定向 6 文件 29 项、typecheck、lint 和 validate:repo 通过。全屏实测仍待多屏设备。
- 统一材质、暗色样式和外观来源，每个窗口按需订阅一次系统主题和对比度。移除官网构建时改写 CSS 的插件。npm run site:build 保留现有稳定版地址。按官网生成清单计，唤出桌宠的专用 JS 不再引用演示业务，除 React 和图片外合计由 45811 B 降至 34662 B。Playwright 本地 1600×900 键鼠及 390×844 触屏验证与系统相反的手动主题，--mac-chrome 分别为 #1f1c26、#efebf6，切页、唤出、键盘挥手及收回通过，无页面报错和越界。临时服务器已关闭。

## 2026-12-16，1.x 用量交接与连接复用

- 基于 454bfbd。原有报表沿用相同 ID。补齐尚未编号部分的回退兼容。迁移和本地模式只读旧资料。云服务启用确认里说明接续，只有已启用且要补报旧用量时，才保留原件 traffic.before-youyu2.json，再为两版写入相同的待报 ID、用量和时间。旧日志包含已入账条目的标记，离线数据和 2.0 新流量不写回。旧账号不符、又有新用量、备份冲突、文件系统不支持硬链接或账本异常时保留待报量，不强写。请在旧版完成同步后退出。不要用过期备份替换已接续的旧账本。
- 只处理本轮开始时已有的批次。第一批失败即停，同步恢复仍用原编号，不因持续流量长时间占用操作。仅启用时创建专用连接，短时间内跨登记、配置、通知与上报复用。15 秒空闲回收，停用和退出主动关闭。订阅、测速、控制器及软件更新仍隔离。
- 原版互通按需运行 go -C native/mygo test -tags legacyinterop -run ^TestV1Interop$ -v ./internal/biz。读本地 feabb25 原始 Windows 1.8.7 存储、日志与原子文件实现，临时写入 10/20 旧批次及未刷新的 15/16，2.0 续接，原版再开确认同一批并再次重开，上传/下载 25/36，待报 0/0。此项检验原版存储代码，不含安装器及线上去重。临时目录模拟两次提交间磁盘失败可续接。回环 HTTP 在第 2 批返回 503，恢复后相同编号，3 批不交叠。TLS 回环 4 次请求、2 个启用会话、2 条连接，两次停用或退出后服务端均观察到关闭。Windows 业务包含真实内核 go test -race 通过，Mac 业务包两种交叉编译通过。
- 未触碰实际用户目录、运行中的旧版或生产服务。自动审批拒绝清理本地首次互通试验的 .cache/ledger-v1-7c70f4d5，理由仅为 blocked by policy，该目录已忽略。真实双端切换、旧版同时运行的冲突提醒和跨真实账号服务回执仍需隔离环境。

## 2026-12-16，减少节点切换和状态读取开销

- 基于 409ff5b。静态节点按需复用 10 秒，组选择与连接取实时值。动态提供者仍取最新目录。配置更换时丢弃旧测速和晚到结果。全局模式跟随主选择器，按需切换并确认一次，复用返回结果。选择相同节点不写控制器、不清连接与 DNS。持久化失败逆序恢复，回自动解除固定。
- Windows i5-14600KF，YOUYU_MIHOMO_DIR 指向隔离的 .cache/windows/resources。在 native/mygo 执行 go test -run ^TestLiveNodeSelection$ -bench LiveController -benchtime=60x -count=1 ./internal/biz，真实内核、256 个本地直连节点和嵌套选择组。单次均值与分配量，连接中读状态 4.61→0.47 ms、250774→57716 B，切换 39.91→14.25 ms、417216→146595 B，重复选择 38.61→0.49 ms、401274→74524 B。后两项控制器请求从 9 次降至 6、2 次，其中写入分别为 3、0 次。实测含回退、自动解除与订阅更换，不代表公网延迟。
- 下一步隔离按节点下载测速，避免临时修改全局线路和打断现有连接。

## 2026-12-16，按节点下载测速与真实窗口

- 83e642a 之后取消测速前后切换分组的做法。精简内核沿用原有控制器认证和选定的出站，普通节点和提供者均可使用，不增加端口。单次最多 10000000 字节、3 至 5 秒、只允许一个下载、固定 HTTPS 目标、不跟随跳转。通过内核原有流量统计计数。GPL 源文件和测试在 resources/mihomo/hub/route，随实际编译目录一同归档并核对哈希。
- 首次真实握手阻塞测试复现客户端取消后 TLS 仍未断开。在内核中由任务持有和回收连接后，TestLiveBandwidthIsolation 用本机 HTTP CONNECT 接收目标，服务端确认取消后断开，下载失败和握手期间均未切换主线路。上游 Go 模块内的 TestYouYuBandwidth 在本地 TLS 完成 10 MB、上限、统计、307 和 503 检查。无公网测速。CDN 预检后本机 npm run build:core 得到 31901696 B，较未加测速增加 12288 B，含修正握手取消的改动。对应源码 c83641fcf2463da77a0c0258306b96799c02bdcd66dda4d8f7976953bc88c98f。
- 节点页按订阅版本保留结果，点击仅通知对应行，筛选和切页仍保留，新订阅不接受旧回复。改用字段比较与稳定排序，避免反复构造索引对象和序列化全表。Windows Node 本地微测 256 行等值副本 5000 次，比较 31.22→0.88 微秒。类型检查、3 份前端测试共 14 项、节点及真实内核相关 Go 竞态测试通过。
- npm run test:window 在隔离资料的 Windows MyGo + WebView2 真实主窗启动、断核、重连、菜单切页，再在 256 节点中切换到 Local 001，点击 Local 255 的带宽按钮得到预期拒绝，主线路仍为 Local 001。MutationObserver 单次观测从点击到列表 DOM 出现 3.6 ms、到新节点选中并解除禁用 30.5 ms。未计入最终屏幕绘制，用量数字也不代表公网带宽。Mac 需在 Apple Silicon 运行相同窗口用例。

## 2026-12-16，缩小常驻采样和连通性查询

- 基于 df54d45。原来每次读总量都要序列化所有连接。现在主窗只读三个计数，按需的用量采样同一次取当前分组和待响应的 TCP 候选。分组不明确时才回到成员解析。恢复策略和二次观察继续留在 Go 核心，窗口契约去掉连接明细。连通性检查在 HTTPS 隧道建立时按自己的回环源端口取实际规则和线路，去掉用主机名猜连接的逻辑，显示耗时扣除本地查询时间。
- Windows 本机通过真实内核保留 128 条 HTTP 回环长连接。YOUYU_MIHOMO_DIR 指向临时预置内核，go -C native/mygo test -run ^TestLiveSessionStats$ -bench ^BenchmarkActiveSessions$ -benchtime=80x -count=1 ./internal/biz。总量平均 682→76 微秒，控制器响应体 89152→68 B。带节点信息的采样 1047→91 微秒，90161→144 B，进程侧分配 81992→8848 B、1033→88 次。连接均已收到响应，存在等待中候选时体积随候选数变化。
- TestLiveSessionStats 比对完整控制器数据与摘要，四条连接和上下行一致。本地 TLS 测试返回实际命中的 127.0.0.0/8 直连规则，与当前显示的 Local 分组区分。含真实内核的 Go 业务包 -race 通过。npm run build:core 和 validate:mihomo 通过，Windows 精简内核 31907840 B，SHA256 98a7ade5a0e92b9cef2f3f6e141ad342a161d31237739f76b6078cb1b428e1b3，对应源码 d0a664bcdc3fcf09067b2dcf18e425fc20667a22f440ab897dbaf785169f1c1f。旧开发缓存须重建，正式安装包仍只放单份。

## 2026-12-16，针对故障修复与手动重启

- 基于 6c80010，对照 1.8.7 targetedNetworkRepair、networkRepair 和 Mac 的 repair。设置与首页沿用原按钮。DNS 修复刷新内核缓存，订阅问题只刷新当前来源，控制器不可用才在确认恢复系统代理后用本机配置替换内核。不再无条件停止、删 cache.db 或联网。停止未完成时先收尾，不重新启动。保留手动修改，修复不能静默提权。
- Windows 托盘在退出上方补回“网络修复…”。系统对话框提供就地修复、重启应用和取消。重启沿用退出清理逻辑，普通活动连接在清理成功后才写一次性续接记录，再次启动从本机订阅恢复。权限隧道、代理已被他人修改或未完成的停止都不自动续接。安装更新有优先权。Mac 继续用既有菜单及原生网络重绑。此轮没有照搬旧版全机 WinHTTP 重置或自动扩大 Store 回环豁免，Windows 专属修复仍需划清适用范围及可回退条件。
- TestLiveRepair 使用隔离资料与真实进程。回环 HTTP 流在 DNS 修复前后收到 before 和 after，PID 和端口一致，订阅只请求一次，本机单次 1.03 ms。验证取消后无下载、订阅原位更新、本机控制器拒绝请求后从离线副本换核、重新创建服务只续接一次、停止遇恢复失败后修复不反向接管。TestWindowsProxyRestoresOnlyOwnedFields 在临时 HKCU 键校验刷新、人工变更保护与还原，TestBuildProductTrayItems 验证菜单。未更改本机网络，未完整操控系统弹窗及进程级重开。

## 2026-12-16，减少连接和订阅更新的重复工作

- 基于 f70cc06。正常连接由实际启动的内核一次解析标准输入，经子进程监听归属与控制器鉴权后才能接管。确认配置拒绝时才可回到同一订阅的可用副本，取消、进程失败和端口冲突不会重试。运行中直接用固定版本的配置接口，明确解析失败时保留原连接，提交失败还原原文件与订阅。只有停止时主动更新仍需单独的内核检查。配置通过匿名管道传入，不在启动日志里回显。进程内按完整地址复用未到期的订阅，手动刷新、切换来源和重新打开程序后的首次普通连接继续联网。
- Windows i5-14600KF，真实精简内核与隔离回环服务，系统代理替身。BenchmarkLiveSubscription 各 8 次，初次连接 214.41→91.39 ms，子进程 2→1。重连 137.73→89.61 ms，请求 1→0。运行中更换配置 94.55→5.48 ms，额外进程 1→0。TestWindowsMihomoLoopback 另测真实 Windows 进程、端口归属与临时注册表键，启动约 109 ms，未变化刷新约 1.61 ms。TestLiveBootAdmission 验证配置拒绝不提交、不接管。Go -race 通过业务、Windows 隧道及主包。
- npm run build:core 及 validate:mihomo 通过。Windows 精简内核 31908352 B，SHA256 72983ef0d7278700f3e75d93307c58c4a4b1a72b0b689d63678665390ba545f0，对应源码 f0bd1b5263aeca7daefb4451fa4baaf969d91193c498eaf0e40717afa7390ea4。Mac 也需按新配方重建内核，不能用旧开发缓存。

## 2026-12-16，节点清单与批量测速

- 基于 32092f4。真实 Windows 程序无验证标签，临时档案、桌宠关闭。npm run test:product 通过。首次创建新构建进程 5305 ms，迁移完成 5332 ms，可见 5726 ms，帧 396×429。首次进程创建仍偏慢。主窗关闭约 1800 ms 后 WebView2 全释放，再次激活 301 ms。相同可执行文件的登录启动创建 35 ms，迁移 56 ms，托盘驻留一个进程，0 个 WebView，工作集 25.8 MiB，首次唤窗 346 ms。
- 实际内核、HTTP 订阅源和两个回环目标复现一节点 4 个控制器请求以及停止后仍访问目标。控制器按需返回分组、来源、名称及最近延迟。HTTP 源更新只读名称。节点按来源直接测速，使用固定并发，取消或更换配置时中断队列和连接，保留上次实测，不将取消标成失败。窗口布局不变。
- BenchmarkLiveProvider 各 12 轮，128 节点每次读取 2.353→0.436 ms，响应 41251→4076 B，主程序分配 193567→40211 B。24 节点两个目标每轮 96→48 个控制器请求，约 24.93→23.42 ms，分配 1469329→716976 B。网络耗时只反映本地目标。TestLiveProviderDelay 真实服务收到 12 条并发请求后验证取消断流和换配置中断队列，业务包 -race 通过。
- 新配方已构建并通过 validate:mihomo。Windows 内核 31916032 B，SHA256 fbb275f26ff36ddb5c50825aba78d79c16ac7ca9111833d64e6ae839375a2e7d，源码 bc0ae09338791eedcf3478931ee0a685597e3b45cd3c644359700e29a8f4d570。

## 2026-12-16，共享连通性测试与首页节点状态

- 基于 2f71bc2。原先测试页逐个发起请求，写入首页可用度的另一套批量调用没有用到，目标也不一致。Go、React、官网演示共用 Mac 的 15 站清单。保留单项重试、Steam 三项依次执行、其余最多三个并行。一次窗口调用，主窗按请求编号接收进度，取消后不再发新请求。Windows 旧 PixVerse 单项仍可识别，不列入批量。
- 首页直接复用内核和手动延迟，去掉额外副本。可用度只由明确执行且完成的批次产生，首次按需读盘，再从内存取。没有数据时显示“未测”。Windows 沿用 1.8.7 的订阅与节点联合摘要，包含带 & 的地址。旧版纯名称记录只有来源唯一时关联，旧文件原样保留。订阅切换刷新节点，取消和写入失败不落残缺数据。日常浏览不触发后台批量访站。
- npm run test:window 通过。实际 WebView2、临时档案、精简内核、回环 TLS 服务，256 节点列表显示 3.8 ms，切换 34.5 ms，拒绝节点测速不改选择。真窗点击“测全部”，首行先返回，随后 14 个可用和 1 个受限，回到首页显示“优秀”，服务端恰收 15 次。没有访问这 15 个真实网站。TestLiveConnectivityCancel 确认首项取消、连接释放、零后续请求和无残缺记录。TestHealthScopeAndRollback 验证两种旧记录及存盘失败。连同四项真实内核测试通过 -race。相关 Vitest 4 文件 23 项、类型、lint、site:build、validate:repo 通过。官网生成在本地，稳定版链接不变。

## 2026-12-16，小白模式单次启动

- 基于 9d76901。删掉旧界面中“设置后再读完整状态、再次启动、反复请求修复”的分支。两端直接用 Go 的 easy-start 返回值。保持小白模式规则与自动选择，不再覆盖已设的 TUN 和刷新周期。启动在接管代理期间被取消，仍要恢复并停止。官网演示沿用同一接口语义。
- Vitest 3 文件 52 项通过，包括正常启动单次调用、窗口销毁时取消、超时及不再触发补救重试。TestLiveEasyStart 在本机实际运行内核和回环订阅，系统代理使用可注入取消的替身。接管时取消后恢复完成、内核退出，重连直接返回活动节点并保留关闭定时刷新的选择，合计一次下载。

## 2026-12-16，自动选择只测必要的候选

- 基于 11c9380。手动点击“自动”后保留自动策略，不再把测速结果保存成手选。沿用现有节点组，优先复用一分钟内有效的延迟，按上次表现分批，每批最多 6 个，没有可用节点才扩大范围。手选、停止、换订阅和网络切换可取消在途任务，旧结果不会覆盖新操作。保存失败回滚，实际路由变化才断开旧连接和刷新 DNS。
- 首选地区可回退时沿用已有提示。显式严格地区在候选缺失或出口不符时拒绝越区，仅此模式对候选实际出口读取两位地区码，随本次节点延迟一起失效。普通选择不增加地区查询。Windows 精简内核 31920128 B，SHA256 44e0f1732d1c712fa0d8ed5e42d20e768edd33e129d76890b1348b565e143ee5，配套源码 047004f550eeca3ac4cd93c41072d3b6400619aba6a6fe65658b4302476ab2dd。build:core、validate:mihomo、内核本地 TLS 出口与带宽测试通过。
- i5-14600KF 实际内核，128 个本地 HK 节点，回环延迟目标 2 ms，BenchmarkLiveAuto 各 8 次。首次 128.67 → 10.44 ms，256 → 12 次控制器调用，3770911 → 508024 B 分配。复用 129.02 → 1.34 ms，256 → 0 次控制器调用，3620366 → 142443 B。6 项真实内核测试通过 -race，覆盖自动选择、手选抢占、严格地区缺失、带宽隔离、小白启动、修复及提供方测速。未实际访问公网地区服务，出口不符的策略判断和 TLS 协议分层验证，双端真实网络仍待验。

## 2026-12-16，实际探测量与后台连接

- 更正 1cd7093 的计数口径，控制器调用数与实际站点访问数分开。Windows 真窗在“手动”后点击首页“自动”，第一批原有 12 次控制器请求，Mihomo 的统一延迟在连接建立后还会测一次，回环站点实际收到 24 次。自动选择改成两处目标交错分摊，每个候选先测一处，有成功即给同批 80 ms 比较，取消卡住的探测。仅全组不可用时再尝试另一处。保留完整的手动双目标测速。
- npm run test:window 通过，256 节点首显 4.0 ms，切换 30.7 ms，15 项连通性，首页从手动切自动，站点收到 12 次。128 节点 BenchmarkLiveAuto 8 次，首次 9.21 ms、6 次控制器调用、12 次站点访问、353974 B，复用 2.18 ms、零次探测。3 项实际内核测试通过 -race，含半数目标卡住、手选抢占。
- 仅 youyucheck 构建支持 -soak=3h，临时档案实际启动 WebView2 和内核，关闭所有窗口后每 15 秒转发 8192 B 的本地请求，每 20 次重建连接，最后比对本地计量并停止。与系统代理、TUN 及真实账号隔离。采样位于忽略目录 .cache/soak-e2fe38，结果见下方三小时后台实测。

## 2026-12-16，大账本的持续写入量

- 基于 ffd7b0b。2.0 本地与已登记账本各自累计同一天、同一节点的增量，共用旧日志条目格式。小账本仍为单文件。达到 32 个节点或 96 天后，原子保存单个 .json.delta，继续每次持久化字节，纯时长最多合并一分钟。跨日、节点变更、身份变更、生成或确认报表和退出等边界合入主档案。提交时记录已合并编号，崩溃残留不会重放。档案缺失、增量损坏或编号冲突时保留现场，禁止重新建账覆盖。备份时完整复制 v2。旧版只读和云服务接续规则不变。
- Windows 本地磁盘 BenchmarkActiveLedger 各 80 次，400 天 256 节点，活跃写入内容 43301 → 159 B，分配 69270 → 1465 B，672 → 15 次分配。保留文件同步，平均 1.30 → 1.23 ms，耗时受文件系统影响。针对账本、上报失败、迁移和用量的 Go 测试通过，覆盖重开、跨日换节点、合并失败后恢复、重复残留、来源不符、丢失主档及上报后新增用量保留。

## 2026-12-16，按实际内容创建和恢复主窗口

- 基于 cd22994。WebView2 逐帧记录四次模式切换，首次均报告标题栏按钮相对窗口移动。两种模式现均按 Mac 版靠右定位，Windows 避开原生关闭、最大化和最小化按钮。YOUYU_VERIFY_MOTION_REPORT 结果 .cache/motion-windows.json，四次切换、分段按钮、五页导航及预览网格未再报告位置偏移。本机基准帧间隔中位数 6.1 ms。该结果限本机显示配置。
- 初次直接创建 380×420 的小白视图，原生角色返回当前模式与缩放，去掉首屏再次请求改尺寸、写全局缩放脚本及用陈旧网址恢复模式。重开时按目标工作区约束位置，不在隐藏或相同尺寸下执行弹簧。Windows 最小跟踪值加上真实的边框差，保留 AppKit 的工具栏处理。
- npm run test:hibernate 在本机 100% 缩放读取 WM_GETMINMAXINFO。小白内容 380×420、整窗和最小尺寸 396×429，专业内容 900×600、整窗和最小尺寸 916×609。真实重载仍在专业模式，坐标和尺寸保持。桌宠 4 次释放，主窗重开 10 次平均 119 ms、最大 217 ms。高 DPI、多显示器和 macOS 尚须实机验收。
- 普通入口 npm run test:product 使用临时旧档案，未签名新 EXE 创建进程约 5344 ms，含创建至可见 5684 ms。之后同一文件登录启动创建约 35 ms、首次激活 347 ms。隐藏后约 1.81 s 释放所有 WebView，0.00% 单核，私有提交内存 60.6 MiB，3 秒短样本。该时间段的代码完整性、应用及防护事件无匹配程序记录，未归因于安全软件。测量程序再分开记录 Windows 进程创建时间戳和 Start 返回时刻。

## 2026-12-16，双端外观与地区提示

- 基于 23e786c。接回 Mac 原有的浅色、深色与材质检查，仅在设置 YOUYU_VERIFY_APPEARANCE=1 后运行 npm run test:window 时启用。复用前面的真实订阅和手动切自动结果。设置页现为保存、修复、导出、更新四个按钮，行距连同已移走同步按钮的刷新行一起检查。版本号由左下角显示，更新在尚未进行时显示“尚未检查”。检查颜色前等待有限动效完成，避免连续读取过渡中的颜色。
- 本机 WebView2 浅色与深色通过，包含玻璃画布或用户选择的不透明模式、选区对比度、节点排序与最快标记、测试行、桌宠 24 个状态、设置排布、未保存的 TUN 表单样式。未调用系统 TUN。截图位于 native/mygo/.cache/appearance-*.png。Mac 仍需运行相同命令检查真实材质和视觉。
- 截图发现成功回退地区仍出现红色“修复”。原有分类只匹配 1.x 文案，现在 2.0 也按普通提示显示，严格地区无法确认出口仍显示错误。补入真窗检查，3 个前端测试文件共 64 项通过。

## 2026-12-16，连接故障与全局出口

- 基于 5f90073。只在真实 TCP 连接完成内核重试后记一次结果，成功通常只读一次原子状态。不记目的地址。沿用每 10 秒的流量采样，不增加定时探测。相同出口组 30 秒内连续失败 3 次、距最近失败不超过 15 秒才考虑检查。仅自动模式且所选节点仍匹配时，先独立检查当前节点，无法连通再小批量选备用。30 秒冷却，切走的失败节点避开 15 分钟，切网和重载清除。手动操作可取消，已建立的连接继续使用。
- 测试初期本机请求被规则直连。改用全局模式并取消测试预置后，真实控制器返回 GLOBAL=DIRECT、节点选择=Stuck，复现没有“自动选择”分组时绕过当前出口。修复无命名策略、自定义选择组、仅含规则与节点、已保存节点下线时的路径。生成的配置用 GLOBAL 引用主选择组，省掉重复节点表和首连后补写。订阅自己的分组保留，缺失的历史手选项也保留。
- Windows 单份内核 31923200 B，SHA256 30b4541259b0376d30e10c3da910bbbe58d1d6f710e54b0586d73c71076a7fc2。build:core、validate:mihomo 通过。实际回环代理连续返回 502，前两次不触发，第三次触发。手动模式无额外探测，自动模式完成切换，既有流收完尾部，新请求返回成功。单站失败且当前出口仍可用时留在原节点。隔离测试 TestLiveRouteRecovery、TestLiveGlobalSelection、TestRouteRecoveryPolicy 及相关节点和流量用例通过 -race。
- npm run test:product 使用重新构建的原生程序与上述内核。全新测试档案从调用到 Windows 进程时间戳 193 ms，至 Start 返回再过 5166 ms，28 ms 后完成迁移，窗口首次可见累计 5763 ms。此处包含尚未定位的系统启动等待，不能只报 404 ms。隐藏后 WebView 子进程归零，3 秒内私有提交 60.4 MiB，单逻辑核 CPU 0.00%。第二实例激活 302 ms。同一文件随后模拟登录启动 35 ms，迁移累计 56 ms，关闭桌宠时无 WebView，托盘首次打开 362 ms。未改真实登录项。

## 2026-12-16，取消重复选点落盘

- 基于 089a75d。追踪到 Mihomo 的 SetSelected 每改一个组就同步等待一次数据库批次，Go 已独立保存用户意图。关闭内核 store-selected，保留 fake IP 缓存和应用设置的同步原子写入。生成分组默认自动时不再读组再确认。手选在内核重开后仍生效，改回自动后不再继承同名分组的旧缓存。重复手选不额外通知主窗和托盘重新取数。只有订阅来源或刷新间隔变化才重排定时刷新，保留启停及手动刷新调度。旧桌宠位置按坐标比较，避免同值设置重复写盘。
- 原有保存失败回退只重载上一个配置文件。先切全局，再让订阅提交失败，实测节点还在 local-b，但模式从 global 变回 rule。现在只在替换运行中的配置前记下所选组，恢复失败或保存失败时按原载荷、运行时分组和模式一起回退。正常选点不写第二份档案。
- Windows 回环真实内核，256 个节点，BenchmarkLiveController 各 180 次。切换 14.03 → 2.59 ms，控制器 6 次请求含 3 次变更，已连接快照 0.45 → 0.44 ms，重复选择 0.51 → 0.61 ms 且无变更。TestLiveNodeSelection、TestLiveGlobalSelection、TestSettingsCacheDetachedAndCommitOnly、TestWindowsMihomoLoopback 等通过。确认了写失败恢复 global 和 local-b、重启恢复手选、改回自动后恢复订阅默认出口、不同坐标仍会保存。

## 2026-12-16，桌宠资源基线和透明窗口

- 对 089a75d 的已生成未签名 Windows 开发程序，设置 YOUYU_RUN_PRODUCT=1、YOUYU_SAMPLE_PET=1、YOUYU_SAMPLE_SECONDS=30 后执行 go -C native/mygo test -v -count=1 -run ^TestWindowsProductProcess$/^pet$ .。仅使用临时账号目录。相同可执行文件已启动过，主窗 471 ms，主窗与桌宠一起可见 472 ms。主窗和桌宠 8 个进程含 7 个 WebView2，提交 281.8 MiB、工作集求和 493.1 MiB、单逻辑核 1.61%。关主窗留桌宠为 7 个进程含 6 个 WebView2，264.6 MiB、405.9 MiB、0.99%。工作集有共享页，不当作独占内存。原有桌宠关闭的测量保留。
- 隔离 -interaction 原型只对本程序窗口取色和用 WindowFromPoint 检查命中，不移动真实鼠标。原桌宠背后色块 #d7c2ed 及白角未变，透传与接收命中均成立。MyGo 原生 UI 的普通透明窗口在本机角落为黑色，托盘浮层保留透明但引入单独的绘图后端，关闭后进程仍有较高的私有提交。实验在忽略目录内，不以原型替换正式实现。

## 2026-12-16，桌宠脱离浏览器进程

- 基于 6a6781b。保留 190×212 透明窗口和原 24 个动作。专业模式预览、官网和桌宠用同一套帧定义和图片。Vite 输出指向已有 WebP 的小清单，原生窗口不再开页面或挂业务接口。共享 Go 播放器按实际时间跳帧，只保留去重且裁掉透明边缘的帧。关闭取消未完成加载，回收图像、画布、事件及定时任务。Windows 用分层窗口原生像素命中，不再为鼠标穿透常驻轮询。AppKit 透明面板保留点坐标、Retina 位图、减少动态效果和键盘事件，未在 Mac 编译或运行。
- Windows 临时档案按上一项相同环境和取样口径。新开发 EXE 14,467,072 B。首次 Windows 进程时间戳 193 ms，启动调用另等 5093 ms，迁移累计 5313 ms，两窗 5690 ms。主窗加桌宠 30 秒，7 个进程含 6 个 WebView2，私有提交 250.1 MiB，工作集求和 420.1 MiB，单逻辑核 CPU 0.73%。仅桌宠 30 秒，一个进程、无 WebView2，私有提交 67.3 MiB，工作集 54.1 MiB，CPU 在采样精度下为 0.00%。关闭桌宠两秒后分别为 60.7 和 47.7 MiB。裁剪前仅桌宠为 81.9 MiB，旧测试把浏览器已退出误判为桌宠丢失，现直接找可见窗口、检查尺寸并要求零浏览器进程。
- Windows 实窗 npm run test:hibernate，桌宠开关 4 轮释放窗口、图集及计时资源，主窗 10 轮重开平均 122 ms，最长 262 ms。youyucheck 程序设置 YOUYU_VERIFY_PET_INPUT=1 后以 -interaction 运行，区域命中检查通过，透明角落落到下层，身体两点落到桌宠。只向本程序窗口投递回车和双击消息，分别触发挥手与主窗显示，未移动实体指针。npm test 通过 41 文件 266 项和普通及验收 Go 套件，typecheck、lint、vet、validate:repo 通过。手动拖拽、混合 DPI 多屏与 Mac 实机仍待测。交互夹具仅在 youyucheck 构建中可用。
- 同机 100 帧基准，裁剪复用前后待机每帧约 361 → 253 μs，底部睡眠 392 → 142 μs，右缘睡眠 388 → 143 μs。24 状态采样图裁剪前后 SHA256 均为 941bfceb8cb2c8a1fe8b943a813843dc3a5134a5707ca74124b2dcb06a9f3eca。重新生成官网，1600×900 鼠标及 390×844 触摸通过演示、主题与桌宠交互，未部署。

## 2026-12-16，Windows 后台启动与旧登录项

- 基于 576a66a。启动来源只取一次，支持旧版 --hidden 和 --startup，重复后台启动不弹主窗。移除每次业务更新读取登录项，改在启动、激活、打开菜单及主动修改时刷新。开关只在主动启用时按用户 SID 查询旧版两个任务名称，使用系统目录的 [schtasks /Query /XML](https://learn.microsoft.com/en-us/windows-server/administration/windows-commands/schtasks-query)。识别到同用户仍启用的旧任务或旧 Run 命令则提示先关闭旧版自启。读不到任务时不能据此断定没有旧任务。只允许修改属于当前路径的 MyGo 登录命令或缺失的值，不清理第三方及旧记录。未对本机真实任务和注册项执行启停。
- 旧执行路径、同名外部命令、UTF-16 任务、停用与其他用户的定向测试通过。普通程序以两个临时档案运行。--hidden 创建 36 ms，57 ms 完成迁移，3 秒内 1 个进程，53.8 MiB 私有提交，首次唤出 363 ms，关闭后 1798 ms 释放 WebView。--mygo-opened-at-login 新 EXE 首次启动进程 5297 ms、迁移 5324 ms，54.3 MiB，唤出 380 ms。首次关闭 5 秒仍有 5 个浏览器子进程，未通过。分开统计原生窗口销毁与浏览器进程退出后，同文件再次启动分别为 1583 和 1800 ms，没有重现，保留原 5 秒限制。下次新程序优先观察该路径。

## 2026-12-16，锁屏暂停与断网重连

- 基于 6f04c5f。电源通知原先各起一个协程，短暂睡眠时唤醒可能先于休眠写盘执行。改为按回调顺序串行，合并连发同类通知，用完即退出。锁屏暂停桌宠绘制、鼠标和全屏探测、隐藏通知并跳过主窗流量推送。解锁后按原意图恢复，关闭过的桌宠不重建。锁屏不停止网络或计量。
- 同一网络经过明确离线后恢复，原先会被当成重复通知略过。改用一次现有 DNS 刷新、隧道状态及必要的服务重绑，保留原进程和健康长连接。没有新增探测或订阅下载。TestLiveRouteRecovery 注入上线、两次掉线和两次原网恢复，真实内核和回环流跨过恢复和切点后仍可读完，只收到一次重绑，后续请求通过。TestPowerEventsStayInOrder 在流量写盘阻塞期间检查顺序，-race 通过。
- npm run test:hibernate 在真实窗口调用锁屏处理，确认计时和绘制暂停，解锁保留原图集，开关桌宠 4 次，主窗 10 轮重开平均 123 ms，最长 262 ms。未对主机执行锁屏、睡眠或断网。新开发程序另测普通登录入口，首次启动 5342 ms、首次激活 381 ms，销毁主窗句柄 1584 ms，5 秒后还有 5 个浏览器子进程，共计私有提交 195.1 MiB，确认需继续诊断。

## 2026-12-16，减少玻璃材质空转

- Windows 开启减少透明度的默认环境里测得材质画布为零，静止或移动时没有额外帧。单独在验收进程的预加载里为 JS 模拟正常透明度，未更改系统设置。真实 WebView2 专业首页有 5 个材质层。测试每个显示帧合成一次指针移动，100 次后移出，观察 1.38 秒。原先移动与移出后仍调度 100 + 168 次帧回调，元素边界读取 500 + 840 次，实际 drawArrays 与 drawImage 均为零。
- 复用可见性检查，只有可见材质使用鼠标光效时才调度跟随光线。保留光学参数、切换与按压。相同隔离测试仍有 5 个画布，帧回调、额外边界读取及绘制均为零。只说明该显示路径及事件样本。类型检查、受影响代码 lint 与官网构建通过。未更新线上页面。
- 在 7c30043 的干净开发构建上另记了一次 Windows 冷登录，启动返回 5300 ms，唤出 347 ms，主窗销毁 1585 ms，所有浏览器进程退出 1802 ms。前两次 WebView2 退出超时仍保留，用户数据目录的释放与原生窗口销毁是不同阶段，参见 [Microsoft 的 BrowserProcessExited 说明](https://learn.microsoft.com/en-us/microsoft-edge/webview2/reference/win32/icorewebview2environment5)。

## 2026-12-16，断开连接时重复刷新

- 基于 60b52a9。显式刷新仍访问订阅源。只在当前进程中保留上次成功校验的设置及内容摘要和文件信息，不保留第二份订阅正文。当断开状态下的完整规则输入、来源及原文相同，且内核文件未变化，不再分配临时端口、重复解析、重写相同文件或起 -t 进程。该记录不得用于授权执行。真正启动内核和校验新候选时仍核验受信 SHA256。原件损坏可用相同的已验证响应恢复。
- Windows i5-14600KF，真实开发内核和本地回环，BenchmarkLiveSubscription/StoppedUnchanged 12 次每次 93.78 → 0.61 ms，319417 → 36898 B，1 → 0 个子进程，前后各请求一次。TestLiveStoppedRefresh、TestLiveBootAdmission、TestFailedSubscriptionNeverReplacesCache、TestBinaryIntegrityBeforeGeneration、TestStopCancelsPendingStart 通过。设置变化、拒绝新内容、恢复缓存、替换内核和中止启动均覆盖。公网时间另计。

## 2026-12-16，减少大订阅解析和下载

- 共用本次进程最后一次接受的输入和内容摘要，已连接时还须匹配原配置文件，跳过重复 YAML 解析、生成和不必要的热重载。已知文件大小的本地读取一次分配并识别读写期间的变化。重连时缓存若与同一来源已知正文不同，重新请求，避免采用外部改写的有效 YAML。原生进程启动仍走原有完整性检查。
- 同一地址、配置、端口及本地内容未变时，可使用 [HTTP If-None-Match](https://www.rfc-editor.org/rfc/rfc9110.html#section-13.1.2) 条件请求。只在内存保留之前成功响应的单个强 ETag。跳转时不转发，no-store 不记标识，不跨来源共用，不将敏感值写入日志。304 仍按需更新外部 Provider。隔离服务器两次返回 304，实际节点列表下载共三次，新增节点立即可见，原选点、PID 和端口不变。缓存损坏和重连前被改写均取回原订阅。
- Windows 256 个本地节点，BenchmarkLiveUnchangedList 40 轮每组，包含快照。原 2.74 ms 和 983149 B/次，返回相同正文约 1.11 ms、191520 B/次，304 约 1.05 ms、159609 B/次，正文 11880 → 0 B。仅是回环样本，时间不含公网延迟。受影响的 Go -race 测试通过，含本地 HTTP、真实内核、掉线与节点恢复、云开关、配置回退、迁移、Windows 临时代理键。

## 2026-12-16，分离构建检查，精简常规程序

- 基于 33c115b。安装、回退和卸载仍识别目录内的其他用户文件。将完整构建检查从旧目录清点的调用路径中移出，打包沿用同一目录句柄，内核内容和构建信息共用同一文件句柄，避免重复打开。Windows 普通程序不再链接 buildinfo.Read 等可执行文件解析逻辑。相同构建参数下 EXE 14,602,752 → 14,023,680 字节，减少 579,072 字节。Go bundle、install 和 npm run test:payload 通过，临时归档 20,978,330 字节，未生成安装包。
- 测量工具增加 [Windows 独占工作集](https://learn.microsoft.com/en-us/windows/win32/api/psapi/ns-psapi-process_memory_counters_ex2)，老系统缺失时显示不可用。托盘启动未启用桌宠，1 个进程，独占工作集 9.7 MiB，工作集 26.1 MiB，私有提交 53.5 MiB。当前 Go 1.27.5 符号里另有 32 MiB 的 crypto/internal/fips140/drbg.memory 静态缓冲，提交数不宜直接当物理常驻量。没有修改加密模块、运行时或系统设置。
- 新建临时档案，普通程序登录启动、第二实例唤窗后立即关闭。原 5 秒限制下仍曾失败。使用仅本地的 go test -overlay 在报错后继续观察，不改结果。开启 [WebView2 调试日志](https://learn.microsoft.com/en-us/microsoft-edge/webview2/concepts/webview-features-flags) 前后分别约 7432 和 7431 ms 才全部退出，主窗句柄 1586 至 1588 ms 已销毁。再次启动相同 EXE，创建 36 ms，唤窗 418 ms，仍出现 7449 ms 情况。日志在销毁时出现 profile_manager.cc，退出前最后为 component_updater_service.cc，相关性不足以判定原因。与新文件首次创建另等约 5.1 秒分开跟踪。不关闭浏览器更新或强杀进程，不放宽超时。

## 2026-12-16，先恢复代理再读取本机流量

- 修复 TestWindowsRecoveryPrecedesLocalLedger 原先报错 left the dead endpoint active。共享服务构造时先归还仍属旧进程的代理，再加载本机流量。账本异常保持原文件并明确报错。用户改动的绕过项保留。2.0 曾迁移后又回退到 1.x 的情况下，仅在启动一次新连接时确认旧版未接管同平台代理，防止两版相互覆盖，不在日常状态更新或选点时检查。
- Windows 恢复文件只读有界普通文件，写入使用同一上限。已与目标一致的字段免注册表写入和对应的同步落盘。临时键中的开关、绕过列表本来一致时只需持久化首个地址字段。修改前记录和修改后通知确认保留。迁移、回退、原值恢复和手动修改测试通过。
- 另在本地用 go test -overlay 一次性组合已有进程退出与恢复场景。临时 HKCU 键和临时档案，真实子进程启动 Windows 精简内核，回环转发 8192 字节后强制终止测试父进程。父进程与内核约 4.5 ms 退出。模拟本机账本损坏，再建服务约 1.9 ms 归还原代理并保留手动更改，随后拒绝损坏账本。该路径在应用下一次启动时恢复，未修改系统代理，未增加常驻看护进程。

## 2026-12-16，去掉原生接口的重复编解码

- 业务参数由 MyGo 原样转交，经主窗与页面授权、参数边界判断后直接执行。空参数数组走短路径。托盘、通知确认、更新、休眠及导出在 Go 内使用执行结果。窗口回复直接交给 MyGo 编码，去掉全量字符串包装、转义及前端二次解析。辅助窗仍只收到通知字段。补齐与 Go 的两种 JSON 编码兼容的空值省略。通知确认使用已有变更事件，不再同步补读一次全量状态。
- 前端共享接口在编译时区分完整状态和普通返回值。修复测速期间托盘状态无法及时送达、取消请求吞掉状态读取两种已复现问题。首屏完成后释放第一次读取的 Promise，晚到的旧读取不能覆盖新状态。保留 Mac 版布局和原焦点关系。
- 用真实内核与 256 个回环节点，按当前 MyGo ipc.go 的编码选项，局部 BenchmarkLiveIPC 各 400 次。单次返回值从 7950 到 6730 字节，分配 23716 → 8646 B，7 → 3 次，31.77 → 23.47 微秒。只计编码，不含 JS 执行和显示。
- Windows npm run test:window 通过小白 380×420、专业 900×600 客户区、窗口隔离、五页、云开关、真实内核恢复、15 项本机 TLS 测试、托盘设置入口和键盘焦点。256 节点读取后显示 3.7 ms，换点 11.9 ms，单次 DOM 样本。接口和生命周期 18 项、Go 请求边界、typecheck、lint、site:build 与 validate:repo 通过。官网仍展示已发布的 1.x。

## 2026-12-16，Windows 三小时后台实测

- 本机 08:32 至 11:32，Go 构建信息是 1cd7093 加当时待提交的长稳代码，随后归入 ffd7b0b。youyucheck，MyGo v0.6.3，当时的精简 Mihomo 31,920,128 B，SHA256 44e0f1732d1c712fa0d8ed5e42d20e768edd33e129d76890b1348b565e143ee5。未覆盖后续内核补丁、原生桌宠和接口优化。
- -soak=3h 退出码 0。初始真实窗口设置并启动代理，所有窗口隐藏释放，云服务关闭，临时档案和隔离系统代理。721 个回环请求，每个 8192 B，20 次后换连接。无失败、监听端口未变，停止后本机计量下载 6,005,209 B，上传 69,216 B，内核与测试程序均退出。
- 08:33:00 到 11:28:05 每 5 分钟采样共 36 次，主程序与内核 PID 未变，主程序下 WebView 计数均为零。CPU 累计增加 0.125 s 和 0.609375 s，合计约占单逻辑核 0.00699%。两进程工作集合计首尾 62.20 / 67.97 MiB，平均 66.43 MiB。私有提交 111.59 / 116.91 MiB，平均 115.46 MiB。主程序句柄固定 408，内核 190 → 192 → 200 → 208，最后 75 分钟保持 208。主程序 goroutine 16 至 18。只记录此负载，不能由此判定长期零增长、真实睡眠或公网稳定性。

## 2026-12-16，大订阅的托盘开销

- 保持原菜单和 40 个节点上限。合并短时间内的刷新后，按策略优先、有效延迟和原订阅顺序选出实际可见的前 40 项。托盘保留这些项、最快标记及当前节点延迟。当前节点在菜单外仍更新提示，其他菜单外的变化不再重建菜单。节点、策略和首页延迟使用内联整数，未测时仍省略字段。
- i5-14600KF，已测延迟列表，每组 120 次局部基准。256 项托盘选取 76.15 → 5.76 μs，4096 项 1787.75 → 61.03 μs，每次分别从 16,384 和 229,418 降到 1408 B。共享节点行构造 4096 项 94.7 → 63.85 μs，4099 → 3 次分配。该基准只量数据处理。托盘状态、同延迟顺序、列表外选点及真实内核的节点、提供方和切换恢复定向测试通过。

## 2026-12-16，缩小内核与界面的重复通信

- 现有认证控制器对静态清单只回传实时选点和最新分组延迟，界面同时取连接数与总量，不读取等待连接明细。主程序只保存静态列表、组名与延迟，实时选点不缓存。动态 Provider 仍读最新成员。负载均衡等无法由当前选择定位的组按原成员表解析。切换前保留实际分组和固定选点以备回退，切换后复用本次读取的静态成员，按内核最新选择确认结果。连接关闭后的统计单独读取。
- BenchmarkLiveController，256 节点、嵌套分组、真实回环内核，每项 50 轮，以 responseMeter 同样的读法计响应正文。当前节点 7141 → 104 B，344 → 82 μs。连接中读取界面 7199 → 172 B，2 → 1 次请求，423 → 111 μs。换点 14340 → 7303 B，2.62 → 2.33 ms，保留实际改组、关闭连接和刷新 DNS。重复手选写操作为 0。
- npm run build:core 已做网络预检和本机 TLS 测试，validate:mihomo 通过。Windows x64 精简 1.19.28 为 31,926,272 B，SHA256 20ed1b07e495651ac9cd74074f77c545d6f38956215c9bdbbd7f4da6eb742c1c，对应源码 SHA256 cef001929868fa78702c781c62d6c430d807ce84b4b19e1ba830458241d6c12f。Go -race 实际内核 10 项定向通过，包括选点失败回退、动态成员、统计、连通性取消、云开关和 Windows 临时代理键。Mac 需从相同修改重新构建内核，不能沿用旧缓存。

## 2026-12-16，订阅替换时隔离尚未保存的节点

- 真实 Windows 内核 TestLiveNodeSelection 在切换至 local-c 后故意拒绝写入。修复前，同期界面读取向控制器请求 1 次并提前显示 local-c，之后实际回退至 local-b。现在只在替换配置、保存和必要的回退期间挂起读取。取消的读取请求为 0，已发出的旧批次在换代时取消，回退保留原有延迟、原节点与 global 模式。下载和准备订阅不占用这个等待窗口。
- 普通静态清单仍为 1 次读取，换配置时以新内核实际成员为准。Go -race 定向通过节点、动态 Provider、条件刷新、取消、自动选择和云服务切换。

## 2026-12-16，Windows 旧版仍在运行时的迁移保护

- 复现旧版已持有单实例锁仍能导入的情况。在首次迁移和明确启用云服务后接续旧待报量这两个边界，短暂占用同目录 lockfile。依据 [Chromium 的单实例实现](https://github.com/chromium/chromium/blob/main/chrome/browser/process_singleton_win.cc) 和 [Windows 文件共享规则](https://learn.microsoft.com/en-us/windows/win32/api/fileapi/nf-fileapi-createfilew)，只创建随句柄关闭而移除的自有临时锁。已有文件只读打开，保留未被占用的残留文件。冲突时提示先退出旧版，不写入账本，不动原有待报量。v2 档案已有时启动不进这条路径，不扫描进程。Mac 稳定版与 2.0 沿用相同 MyGo 应用名和实例锁，需在实机核对。
- TestWindowsLegacyProfileAccess 及原回退、旧账本接续、冲突测试通过。另在隔离目录用 v1.8.7 锁文件对应的本地缓存 Electron 43.8.3 运行原 app.setName、app.setPath、app.requestSingleInstanceLock 三步，首次脚本未就绪退出。改用 .js 入口并从新测试子进程环境移除运行模式变量后，TestV1LockBoundary 在持锁期间拒绝导入，退出后成功。只运行旧版单实例代码，未启动旧产品，不读取用户档案。此本地试验未引入产品或仓库依赖。

## 2026-12-16，大订阅的节点页

- 保留节点页原有工具栏、布局、行样式和按钮。超过 320 行时按视口和缩放分段显示，前后保留额外行，始终保留首尾、当前节点和焦点附近的控件。监听仅在长列表挂载期间存在。按 [WAI-ARIA 列表位置](https://www.w3.org/TR/wai-aria-1.2/#aria-posinset) 和 [列表总数](https://www.w3.org/TR/wai-aria-1.2/#aria-setsize) 标注完整顺序。Mac 需实测快速滚动、VoiceOver 和键盘往返。
- Windows 真实 WebView2 和精简内核，临时本地订阅 4096 项。基线以同样数量的本地覆盖测试测得。优化后设置 YOUYU_VERIFY_LARGE_NODES=1 运行 npm run test:window，清空筛选后挂载 24 行。点击到首批节点进入 DOM 38.1 → 5.0 ms，切换到选中按钮恢复可用 106.9 → 12.2 ms。实测选点、滚动到中间并保留焦点、最后节点测速失败且原选点不变、筛选再清空后保留带宽结果、重连和五页交互通过。记录的是本次交互样本，不代表所有机器的帧耗时。
- 首轮长列表测出地区提示偶发被通用完成消息覆盖。将提示与选点完成合成一次状态更新，移除额外的 React effect。复测区域回退提示与 12 次本机探测通过，操作与交互 14 个测试通过，已重新生成官网本地演示。

## 2026-12-16，共享规则组的选点开销

- 自定义订阅没有“节点选择”同名组时，过去给每组打分都会重建节点表、按同样规则过滤名称。现同次读取共享已过滤结果和遍历空间，每组单独去重与计数，动态订阅仍重新选组。静态订阅沿用已确定的入口组名，实际选点、固定状态和回退数据每次取自内核。没有明确出口的组只找第一个合格节点。
- Windows 真实内核 BenchmarkLiveSharedGroups，1024 个本地目标和 18 个引用同一入口的业务组，每项 8 次。换点 25.16 → 3.67 ms，分配 3,944,622 → 415,228 B。重复选择 22.38 → 1.38 ms，分配 3,853,083 → 306,368 B，写操作仍为零。普通快照的 8 次样本波动未作为收益。分组重叠、循环、排序、真实选点、自动与全局策略、动态订阅和连接故障恢复 6 项通过。

## 2026-12-16，Windows 重连复用已校验内核

- 内核文件先比对内置 SHA256，再保留一个仅允许共享读取的 Windows 句柄。按 [CreateFileW 共享规则](https://learn.microsoft.com/en-us/windows/win32/api/fileapi/nf-fileapi-createfilew)，仅在无法写入、无法替换、仍为同一文件和同一摘要的前提下复用。订阅下载可能耗时，执行前核对路径仍指向已保护的文件。准备更新或成功关闭时释放，下一次重新校验。Mac 普通文件句柄没有相同保证，仍在执行前完整核验。
- 真实内核 BenchmarkLiveSubscription/Reconnect，10 轮平均 92.25 → 77.24 ms，1 次启动、0 次下载。TestWindowsCoreHandleLifetime 实测受保护时阻止写入和改名、错误执行目标未启动、准备更新后文件可修改、同大小替换被拒绝、退出后可改名。包括校验失败时无请求、取消、中断、首次启动及停止时刷新共 6 项通过。

## 2026-12-16，后台云请求和本机操作解耦

- 已在临时回环服务阻塞云配置 GET 复现本地切换等待超过 1 秒。窗口激活和定时同步现在共享一个后台请求和 12 秒间隔，仅读取网络响应时释放操作锁，提交前核对会话和身份。用户主动同步、登记、确认通知、保存云配置或停用均可使旧请求失效。定时补报在写入待报批次后释放锁发送，拿到响应后再提交。未确认时沿用原批次号。旧档案占用提示可传达至同步操作。
- TestCloudRefreshLeavesLocalActionsAvailable 同一情形下本地切换一次样本 1.54 ms，重复唤醒无新请求，手动同步中断旧请求。TestBackgroundReportInterruptedByOptOut 确认补报慢时本地可操作，关闭中断在途请求，重新启用使用原 ID 提交，待报量正确归零。云开关、旧账本和身份边界等 8 项定向 -race 通过。稍早的 df7cc3f 执行 npm run test:race 全部通过，Darwin arm64 业务包普通与验收标记交叉编译通过。未在两个真实账号之间切换。

## 2026-12-16，普通程序的首启、登录和桌宠实测

- Windows x64，df7cc3f 普通未签名程序 14,042,624 B，YOUYU_USE_BUILT=1 YOUYU_SAMPLE_PET=1 npm run test:product。隔离目录启动、登录参数、隐藏参数和桌宠四个场景共 39.84 秒通过。新文件首次可见 5690 ms，系统记录创建时间在 164 ms，Start 又过 5116 ms 返回，迁移结束 5302 ms。约五秒发生在启动调用返回前，原因未定。同一程序新目录再开主窗 368 ms，连桌宠 369 ms。
- 托盘启动无桌宠时一个进程，无 WebView，独占工作集 9.6 MiB，总工作集 26.1 MiB，私有提交量 53.4 MiB。登录和隐藏启动后唤起分别 360、348 ms。主窗和桌宠同时可见独占工作集 116.0 MiB，单独桌宠 21.4 MiB，关桌宠 15.2 MiB。后两者一个进程、零 WebView，短时单核 CPU 样本四舍五入为 0.00%。这次最后一个 WebView 约 1.80 秒退出，之前首次唤起立刻关闭偶发 7.4 秒的问题仍保留。

## 2026-12-16，手动同步中可停用云服务

- 唯一入口和按钮排列不变。手动同步时允许点停用，停用中禁止重复提交。已被取代的操作结束时仍清理自己的任务，不再改写进度、提示、快照或额外请求一次恢复快照。其他写入仍互斥。
- 两条回归先失败，改动后 appBehavior 和 appOperationRunner 共 44 项通过。npm run test:window 在真实 Windows WebView2 用挂起的本地 TLS 配置请求验证，停用后连接断开，旧身份、通知和云配置消失，焦点回到版本号。256 节点、测速、15 项连通性、异常恢复及五个页面通过。npm run site:build 仅刷新本地官网演示，稳定下载不变。

## 2026-12-16，订阅刷新时保持本地控制可用

- 真实内核运行中刷新当前订阅时，只在读取条件缓存和下载期间释放操作锁，手动、定时与修复共用。手动优先，换源、停机、睡眠、停用云服务和更新会中断旧下载。重新持锁后从当前设置取模式、选点及规则。断开时仍先确认内核合法再下载。定时器在休眠时停止，唤醒后重新计算。旧定时器与新设置同时到达时先处理设置。
- TestLiveRefreshLeavesControlsAvailable 阻塞 GET 后切换模式从超过 1 秒缩至约 2 ms。复现另一个多余动作，切换模式后收到 304 仍重载规则并中断测速。现在模式单独用 PATCH 管理，策略和云端元数据不再影响规则缓存，重启仍用最新设置生成文件。同一测试证实未重置测速，请求数未增加，换源成功后旧连接断开。加上条件请求、动态订阅、选点、修复、云端切换、重连等 9 项 -race 通过。范围限于刷新当前订阅，提交配置或更新内核管理的外部节点列表仍保持串行。

## 2026-12-16，复用上一次连接的节点与规则

- 生成配置时把节点和规则放在同一个 JSON 对象的前半部分，后面拼接当前运行选项。上次成功加载的内容未变时，从已有 config.yaml 复用这一段。只保留边界和摘要，端口、模式等按当前设置重建。没有额外文件、常驻配置副本或跳过内核准入。外部替换、特殊 YAML 键、本地文件型订阅及超出读取上限的配置按原路径生成。
- Windows i5-14600KF，真实精简内核，本地 4096 节点，BenchmarkLiveReconnectList 每组 6 次，重连至取得含节点的快照平均 140.37 → 121.30 ms，应用分配 12,873,458 → 2,408,809 B，174,115 → 17,592 次，无重复下载。TestLiveBootAdmission 在同一组启动里确认当前端口、DNS 和模式，更换同长度配置并让订阅失败后恢复了原始节点。另含真实内核回环、条件请求、云配置、修复与选点共 8 项通过。

## 2026-12-16，桌宠常驻绘制与高分屏

- Windows 在工作线程解码时直接排列为预乘 BGRA，窗口线程每帧只需拷贝。Mac 继续预乘 RGBA。共享播放器为短循环最多复用四张裁剪图，按原图和变换匹配。靠边睡眠只留一张静止身体，呼吸姿态仍按实际时间绘制，睡眠字形和焦点独立。改变显示比例、减少动态效果、停靠和关闭时清理不再使用的资源。没有改变动作顺序、尺寸或帧率。
- Windows，BenchmarkLayeredSprite 各 150 帧，含绘制和写入位图，不含系统合成。1 倍待机 273.1 → 11.8 μs，右缘睡眠 178.0 → 7.0 μs，底部睡眠 179.8 → 146.8 μs。2 倍依次 1089.6 → 35.5、719.5 → 25.9、713.1 → 583.9 μs。2 倍待机样本额外保留约 761 KiB，右缘睡眠约 259 KiB。测试对照两种像素排列、焦点逐帧切换和 1、1.5、2 倍显示。24 状态合成图 SHA256 仍是 941bfceb8cb2c8a1fe8b943a813843dc3a5134a5707ca74124b2dcb06a9f3eca。原生分层窗口透明角、主体命中、回车和双击均通过。未在 Mac 实机测绘制耗时。

## 2026-12-16，双端接续与组合检查

- 基于 82f2278，Windows 本地 npm run typecheck、lint、vet、validate:repo 和 npm test 通过。Vitest 默认并行 41 个文件 271 项，Go 普通和 youyucheck 两组通过。
- 额外核对 Darwin 分支时发现 network_check.go 仍导入已不再使用的 strings，移除后两种构建的 Go 文件均通过编译。方法为 Windows 本地 go tool cgo 从 pet_surface_darwin.go 和 tunnel_darwin.go 的声明生成调用端，GOOS=darwin GOARCH=arm64 的依赖导出表及嵌入资源交给 go tool compile，含测试普通 25 个文件，youyucheck 33 个。C 类型按本机头文件生成，仅覆盖 Go 层，未编译链接 AppKit、Objective-C 或 Swift，不能替代 Mac 原生构建与实机测试。

## 2026-12-16，拖动与跨屏定位

- MyGo v0.6.3 的 Windows 屏幕和指针逻辑坐标按各自 DPI 换算，主屏 1 倍与右侧 2 倍屏的位置会重叠。现在按原生窗口所在显示器切换和恢复主窗，按指针所在显示器移动桌宠，通知按目标屏定位。启动共用一次屏幕列表，主窗尺寸、动效与页面不变。Windows 本机位置文件可增加显示器名，仍读取仅含坐标和隐藏状态的旧文件。Mac 坐标沿用系统点。
- 参考 [WM_MOUSEMOVE](https://learn.microsoft.com/en-us/windows/win32/inputdev/wm-mousemove)、[ClientToScreen](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-clienttoscreen)、[MonitorFromPoint](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-monitorfrompoint) 和 [SetWindowPos](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-setwindowpos)。Windows 仅在捕获拖动时保存最新物理坐标，显示器列表在按下和屏幕变化时获取，移动帧不再跨线程反复枚举显示器。保留原按下位置并按目标屏缩放。取消拖动时还原原屏及其缩放。
- YOUYU_VERIFY_PET_INPUT=1 的 -interaction 验收向自己的真实分层窗口发送按下、移动、释放，系统窗口坐标变化 +48、−36 像素，透明区、主体、回车和双击通过。未移动用户鼠标。本机只有一块显示器。TestPetMixedScale 覆盖重叠坐标、移除副屏、负坐标与 1、1.5、2 倍换算。混合 DPI 物理多屏仍待验。
- npm run test:hibernate，真实专业模式重载保留 (510, 212) 及 900×600 内容，4 轮桌宠销毁重开正常，10 轮验收程序主窗重开平均 131 ms、最长 296 ms。含云同步取消、真实内核恢复。Darwin arm64 Go 层两组编译通过，原生与睡眠仍需实机。

## 2026-12-16，多源订阅刷新

- 外层配置未变时，Mihomo 按源下载外部列表。每份 HTTP 列表已有独立缓存路径，手动刷新现在最多同时处理 3 份。单源仍直接请求，任一失败后停止给队列分发新任务，等待已发出的控制器调用结束，保留配置、启停和用户变更的顺序。控制器连接取消不保证内核已开始的外部下载也同步中止。
- Windows 上 TestLiveRefreshExternalLists 以真实内核和 7 个本机列表验证完整刷新，每个服务端请求固定延时 50 ms。串行峰值 1、耗时 439.6 ms，有界并发首轮峰值 3、耗时 189.6 ms，7 个节点都已换新。队列简化后与刷新时操作、延迟测试、条件请求共 4 项通过 -race。该结果只说明本地受控延时下的等待变化。

## 2026-12-16，恢复全部测速的进度

- 对照主线 Windows 的进度回调，保留节点页的原列表和停止按钮。真实测量只在主窗发起的批次内按 300 ms 合并同一行的变化，按请求编号和当前订阅匹配。只传行位置、名称、状态和延迟。无需前台定时器，不再为进度重取完整列表，短批次直接返回最终结果。中途手选不被进度覆盖，结束后保留最新选择。停用和切窗不向旧页面写进度。
- YOUYU_VERIFY_LARGE_NODES=1 npm run test:window。最初只放行 12 个回环请求，实测首 6 个节点全超时。核对固定上游 adapter/adapter.go 的 URLTest，统一延迟会用同一连接发第二个请求。让本地测试服务正常完成前 24 个请求后阻塞下一组，未改内核或超时。4096 节点，24 行挂载，开页至 DOM 5.0 ms、手选 11.6 ms。WebView2 显示已测延迟和“测速中”，实点切换 Local 002，36 个本地请求后停止，页面无残留测速且选点未变。
- 主窗接口 Vitest 9 项通过，包含快速停止、旧进度和切换后晚到结果。typecheck、lint、site:build、validate:repo 通过。仅更新本地官网演示构建。

## 2026-12-16，异常日志成本和故障导出

- 满载后复用旧条目，以指针维护顺序，按需缓存已格式化的摘要。首页沿用最近 7 条，同一把锁读取数目和展示内容。完整导出仍保留 200 条。只有缺少必需字面量或长度不足的情况才略过相应正则，按原顺序脱敏后提取警告目标。超过单行上限的内核输出整行丢弃并继续排空管道，避免读到超长行后永久停止消费。
- Windows，BenchmarkDiagnosticBurst 1500 次，512 条不同的本机拨号警告循环写入。满载追加平均 137.5 → 93.2 μs，29,990 → 3,459 B，90 → 33 次分配。未变化的首页日志读取 23.8 μs → 约 0.034 μs，12,297 → 112 B，321 → 1 次分配。只测日志部分。
- 复现设置损坏后首屏导出同样失败。改为从本地读取运行状态及脱敏日志，不依赖主窗快照、节点、网络请求或可读的设置。缺少设置时报告写明无法读取，不把未知开关写成关闭。原首屏两个按钮下显示保存结果，取消不报成功，导出期间避免重复操作。失败提示变化只上报一次主窗状态，重试成功仍通知原生层。
- TestDiagnostic 系列通过，覆盖滚动与跨时段合并、导出顺序、中英文及表情边界、脱敏、丢弃连续超长行并保留后续正常行、原损坏文件未改。应用生命周期和主窗接口 Vitest 20 项通过。site:build 已同步本地演示。未向真实用户目录导出文件。

## 2026-12-16，隔离桌宠偏好故障

- 启动和首次迁移不再因可选桌宠位置损坏而退出。迁移仍优先使用完整原件和备份，无法读取时保留 1.x 原文件，2.0 暂时关闭桌宠。在 migration.json 的 skippedFiles 里记录未采用的桌宠位置或旧节点历史。订阅、身份、流量等数据迁移的错误处理不变。
- 已有 2.0 位置文件损坏时，启动不改原件。用户从托盘重新开启后，先保留异常原件的同盘硬链接再原子替换。文件类型、大小或备份失败时停止写入，仍可在当前会话用桌宠。以最后一次保存成功的值跳过相同位置和显示状态的写盘，重置位置只写最终位置。保留旧坐标、隐藏状态和选屏兼容。
- Windows 临时档案 TestPetPreferencesAreOptional、原迁移与桌宠测试通过。覆盖损坏偏好不影响订阅导入、旧原件不变、新原件可取回、重复保存未替换文件、负坐标和显示器重读。

## 2026-12-16，动态列表按版本复用

- 固定上游的 adapter/provider/provider.go 在 setProxies 时按源递增 Version。每次请求在内核内读取当前配置中所有实际代理源的计数，未变化时只回传当前选择、组延迟及所需的实时流量。发生变化时同一响应直接返回完整节点和对应来源。沿用原 10 秒上限补取延迟历史。作用域限定为本次已装入的配置，配置重载或回退都会放弃旧来源版本。较晚返回的低版本不能覆盖已发布的较新版本。未增加轮询、逐节点哈希或第二份内核。
- Windows，BenchmarkLiveProviderCatalog 真实 HTTP 代理源 1024 节点，60 轮。读取列表单次响应 27,426 → 101 B，平均 2.151 → 0.115 ms，应用分配 295,395 → 67,350 B，2185 → 91 次。TestLiveRefreshExternalLists 直接让控制器更新 7 个源中的一个，紧接着读取就出现新成员。另以实际重载后本机设置拒绝保存，验证回退后重新读取并恢复精简响应。动态刷新、延迟、全局和普通选点 4 项通过 -race，合并目录锁后再次通过实测刷新和回退。
- npm run build:core 的预检及上游路由测试通过。npm run validate:mihomo，Windows 1.19.28 为 31,927,808 B，SHA256 e96b4a461d1967822b1a1c3c9603a2c5ee546a6d433381341fc8ee8e2f340f07。对应源码 SHA256 647af4292773652645061dbe8ccc79071fce406eaf8903a35dd9a6d9864daee4。Mac 需按新补丁构建本端内核。

## 2026-12-16，主窗口恢复和就绪通知

- 在 25a076c，npm run test:race 通过 9 个 Go 包，npm run test:install 用同一本机开发程序完成隔离安装、启动、注册回退、卸载并保留用户档案。耗时 10.05 秒，其中首启 5702 ms，窗口资源回收 1774 ms。没有重新制作安装包或执行公开更新。只读 fetch 后 origin/main 仍为 f29a91d。
- MyGo 的 OnRenderProcessGone 接入现有窗口生命周期。单页退出时在原窗口重载，Windows 整个浏览器退出时先释放受影响的控件再按需重建。保留模式、窗口几何和 Go 服务，已隐藏的窗口不唤起。短暂无响应不重载。连续异常停止自动重建，可从托盘再开。没有跨崩溃保存表单或云服务口令。事件区别参照 [WebView2 进程事件](https://learn.microsoft.com/en-us/microsoft-edge/webview2/concepts/process-related-events)。
- 用 React 的就绪通知立即取消计时，取消每 250 ms 探测。只有迟迟未收到通知才补查页面，最多两次。卡住的页面支持用户重新打开。Windows npm run test:hibernate 通过，原位重载后专业模式为 (510,212) 900 × 600。10 次重开测到 DOM 就绪平均 124 ms，最长 261 ms。后续计时还要求窗口可见，检查就绪后无遗留计时器。
- 另用本地 go build -overlay 的 youyucheck 程序和独立临时 WebView2 档案，运行本机订阅与真实 Mihomo，按父进程、创建时间和临时目录确认归属后，分别让测试实例的渲染子进程和浏览器子进程实际退出。原窗重载与新窗重建两条路径都恢复了专业模式的原位置和尺寸。两个样本从就绪信号到恢复为 460 和 500 ms，含测试端发现与触发时间。原内核进程保持存活，恢复后均可打开 256 个节点并从页面停止。没有操作日常进程、机器代理或旧用户档案。Mac 仍需实测 WebKit 内容进程被系统回收。

## 2026-12-16，减少主窗重复传输

- 控制器至 Go 的目录复用继续延伸到 React。主窗每次请求只携带自身已有的节点版本。列表成员、顺序或延迟刷新会换版本，测速中和失效的读取不给可复用版本。选择始终以当次响应为准。前端保留该次请求出发时的数组，切换仅替换选中状态改变的节点。丢弃过期结果，停止和页面销毁时释放引用。没有全列表哈希、额外网络请求或定时检查。
- 第一轮真实切换发现 MyGo 把未传的节点切片编码成空数组。已改成仅按有效版本相等判断。desktopBusiness 10 项及 TestLiveNodeSelection、TestLiveProviderDelay 通过，覆盖乱序、订阅更换、测速完成和在途。
- Windows 隔离 WebView2 和实际内核，4096 个本地节点。使用 go build -overlay 在同一专业页面计时 window.youyu.getSnapshot() 30 次和交替 selectNode 12 次，逐次核对实际选中项。读取平均 3.99 → 0.61 ms，中位 4.0 → 0.5 ms。切换平均 9.13 → 5.95 ms，中位 9.3 → 5.6 ms。响应 JSON 按 UTF-8 重编码，原完整 90,475 B，本次完整 90,493 B，复用时 1366 B。30 次复用同一数组。
- YOUYU_VERIFY_LARGE_NODES=1 的 npm run test:hibernate 通过。节点页 24 行挂载、5.1 ms 出行、9.5 ms 切换，批量测速期间改选后取消，真实连通测试和内核异常恢复通过。包含可见状态的 10 次重开平均 133 ms，最长 266 ms，就绪后探测计时器均已撤掉。

## 2026-12-16，手选节点只重新读取变化的状态

- 固定订阅复用已经解码的分组类型及成员。最多 1024 组、32,768 个成员引用，超出则沿用按需读取。每次向内核读取实际选择，不缓存选中项或手动固定值。动态来源、换配置、选中路径经过自动组等仍按完整状态处理。提交失败继续逆序恢复。
- Windows 真实内核 BenchmarkLiveSharedGroups，1024 节点和 18 个共享组，同机 16 轮。交替切换 3.33 → 2.08 ms，分配量 418,733 → 228,411 B。保持当前选择 1.26 → 0.33 ms，293,438 → 126,464 B，写请求仍为 0。4096 节点 WebView2 重测 12 次，两节点交替选择平均 2.82 ms，中位 2.8 ms。选点、全局、自动及设置拒绝保存后的固定节点回退 4 项真实内核测试通过。
- 自动审批以 blocked by policy 拒绝清理本次窗口进程故障试验的三个本机目录 native/mygo/.cache/wr-3270fddba8、wr-3f6dab6a1f 和 wr-a703b6454b，合计约 19 MiB。均在 Git 忽略目录，不用于构建或交接。

## 2026-12-16，首页历史用量

- 原 Go 汇总每次展示都遍历历史，主指标相同的节点可能随机切换。以 Windows 1.8.7 的 src/main/traffic/store.ts 为依据，先比较主指标，再比较另一指标和最近使用时间，完全相同时按名称稳定排列。空名称、直连和无用量的记录不参加排名。账本首读建索引，后续只比较新增流量或时长的节点。托盘后台不需要排名，不为它创建索引。原文件格式、统计总量和补报不变。
- TestUsageRankings 已复现并修好流量相同、时长不同以及时间含不同时区的排序。实测更换账号清空排名，修改返回的快照不影响下一次读取。流量、账本、采样和用量相关 Go 测试通过。BenchmarkUsageSummary 的 4096 个历史节点，预热后 2000 次读取平均 32.56 → 0.13 µs，1293 → 144 B，20 → 3 次分配。

## 2026-12-16，避免开发流程重复构建和测试

- Validate 的 npm test 通过 YOUYU_TEST_COVERAGE=1 直接生成 Vitest 和普通 Go 版本覆盖率，保留默认并行、原覆盖率门槛、完整 youyucheck、竞态、真实窗口、安装更新和独立 PowerShell 进程边界步骤。去掉另跑一次覆盖率套件的重复工作。Windows 本地此组合 39.3 秒，41 文件 274 项通过，Go 两种构建通过，coverage-summary.json、lcov.info、desktop.out 均生成，前端关键路径行覆盖率 92.58%。actionlint 通过，未运行远端工作流。
- Windows、Mac 使用同一段前端构建代码。只在显式 YOUYU_USE_BUILT=1、验收程序、全新目标目录三个条件下复用同次普通构建的 web 资源。独立检查、日常程序及分发仍重新构建。Windows 复制 17 个文件逐字节一致，13.0 ms。npm run test:race 在共享构建路径完成，业务包 19.277 秒。启动脚本直接在系统搜索路径末端追加可用的本地工具，无需为每条命令先启动 Go 和 GCC。
- 让原生工程脚本加入已有的 lint 与格式化流程。修正未用导入、错误分支和清理原错误被覆盖的问题。菜单栏保留可编辑 SVG 和实用的 36 px 模板，删除无调用的另两份变体及依赖未安装 sharp 的旧生成器。没有改动实际显示的图标。
- 内核构建不再为了摘要整块读入二进制文件，编译脚本和控制器补丁的复制与摘要使用相同输入。npm run build:core 内置网络预检与 npm run validate:mihomo 通过。内核仍为 31,927,808 B，SHA256 e96b4a461d1967822b1a1c3c9603a2c5ee546a6d433381341fc8ee8e2f340f07。含新构建脚本的对应源码 SHA256 62e8f67ed30374ffecb780cab84801ab795a8c1e8927bf3302d1b1a80b30385f。

## 2026-12-16，连接与订阅更新可中止

- 节点页“启动并更新”在断开时明确请求新内容并直接启动。不重复下载，不先用旧缓存连接。后台刷新和普通 updateSubscription 保持原来的行为，不能在用户停止后自行接管系统代理。小白和专业首页复用电源键取消连接，节点页复用更新按钮取消在途请求。未设地址进入设置并聚焦订阅输入框。手选节点等待连接时也受停止操作控制。
- 真实精简内核 TestLiveConnectAndRefresh 检查缓存存在时只请求一次、启动一次、使用新节点，503 不建立连接。YOUYU_VERIFY_LARGE_NODES=1 npm run test:window 通过，WebView2 中两次主动取消让本机 HTTP 服务收到连接关闭，更新取消后仍显示当前节点和“已取消”。4096 项挂载 24 行，打开 5.0 ms，选点 5.9 ms，计时到 DOM 变化。相关前端 3 文件 58 项、typecheck 和 site:build 通过。未部署。

## 2026-12-16，缩短大订阅内核重连

- 33ca5ad 之前的应用已生成 JSON，内核仍为整份内容构建 YAML 语法树。现在用合法换行分隔规则与运行参数。仅在应用托管、至少 16 KiB、有明确分段的 JSON 上直接解码策略。DNS、端口、模式等仍由上游 YAML 处理。其他输入和未知字段走原路径。构建时在上游 config 包对比完整解析结果，覆盖嵌套选项、64 位整数、规则、来源、运行设置和回退。
- Windows i5-14600KF，同一份 4096 个本机节点配置，隔离的内核源码中调用 UnmarshalRawConfig 各 10 次，单次 9.93 → 3.52 ms，分配 8,000,337 → 3,904,878 B。256 节点 1.00 → 0.46 ms。真实内核 BenchmarkLiveReconnectList 各 10 轮，从重连至完整快照 114.56 → 106.74 ms。不是新文件首次启动或公网下载时间。配合内核回环、首次配置、强制刷新场景通过。
- npm run build:core 和 validate:mihomo 通过。Windows 精简内核增加 6144 B，现为 31,933,952 B，SHA256 03fc0508a6affa4b979190b9cb6b0782a912ef67fd47f2ba29807b9467d58d18。对应源码 6bdb6e6799ef7989e72314e6f0a78f3fe8636f3ccb275622ded11edfe157afaf。Mac 需由同一构建脚本重建。

## 2026-12-16，复用 Go 节点快照与托盘菜单

- Go 侧把原本独立的名字切片和内核延迟表合成当前的只读节点行。每次仍从内核取得实时分组、出口和流量。节点版本及出口相同时复用行，变化时复制后更新。测速中的行不写回。后台托盘任务仅复用同版本同选点的前 40 个菜单结果，模式、端口及用量独立变化。没有增加定时任务。
- Windows 同一内核，BenchmarkLiveLargeCatalog/ConnectedSnapshot，4096 个本地节点，连续读取各 150 次。每次 Go 分配从 243,434 到 9,450 B，耗时 208.95 → 155.96 µs。指读状态时的分配，不代表常驻内存减少相同数值。只读切片、进度撤销、真实内核手选与回退、全局模式及托盘变更定向检查通过。

## 2026-12-16，减少控制器遍历

- 在内核 UpdateProxies 切换配置时一次性建立分组索引。桌面状态读取从同一代取分组、节点和来源，离开内核配置锁后再查实时选择。普通流量摘要直接使用连接表已有的计数，十秒采样仍逐条识别等待中的连接。没有增加常驻进程、定时器或统计副本。
- Windows，真实内核各 240 次。4096 个本地节点的 BenchmarkLiveLargeCatalog/ConnectedSnapshot 145.00 → 108.25 µs。128 条本地连接的 BenchmarkActiveSessions/Totals 67.05 → 61.79 µs，Sample 69.62 → 72.93 µs，采样未见加速。定向 -race 覆盖普通与采样的实时计数、视图共享、托盘、外部来源、节点操作和刷新。
- npm run build:core、validate:mihomo 通过。Windows 31,935,488 B，内核 SHA256 b936207db4e31197ae111a18e22cb990e32b2f93d9ac310c8ba77292263c0a28，源码 SHA256 aea272c78c5fcd7b2c90e3c7943d1ae3d001e0eb6bf1a944573f0e7055d1c41e。

## 2026-12-16，网络通知中断恢复与 Mac 编译

- Windows 注册接口失败，或 Mac 的网络监听子进程意外退出时，保留上次路由签名重新订阅。连续失败的间隔为 1、4、16、60 秒，正常监听没有重试计时器。停止立即取消等待，稳定期间没有额外查询。TestWindowsListenerRecovery 使用真实系统接口，终止首次订阅后约 1.01 秒再次收到初始通知，正常取消后未留下监听。
- Windows TestLiveRouteRecovery，真实精简内核、回环连接、输入离线与原线路恢复事件。三次连接失败后切换到正常节点，原有数据流读完，后续请求成功。未改本机代理、切换实际网卡或提权。
- a5cd077 的对应源码包按内置 YouYu-build.txt 命令在 Windows 交叉编译 GOOS=darwin、GOARCH=arm64、CGO_ENABLED=0。内核 28,409,954 B，SHA256 f0a9d19b79404352e2479537a04364896537365c1176a88123648e8d38f5da28，仅供 Mac 原生构建对照。共享业务的普通及 youyucheck 测试程序均可交叉编译。主包采用 cgo 生成声明与 darwin/arm64 实际 Go 依赖编译 26 / 34 个文件，尚未链接 AppKit、执行 Swift 或在 Mac 启动。

## 2026-12-16，切换节点前结算本机及账号用量

- 复现两次定时采样间快速换节点，A 下载 32 KiB，立即切换 B 下载 4 KiB，原来总计 37,288 B 全记给 B。手选、自动选点与策略切换现在从切换前已有的分组请求取得同一时段的计数。若定时采样已先完成，丢弃迟到的旧计数。无额外定时采样或控制器请求，不改变上报批次。统计按所选出口和采样区间划分，跨切换继续传输的长连接、内核自行调度的逐连接出口并非逐字节分类。
- TestLiveNodeTrafficBoundary 使用真实 Mihomo 全局模式、两个直连节点和回环 HTTP。修复后计入 A 33,029 B、B 4,259 B（含协议开销）。将较早的实际控制器响应推迟到下一次采样后提交，节点之和、本地账本与内核最终上传下载仍相等。真实自动选点、分组固定与回退、外部来源、手选及全局模式通过。4096 节点手选仍为 6 次控制器请求，已选节点无写请求。
- 内核按需单独返回完整分组和计数，省掉来源及逐节点延迟。Windows 构建及 validate:mihomo 通过，31,936,000 B，SHA256 cd251777df536bef362b99df268fe29a6ba98accc4f1e182485dc65235b6e3fd，对应源码 b0cdbd8b6f56055e8183214e010c3cc74b1525859621807e6f6e287b80c6cfb6。

## 2026-12-16，官网跟随实际发布版本

- 共用同一份发布记录生成首页、下载说明和指南。当前保留 Windows 1.8.7 和 macOS 1.8.21 的下载地址和登记说明。将来统一版本只列一个 Release 页面，并切换专业模式入口、云服务、隐藏释放、修复范围和升级回退指引。移除安全提示一律放行的表述。
- 官网演示移除模拟身份、云端上报与登记逻辑，普通刷新保持停止状态，明确选择“启动并更新”才启动。保持页面布局和产品组件。已在本地重新构建，发布信息与演示行为 9 项定向检查通过，未部署。

## 2026-12-16，更换订阅时不占用操作锁

- 已连接时替换地址原本会在持锁状态等待下载。真实内核加暂停的本地 HTTP 复现，切换模式超过 1 秒仍被阻塞。现在只把取回订阅这一步移出锁，在原连接上切换模式实测 2.06 ms。下载后按当前设置应用变更，保留期间切换的节点和模式，后一次替换会取消前一次，原配置在接受前保持有效。
- 设置页复用原保存按钮取消等待，主界面保留停止能力。Windows WebView2 使用 4096 节点的 test:window 确认取消保存后服务端请求结束，旧连接可用，输入草稿保留。更新和启动也可取消。此次节点列表挂载 24 行，列表就绪 5.2 ms，切换 9.4 ms。npm run test:race 使用最新版内核 cd251777，业务包 18.265 秒，其他包也通过。官网本地构建同步共享组件并移除已失效的局域网开关说明。

## 2026-12-16，按成功结果合并网络通知

- 监听器原来按最后一次收到的线路去重。临时性系统代理绑定失败后，再次收到相同线路无法恢复。现在仅对已成功应用的线路去重。保留同一网络恢复时的长连接，局部切换失败后等下一次原生通知处理，不轮询，不额外下载。恢复成功只清本次故障，保留其他错误。
- 隔离网络适配层首次返回绑定失败，TestLiveRouteRecovery 在改动前复现漏恢复。修复后同网恢复、跨网切换以及成功后的重复通知均符合预期，真实 Mihomo 本地流与后续请求通过。Windows 监听注册和退出测试通过。未改系统代理。

## 2026-12-16，云服务手动同步期间保持响应

- 登记切换和启动准备仍串行。已启用云服务的手动同步与后台刷新共用一条可取消路径，仅在网络等待期间让出操作锁。批次落盘后再发，设备、会话和订阅归属都在提交前确认。定时任务让位给本机操作和手动同步。关闭模块会取消请求。
- 原先手动补报暂停时，本机模式变更超过 1 秒仍无响应。定向测试首次复现时尚未读完 POST 的本地测试服务无法退出，核对 PID、创建时间与临时路径后只结束该测试进程，并修正夹具的接收与退出路径。改动后用真实 Mihomo 和本地 HTTP 依次暂停上报、配置和订阅请求，切换模式分别用时 2.12、1.53、1.54 ms。原进程、监听端口与新模式保持，已报批次正确清零。云服务、停用、切网和订阅操作定向竞态检测通过。

## 2026-12-16，减少真实内核用例的重复读盘

- 同一个 Go 测试进程从 YouYu.json 取一次随构建记录的内核摘要。单独提供原始内核的场景用流式散列一次。每个新实例照常核验实际启动的文件。当前 Windows 构建每个用例省去测试准备阶段额外的 31,936,000 字节整文件读取、分配和散列，不改变用户启动时的安全边界。
- TestWindowsMihomoLoopback 与 TestLiveEasyStart 使用本机构建目录通过，未重打安装包。

## 2026-12-16，交付验收 1，停止时切换订阅启动

- 2f35e5e 实测无效节点和 HTTP 503 都会先写入错误地址、rule、auto 和空选点，重开档案再次启动仍然 503。现将 easy-start 视为一次候选连接，原设置在内核、隧道和代理接管成功前保持不变。提交失败要恢复网络并停候选内核。专业模式主动保存仍可离线使用。
- Windows 隔离目录和真实内核，TestLiveEasyStartRollback 逐字节核对两次失败前后设置，关闭服务、重开相同档案并启动新内核，恢复 global、manual 和 chosen。HTTP 客户端仅允许拨号到该内核的混合端口，收到目标响应。TestLiveEasyStart 在代理接管时取消，磁盘保留原策略，再次成功后正确提交新策略。TestLiveRunningSourceRollbackAndSameBody 确认运行中失败不影响转发，相同内容改地址后下一次只请求新地址，进程和端口不变。

## 2026-12-16，交付验收 2 和 3，云服务授权与本机继续

- 基线实测匹配缓存的托管地址返回 503 或无效配置时，setCloudEnabled(true) 报成功，cloud.json 已写成启用，界面状态 ready，原本地进程停机。改为暂存候选会话，运行中的内核接受订阅、规则后，才在用量切换边界写入授权并启动后台任务。停用可以取消候选。停用时如本机连接恢复失败也会返回实际错误。
- 已登记且无匹配缓存时曾只返回 remote config failed 503。现明确提示重试同步或停用云服务。正在使用本机连接时若启用所需配置不可用，保留原本机状态。登记已在服务端生效却无法取得对应规则时保留登记，停止原会话，不能沿用其他用户或本机线路。仅在原管理入口且缺少匹配配置时提示本机路径。用户选择“本机连接”才先停用云服务，成功后调用普通启动，不改写原模式和选点。
- 使用本地服务和真实内核，TestLiveCloudEnableRollback、TestLiveOptInCancellation、TestLiveCloudUnavailableLocalChoice 和 TestLiveMissingManagedPolicy 通过。验证失败后内核 PID、端口、本机配置和转发不变，重启不自动授权，停用后本机可转发。React 交互 38 项通过，含停用保存失败不会误发启动。待真实窗口组合复验。

## 2026-12-16，交付验收 4，本机用量恢复

- 原用例实测主档损坏时即使有备份也无法启动，主档缺失时把 37 / 49 字节读成 0 / 0。历史较长的档案带增量时也不能恢复。复现后改为在新建、迁移和完整落盘时写两份独立且字节一致的主档。旧版 2.0 档案打开时补齐备份。每个增量仍只写一份，绑定对应主档的编号。备份中断时保留旧增量直至两份都写完。新主档记录已合并的编号。
- 有效备份仅在主档损坏或缺失时回填，先核对增量编号和数值，再原样恢复未叠加增量的主档。损坏原件保留为 .damaged-*。首次记账后留一个 .initialized 标记，已有导入记录、标记或孤立增量时不按首次使用清零。无法安全恢复则提示先备份再按同一次备份还原。若旧 2.0 本机档案在升级前已完全丢失，且无迁移记录和增量，无法凭空判断曾有用量。
- 本机 TestLocalLedger 系列、TestLiveLocalUsageRecovery、TestLiveLedgerReopen、TestAccountLedgerReopen、迁移和 Windows 代理恢复顺序用例通过。含双档丢失、错误编号、未来版本、账户混入、写备份中断时原进程重试和重新打开、合并后残留增量、跨天切点、重复打开。连续两次恢复仍是 37 / 49 字节，本机授权关闭，真实 Mihomo 转发回环 HTTP 通过。同一轮验收 1 至 3 和指定回归也通过。未碰真实用户数据。

## 2026-12-16，交付验收 1 至 4 和指定回归的真实窗口收尾

- 基于 71d88d1，Windows x64，MyGo / WebView2，隔离临时目录、回环 TLS 服务、本机编译的精简 Mihomo。YOUYU_VERIFY_DELIVERY=1 运行 npm run test:window，256 节点及损坏主档通过。另设 YOUYU_VERIFY_DELIVERY=missing、YOUYU_VERIFY_LARGE_NODES=1、YOUYU_VERIFY_HIBERNATE=1、YOUYU_VERIFY_APPEARANCE=1、YOUYU_USE_BUILT=1 重验，4096 节点和主档丢失通过。验收入口仅编入 youyucheck。Validate 已配置同批运行，未触发云端 CI。
- 小白窗口经真实业务桥提交两组无效草稿，拒绝后原地址、global、manual 保持，再启动选回 Local 001。运行中无效订阅回滚及同内容改地址通过，后者两次请求新地址。坏缓存分别为 503 和无效节点，点击云服务“启用”均显示失败，未显示“已同步”，授权仍关。上述路径均从原监听向回环目标转发成功。再移走测试账号缓存、令配置服务返回 503，点击“启动代理”明确提示入口，保留登记和授权且没有监听。专业模式连点版本号 7 次，点击“本机连接”才停用并恢复原选点转发。
- 主档损坏和缺失时窗口累计均为 37B / 49B（备份 30 / 38，增量 7 / 11），只为损坏原件保留一份副本。专业模式重载 900 × 600，亮暗切换通过。桌宠 4 次释放，主窗隐藏销毁重开 10 次，平均 133ms、最大 270ms。此处是窗口休眠，非整机睡眠。日志在本机 .cache/window-delivery-71d88d1.log 和 .cache/window-delivery-missing-71d88d1.log。

## 2026-12-16，自动切换自然等待基线

- 401a5a1，TestLiveRouteRecovery，Windows 真实内核 cd251777，回环 HTTP 代理返回 502。原手动 Flush 提前触发了 10 秒一次的采样，掩盖实际等待。现以控制器记录的第三次最终 TCP 失败时间为起点，只观察内存中切换结果，立即发新 HTTP 请求并读完正确响应后计时结束。测试端不调用 Flush、界面刷新、主动测速或手动切换来触发恢复。
- 原逻辑 3 秒时已判定失败，继续观测得到 9.7097441 秒，服务端健康检查 2 次。测试中已有长连接的客户端 5 秒时限也在等待中到期，不能据此认定内核主动断开。证据 .cache/natural-401a5a1.log。完成条件沿用 3 秒时限并覆盖新请求读完，保留健康连接、手动优先、单站故障不误切、冷却和现有空闲采样频率。

## 2026-12-16，自动切换已达到本轮目标

- 97684c2 的自然计时用例，Windows 真实内核。同组连续失败首次达标，经内核已有标准输出发固定通知，不带地址或配置。原采样协程收到提示再从认证控制器读取当前选点和失败信息。无提示时仍每 10 秒采样，不增加计时器或常驻探测。切换仍须同组 30 秒内 3 次最终失败、最近 15 秒有效、自动模式、当前节点复核失败及候选可用。保留 30 秒冷却和临时避让，手动操作可取消。
- 同一回环场景 3 次，第三次 TCP 最终失败至首个新的 HTTP 正确响应读完分别为 12.1455 / 10.8934 / 34.8666ms。用例每 10ms 在内存观察选点完成，记录值包含该观察间隔，不含累计 3 次失败的时间，不代表公网延迟。每次 2 次健康请求，原长连接读完，未自动改变手选，单个目标异常时复核健康线路后不切换。TestLiveAutomaticChoice 和 TestRouteRecoveryPolicy 随 npm run test:race 通过。已达标，回到交付。
- npm run build:core、validate:mihomo 和 test:race 通过。Mihomo 1.19.28 Windows 31,937,024 B，SHA256 e36dae5ad46288ff18a8891354258135ccbbc742d8c0d883bb08d4ab5e09d56a，对应源码 5f7204bf0930e1670dc2d630dffb868727e3ffcc41aee026f7293268c094a8ae。证据 .cache/natural-e36dae5ad.log、.cache/core-route-97684c2.log 和 .cache/race-route-97684c2.log。

## 2026-12-16，Windows 安装退出与普通程序

- d5ce166。首次隔离安装中主窗口已经销毁，等待浏览器进程 5 秒超时，安装检查在发出退出指令前失败。该顺序把留驻托盘与正常退出混在一起。仅修正测试流程，先确认目标窗口、所属进程和线程，维持主窗口 2 秒销毁要求，再请求同一 UI 线程退出，在从关闭起算的原 5 秒总时限内同时等待 GUI 与 WebView2 两个进程，并核对宿主退出码。进程资源释放和窗口销毁是不同事件，参见 [Microsoft 的进程退出说明](https://learn.microsoft.com/en-us/microsoft-edge/webview2/reference/win32/icorewebview2environment5)。未更改产品的窗口释放逻辑，不能据此宣称以往留驻托盘偶发延迟的根因已消除。
- cmd 清除继承的两个 PowerShell 模块环境变量后，真实 Windows PowerShell 5.1 进程边界两项、npm run test:install 通过。新进程挂载 633ms，关窗至两个进程退出 1662ms。隔离 HKCU 项与快捷方式写入、单实例、应用运行时阻止替换、启动失败后恢复原 EXE 文件身份及注册项、保护未知文件、卸载后保留原资料通过。测试使用开发程序压缩内容，未操作真实安装或制作新安装器。失败及复验证据 .cache/delivery-ps51-install-d5ce166.log、.cache/delivery-exit-d5ce166.log。
- 独立的普通 GUI 留驻托盘测试没有改时限或退出顺序。YOUYU_USE_BUILT=1、YOUYU_SAMPLE_PET=1 npm run test:product 通过，手动、登录、隐藏和桌宠 4 路。普通首窗 574ms，二次启动唤窗 316ms，登录及隐藏唤窗各 362ms。4 次最后浏览器释放 1800 至 1812ms。可见窗口 7 个进程，独占工作集 97.8MiB，短样本单逻辑核 CPU 1.55%。隐藏 14.9MiB、登录 9.2MiB、仅桌宠 22.3MiB、关桌宠 15.8MiB，均一个进程无 WebView，短样本单核 CPU 显示 0.00%。上述均是本次样本，首次安装的未签名 GUI 首次实测 5952ms 仍列为待观察。见 .cache/delivery-product-d5ce166.log。
- Windows GUI 14,132,736 B，开发目录 49,008,947 B，test:payload 实际无订阅单内核应用压缩档 21,045,234 B，非发布安装器。最终 e36dae5a 内核再次通过真实窗口组合验收，含四项修复及两项回归，主窗口 10 次重开均值 135ms、最大 271ms。证据 .cache/delivery-full-d5ce166.log。

## 2026-12-16，组合验收与构建兼容性

- d5ce166。本地 npm test 设置 YOUYU_TEST_COVERAGE=1，Vitest 默认并行 41 文件 276 项、Go 普通与 youyucheck 两组通过，Go 业务语句覆盖 80.3%，前端关键路径行覆盖 92.4%。Worker 98 项、本地类型检查和 dry-run 通过。typecheck、lint、vet、actionlint、validate:repo 通过，清单 25 个领域、91 个 Go 文件、29 个 API 成员。format:check 首次发现官网指南的一行换行不合规范，按 Prettier 调整后复验和 site:build、validate:repo 均通过，下载仍指向稳定版。未部署。证据 .cache/delivery-coverage-97684c2.log 和 .cache/delivery-d5ce166-*.log、.cache/delivery-fix-d5ce166-*.log。
- 使用同一份对应源码 5f7204bf 在 Windows 交叉构建 Darwin arm64、CGO_ENABLED=0 内核 28,409,954 B，SHA256 8a0bf4477f49a77f4883856086b1378d2e9f0b3b8df0e52b2bc4a881180e742d。Go 业务普通及 youyucheck 测试程序可交叉编译。沿用前文 cgo 声明检查，主程序 Go 层分别 26 / 34 文件编译通过。见 .cache/delivery-mac-d5ce166.log。未在 Mac 链接运行，未验证 Swift、AppKit 或权限弹窗。

## 2026-12-16，自动更新的进程交接和回退

- d1e81b0 上补入 Windows 专用进程边界用例，复用 test:install 已生成的开发程序压缩内容。测试进程充当隔离目录的旧程序及更新器入口，调用实际的 windowsLocation.apply 自动路径与匿名管道。收到预展开确认并提交后，旧进程仍持有映像，此时核对磁盘原件未变且尚未改名。原进程退出后才更换。真实新版 GUI 使用一个不能作为目录的 APPDATA，启动拒绝，更新进程还原原映像和临时 HKCU 注册项，重新启动旧进程并收到同版本的回执。没有改动生产程序或版本号。
- npm run test:install 通过，合计 5.73 秒，见 .cache/delivery-transfer-d1e81b0.log。Windows 注册与 PowerShell 5.1 子进程环境、安装包 Go vet 和 TestSignedUpdateOverLocalTLS 双目标均通过。签名下载用临时 Ed25519 密钥、回环 TLS 和受控测试内容，与真实程序安装回退分段验证。不能视作从正式签名旧版在线升级成功。

## 2026-12-16，Windows 端口冲突与唤醒处理

- 在 1f929c0 上用一次性 Go 测试覆盖文件执行 TestDeliveryPortCollision。先由独立回环 HTTP 服务占住测试配置的控制器端口，再将这份配置交给真正的内核。Windows 监听归属检查 15.22 秒返回启动失败，没有向占位服务发出任何请求、没有遗留内核、发布监听或保存错误配置。保留原有超时和明确失败，此项不接着做性能调整。
- 保持占位服务运行，重新正常启动，从新端口完成转发。调用 prepareSleep 和 resumeNetwork，原监听和进程未变，再次收到正确响应。未让电脑进入睡眠或修改系统设置。见本机 .cache/delivery-port-d5ce166.log，临时用例与 -overlay 文件在 .cache/delivery-port-d5ce166，未扩大常规套件耗时。
- 只读 fetch 确认 origin/main 仍为 f29a91d。此前自动审批曾拒绝清理四个临时 WebView2 目录、早期未签名安装器样本、首轮旧用量互通目录和三个窗口故障隔离目录，理由仅为 blocked by policy。未绕过拦截。这些本机临时文件均不属于仓库及交接包。

## 2026-12-16，当前内核后台样本与无法恢复时的原生提示

- Windows x64，真实内核 e36dae5a，隔离档案，youyucheck -soak=15m。经主窗启动本机连接，隐藏并释放窗口。61 次回环转发全部成功，每次 8192 B，每 20 次换连接。停止后本机统计下载 508069 B、上传 5856 B，程序与内核均正常退出。15 次采样跨度 842.13 秒，两个进程 PID 不变，WebView2 数量均为零，工作集合计均值 64.26 MiB，私有提交均值 114.20 MiB，两进程合计使用 0.03125 秒 CPU，约占单逻辑核 0.00371%。主程序句柄 407 至 417，内核 190 至 201，需结合更长样本判断。数据见本机 .cache/delivery-soak-d5ce166。
- 用普通 Windows GUI 和独立的 APPDATA、LOCALAPPDATA、TEMP 与 WebView2 目录，放入损坏主档、损坏备份、无效增量和初始化标记。UI Automation 实际读到“无法安全恢复本机流量，原件已保留。请先备份 v2 目录，再还原同一次备份的本机流量文件和增量。”首次按 Button 查找关闭控件未命中，系统将其列为 Pane。核对“关闭”文字及区域后，用本次进程的 WM_CLOSE 关闭，程序退出码 1，四份文件逐字节不变。见 .cache/u-385e3/result.log。

## 2026-12-16，当前构建三小时后台验收收尾

- 北京时间 17:04 至 20:04，Windows x64，当前验收程序和内核 e36dae5a。使用 -soak=3h，在隔离档案的真实窗口启动本机代理，关闭云服务，隐藏并释放全部窗口。每 15 秒只向回环目标转发 8192 B，每 20 次换连接。721 / 721 次状态和长度正确，监听不变。停止时读取本机计量下载 6,005,209 B、上传 69,216 B，与早期同负载结果一致。主程序和内核均已退出，测试退出码 0。
- 每 5 分钟记录主程序及其内核，共 36 次，首末跨度 10,505.03 秒。PID 和进程数稳定，WebView2 子进程始终为零。两进程工作集合计首末 62.39 / 66.88 MiB，均值 65.95 MiB，逐小时均值为 64.87、66.30、66.67 MiB。私有提交均值 114.34 MiB。累计 0.765625 秒 CPU，相当于单逻辑核约 0.00729%。主程序句柄固定 401，goroutine 在 15 至 18 之间。内核句柄从 188 分段升至 189、191 和 199，最后 6 次为 199。保留为后续长时观测项。上述仅覆盖这一负载，无法据此断言永不增长或公网、整机睡眠恢复正常。本机证据 .cache/delivery-3h-d5ce166/{out.log,stats.csv}。
- 当时只读同步后 origin/main 保持 f29a91d。四项修复、两项订阅回归和自然切换已收尾。c3d3c88 与 f1c6904 的产品和测试代码相同。原离线 Git 包留在 Windows 本机备查。

## 2026-12-16，Windows 阶段转交 GitHub 开发分支

- 交接前工作区干净，origin 拉取和推送均指向 fishknowsss/YouYu。远端仅有 main，尚无同名开发分支。f1c6904 相对 origin/main 领先 89 个提交、落后 0 个，无合并提交。两个稳定版标签的对象和目标提交与 GitHub 一致。
- git fsck、git diff --check、npm run validate:repo 通过。核对上述提交的 373 个新增或修改路径和 1,244 个新增文件版本，未发现新增真实凭据、私有订阅、用户档案、签名密钥、安装包或验收缓存。命中的示例来自测试及演示。报告只保留脱敏结果，原始日志在本机。
- 本次仅调整 AGENTS.md 和 LOG.md。接续以文首 GitHub 分支为准，交接消息给出推送后核实的完整提交号。现有 Validate 仅由 main 推送、拉取请求或手动触发，开发分支推送不代表远端验收已通过。未安排合并、标签、发布或部署。Windows 至此停止开发和调优，等待 Mac 实机反馈。

## 2026-12-16，Mac 接续基线

- Apple M5 Pro，macOS 27.2，Node 24.14.1，Swift 6.4。已读工程约定、全部日志和发布清单。工作区干净，origin 与交接一致，两端开发分支无分叉，较 main 领先 90 个提交。末笔只改 AGENTS.md 和 LOG.md。修正 zsh 把 `$branch:r` 当成变量修饰符的问题。git fsck、git diff --check、仓库卫生检查通过。复查相较 main 新增的 1246 个文件对象，凭据模式仅命中 invalid.example 的拒绝测试。
- [首次 Validate](https://github.com/fishknowsss/YouYu/actions/runs/49833691807) 的 Mac 任务在内核预检获取发布元数据时 curl 连续返回 403，本机相同预检通过。先让 Actions 的 gh 使用当前仓库只读权限，保留原下载量、速度门槛和后续校验。完成条件为两端实际完成预检及内核校验。
- 本机独立编译 platform.swift，verify-restore 和 verify-cross-nic 通过，verify-preferences 在提交临时偏好时失败。用全新和预建的临时 plist 单独重现，普通用户的 SCPreferencesLock 和 SCPreferencesCommitChanges 均返回 1003。须在不提权的情况下验证真实 SystemConfiguration 数据结构、落盘重读、切网、失败重试、保留手工更改和还原。实际系统授权和 ApplyChanges 另验。

## 2026-12-16，双端首轮排障

- 0039cc7。项目单独使用 Go 1.27.5，npm ci、go -C native/mygo mod download 与 mod verify、typecheck、lint、vet、validate:repo 以及发布脚本 14 项通过。本机 format:check 还扫描到旧版忽略目录 .mygo/smoke.ts，原件未动。对 git archive HEAD 的完整快照使用同一依赖和原命令通过。内核预检、上游定向测试和 validate:mihomo 通过，Mac 1.19.28 为 28,409,954 B，SHA256 8a0bf4477f49a77f4883856086b1378d2e9f0b3b8df0e52b2bc4a881180e742d，与 Windows 交叉构建一致。配方只增加预检后移除 Actions 凭据，对应源码 SHA256 26d86f51cc5fc89d5e884f893dc1030b0eaf43898295e15661e2e49c19ffe6ca。
- 首轮 Windows 的 TestWindowsShellRegistration 在第二次登记刚创建的快捷方式时失败。原先用 [IShellLinkW 的原始路径](https://learn.microsoft.com/en-us/windows/win32/api/shobjidl_core/nf-shobjidl_core-ishelllinkw-getpath) 直接比较，未处理环境变量和临时目录的短名称。改为取展开路径，必要时仅对已知本机安装目录求长名称，仍要求准确目录和文件名。增加含空格的长短目录、同名异处及错误文件名验证。Mac 交叉编译 Windows 安装包测试及 vet 通过，登记、回退与卸载待真实 Windows runner 复验。

## 2026-12-16，Mac 隔离偏好和真实窗口，Windows runner 权限

- [4c4a6c3 的 Validate](https://github.com/fishknowsss/YouYu/actions/runs/49836012422) 双端预检、精简内核校验、竞态和覆盖率通过。Windows 第二次登记已通过，独立 Windows PowerShell 5.1 边界通过，安装后等待启动确认 45 秒超时。Mac 已通过窗口组合，在临时偏好提交重现 1003。
- [Windows 托管 runner](https://docs.github.com/en/actions/reference/runners/github-hosted-runners) 以管理员运行。应用在就绪握手前拒绝管理员并显示对话框。仅 CI 验收子进程使用 [当前用户降权](https://learn.microsoft.com/en-us/windows/win32/api/securitybaseapi/nf-securitybaseapi-createrestrictedtoken)，保留产品权限检查、原超时和所有步骤。降权工具通过 Windows amd64 交叉构建及 vet，待复跑。
- 本机首次用临时源码快照核对格式，Vitest 误收集仓库缓存内的重复测试，已把本次快照整体移出项目再按原命令运行。YOUYU_TEST_COVERAGE=1 npm test 通过 41 个文件 276 项，前端关键行 92.4%，Go 业务语句 78.6%，两组 Go 套件和 test:race 通过。Mac 真实开发应用 test:payload 往返 19,141,651 B，非安装包。
- 实窗首轮捕获截图时，结束隔离内核后窗口保持运行中。加诊断复现 document.hidden 为真，监听已关闭、页面无异常。只让验收版的主窗在交互期间保持可见，产品隐藏暂停策略不变。YOUYU_VERIFY_DELIVERY=1 损坏原件和 missing 缺失两种夹具分别还原 37 / 49 B。missing 另开 YOUYU_VERIFY_LARGE_NODES、YOUYU_VERIFY_CAPTURE、YOUYU_VERIFY_APPEARANCE 和 YOUYU_VERIFY_HIBERNATE。在 Retina 2×，380×420 与 885×590 的内容、整窗和实际最小尺寸一致。重载保留位置。4096 节点首屏挂载 24 行，滚动保留焦点、中途选点停止、15 个回环探测、暗亮五页、云权限、在途取消、断核重连、四项修复和两项回归均通过。桌宠 4 轮释放，主窗重开 10 次平均 103 ms、最慢 109 ms，等待设为验收用的 150 ms。
- Swift 以系统原生 SCNetworkSet、Service 和 Protocol 创建隔离档案。无授权时明确断言原生锁及系统提交均被拒绝且未创建文件。在仅限验收的临时目录中原子保存同一份配置并由 SystemConfiguration 重读。生产仍走原授权、独占锁、提交、生效和回读。三个 verify 子命令在 M5 Pro 通过。

## 2026-12-17，临时签名升级和 Windows 标准权限

- [70d2ae4 的 Validate](https://github.com/fishknowsss/YouYu/actions/runs/49839138335) 与本机均通过 Mac 业务套件，随后在 bundle.Pack 拒绝 Go 测试二进制。go version -m 确认 go test 的模块名多了 .test。保持包体校验不变，只有旧版测试驱动扮演更新发起者和回退程序，新版用 go build 构建实际 GUI，使用独立标识、HOME、CFFIXED_USER_HOME 和临时签名。只按临时应用的标识及准确可执行路径退出。
- M5 Pro 的 TestMacInstallLifecycle 6.02 秒通过，含错误签名拒绝、坏数据目录触发自动还原、原件不变、主窗就绪才提交、备份清理与 codesign 深度检查。与正式 Developer ID、公证或线上旧版升级分开。Windows 子进程创建失败，受限句柄没有继承用于启动自身子进程的 TOKEN_ASSIGN_PRIMARY。CI 启动器补齐该句柄访问权，仍断言已降权，未改变用户账户、UAC 或正式应用。交叉构建、vet 通过。

## 2026-12-17，Mac 监听归属与进程回收基线

- [d608b20 的 Validate](https://github.com/fishknowsss/YouYu/actions/runs/49841744580) Mac 全部通过。Windows 前两组 Go 通过，youyucheck 的 TestLiveRefreshLeavesControlsAvailable 更换地址超过原 1 秒，模式切换 285 ms，业务包 47.48 秒。此前同用例和这轮普通组均通过，尚不能归因为锁或 I/O，不改用例时限。Windows 安装和实窗仍须复验。
- Mac 主程序原来没有实现可选的监听归属接口，隔离适配器也会丢失此检查。M5 Pro 真实内核 TestLiveMacPortCollision，把本机临时 HTTP 服务放到候选控制端口，原逻辑一秒内收到 9 次请求。改为每个平台在启动准入直接核对，Mac 仅查询本次子进程的 IPv4 回环 TCP 控制和混合监听、UDP 混合和 DNS 绑定。无原生能力时拒绝准入。没有周期性全机扫描。
- 同用例修复后零请求，取消不留子进程、未发布端口，重连转发成功。另用 go test -overlay 去掉夹具提前取消，按产品原 15 秒时限实测 15.219 秒报冲突，仍零请求。Mac test:race、双标记 vet、validate:repo、真实窗口 256 节点及 10 次重开通过。Windows amd64 业务测试交叉构建与 vet 通过。TestLiveRouteRecovery -count=3 从第三次最终 TCP 失败到新请求读完为 23.703 / 33.106 / 22.316 ms。各 2 次健康请求，原流可读完。
- 另用隔离的 -soak=1m，在释放所有窗口后确认唯一子进程的路径和父子关系，终止本次验收宿主。4 秒后内核仍在，已核验并结束该测试子进程。接下来须在无轮询、无新增常驻进程的前提下解决该残留，仍保留正常停止先恢复代理的顺序。

## 2026-12-17，Mac 宿主意外退出

- 基于 ba277fd。仅受管的 Darwin 内核继承一个独立管道读端，进程存续期由桌面持有写端。父进程崩溃时管道关闭，内核沿用自己的 SIGTERM 收尾。未增加巡检、守护进程或额外监听。正常启停、只读校验和提权中继的顺序不变。系统代理在意外退出后仍依赖下次启动恢复，真实系统接管未执行。
- npm run build:core 预检、validate:mihomo、test:race、TestLiveMacOwnerExit -race、YOUYU_USE_BUILT=1 npm run test:mac:suite 通过。Mihomo 1.19.28 Mac arm64 未签原件 28,410,002 B，SHA256 1656c3fda0a3ca12d2bb7f673e4c0d104f15a34a268dc0b65643379e61687e3c，双平台对应源码 6cc4ac3c19f5c68b5b2a5431c13c7b832b491521b4572260dce8007b72d270c0。重新按前述方式终止宿主，约 32 ms 后已无该子进程。普通启动、切网、重连、停止、临时签名更新与回退通过。

## 2026-12-17，Windows CI 临时档案与诊断

- b331a55。对照最近几次 Windows 的 youyucheck，业务包由 20 至 21 秒升至 47 秒，慢在更换订阅路径，本机相同真实内核用例通过（两次切模式各约 4 ms）。未能证明是操作锁阻塞。改用 runner 分配的临时卷放置本次隔离档案，保留全部同步写入、原 1 秒时限、默认并行和失败状态。逾时会同时给出已发请求数和两个旧传输的取消状态，便于区分本机提交慢和下载未被中断。
- 仅在载荷验证通过后，独立的安装、窗口和普通程序检查可在一次任务中收集结果，任一失败仍令任务失败。工作流测试 4 项、lint、格式及 validate:repo 通过。上一阶段的两项 Mac 修复与本轮合并推送验证。

## 2026-12-17，跨网络服务提交中断

- c07a02a。把两个原生 SCNetworkService 放入同一份隔离的临时偏好。第一次切换在写下恢复记录后让偏好提交失败，重复同一路线，原实现报“重试没有完成跨网卡代理交接”。新服务在实际写入前就被视作已经接管。
- 仅对切换中新加入的服务标记尚未提交，重复通知时按 HTTP、HTTPS、SOCKS 和自动配置分组，只接续仍匹配交接前原值的组。提交已写盘但生效失败的重试仍需 Apply，生效并核对后才撤去旧记录。旧格式可读。断点期间另改 HTTPS，实测 HTTP 和 SOCKS 接续成功，手改 HTTPS 和例外列表均保留，旧网卡恢复，停止后恢复新网卡。三个 Swift 子命令、npm run build 和 YOUYU_USE_BUILT=1 npm run test:mac:suite 通过，含实际内核与临时签名回退。真实系统设置、权限和外部切网未动。

## 2026-12-17，Windows 托管验收进程

- [c07a02a 的 Validate](https://github.com/fishknowsss/YouYu/actions/runs/49848278072) Mac 全部通过。Windows 三组业务测试 21.752 / 17.711 / 17.539 秒通过，订阅切换维持原 1 秒要求。Windows 内核仍为 e36dae5a，两端对应源码同为 6cc4ac3c。降权子进程已启动，三个独立检查均在工具初始化时失败，Go 报无法打开匿名管道，未到应用握手。
- 仅给本轮 CI 的受限子进程设置新建对象的默认访问列表，限当前用户和系统。保持移除管理员权限，原 runner 的权限、磁盘 ACL、真实应用及用户环境不变。Windows amd64 交叉构建和 vet 通过，待远端实测。

## 2026-12-17，首轮双端通过与原生桌宠

- [1d2fdb4936cce7c59a6caf853fc6b2549a4c6ca3 的 Validate](https://github.com/fishknowsss/YouYu/actions/runs/49850991029) 两端全部通过，含 Windows 降权后的安装回退、WebView2、普通程序和 Mac 的原生业务、升级回退。保留先前失败记录。go -C native/mygo test -tags legacyinterop -run '^TestV1Interop$' -v ./internal/biz 在 M5 Pro 调用原 v1.8.7 存储代码交叉读写，回退后合计 25 / 36，待报 0 / 0。
- 对照 mac-v1.8.21 留存的明暗五页画面。标题栏、五页导航、工作区、桌宠动作和设置分组延续，保留节点筛选，默认本机模式不显示同步。YOUYU_VERIFY_MOTION_REPORT 分明暗两次核对分段按钮、导航和 8 次模式切换，切换帧间隔中位数 16 至 17 ms，单帧最大 24 ms，均无异常。
- 用独立标识、临时签名与空 HOME 运行普通应用。从创建进程起到首次出现桌宠 1404 ms、小白主窗到 380×420 为 1603 ms。Cmd+, 到设置，Tab 焦点可见。Cmd+W 隐藏主窗，桌宠 Return 挥手、Esc 和 Cmd+W 关闭，第二次启动唤回原位置 885×590 用时 521 ms，Cmd+Q 返回 0，相关进程退出。主窗与宠物、仅宠物、仅菜单栏分别采样 12 / 15 / 10 秒，宿主 CPU 占单核 4.06% / 4.57% / 0.001%，物理占用 149.85 / 149.81 / 68.69 MiB，不含系统托管的 WebKit。
- 键盘唤起的矩形焦点穿过触手，透明角也落在旧点击框内。共享播放器在气泡之前沿角色内缘着色，所有像素透明度保持不变，Mac 取当前画面的可见像素判断命中。TestFocusPreservesSprite 先失败后通过，1× / 1.5× / 2×、两端像素顺序、失焦复原、减少动态、竞态、vet 与 Windows 交叉构建通过。24 动作未聚焦合成图 SHA256 仍为 941bfceb8cb2c8a1fe8b943a813843dc3a5134a5707ca74124b2dcb06a9f3eca。
- Apple Silicon 的 youyucheck 启用 YOUYU_VERIFY_PET_INPUT=1，运行 -interaction。实测两个 2× 屏幕的 AppKit 透明窗口、可见与透明点的忽略鼠标状态、跨屏拖动取消与放下、辅助功能触发挥手、主屏右下方通知 (1536,775) 336×188。输入使用窗口内测试坐标，未移动系统指针。仅验收版包含此入口。

## 2026-12-17，Mac 旧版往返和全屏基线

- 269cadf。用 git archive mac-v1.8.21 提取 Go 业务源、go.mod 与 go.sum，测试进程调用原 TrafficStore，独立临时档案和替代密钥。2.0 以 go test -race -overlay 读两种旧账本。未启用云服务时旧文件字节不变。测试账号接续 10 / 20 的已有批次后为剩余 15 / 16 保留原件，两端编号和时间一致。旧程序确认、再入 2.0，合计 25 / 36、待报 0 / 0、节点时长 800 ms。旧加密口令逐字保留，设备种子在打开云账本时加密，未触碰钥匙串或真实账号。
- 普通应用用旧版隐藏桌宠偏好和 --mygo-opened-at-login 模拟启动来源。无可见窗口、无同组新 WebKit 进程，物理占用 27.16 MiB。第二实例到首窗 528 ms。主窗和同次启动的 WebContent、GPU、Networking 进程按责任组和创建时间取样，12 秒后 RSS 合计 227.17 MiB、物理占用合计 86.36 MiB、CPU 占单核 0.374%。关窗后 WebContent 和 GPU 消失，宿主及 Networking 合计 50.92 MiB、CPU 0.001%，再唤出 268 ms。进程合计可能重复计算共享页。退出码 0。未注册真实登录项。
- 用临时 go build -overlay 扩展 youyucheck。主窗在两块 Retina 屏均为 885×590。首次绕过菜单通知直接调用业务，页面未刷新。改走实际 runTrayCall 验证隐藏时暂停、再显示读取新模式和前台切回。切换中在 831×572 反向回到原位置。只在窗口里模拟 JS 减少动态，切换约 43 至 45 ms。WebKit 测试方法未触发退出事件，随后按独立主窗 WKWebView 确认其内容进程，单独结束该进程，收到真实 terminated。原主窗、位置、运行状态和内核监听保留，重连及节点操作通过。临时探针不进产品。
- 复现专业模式进入原生 1888×1062 全屏，来回切换后退出尺寸正常。切到小白后直接退出却仍为 885×590，只有最小尺寸变成 380×420。完成条件为退出全屏或取消最大化后按最后选定的模式还原，保留专业模式原有尺寸和中心，同模式回返不重置用户窗口。

## 2026-12-17，主窗退出全屏和最大化

- 旧实现按相同 3 秒观察期仍停在 885×590。现在只在扩展窗口内记录首次切换前的模式，待系统还原普通窗口后用共享布局逻辑应用最后的选择。回到原模式不改变用户尺寸。Mac 窗口菜单接入 MyGo 原生全屏命令。
- 在两端 Validate 的 test:window 增加 YOUYU_VERIFY_EXPANDED=1。全屏切小白再退出，最大化切专业再还原，均需收到原生事件并核对内容、最小尺寸和原始位置。M5 Pro 与 YOUYU_VERIFY_DELIVERY=1、YOUYU_VERIFY_HIBERNATE=1 组合通过。主窗 10 次重开平均 100 ms，最慢 105 ms。定向竞态、Windows amd64 youyucheck 交叉构建及 vet、工作流测试和格式检查通过。Windows 事件与恢复待本次远端验证。

## 2026-12-17，Mac 桌宠独立运行基线

- 0ea2b22 普通程序。Cmd+, 从桌宠打开设置，Ctrl+Cmd+F 两轮进出全屏，Retina 截图实际 1770×1180 → 3776×2124 → 1770×1180。Cmd+Q 退出码 0。
- 仅启动底栏睡眠桌宠，空临时档案放置旧版可见位置 (1612,767)，通过登录标记避免创建 WebKit，实际仅 190×212 透明面板。15 秒 CPU 占单核 5.344%，物理占用 136.66 MiB。2× 同姿态播放器基准约 306 微秒一帧。只对照一次 AppKit 图像显示路径。用同一姿态、帧率、输入和时长，若宿主 CPU 不能明显下降，或画面、交互和释放有回退，保留原实现并结束这项优化。
- 同机同版本改用 CALayer 直接显示每帧 CGImage，保留动画节奏和角色。15 秒宿主 CPU 5.884%，RSS 131.16 MiB，物理占用 57.95 MiB。普通与聚焦画面正常。物理占用下降，宿主 CPU 未改善，无法推断整个系统的显存或功耗。保留原 NSImage 路径，不追加优化。

## 2026-12-17，工具链审查与本机复验

- 0ea2b22。npm audit 在本分支的开发依赖中列出 5 项。对照 [minimatch](https://github.com/advisories/GHSA-3924-r96c-gp9w)、[semver](https://github.com/advisories/GHSA-rfgr-cjwv-66j6) 和 [ws](https://github.com/advisories/GHSA-37g9-w4hg-h9qr) 公告，仅更新 minimatch 到 11.0.13、Miniflare 引用的 ws 到 8.23.3，锁文件保留 semver 两个主版本并分别补到 6.3.2 / 7.8.6。未升级 Wrangler，未动 Worker 源码或部署配置。npm ci 后 npm audit 为 0，锁文件无生产 npm 依赖。
- M5 Pro。npm run test:race、vet、test:payload、YOUYU_USE_BUILT=1 npm run test:mac:suite 通过，含真实内核与 TestMacInstallLifecycle。未分发的应用归档 19,146,291 B。npm run lint、typecheck、test:worker（98 项）、typecheck:worker、build:worker（仅 dry-run）、YOUYU_TEST_COVERAGE=1 npm test 通过，前端 41 文件 276 项，关键行 92.4%，Go 业务语句 78.9%，普通与 youyucheck 均通过。临时源码快照加本次依赖清单运行原 format:check、site:build、site:check，README 与 docs 逐文件无差异。工作区 validate:repo、git diff --check 通过。

## 2026-12-17，Mac 原生切网通知审查

- 4a44bff。Go 只对成功的线路去重，Swift 却按最后发出的线路先去重，不知道接管结果。以临时 Swift 数据源向原 publishServices 依次送入一次以太网、三次同一 Wi-Fi，管道只收到 2 行。第一次 Wi-Fi 接管若失败，后续相同通知到不了共享层。完成条件为失败后原生通知可触发重试，成功后相同通知不再接管，不引入轮询和新监听。
- 去掉 Swift 的发送前去重。相同夹具复测为 4 行，3 次 Wi-Fi 通知均保留。把原生 verify-cross-nic 输出的三次相同线路送入 check.mjs 的隔离管道，在第一次实际重绑处注入失败。npm run build 与 YOUYU_USE_BUILT=1 npm run test:mac:suite 通过，原 5 秒内重新接管成功，仅新增一次有效接管，原监听保留。后续切回、隧道替身切网与睡眠恢复、签名回退通过。格式、脚本 lint、validate:repo 通过。

## 2026-12-17，小屏窗口还原

- [4a44bff 的 Validate](https://github.com/fishknowsss/YouYu/actions/runs/49866568002) Windows 通过，包括全屏、最大化、普通入口、安装回退与 10 轮重开。Mac 托管机初次专业窗口 480×320，全屏切小白后还原 380×420，最大化再切专业时 3 秒后仍为 480×420。M5 Pro 实际 885×590 时未见此现象。
- 本机随后锁屏，完整全屏无法获得焦点，隐藏页面也不会刷新断核状态。另用临时验收覆盖把窗口目标设为 480×320，单独缩放可恢复。模拟在取消缩放后一帧再送一次旧尺寸，重现新的布局被覆盖。托管机上是否同一时序需复验。保持原有 3 秒和位置、最小尺寸、实际内容断言。
- Mac 退出缩放或全屏时，仅在最后一组原生 resize 通知期间临时监听，静止 50 ms 后进行一次布局。不为普通缩放和闲置保留监听或计时器。Windows 继续直接响应恢复事件。小屏覆盖中晚送一帧的用例已通过，专业模式 480×320、原中心、最小尺寸和 WebKit 视口保持一致。正式用例要求实际进入扩展状态，Mac 同时要求网页尺寸跟上原生窗口，失败附各阶段尺寸。定向竞态、vet、Windows amd64 交叉构建与 vet、仓库校验通过。

## 2026-12-17，Windows 签名包验收调用路径

- a256998。审查发现 Build Desktop 通过 go test 直接启动 Windows 安装生命周期，绕过了 Validate 的普通权限入口。签名 GUI 也要经过启动权限检查，预计会重现最早的握手失败。仅统一两条流水线调用方式，安装器及待比较目录必须仍取本次签名构建。不得对应用本身降标或跳过嵌入载荷比对。未触发受保护环境或签名工作流。
- Build Desktop 仍显式指定本标签的安装器，改调 npm run test:install。脚本在有安装器时只用 windows-release 目录，没有时使用开发目录。两者在 Windows 托管环境都先经现有普通权限进程，再执行同一个 TestWindowsInstallLifecycle。新增工作流测试原先失败，改后工具链 34 项通过。用本地进程替身分别检查两种入参、权限分派、测试名、路径和安装器透传。脚本 lint、格式和仓库检查通过。真实签名安装器未构建。
- 89ccf6a。actionlint 1.7.12 校验 Validate、Build Desktop、Publish GitHub Release 通过。

## 2026-12-17，保留进入全屏前的实际窗口

- [a256998 的 Mac 日志](https://github.com/fishknowsss/YouYu/actions/runs/49869244627/job/153674701476) 显示仅延后布局仍未解决。初始专业窗 (272,141) 480×320，缩放还原时最小尺寸仍对，但已保存的专业窗和实际窗口都成了 (322,91) 480×420。说明在退出全屏后才取普通尺寸会把旧位置和小白高度一起记入专业模式。改用 AppKit 进入全屏前的实际窗口记录，保留用户手动调整，退出时仍按当前显示器工作区收敛。
- 同次 Windows 作业全部通过。M5 Pro 只向隔离主窗投递全屏前通知，用 AppKit 缩放和原生位置回写模拟相同偏差。对照 a256998，先重现专业窗比原来高 100、位置偏移 (+50,-50)，改后原尺寸、原中心和最小尺寸均通过。每个观察者只对应这一扇主窗，销毁时撤销。Windows 继续采用系统恢复的普通窗口位置。两端 vet、交叉构建、validate:repo 通过，待远端复验。

## 2026-12-17，Mac 本轮代码审查和双平台复验

- [cc0a120 的 Validate](https://github.com/fishknowsss/YouYu/actions/runs/49871463446) 第 1 次运行成功。[macos-15](https://github.com/fishknowsss/YouYu/actions/runs/49871463446/job/153682499050) 和 [windows-latest](https://github.com/fishknowsss/YouYu/actions/runs/49871463446/job/153682498510) 均为 41 个前端及工具测试文件 277 项，另含 Worker、Go、竞态、内核、载荷、实窗与更新。两端均为 380×420 → 480×320 → 全屏切小白并还原 380×420 → 最大化切专业并还原 480×320，最终位置未变。Windows 隔离安装主窗就绪 2038 ms，首次关闭到 GUI 与 WebView2 退出 1913 ms，安装失败还原及卸载通过。
- 托管机 10 次重开的平均 / 最慢，Mac 2845 / 3329 ms，Windows 316 / 548 ms。M5 Pro 之前同场景约 100 ms，未以托管机数值推断同一台设备出现回退。保留速度差异供实机反馈。Mac 本机重新构建普通版和验收版，去除临时覆盖。应用各文件合计 44,360,050 B，test:payload 归档 19,147,830 B，未制作分发包。临时签名深度检查、test:mac:suite 和 TestMacInstallLifecycle 再次通过。
- [PR 审查](https://github.com/fishknowsss/YouYu/pull/21#pullrequestreview-6377709302) 对应上述代码提交。复核窗口与业务权限、云服务撤销与请求取消、旧账本、系统代理、内核归属与回收、安装回退和工作流。未代替独立批准。保持草稿，未处理 main 的旧依赖告警。

## 2026-12-17，Apple Silicon 长稳和最终验收

- M5 Pro 上 00:31 至 03:31，b331a55 的独立验收应用运行 `-soak=3h`。临时 HOME、隔离网络设置和回环服务，关闭主窗、通知和桌宠后，持续使用同一监听及一个内核子进程。每 15 秒读取 8192 B，每 20 次关闭空闲连接。721 / 721 成功，统计下行 6,005,209 B、上行 69,216 B。正常停止后监听清空，退出码 0，按 PID 和启动时间复核宿主与内核均已退出。
- 每 5 分钟读取一次进程资源，共 36 组。宿主和内核合计物理占用首末 78.41 / 79.69 MiB，均值 78.51 MiB，最高 80.33 MiB。RSS 合计均值 112.96 MiB。首末样本间隔 10,500.47 秒，合计 CPU 时间 7.859 秒，约占单核 0.075%。宿主文件描述符始终 19，内核始终 16。验收程序每 20 次请求记录的 Go 协程数为 18 至 20。该长稳不涵盖真实系统接管、桌宠常显或公网负载。长稳程序与 cc0a120 本机开发包的签名后内核 SHA256 同为 942274d5a46c8070040a28f9abd1f44c4aed705166b9243281d73188392942b1，业务和回环测试路径相同。
- cc0a120 重新在本机可见桌面运行验收程序 `-verify-window`，启用 `YOUYU_VERIFY_EXPANDED=1`、`YOUYU_VERIFY_DELIVERY=missing`、`YOUYU_VERIFY_HIBERNATE=1`、`YOUYU_VERIFY_LARGE_NODES=1`、`YOUYU_VERIFY_APPEARANCE=1` 和 `YOUYU_VERIFY_CAPTURE=1`。全屏和最大化退出后 380×420、885×590 及位置正确，专业模式重载保留 (502,78)。缺主档恢复 37 / 49 B，4096 节点挂载 24 行，测速中切换与取消、明暗五页、断核重连、订阅和云授权失败回退均通过。桌宠释放 4 轮，主窗释放等待 150 ms，10 次重开平均 115 ms、最慢 136 ms。
- 交接前重新核对 origin、远端开发分支、main 和两个旧标签的目标。当前仅把实测结果和 Windows 待验项写回本文件，最终提交以交接消息和 PR 检查为准。未合并 main、发布、部署或变更生产环境。未接管真实系统网络，未修改用户档案和登录项。

## 2026-12-17，Windows 主程序按用户选择的权限运行

- 基线 `c93d99b`。用户明确允许右键“以管理员身份运行”。原清单已是 `asInvoker`，主程序、TUN 授权预检和会话启动却各自拒绝已提权的进程。完成条件为双击和登录启动不主动提权，管理员启动能进入同一主程序，开启 TUN 复用已有权限并保持会话隔离。最初保留安装器原有的普通权限要求，下文已按反馈取消。使用隔离夹具与托管检查，真实 UAC 和系统网络接管另验。
- `9212e42` 让 Windows 主程序沿用调用方权限。重复打开沿用单实例唤窗。普通进程只在启动 TUN 会话时请求授权，已有权限时直接启动同一程序的固定助手，不继承句柄。助手继续验证权限、会话、同一用户、父子进程、内核摘要与监听归属。这一版在更新前提示重开，下文已撤销。
- M5 Pro 上 Go 1.27.3，Windows amd64 交叉构建、主包和 tunwin 测试编译、普通与 youyucheck 的 vet 通过。Mac 主包、internal/update 测试及竞态检查通过。actionlint v1.7.12、工作流格式、publication 5 项及 `npm run validate:repo` 通过。Validate 在原普通权限检查之外，新增使用 runner 现有权限执行 `TestWindowsProductProcess/manual`，读取成品内嵌清单，比对父子权限，核对隔离迁移、WebView2 实窗、释放与重开。握手夹具只交换本机管道消息，不启用 TUN 或请求 UAC。
- [f8ce060 双端 Validate](https://github.com/fishknowsss/YouYu/actions/runs/49890034435) 通过。Windows 普通权限及托管机原有管理员权限实窗分别为 945 / 1136 ms，第二次唤回为 491 / 475 ms，两次关窗后 WebView2 最慢 1773 ms 释放。
- 用户要求两种方式直接可用，去掉自行切换权限的负担。`666aa52` 取消当前用户安装器、完成安装、卸载及更新的权限拦截，设置页不再建议管理员重启。保留同一用户目录和 HKCU 注册、签名验证、父进程握手、更新回退、忙碌保护及 TUN 校验。重复打开只唤回现有实例。常规启动不请求提权，开启 TUN 时按需使用系统授权。托管机沿用现有权限增加同一隔离安装、升级回退与卸载检查。Mac 本机 Windows x64 交叉编译、vet、相关前端与工作流 29 项、类型、构建、网站生成与仓库检查通过。
- [08adaff 的双端 Validate](https://github.com/fishknowsss/YouYu/actions/runs/49892264470) 首次通过。Windows 托管进程已有管理员权限，实际主窗 599 ms 可见，关闭两轮后 WebView2 最慢 1760 ms 释放。相同隔离安装检查的主窗就绪 618 ms，关闭至进程退出 1669 ms，自动更新失败回退、旧程序重开及卸载保留档案通过。未执行实际提权或真实安装。

## 2026-12-17，Mac 启动首帧与本地预览

- 基线 `666aa52`。用户在稳定版 1.8.21 观察到主窗和桌宠启动闪白。当前 /Applications 仍是原版。2.0 主窗在 React 挂载后显示，桌宠已改为透明原生面板，须核实实际可见帧。用独立临时档案验证，目标为首帧直接出现内容、桌宠无白色底板，不增加固定等待。保留可单独打开的 2.0 预览，不替换原版。
- M5 Pro，macOS 27.2。使用本地 Go overlay 仅采样本进程主窗和原生桌宠，按当前 PID 和窗口号过滤，独立 HOME、临时档案和应用标识。设置应用自身明暗外观，记录从首个可见像素起的 450 ms。早期 2.0 的 React 挂载信号先于合成，主窗深色样本约 94 ms、浅色约 28 ms 后才出现界面。首个键盘接收者被 AppKit 自动设为右上角按钮，未按 Tab 已出现 2 px 紫框。桌宠首帧已有角色，未见白底。
- `bd49f6a`。完全隐藏时 WebKit 暂停帧回调，单等动画帧会触发 1.5 秒兜底，单等图标解码仍会短暂露出空窗。最终在原尺寸零透明度下无激活绘制，等图标解码和相邻两次动画帧回调后显示，保留错误页、迟到恢复和关窗取消处理。主窗、通知把初始键盘响应交给 WebKit，云服务弹窗先聚焦对话框本身，保留输入框引导和关闭后回到入口。实窗验收新增初始焦点、弹窗焦点、重建后可见性及透明度检查。
- `ca2b3cb`。实际按 Tab 发现中央图标仍有矩形框，改为用自身透明轮廓生成内描边。原有高对比度模式使用系统高亮色。Computer Use 实测初次打开焦点在网页，第一下 Tab 到模式按钮，第二下到一键连接，空格切换连接和停止，图标两种状态均无矩形框。没有禁用键盘焦点或移动鼠标。
- 最终界面资源与预览一致。浅、深各一次冷启动和三次主窗重建，8 次首个可见采样均包含完整图标及按钮，初始焦点均在页面。此次冷启动从原生 ready 回调到首帧为 571 / 425 ms，重建为 111 至 122 ms。桌宠首帧不透明区域约 16.7%，其余区域无白色面板。仅代表这台设备的采样，未替换或重启 1.8.21。
- `YOUYU_VERIFY_EXPANDED=1 YOUYU_VERIFY_APPEARANCE=1 YOUYU_VERIFY_HIBERNATE=1 YOUYU_MAIN_HIBERNATE_MS=150 YOUYU_VERIFY_DELIVERY=missing` 运行 Mac 验收程序 `-verify-window`，首启、明暗五页、全屏切换、云服务、断核恢复、桌宠四轮和主窗十轮通过。主窗重开平均 128 ms，最慢 132 ms。前端相关测试、Go 竞态和 vet、跨编译、`TestFocusPreservesSprite`、站点生成和仓库检查通过。
- 本机 `out/预览/YouYu 2.0 预览.app` 使用独立标识、临时档案与验收用回环服务，保留真实界面与内核，附带的节点仅供本地交互检查。测试构建通过本地 overlay 接入原有隔离适配器，禁用登录项和 TUN，不安装系统服务。退出后重置。此临时签名预览不进入仓库和分发包。
- [bd49f6a 双端 Validate](https://github.com/fishknowsss/YouYu/actions/runs/49896620457) 首次通过。两端新增的初始焦点和重建检查按平台执行，弹窗焦点、键盘导航、全屏、回收和升级回退通过。Windows 普通与已有管理员权限主窗 416 / 533 ms 出现。macOS 15 托管机 10 次重开平均 2065 ms，最慢 2360 ms。最终图标内描边与本记录的检查见 PR。

## 2026-12-17，Mac 下载恢复与候选复验记录

- Apple M5 Pro、macOS 27.2、Node 24.14.1。#23 的 `72ea7d3` 在 Mac 上 `npm ci`、`npm audit`、类型检查、构建、应用归档和原生实窗通过。Vite 7.3.8，审计为 0，17 个 Mac 页面资源与上版逐字节相同。[PR 双端检查](https://github.com/fishknowsss/YouYu/actions/runs/49994867815) 普通权限与托管进程原有权限的安装用例中，WebView2 自然退出 1853 / 1726 ms，退出码均为 0，保留 5 秒上限。
- `23e6747`。同一回环夹具只访问 GitHub 发布文件域名，初始节点连续三次连接失败。#23 能恢复，交接版 3 秒内未恢复。新增下载组把跟随主线的故障也当成临时覆盖失效。现按采样分组关系分流，临时备用退回默认，默认路径沿用主节点独立复测，回退前的故障不触发主节点复测。托管配置按实际生效的规则来源判断。
- 新分支重新 `npm ci`，0 个已知漏洞。使用 `GOTOOLCHAIN=go1.27.5` 执行 `go -C native/mygo mod verify`、`npm run build:core`、`npm run validate:mihomo`、`npm run build`。构建时原预检 0.95 MB/s。Mihomo 1.19.28 的 Mac 签名前 SHA256 为 `ecd1e781d210876272f8ecf9efdd518985b5c48fc25115584208945517914b05`。设置 `YOUYU_MIHOMO_DIR` 为开发包 Contents/Resources，执行 `go -C native/mygo test -race -count=1 -v ./internal/biz`，85 个顶层测试通过，无跳过。真实内核约 20.1 秒后只为后续下载换路，原传输完整，GitHub 主站和 Copilot 未换路，候选越组被拒。备用失败、手选接管和主节点故障恢复均通过。未重复 Windows 的公网限速实验。
- `230b213`。1× 屏幕 885×590 专业窗口，WebKit 在缩放网格里把侧栏算成 144 px，标题和连接卡片左缘分别 160.28 和 162.69 px。改用原生 Mac 网格自身宽度的 16%，保留宽度上下限与 2 px 验收标准。隔离 HOME，开发包与验收包页面一致。以 `YOUYU_VERIFY_EXPANDED=1 YOUYU_VERIFY_APPEARANCE=1 YOUYU_VERIFY_HIBERNATE=1 YOUYU_MAIN_HIBERNATE_MS=150 YOUYU_VERIFY_DELIVERY=missing` 运行 `-verify-window`。明暗五页、全屏最大化、重载、键盘焦点、订阅回退、丢失用量还原和真实内核恢复通过。桌宠释放 4 轮，主窗重开 10 轮平均 121 ms，最慢 126 ms。
- `YOUYU_USE_BUILT=1 npm run test:mac:suite` 通过隔离服务和临时签名安装升级、失败回退。系统事件及网络写入由夹具模拟。`npm run vet`、`test:payload`、`typecheck`、定向 lint 与格式检查、`site:build` 和 `validate:repo` 通过，官网生成无差异。未改日用版、系统设置或生产配置。
- [PR #24 首轮](https://github.com/fishknowsss/YouYu/actions/runs/50010989304) 的 Mac 通过，Windows 专业模式重载时 480×320 原窗失效，读到 0×0。验收程序在 DOM 出现后即可切走首屏，可能先于 WebView2 报告图标已绘制。未就绪时恢复逻辑会替换窗口。Mac 临时 Go overlay 模拟首帧回报延后 440 ms、首图已移除时不再回报，复现相同的原窗销毁和超时。仅在 `youyucheck` 中要求宿主先确认同一窗口就绪，再执行首次交互。未增加固定等待，重载仍限 3 秒，原窗及尺寸断言不变。相同夹具和移除 overlay 后的完整实窗均通过，后者损坏原档恢复 37 / 49 B，重开 10 轮平均 120 ms，最慢 127 ms。Windows 以本次修复后的双端检查为准。
- [52d8644 的 Windows 任务](https://github.com/fishknowsss/YouYu/actions/runs/50014477669/job/154172035087) 已通过原窗重载和十轮重开。独立的普通权限首装用例挂载耗时 26312 ms，关窗 5 秒时 GUI 已退出，WebView2 未退，临时档案仍锁定。相同产品代码上一轮首装退出 1830 ms，本轮随后六次启停均在 1760～1768 ms 释放，托管进程原有权限的安装用例退出 1674 ms。现有日志无法定位这次异常耗时，保留为 Windows 发布前冷机复测项。
- 首装测试原先共用 45 秒流程时限，可能漏报超过实际启动预算的握手。现在与 `Launch` 共用原有 25 秒上限，超限记为失败并继续取退出证据。仍以 WM_CLOSE 起 5 秒内 GUI 和 WebView2 都正常退出为准。在计时等待后从既有句柄读创建时间，分别记录启动至浏览器创建、创建至挂载和关窗至窗口销毁。未预热、强杀浏览器或调整重试。Go 1.27.5 的 Windows 安装用例交叉编译、两端安装包 vet 与本机隔离 `TestMacInstallLifecycle` 通过。
正式 Release v2.0.1 已由 Build Desktop run 50526962712 attempt 4 生成七个公开文件。macOS 与 Windows 构建、25 种 Mihomo 出站、安装、覆盖、回退、卸载和 Windows PowerShell 5.1 检查通过。Publish GitHub Release run 50529179967 已完成，远端七文件、SHA256 和两份更新描述核验通过。用当前更新客户端以 2.0.0 为基线检查 Windows 与 Mac feed 均返回 2.0.1，下载两个更新包并在写入临时目录时完成摘要验证。旧 Mac 1.8.21 feed 已切到 2.0.1 更新包，兼容格式的旧摘要签名验证通过。Windows 1.x 的 Electron/NSIS 更新器不能接收 MyGo 安装包，保留首次手动迁移边界。
