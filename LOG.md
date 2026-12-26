# YouYu 开发与交接

> 仅保留最近版本记录（2.4.0 及以后）。[2.3.10](docs/archive/LOG-2.3.10.md) 已归档。[2.3.9](docs/archive/LOG-2.3.9.md) 已归档。[2.3.8](docs/archive/LOG-2.3.8.md) 已归档。[2.3.7](docs/archive/LOG-2.3.7.md) 已归档。[2.3.6](docs/archive/LOG-2.3.6.md) 已归档。[2.3.5](docs/archive/LOG-2.3.5.md) 已归档。[2.3.0](docs/archive/LOG-2.3.0.md) 已归档。2.0.0–2.0.5 已归档至 [docs/archive/LOG-2.0.md](docs/archive/LOG-2.0.md)，2.1.0–2.1.6 已归档至 [docs/archive/LOG-2.1.md](docs/archive/LOG-2.1.md)，2.2.0–2.2.3 已归档至 [docs/archive/LOG-2.2.md](docs/archive/LOG-2.2.md)。

# 2026-12-27，2.4.2 正式发布

- `v2.4.2` 指向 `2be117231c6e93e810c8e44723542ac84222dc27`。Validate `51977453536` 八项通过，双端实窗在网站测试中途释放主窗并重开，恢复已完成行和运行中状态，整批仍为 17 次回环请求。Check Mac TUN `51978230076` 通过一次授权、三次启动、服务重载、转发与身份接续，未做整机重启。
- Build Desktop `51978229853` 和 Publish GitHub Release `51978882320` 通过。回下载验证 7 项资产、更新签名和 6 项 SHA-256。加速源的双端安装包与 Mac 更新包逐项核对通过。正式 Mac 分发包启动、回退、替换验证通过，主程序与辅助服务身份匹配签名更新描述，辅助服务与 2.4.1 相同。已归档 2.4.0–2.4.2 并同步旧版 Mac 更新描述。

# 2026-12-27，2.4.2 订阅、出口和网络设置

- 公网域名仅命中 198.18.0.0/15 时，优先走已有代理，必要时经内置加密 DNS 重新解析。保留原 HTTPS 域名、证书、总时限、重定向与内网限制。使用合成订阅和回环 TLS 服务验证，未读取私人订阅。
- 连接和切节点后经本地代理单次检测通用出口，区分地址族和 DNS 配置。地区筛选仅保留名称，IPv6 和增强 DNS 移到网络页，端口与测速选项收进高级网络。
- 网站、延迟与带宽测试由后台持有，在关窗休眠后恢复进度和结果。明确停止仍取消，换线路清理旧出口结果，断开或切换订阅清理本次测试记录。网站明细和带宽不写入磁盘。
- 本机 10 项无缓存检查、380 项前端与工程测试、实窗切页和中途释放重开、双主题及 10 轮休眠、竞态、载荷、产品和安装回退通过。首次竞态与其他内核测试并行时有一次端口归属等待超时，该用例单独三轮及整套单独重跑均通过，保留原限时与归属检查。

# 2026-12-27，2.4.1 正式发布

- `v2.4.1` 指向 `eecd21025f60694999f6b297728b8fc22b343fcd`。双端 Validate `51970149197` 八项通过，托管 Mac Check Mac TUN `51970779991` 实测一次注册、三次启动、系统级服务重载、转发、路由恢复、新身份先拒绝后接续以及卸载。未测试物理重启。辅助程序或内核改变、手动替换应用可能需要重新授权。
- Build Desktop `51971573301` 和 Publish GitHub Release `51972228151` 通过。GitHub 最新正式版共七项资产。本地回下载、签名与六项 SHA-256、加速源清单和双端更新描述一致性通过。回下载的 Mac 分发包再次通过安装、更新替换和回退，应用与服务的代码身份匹配已签署的更新描述。归档保留 2.3.10、2.4.0、2.4.1 及历史 1.x，同步旧版 Mac 更新描述。

# 2026-12-26，2.4.1 订阅兼容、TUN 与网络修复

- 2.4.0 新增的 AI 备用组会截掉节点及提供方名字首尾的空白，造成引用失配。保留原名并规避重名，内核明确拒绝时只回退可选组。迁移遇到满额不提前标记完成。增强 DNS 关闭后保留本机真实 IP 解析与端口归属检查。
- Mac 使用固定的系统级按需服务，双向固定代码身份。仅通过签名更新接续同一辅助服务，保留一个回退身份。断开后可从菜单栏卸载。后台检查不提权。
- 首页、设置和菜单栏共用修复流程。优先完成未完成的断开，保留用户修改和订阅缓存，运行中复测代理访问。前端统一原生进度与结果弹窗，显式限制标题字重。
- 本机通过 10 项无缓存检查、实窗 CI、竞态、载荷、产品、外观、10 轮休眠恢复（平均 170 ms）与 2.4.1 实际 DMG 启动、更新替换和失败回退。隔离订阅覆盖空白名称、手选和收藏重启、关闭增强 DNS 冷启动与双向热切换、401 缓存保护、满额迁移补救。未读取个人订阅、变更系统代理、提权或换装日常应用。

# 2026-12-26，2.4.0 正式发布与官网日志按次版本收敛

- `v2.4.0` 指向 `1aa08c54b57921d855126db80a233b05af73b8f4`（同步 `package.json`、`package-lock.json`、`site/published.json`、`CHANGELOG.md`、`README.md` 与 `docs/`，`2.3.8` 已归档至 `docs/archive/LOG-2.3.8.md`）。主干本地全量无缓存门禁（10/10，含 43 文件 378 Vitest 用例、Go 全包、Windows amd64 交叉编译、`test:race`、`test:payload`、`YOUYU_VERIFY_APPEARANCE=1 YOUYU_USE_BUILT=1 npm run test:window`、`YOUYU_USE_BUILT=1 npm run test:hibernate` 10 轮均值 164ms）全通过。
- 改造官网 `#changelog` 渲染逻辑（`scripts/site-pages.mjs`、`docs/assets/site.css`、`docs/assets/pages.js`）：按 `2.X` 次版本分组，将同一 `2.X.*` 补丁改动收敛折叠在 `v2.X.0` 条目下（支持 `#v2.3.10` 等补丁锚点自动展开所属组并滚动定位），同步修正 `scripts/capture-site-screenshots.mjs` 中 `social-cover.png` 等待场景 WebP 编码落盘后再采集的时序，重建并人工核验 14 张双主题截图与 `social-cover.png`。
- 双端主干 Validate `51955926655`（8 项首轮通过）、Build Desktop `51955930350`（双端无缓存构建、安装包与回退校验及 Ed25519 签名封存）与 Publish GitHub Release `51956648839` 全部通过。
- 7 项正式资产已回下载、验签并归档至 `release-archive/2.4.0`（保留 `2.3.9` 至 `2.4.0`，清理 `2.3.8`），同步 `docs/mac/latest-mac-arm64.json`；本机 `release:verify:remote` 核验 GitHub Release 与边缘加速源 `dl.fishknowsss.com` 全部 7 项资产与双端更新描述一致；`site:deploy:cf` 部署官网 `youyu.fishknowsss.com`（版本 `a90c4d2f-2434-4614-b89e-34d909a3d477`），已清理本机临时构建残留，未换装本机应用。

# 2026-12-26，2A 全自动「AI 避坑」分流与小白/极客双轨体验精修

- 落地 2A 智能分流：从 `mihomo_rules.go` 裁掉 `Telegram / Discord / 开发平台 / 验证码 / 国际媒体` 5 个无选点意义的空壳策略组（规则直走主出口），保留 `苹果服务 / 微软服务` 默认 `DIRECT`；新增 `ai_routing.go` 实现零配置全自动「AI 避坑」——主节点位于受限区（`CN/HK/MO/RU/BY/KP/IR/SY/CU`）时，自动将 `AI` 切至隐藏 `url-test` 组「AI 自动避坑」择优非受限最快节点，主节点在可用区时直接复用主节点；连接页与离线规则测试器透明展示 AI 实际命中节点。
- 小白与极客双轨精修（严格保持 900×600 单屏零滚动，新增高级项全部收敛至内联轻控件与原生 `<dialog>` + `showModal()`）：简洁视图新增已连接状态胶囊（出口/延迟/模式）、悬停轻提示与首启一键识别剪贴板；节点页去除重复「自动节点」列表行并收敛每行「测带宽」为轻量纯图标；连接页升级 4 枚高辨识度操作图标、可排序列头（`aria-sort` + `Intl.Collator`）与点击长域名展开原生详情弹层；错误提示在 `userFacingCopy.ts` 两层化（短标题 + 可行动原因与下一步）。
- 补齐极客高频能力：监听端口行提供跨平台「复制终端命令」（含 `NO_PROXY=127.0.0.1,localhost,::1`）；「高级网络」弹层开放 IPv6、增强 DNS（Fake-IP 逃生开关）、Sniffer 与系统 DNS 回退；自定义规则扩展至 6 类（补齐 `DOMAIN-KEYWORD`/`IP-CIDR`/`PROCESS-PATH`）并新增「日志与规则」原生弹层（实时脱敏内核日志环缓与离线规则命中测试）；区分远程与本机主动录入 SSRF 边界，支持显式勾选确认导入本地/LAN/HTTP 订阅及本地 Clash YAML 离线导入；同步更新 `README.md`、`site/pages/guide.html`、`site/pages/index.html`（未签名 2 步放行说明与 macOS `xattr` 一键复制按钮）并重建 `docs/` 演示与 14 张双主题截图。
- 验证：`npm run check:local`（10/10，含 43 文件 378 Vitest 用例、Go 全包、Windows amd64 交叉编译、`site:build` 与 `validate:repo`）、`npm run test:window:ci`（含 10 轮休眠均值 163ms）、`YOUYU_VERIFY_APPEARANCE=1 npm run test:window`（双主题实窗零滚动与行高对齐）、`npm run test:race` 与 `npm run test:payload` 全通过。

# 2026-12-26，架构治理、地区单一事实源、CSS 瘦身与顶部对齐排版

- 仿照 `connectivity.json` 抽取地区单一事实源 `native/mygo/internal/biz/region-catalog.json`，由 Go `region_catalog.go` 与前端 `src/shared/regionCatalog.ts` 统一驱动后端选点、托盘菜单、前端 `NodeControls`/`FlagIcon` 与 `site/demo-api.ts`（统一 8 分组顺序并消除 4 处正则漂移），同步补齐 macOS 菜单栏「网络修复…」入口与 Windows 对称。
- Go 后端与内核治理：将 `Service.opMu` 拆为 `lifecycleMu` 与 `prefsMu`（严格锁序 `lifecycleMu → prefsMu`，纯本地偏好不阻塞于启停/拉订阅）；拆分 `mihomo_runtime.go`（`mihomo_ports.go` / `mihomo_controller.go` / `mihomo_groups.go` / `mihomo_delay.go`）并将 `applySettingsMutation` 重构为单次 Diff Plan → 执行阶段 → LIFO 回滚栈；在 `resources/mihomo/hub/route/youyu_connections.go` 新增内核端点 `DELETE /connections/group`（Go 侧单次关闭并保留 404/405 优雅回退）；收口 `mihomo_filter.go` 过宽英文黑名单，不再误杀独立 `official`/`address`/`reset`。
- 前端排版、CSS 瘦身与组件拆分：桌宠 6×4 与设置面板统一仅顶边上延对齐首页、底边锁死不动（原生 WKWebView 1800×1200 明暗 6 页底边 0px 偏差、设置「常规」「网络与高级」零滚动）；合并清理双层 CSS 叠压（10,106 → 5,460 行，-46.0%，生产包 `index.css` 194.3 KB → 109.25 KB，`!important` 40 → 0，`backdrop-filter` 21 → 4，`oklch` = 0，新增第 53 条跨内核供应商伪元素 PostCSS 防回归断言）；拆分 `useAppController.ts` / `Connections.tsx` / `ProHome.tsx` 并修复 `exportDiagnostics`/`selectNode` 竞态、`useThroughput` +500ms 时钟裕量与 `useConnections` 超时保留快照。
- 验证：重建客户端内核通过 `validate:mihomo`，全量 `check:local`（10/10，含 42 文件 373 用例、Go 全包、Windows amd64 交叉编译、`site:build` 与 `validate:repo`）、`test:race`、`test:payload`、`test:window:ci`、`YOUYU_VERIFY_APPEARANCE=1 YOUYU_USE_BUILT=1 npm run test:window`、`YOUYU_USE_BUILT=1 npm run test:hibernate`（10 轮休眠均值 162ms）全通过，同步重建 `docs/demo/` 与 14 张双主题截图。

# 2026-12-26，测试页 15 项升级、重测图标减噪、运行期健康感知与端口选段

- 测试页严格维持 15 项（删 `hcaptcha`/`recaptcha`/`microsoftStore`/`steamCloud`，留 `tco`，新增 `GitHub`、`Google AI API` HTTP/2 探测、`Google 搜索` 防风控与 `YouTube` 512KB 流式解析归属地/已送中）；修正 `classifyHTTPProbe` 不再将 `403` 或 `cf-mitigated: challenge` 归为可用，`ChatGPT`/`Claude` 补齐禁区（`CN/HK/MO/RU/BY/KP/IR/SY/CU`）与业务端点复核，`Gemini` 补齐地区受限判定。
- 清除 `.youyu-desktop .test-retry` 遗留卡片框、背景填充与阴影，双主题保留柔和纯图标（≥ 3:1 非文本对比度，hover/`:focus-visible`/旋转态清晰提亮）。
- 节点双源测速保留 1/2 失败的 `unstable` 警告态（`~XXms` / `XX ms 抖动`，不评为最快），`autoBatch` 对首批候选增加异源复核；内核 `tunnel/youyu_health.go` 升级为 60 秒滑动窗口失败计数/失败率感知（连续 3 次成功或换健康叶子恢复），手动节点不擅自切线但在首页状态与诊断栏温和提示「当前线路抖动/超时偏高」；自动端口分配与自定义端口引导偏向 `10240–32000` 并完全兼容已有 `1024–65535` 端口。
- 验证：重建客户端内核通过 `validate:mihomo`，全量 `check:local`（10/10）、`test:race`、`test:payload`、`test:window:ci`（10 轮休眠）、明暗外观实窗验收及隔离 `-business-stdio` 15 项公网实测通过，同步重建官网演示与截图。

# 2026-12-26，云服务 4A 停服去云与 Phase 0 止血

- 完成线上 `youyu_traffic` D1（21 表、46 用户、76 设备、599 条日用量共 1,266,984,664,985 字节、6 条异常）100% 离线归档（`.sql`/`.sqlite`/`.json` + 零外部依赖离线 HTML），存放在仓库外私密目录；经人工确认后下线线上 `youyu-traffic` Worker 及其 6 小时清理 Cron（保留远端 D1 冷备），并将云服务代码归档冻结至 `docs/archive/cloudflare-youyu-traffic/`（停用部署流水线，保留无 URL 注释占位的 `resources/traffic-api-url.txt` 兼容旧版更新器清点）。
- 客户端全链路去云（移除 6 项云 RPC、原生通知窗、设置云服务页签与 7 次连点入口），并实现策略 B 平滑兼容：首次升级自动将旧 `cloud/remote-config.json` 或 `settings.json` 中的云端订阅复制保存为普通本机订阅（`原云端订阅`，幂等不复活），静默忽略旧云字段，磁盘原 `traffic.json` 与 `cloud/traffic.json` 只读不动，全量本机统计走 `local-usage.json`。
- Phase 0 轻量止血：`TrafficStore.AddTraffic` 从每 10 秒强制刷盘改为 60 秒合并刷盘（保留单次增量 >10 MiB、切节点、切模式、跨日、休眠、停止与退出立即落盘）；修复 `NodeControls.tsx` 地区正则前词边界及 `DE` 误判（新增边界单测）；核实无引用后删除 `src/renderer/assets/pet/youyu/` 下 2 份冗余 PNG 精灵图（约 3 MB）并校准 `pet.json`/`spritesheet-manifest.json` 为 `.webp`；修复 `site/demo-api.ts` 实时速率过期导致的 `0B/s` 穿帮与连接页 900px 宽下搜索框占位符截断，重建演示站点与 14 张双主题截图。
