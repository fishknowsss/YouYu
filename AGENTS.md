# YouYu 工程规则（面向 Agent）

核心原则：**代码面向 Agent（清晰、精简、低噪音、少注释），软件面向用户（直觉、稳定、原生质感）**。

## 仓库与许可
- 单仓库 `fishknowsss/YouYu`，单主干 `main`，不重写公开历史。临时分支命名：`feature/*`、`fix/*`、`release/*`。
- 临时分支合入 `main` 后及时删除本地/远端已合入临时分支；严禁在仓库中提交 `.codex/`、`.agents/`、`.claude/` 等本地 Agent 状态目录（受 `validate-repository-hygiene.mjs` 门禁拦截）。
- 自有代码与文档采用 `GPL-3.0-only`；原创美术与品牌按 `resources/BRANDING.md`；保留第三方声明和历史版本许可。
- 依赖由维护者在 `main` 手动审查更新，不启用 Dependabot 自动 PR。
- 文档职责：`README.md` 面向用户和开发者；`AGENTS.md` 维护长期工程规则与红线（本地 Codex / Agent 自动加载）；`LOG.md` 记录最近 2–3 版关键决策、验证结论与发版记录；`docs/release-packaging.md` 维护构建与发布闭环。

## 架构与行为红线
- 技术栈：`MyGo + Go + React`，macOS（Apple Silicon）与 Windows（x64）共享业务核心、前端界面、数据模型与权限边界；平台差异收敛在原生适配层。
- 内核与规则：两端内置离线可核验的 Mihomo（开启 `with_gvisor`，保留全部客户端出站与自研增强，仅裁剪服务端功能）；智能规则使用 `.mrs` 二进制规则集（边缘加速 + GitHub Raw 回退），默认开启广告拦截且允许关闭；支持系统代理 / 仅 TUN / 仅本地端口。
- macOS 系统代理：写入与恢复默认经硬编码 `/usr/sbin/networksetup` + 只读 `SCPreferences` 服务名解析与回读核验，完整保留 `ownership.plist` 与 `restoreFields` 保护用户手动改动；仅权限不足时降级 `SCPreferences`，且 `restore`/`rebind`/`resume` 严禁交互弹窗。
- 节点记忆与套餐缓存：未连接与重启代理时忠实记忆并恢复 `SelectedNode`，严禁打开软件或启动代理时主动触发自动选点；全端与托盘统一文案「自动节点」（内核与过滤层同时兼容旧订阅「自动选择」组）；本地单/多订阅的 `SubscriptionUserinfo` 经 `subscription-userinfo.json`（按订阅源 SHA-256 摘要索引）落盘持久化。
- 设置与桌宠权限边界：仅主窗可调用业务 API；桌宠通过共享 Go 播放器与原生透明窗口运行，关闭时释放窗口和轮询资源，并与 `desktopPetEnabled`（默认开启）双向防回环同步；`resetSettings` 仅重置常规/外观/网络/桌宠偏好，**绝不清空**订阅、收藏节点、自定义规则、已选节点/策略与流量历史。
- 网络与恢复：按序执行启停、配置、唤醒和更新；停止前先恢复仍属本程序的系统代理，保留用户手动修改；失败必须可重试。验证期间禁止修改开发机日常系统代理、登录项、`/Applications/YouYu.app` 或触发系统提权。

## 产品体验与视觉
- 简洁视图（380×420）/ 专业视图（900×600，>=900×600 显示器默认 1:1 原生清晰不缩放）并行，覆盖首页、节点、连接（内含「活动连接 | 自定义规则」双子标签）、测试、桌宠、设置六页；6 页底边须像素级齐平，设置「常规」「网络」「高级」分页在默认 900×600 窗下零多余滚动。
- 视觉规范：纯原生 CSS/SVG 材质（毛玻璃、细棱线与浅/深色层次，不引入 WebGL 玻璃渲染层）；**严禁圆角容器（`border-radius > 0`）任何方向的单边粗装饰条（`>= 2px`，含伪元素与内阴影）**；禁用紫蓝霓虹渐变、无意义多层嵌套卡片与正式界面彩色 emoji；禁止 `color-mix(in oklch, ...)` 与中性色混合（改用 `in oklab` 或设计 token）；保持内嵌非紫晕 `:focus-visible` 与明暗双主题对比度达标（正文 `>= 4.5:1`，图标/控件边界 `>= 3:1`）。
- 跨端适配：所有前端与窗口改动须同时兼顾 macOS 与 Windows（52px 隐藏标题栏、右侧 138px 窗口控制区留白、简洁视图顶栏左置、100%–200% DPI 缩放与明暗双主题）。
- 界面文案短直白，按钮 2–4 字，空状态直接给下一步，不放实现细节和营销话术；确认弹窗优先使用原生 `<dialog>` + `showModal()`，不手写焦点陷阱或 `Esc` 监听。
- 纯本机运行、零云端请求、零遥测上报。原云服务（`youyu-traffic` Worker）已离线归档停服，代码冻结在 `docs/archive/cloudflare-youyu-traffic/`；客户端启动时保留策略 B 兼容（自动将旧云端订阅复制保存为普通本机订阅，静默忽略 `settings.json` 旧云字段，保留原 `traffic.json` 只读不动，统一使用 `local-usage.json` 统计）。

## 代码与测试原则
- 模块职责单一、命名自明；删除解释“代码字面意思”的多余注释，只留真正非显然的系统约束（如协议字节序、Windows PowerShell 5.1 环境变量清理）。
- 核心红线：保留 `ProxyNode.Delay` 的 `omitzero`；不弱化 Windows TUN 私有目录执行与同用户身份校验；保留 TUN + 增强 DNS 下订阅经本地已验证代理回退能力；Go `internal/biz`、TS `src/shared/ipc.ts`、`window_request.go` 与 `cloudflare/youyu-download` `.mrs` 白名单受 `tests/tooling/` 跨层契约测试约束。
- 拒绝脆弱的静态 CSS/文案/YAML 逐行断言和重复测试；测试只守核心行为、网络转发、更新验签、数据安全和真实窗口渲染。
- 仅在隔离临时目录与回环服务中运行测试，严禁读取私有订阅或真实用户数据。
- 文档维护：根级 `LOG.md` 仅保留最近 2–3 版（`<= 150` 行），早期记录归档至 `docs/archive/`；`CHANGELOG.md` 面向真实用户用直白语言书写，禁放代码符号与技术黑话。

## GitHub Actions 失败判断
- macOS、Windows 和 Linux 采用同一标准。先看首个错误，区分等待超时和操作完成后的结果错误。优先对照同一提交或标签、相同关键输入下的已有记录，必要时按[项目 CI 流程](docs/release-packaging.md#ci-与环境)复测，保留原时限、断言和覆盖范围。
- GitHub 服务中断、多个无关步骤同步变慢，或独立对照指向冷启动、调度、资源争用等短时波动时，原检查通过即可按环境问题结案。简述依据即可，无需追查宿主机细节、反复跑全量或列入产品待办。
- 仅凭重跑成功不作归因。若最终状态错误、有数据竞争、校验不一致，或正常负载下反复出现同一故障，继续排查代码和测试。

## Agent 开工与交接规范（Codex / 本地 Agent）
- **开工必读**：先读 `AGENTS.md` → `LOG.md`（确认最新架构决策与已知边界）→ 涉及构建发版时再读 `docs/release-packaging.md`；随后检查 `git status` 与 `git log --max-count=5 --oneline`，基于最新 `main` 切 `fix/*` 或 `feature/*` 分支开发。
- **跨层改动顺序**：凡涉及前后端新增配置或 RPC，先同步 `src/shared/ipc.ts`、`native/mygo/internal/biz/types.go`、`window_request.go`、`settings.go` 与 `site/demo-api.ts`，先过 `tests/tooling/ipcContract.test.ts` 再改页面或业务细节。
- **实窗预检**：改动前端、设置或迁移逻辑后，先运行 `npm run test:window:ci`。本机从当前源码构建，跑设置与迁移用例，并与 Validate 共用 `YOUYU_VERIFY_DELIVERY=1`、`YOUYU_VERIFY_HIBERNATE=1`、`YOUYU_VERIFY_EXPANDED=1`，会聚焦验收窗口。两端检查全屏、最大化及顶栏双击已禁用，不进入全屏空间。Windows 另验手动调整大小，仅在一次性托管 Windows 中用系统快捷键验证左右贴靠和恢复。依赖和内核已就绪时目标 30 秒内完成。此入口不替代双端竞态、产品、外观或分发门禁。
- **提交前必跑门禁**：
  - 快速并行门禁：`npm run check:fast`（并行执行类型、lint、格式、vet、Vitest、Go 测试、Worker 检查与 Windows amd64 交叉编译测试/vet；带 `--full` 或 `npm run check:local` 另含隔离重建并比对演示的 `site:verify` 与 `validate:repo` 等价检查）。`check:changed` 和 `--only` 仅用于开发反馈。提交后可运行 `npm run check:merge` 核对本机快进候选和两个 Worker 干构建，仍需按改动范围完成下列验证。
  - 基础必检（完整无缓存等价入口）：`npm run typecheck && npm run lint && npm run format:check && npm run vet && npm test && npm run test:worker` + Windows amd64 交叉编译测试与 vet（`cd native/mygo && GOOS=windows GOARCH=amd64 go test -c ./internal/biz && GOOS=windows GOARCH=amd64 go test -c . && rm -f biz.test.exe mygo.test.exe && GOOS=windows GOARCH=amd64 go vet ./...`）。
  - 涉及 `src/renderer/**`、`src/shared/**` 或 `site/**`：必须跑 `npm run site:build`（有视觉变化再跑 `npm run site:screenshots`）与 `npm run validate:repo`，确保 `docs/demo/` 与生成页和提交一致。
  - 涉及原生窗口、代理或生命周期：补跑 `npm run test:race`、`npm run test:payload`、`YOUYU_VERIFY_APPEARANCE=1 YOUYU_USE_BUILT=1 npm run test:window`、`YOUYU_USE_BUILT=1 npm run test:hibernate`。
- **产物清理**：实机验收或发版收尾后及时删除本机临时构建残留（`native/mygo/.cache/{mac,mac-check,mac-release,web,build-cache,*.png,*.json}` 及根 `release/`，保留 `native/mygo/.cache/runtime/` 与 `mihomo-src/`）。

## 构建与发布
- 详见 `docs/release-packaging.md`。每版一个 `vX.Y.Z` 标签、一个 GitHub Release，固定 7 项公开资产（Win EXE、Mac DMG、Mac update tar.gz、两份 Ed25519 签名 feed、Mihomo 对应源码、SHA256SUMS.txt）。
- Windows 无商业签名，macOS 用 ad hoc 签名与强化运行时，更新完整性由 Ed25519 + SHA256 保证。
- 双机协作与发布收尾：单平台实机改动优先走临时分支（`fix/*`/`feature/*`）或在合入后由具备 `gh`、`wrangler` 与 `release-archive/` 的发布主机统一完成发版打标、双端 CI 和两阶段发布。先从标签对应的封存构建重建并预部署补丁，官网、下载 Worker 和 Pages 连续两轮通过完整及续传验收后才能公开七项资产。公开前保持 `site/published.json` 和所有公开更新描述不变。公开并核对后运行 `release:archive`、`site:build`，保留上一代签名补丁，推送后分别通过 `download:deploy:cf` 和 `site:deploy:cf` 部署两个 Worker，绑定各自的 `YOUYU_DOWNLOAD_VERSION`、`YOUYU_SITE_VERSION` 后再执行 `npm run release:verify:remote -- --site`。
