# YouYu 工程规则（面向 Agent）

核心原则：**代码面向 Agent（清晰、精简、低噪音、少注释），软件面向用户（直觉、稳定、原生质感）**。

## 仓库与许可
- 单仓库 `fishknowsss/YouYu`，单主干 `main`，不重写公开历史。临时分支命名：`feature/*`、`fix/*`、`release/*`。
- 临时分支合入 `main` 后及时删除本地/远端已合入临时分支。
- 自有代码与文档采用 `GPL-3.0-only`；原创美术与品牌按 `resources/BRANDING.md`；保留第三方声明和历史版本许可。
- 依赖由维护者在 `main` 手动审查更新，不启用 Dependabot 自动 PR。
- 文档职责：`README.md` 面向用户和开发者；`AGENTS.md` 维护长期工程规则；`LOG.md` 记录关键决策、验证结论与发版记录。

## 架构
- 技术栈：`MyGo + Go + React`，macOS（Apple Silicon）与 Windows（x64）共享业务核心、前端界面、数据模型与权限边界；平台差异收敛在原生适配层。
- 内核与规则：两端内置离线可核验的 Mihomo（开启 `with_gvisor`，保留全部客户端出站与自研增强，仅裁剪服务端功能）；智能规则使用 `.mrs` 二进制规则集（边缘加速 + GitHub Raw 回退），默认开启广告拦截且允许关闭；支持系统代理 / 仅 TUN / 仅本地端口。
- 权限隔离：仅主窗可调用业务 API；桌宠通过共享 Go 播放器与原生透明窗口运行，关闭时释放窗口和轮询资源。
- 网络与恢复：按序执行启停、配置、唤醒和更新；停止前先恢复仍属本程序的系统代理，保留用户手动修改；失败必须可重试。验证期间禁止修改开发机日常系统代理、登录项或触发系统提权。

## 产品体验与视觉
- 简洁视图 / 专业视图并行，覆盖首页、节点、连接、测试、桌宠、设置六页。
- 界面采用纯原生 CSS 材质（毛玻璃、细棱线与浅/深色层次，不引入 WebGL 玻璃渲染层）；禁用圆角容器单边粗色条、紫蓝霓虹渐变、无意义多层嵌套卡片与正式界面 emoji；保持内嵌非紫晕 `:focus-visible` 与亮/暗对比度达标。
- 界面文案短直白，按钮 2–4 字，空状态直接给下一步，不放实现细节和营销话术。
- 本地功能无需登记。云服务（身份、配置/订阅同步、流量上报、通知）默认关闭，唯一开关为专业视图左下角版本号连点 7 次；关闭时零云端请求、零上报。

## 代码与测试原则
- 模块职责单一、命名自明；删除解释“代码字面意思”的多余注释，只留真正非显然的系统约束（如协议字节序、Windows PowerShell 5.1 环境变量清理）。
- 核心红线：保留 `ProxyNode.Delay` 的 `omitzero`；不弱化 Windows TUN 私有目录执行与同用户身份校验；保留 TUN + 增强 DNS 下订阅经本地已验证代理回退能力；Go `internal/biz`、TS `src/shared/ipc.ts` 与 `cloudflare/youyu-download` `.mrs` 白名单受 `tests/tooling/` 跨层契约测试约束。
- 拒绝脆弱的静态 CSS/文案/YAML 逐行断言和重复测试；测试只守核心行为、网络转发、更新验签、数据安全和真实窗口渲染。
- 仅在隔离临时目录与回环服务中运行测试，严禁读取私有订阅或真实用户数据。
- 文档维护：根级 `LOG.md` 仅保留最近 2–3 版（`<= 150` 行），早期记录归档至 `docs/archive/`；`CHANGELOG.md` 面向真实用户用直白语言书写，禁放代码符号与技术黑话。

## 构建与发布
- 详见 `docs/release-packaging.md`。每版一个 `vX.Y.Z` 标签、一个 GitHub Release，固定 7 项公开资产（Win EXE、Mac DMG、Mac update tar.gz、两份 Ed25519 签名 feed、Mihomo 对应源码、SHA256SUMS.txt）。
- Windows 无商业签名，macOS 用 ad hoc 签名与强化运行时，更新完整性由 Ed25519 + SHA256 保证。
- 跨端提交门禁：改动涉及 `src/renderer/**`、`src/shared/**` 或 `site/**` 时，提交前必须执行 `npm run site:build`（有视觉变化时再执行 `npm run site:screenshots`）与 `npm run validate:repo`，确保 `docs/demo/` 与生成页和提交完全一致。
- 双机协作与发布收尾：单平台实机改动优先走临时分支（`fix/*`/`feature/*`）或在合入后由具备 `gh`、`wrangler` 与 `release-archive/` 的发布主机统一完成发版打标、双端 CI 公开、本地归档、同步 `docs/mac/latest-mac-arm64.json`、`site:deploy:cf` 与 `npm run release:verify:remote`。
