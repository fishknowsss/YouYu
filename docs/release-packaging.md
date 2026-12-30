# YouYu 构建与发布

## 产物与版本契约
- 单版本号（`package.json`）、单标签（`vX.Y.Z`）、单 Release，仅分发 Windows x64 与 macOS Apple Silicon 两个无内置订阅版本。
- 每次 Release 固定 7 项公开文件（`K` 为 `resources/mihomo/manifest.json` 版本）：
  1. `YouYu-X.Y.Z-x64.exe`（Windows 安装与更新）
  2. `YouYu-X.Y.Z-arm64.dmg`（Mac 安装包）
  3. `YouYu-X.Y.Z-arm64-update.tar.gz`（Mac 自动更新载荷）
  4. `latest-windows-x64.json`、`latest-mac-arm64.json`（Ed25519 签名更新描述，Mac 同时保留旧版兼容签名）
  5. `YouYu-X.Y.Z-Mihomo-vK-source.tar.gz`（内核源码与构建说明）
  6. `SHA256SUMS.txt`（其余 6 项按名称排序的 SHA256）

## 官方更新线路

- 2.4.8 起，自动模式在下载变慢时允许同一官方文件经直连或代理继续。仅代理模式要求已连接的非直连出站，检查和回退都不允许绕过代理。两种模式均不修改系统网络。这里的直连指不显式使用应用代理，系统路由或隧道仍可能接管连接。
- 变更更新域名、GitHub 仓库、重定向或文件命名时同步核对 `internal/update/channel_policy.go`、`internal/biz/update_proxy.go` 与 Mihomo 中的 `youyu_update.go`。保留旧客户端可访问的路径。验收覆盖代理不可用、同源换线、跨来源断点、增量失败后完整包验签。

- 从 2.4.13 起，官网和 GitHub Pages 的 `feeds/latest-{mac-arm64,windows-x64}.json` 是完整的独立静态副本。沿用发布时的 Ed25519 签名，不二次序列化。两端只允许对应站点的精确路径，不接受其他来源或任意重定向。旧 Mac 专用描述仍单独生成。检查、重试及安装前复核始终服从当前更新线路。先预部署补丁。官网、演示、下载入口、README 及三个静态更新描述在七项资产公开前继续指向已发布版本。官网更新日志只显示已发布条目。
- 部署后用 `npm run release:verify:remote -- --site` 核对官网和 Pages 上四个响应与签名发布文件逐字节相同，并保持所有补丁的范围校验。若遇站点同步或边缘缓存延迟，先核对 Pages 提交和两处 Worker 的部署版本，再等缓存更新并复测，不能以旧副本替代本次签名。

## 增量更新

- 从 2.4.12 起，Windows 不给 2.4.11 及更早的来源签发差分。这些版本升级时必须运行新版完整安装器，避免旧版内容助手沿用前缀清扫。对应基底在独立构建目录生成和重放差分，产物仅带回放记录。签名、归档和部署按实际可用补丁核对，2.4.12 首发预期 Windows 零份、Mac 四份。以 2.4.12 及以后为起点可继续增量。不得改写历史版本已有的签名或补丁。

- GitHub Release 仍为七项。2.4.10 起 Build Desktop 以及手动 Validate 在构建前锁定最近三个不同的正式版本，两端共用同一有序列表。每版分别验证来源、旧版描述、安装包与平台，生成直达本版的差分，不依赖中间补丁或中间版本启动。构建和签名隔离。
- 对规范化应用 tar 比较复制指令和稀疏字节差分，经 Zstd 压缩后选实际较小的一份。发布前在旧安装树上重放。签名作业独立读取本版正式安装载荷，逐项比较补丁头、算法、输出长度和摘要。每项另用 Ed25519 绑定起止版本、平台、完整包摘要、传输长度和摘要、还原长度和摘要、算法。超过 16 MiB 或完整包 75% 的候选不发布。
- 下载后、启动安装助手前按原网络策略复核签名版本、隧道授权和实际使用的内容补丁。补丁暂存失败后回退完整包会再次复核。查询失败或版本变化时丢弃本次临时文件并保留当前应用。
- 新客户端使用与当前版本匹配的唯一有效项，按签名摘要续传。新任务通常先下载差异，已有完整包所剩字节更少时接着下载完整包。对较大补丁，利用前 384 KiB 的传输和本机读写校验时间，结合最近一次本机还原耗时估算收益。只有预计明显更快且完整包自身的前段下载也足够快时才换包。速度不足则继续原断点。仅在私有缓存记录每 MiB 的本机还原时间，最多参考 90 天。
- 助手通过继承的只读文件句柄接收原始 tar。助手独立验证签名、版本和读取摘要，沿用严格解包、旧进程退出、登记、启动确认和回退。增量准备失败在停网之前回退签名完整包。旧版 Mac 保留原 tar.gz 格式、相邻补丁及 TUN 接续授权。Windows 自 2.4.10 改用 Zstd 压缩安装器载荷，旧客户端不识别内容补丁时下载标准 EXE。
- 手动 Validate 勾选 retain_delta 可暂存一天未签名的最近版本内容补丁，正式签名不读取这些样本。用 npm run test:update:archive -- 2.4.7 2.4.8 2.4.9 可用已验签归档、一次性密钥和回环服务逐一演练最近与跨版本升级、非零断点及错误基底回退，不安装或发布。
- 补丁保持 `docs/updates/<sha256>-<size>.yyd` 路径。正式站点同时提供本版和上一版的补丁，上一版的两份原始签名描述存于 `site/previous-feeds/`，不作为在线检查入口。预部署时仅增加候选补丁。签名描述只从验签通过的资产原样复制。重建时缺少历史基底则从公开 Release 回下载并验签。
- 官网只对补丁路径优先运行 Worker。下载加速源使用独立的静态资源绑定，只挂载 `docs/updates/`。下载 Worker 先处理所有请求，只允许精确的 `https://dl.fishknowsss.com/updates/<sha256>-<size>.yyd`。补丁缺失不转发到 GitHub，原有完整包、描述、规则白名单保持独立。两个 Worker 均返回对应的 `X-YouYu-Version`。下载补丁还需核对 `X-YouYu-Origin: edge` 和以摘要为值的强 ETag。下载入口的补丁由 Worker 处理单段续传，静态绑定缓存原文件，错误与范围响应不缓存。下载源 206 必须返回 `Cache-Control: no-store`。默认入口禁用[前置缓存](https://developers.cloudflare.com/workers/cache/configuration/#range-requests)，防止平台提前截取已缓存的 200，绕过范围校验。安装包、描述和规则仍经过开启缓存的 `CachedDownloads` 入口。2.4.13 客户端仍从官网和 Pages 取补丁，继续从加速源与 GitHub Release 获取完整包。
- 官网和下载源共用 Cloudflare 网络。保留 GitHub Pages 作为独立分发路径。任何 CDN 横测只用于评估，不将第三方镜像加入官方白名单。
- 检查每个来源的完整 200 和非零起点 206，核对长度、Content-Range、内容摘要。连续两轮全部通过才算就绪。每轮记录时间、文件、HTTP 状态、范围、耗时及可用的边缘请求标识、版本和缓存状态。遇到传播中的旧版本、404 或短暂断网，保留第一条错误并重置连续成功计数。摘要、范围等完整性错误立即阻止发布。时限或轮次耗尽即失败。

## CI 与环境

- 竞态测试必须实际通过自动端口复用与冲突、慢握手下的 HTTPS 与 WebSocket、线路统计与 AI 设置。Windows 另验中继配置、端口归属、发现路由范围和隔离局域网收发。测试用两个内存网络栈模拟电脑与设备，检查错误出口、发现回包、控制心跳和加密文件传输，并验证外网仍交给 TUN。模拟未覆盖 Windows 提权后实际路由写入、设备固件或厂商登录，实机检查需单独记录。
- 工作流从 `native/mygo/go.mod` 选择 Go 工具链。通用检查用 Go 解析窗口接口并生成实际规则，与 TypeScript 类型和下载 Worker 对照。本机 `win:cross` 同时检查原始模块和正式构建使用的 MyGo 扩展。
- `Validate` 的 `plan` 与 `checks` 同时启动。只改 `docs/`、`site/`、`cloudflare/` 或根目录 Markdown 时只跑通用检查，手动触发始终全量。通用检查包括干净安装、完整 npm 公告审计、生成文件比对、类型、lint、格式、Vitest 和两个 Worker 的类型、测试与试构建。每个检查进程池最多三个任务。用 `npm run site:build && node scripts/capture-site-screenshots.mjs --check` 在临时 Chrome 配置中检查悬停、浮层和桌宠，不写截图。仅一次性托管 Linux 读写合成剪贴板内容。
- 每端五个任务并行启动。窗口任务干净安装依赖，执行桌面 TypeScript 检查和 Vite 构建。Windows 还检查冷启动组件。内核任务命中缓存时仍核验二进制、元数据、对应源码、模块及所有出站。未命中时仅该任务构建内核。通过这些检查后，内核仅作为同次验证的测试输入共享。归档中的六个包（含自动组出口保持和故障切换）、独立测试模块、集成编译与桌面验收并行，网络预检和 Windows 卸载边界仍须通过。所有内核检查成功后才保存缓存。冷跑在分发任务提前执行双模式 vet，其他运行在内核任务执行。
- 输入绑定运行、计划尝试、提交、平台和架构，保留一天。消费者核对唯一编号、摘要及本地源码，下载摘要不匹配即失败。仅重跑失败任务时沿用原计划的不可变输入，生产任务重跑还须与原件逐文件比对。过期、缺失或不一致时重跑整次 Validate。完整重跑生成新的计划编号。
- 核心任务先独立运行时序敏感的更新包竞态。业务包用同一竞态程序并行运行耗时较长的回环恢复及备份测试和其余用例，单独读取两份 Go 测试事件，指定用例必须有自身的通过记录。其余包按 Go 清单全部执行竞态，保留带标签检查、普通及竞态载荷和清理测试、Mac 签名安装和回退。
- 窗口任务检查实窗、休眠和交付恢复，Windows 预读 WebView2 文件后使用全新配置，首页限时 12 秒。Mac 窗口任务结束后检查签名安装与回退。产品任务检查 Mac 外观，实窗退出后并行验收服务、签名应用载荷与手动全量要求的临时镜像。Windows 产品任务检查受限用户启动和任务栏重建。分发任务检查正式分发包、回退和 Mac 隧道身份。Windows 全量验收预读 WebView2 时下载三个固定基底，回放时逐个核验签名和摘要。安装握手与差分回放串行执行，安装失败仍收集回放结果。
- 手动全量计时使用同一提交和基底。勾选 `cold` 禁用 npm、Go、Mihomo 和 Mac 辅助构件的 Actions 缓存读写，保留托管镜像预装的工具链。热测核对命中日志，计入排队。Go 缓存按依赖和任务区分，Windows 只恢复编译缓存和模块下载文件，模块目录由 Go 展开。每次都重新运行测试。
- 仅 Validate 复用内核。缓存按系统、架构、Go 版本、依赖、清单、补丁、构建脚本及源码归档工具精确匹配。命中后仍执行网络预检、`validate:mihomo` 和对应源码的回环测试。本地前端及本地与 Validate 的平台辅助组件按输入 SHA256 在 `.cache/build-cache` 增量复用；正式构建工作流关闭所有跨任务与本地缓存。
- 正式构建和签名任务关闭 Actions 的 Go 与 npm 缓存，不读取 Validate 产物。双端从标签源码独立构建内核，安装与回退检查通过后才上传。签名只接收同一次尝试生成的双端产物。若正式构建失败，重跑整个 Build Desktop，避免混用不同尝试的安装包。
- `Build Desktop`（push `v*.*.*` 触发）：`ready` 核对 tag 与 `main` 提交一致后，双端干净 `build` 与无密钥 `validate-gate`（要求同一提交的 `main` 推送验证成功，逐项核对通用检查与双端十项任务。推送仅跑通用检查时，须补验同一提交的 `main` 手动全量运行）并行运行；仅两者全绿后 `assemble` 才进入 `desktop-update` 环境使用 `YOUYU_UPDATE_PRIVATE_KEY` 签署更新描述并封存 `release/`。
- `Publish GitHub Release`（手动 dispatch）：绑定同次签名产物、标签、预部署提交与两个 Worker 各自的 Version ID，校验原有公开入口和三个补丁来源。草稿上传后再次验收并核对七项远端摘要，最后才公开和运行 `release:verify:remote`。与 Deploy Site 共用互斥组。
- GitHub Environment 策略：`mac-arm64`、`windows-x64`、`desktop-update` 匹配 `v2.*` 标签；`desktop-release` 匹配 `main` 与 `v2.*` 标签。
- Mac 窗口和产品任务各自打包验收程序，核验签名后按场景启动独立进程。常规验证含明暗外观和产品服务。手动验证在双端用 4096 节点检查明暗外观和中文字形，保留一天隔离截图，并验收原生桌宠输入。Mac 另验独立休眠。窗口任务在实窗退出后检查同一份签名应用的安装生命周期。手动验证在同一个 Go 测试程序中另验临时分发包与回退，逐项核对通过记录。分发任务始终单独验收正式打包路径。单项失败仍收集后续场景结果，任一失败会使任务失败。
- `Check Mac TUN`：仅在需要真实提权验证 macOS XPC/TUN 路由时从 `main` 手动触发一次性托管 Mac。

## Windows 卸载验收

- 从正式 Windows 包提取应用入口（不是外层安装器），复核长度与 SHA256 后才可登记历史助手。分别覆盖旧数字空目录、32 位十六进制目录、不同版本助手、混入文件、硬链接、重解析点、命名数据流、文件占用及锁释放。未知内容必须原样保留。更换旧安装或发现不完整备份时，检查同级 YouYu-preserved-* 里的原件和更新回退。

- 2.4.9 起客户端卸载不调用 PowerShell。安装器写入完成后，由同一 Windows PowerShell 进程依次检查内核、应用和安装器。三份 Authenticode 结果全部通过后才能继续。固定使用系统目录的 CMD，在用户私有目录启动辅助程序并等待退出。不要把用户路径插入命令，不递归删除助手目录。
- Validate 的 Windows core 覆盖映像替换、中止、提交和特殊路径。分发检查继续验证受限令牌下的安装、失败回退和卸载。变更卸载流程时，在一次性托管 Windows 另用正式图形映像核对取消、保留和清除，确认快捷方式、卸载登记、临时文件与控制台可见性。

## 依赖审查

- 使用完整的 `npm audit` 和 `npm audit signatures` 检查锁文件及当前平台的包签名。桌面与官网会打包部分开发依赖，判断用户影响还需核对实际产物。
- 核对 [内核依赖锁](../resources/mihomo/SOURCE.md) 和桌面 Go 模块。用 `govulncheck` 分别检查 `native/mygo` 和内核对应源码归档中的 `mihomo` 目录。内核采用 `CGO_ENABLED=0`、`-tags=with_gvisor` 和主程序目标 `.`，覆盖 darwin/arm64 和 windows/amd64。记录数据库日期，结合 `go version -m` 核对产物。裁剪符号的二进制可能只能报告模块级结果，用同版本源码复核调用范围。
- 另查源码包的 `mihomo/test` 独立模块。纯测试包的源码扫描可能遗漏测试依赖，需用 `go test -mod=readonly -tags=integration -c -o <临时文件> .` 编译并对产物运行 `govulncheck -mode=binary`，核对实际包含 Moby 客户端。三个 Go 模块分别用 `go list -mod=readonly -m -json all` 按替换后的版本核对完整依赖图。

## 发版步骤

### 从客户端提交连续执行

先完成下面第 1 步的版本准备和主干推送。正式发版获准后，在以该提交为 HEAD 的独立 `release/*` 工作树中运行。需要 Node、Go、平台构建工具、已登录的 gh 和 Wrangler、已验证的内核，以及原仓库 `release-archive/` 下的三个正式基底。普通开发、检查和推送不会启动发布。

```sh
npm run dev:setup
client_sha=$(git rev-parse HEAD)
npm run release:run -- --execute "$client_sha"
```

此命令会创建并推送标签、提交预部署与正式官网、部署两个生产 Worker、公开 GitHub Release 并归档。仅可在正式发布时使用。要复查旧版，可单独运行下文的只读工作流。不要把演练版号写入真实发布渠道。

- 全量 Validate 与本机准备同时进行。托管 TUN 仍在同一提交通过 Validate 以后启动。复查完整 npm 公告后才打标签。正式构建的每个平台同时准备内核、锁定依赖和三个签名基底，使用本轮原生工具链，重放前仍校验基底。签名任务仅并行取回同一尝试的两份产物。
- 正式构建成功后，本机取回七项封存文件，同时由只读 Rebuild Signed Patches 从同一份封存包和公开基底重建补丁。Mac 发布机按归档编号及 SHA-256 保存已完成区间，默认每段 1 MiB，最多 16 段并发，长度和整包摘要均通过才解包。Windows 和托管任务沿用 gh 下载。重建任务仅交付描述中列出的补丁，发布机重新验签、逐项核对大小和摘要、检查预部署差异。正式归档时还会从本机基底独立重建。
- 两次切换都按下载服务、官网顺序部署，从两份 Wrangler 回执取各自 Version ID。预部署由托管 Mac 和 Windows 执行原 `release:verify:stage`。发布工作流独立重复检查，上传前和草稿完成后仍复核。正式切换后并行运行 Verify Update Delivery 与 Verify Release Site。后者以本轮封存清单摘要为准，执行 `release:verify:remote -- --site`、官网交互和双端 Chrome 四项真实下载。每个入口均要求可信点击、落盘、完成状态、字节数和原始摘要一致。
- 部署就绪探测先查两个新版本、公开签名描述、兼容入口、演示及下载链接。等待传播产生的首次异常写入日志。就绪后仍从零开始三源验收，完整和续传连续两轮、连接 10 秒、单请求 60 秒和共享 300 秒均不变。本机链路可另用 `release:diagnose` 定位，诊断不能替代正式任务。
- 公开后 Verify Published Release 和 Verify Public Installers 并行。后者在一次性双端环境验证历史安装包、三基底更新、失败回退、普通下载、1 MiB 处中断、仅加速源和仅 GitHub 的恢复。Windows 继续以普通用户验证托盘、图形卸载和遗留清理。所有验证均通过后才推进公开描述。

中断后保留原发布工作树，用相同提交号重入。运行编号、封存清单、部署回执与待提交的 Git 树保存在该工作树的 Git 目录 `release-<客户端提交号>/state.json`。先核实失败任务、重跑范围与输入，检查仍失败时停止。只对首次单一 Mac 批量重开首帧等待超时自动提交一次原条件复测，仍需核对首发日志与独立耗时再继续。正式构建只允许完整重跑，已绑定的尝试发生变化时停止。已公开则只补只读验收，不会重发。发现主干前进、暂存内容变化、未知标签、未绑定文件或中断的补丁交换时，保留现场按下文核查。异常退出留下 `running` 目录时，先确认没有进行中的发布进程及未记录的远端动作，再清除该空目录。

以下为相同流程的分步入口。

### 准备与预部署

1. 更新 `package.json`、锁文件、`CHANGELOG.md` 和 `LOG.md`。保留 `site/published.json` 的公开版本。更新日志首项必须对应构建版，最多只允许一个待发布版。运行 `npm run site:build` 和工程门禁，视觉变化要更新双主题截图及社交封面。推送 main，等待精确提交完整 Validate，按发布规范完成托管 Mac TUN。打标前在同一提交复查 `npm audit`，通过后打唯一标签，等待 Build Desktop 干净构建和独立签名全部成功。
2. 发布机在该标签对应的隔离工作树执行 `npm run release:fetch -- <Build Desktop 运行编号>`。要求 `release/` 不存在。核对仓库、标签、版本、提交、成功运行和尝试次数后下载七项封存资产。使用已核验的历史 `release-archive/`。运行 `npm run release:verify` 和 `npm run release:stage`。预部署先复查完整的 `npm audit`，通过后才重建签名指定的补丁，写入时保留当前及上一代文件。只提交新增的 `docs/updates/*.yyd` 与 `site/patch-stage.json`。后者记录起止版本、封存清单摘要与文件名，不含可供客户端发现新版的更新描述。
   若锁文件在打标后被新公告拦截，停止预部署，保留原标签。已推送预部署的先撤回该批新增文件。修正依赖后升补丁版本，重走构建与签名。
3. 通过工程门禁，把仅含这些新增文件的提交推送 main，等对应 Validate 和 Pages 部署成功。在干净的同提交工作树保留同次 `release/`，先 `npm run download:deploy:cf`，再 `npm run site:deploy:cf`。如使用受保护的 Deploy Download Worker 和 Deploy Site 工作流，分别输入精确 main SHA 和同一构建运行编号。下载 Worker 从本次 Wrangler 回执读取新版本，验证实际返回的完整文件和非零范围。发布机将两个部署输出的 Version ID 分别设置为 `YOUYU_DOWNLOAD_VERSION` 和 `YOUYU_SITE_VERSION`，再执行 `npm run release:verify:stage`。必须验证全部来源的公开版本、签名描述及所有代次补丁，不能仅凭部署成功或单源抽查放行。

### 公开与切换

4. 在 main 触发 Publish GitHub Release，输入标签、同一构建运行编号、预部署的 `site_version`、`download_version` 和更新说明。工作流拒绝标签后混入其他改动，核对最新主干、Validate 和草稿，先由只读 Verify Update Delivery 在托管 macOS 和 Windows 分别验证三处来源，再由 Ubuntu 在上传前后独立探测。发布后加速源 `dl.fishknowsss.com/latest/` 会跟随 GitHub 最新正式版，此时三处补丁均已可下载。
   公开后的 Verify Published Release 只读核对最新正式版。若七项已经公开，仅复验失败，先查首个错误。确认镜像同步后只重跑失败的复验任务，或在 main 单独触发 Verify Published Release，传原标签和 Build Desktop 运行编号。不要重跑上传，也不能用这一步替代正式切换后的三源验收。
5. 重新下载公开七项，与封存产物逐字节核对，执行 `npm run release:verify`、`npm run release:verify:remote`，完成双端安装、更新、中断续传、回退和兼容验收。运行 `npm run release:archive`，它再次比对 GitHub 最新版和七项摘要，重建补丁，更新 `site/published.json`、`docs/feeds/`、`docs/mac/latest-mac-arm64.json` 及保留集，移除预部署清单。归档保留当前和前两版 2.x 及历史 1.x。执行 `npm run site:build`，检查 README、网站、演示、签名描述和补丁变更。补齐 LOG，过门禁后提交并推送。
6. 等新提交的 Validate、Pages 生效，依次执行 `npm run download:deploy:cf` 和 `npm run site:deploy:cf`。将两个版本环境变量分别改为本次正式部署的新 ID，再运行 `npm run release:verify:remote -- --site`。完整验收包含七项公开资产、加速源、静态签名描述、所有当前补丁和保留代的三源完整与范围请求。独立复核可用 `npm run release:verify:patches`。在 main 触发 Verify Update Delivery，输入本轮的 `site_version` 和 `download_version`，留空构建编号。继续做真实 Chrome 下载及官网交互验收。

### 发布机网络诊断

- `npm run release:diagnose` 继承当前网络环境，`npm run release:diagnose -- --direct` 只对探测子进程移除代理环境变量，系统路由及隧道仍可能接管。诊断可省略两个版本编号，此时仍核对各源版本稳定、所有摘要及区间。若存在预部署清单，需要同批封存产物。诊断不会修改系统设置，不替代主干、GitHub 或正式发布门禁。
- 入口校验结束后才探测补丁，入口异常也会继续采集其他来源的结果。三个来源分别保留执行名额，第四个名额帮助剩余任务较多的来源。总预算仍为 300 秒，单请求至多 60 秒、连接至多 10 秒，所有来源仍须在同样的部署上连续两轮全部匹配。首轮之后的结果不覆盖首发记录。
- `Release transfer` 记录公开服务、HTTP 状态、curl 错误码、字节数、吞吐和各阶段耗时。首字节从请求开始计算，TCP、TLS 和传输耗时分段计算。代理握手可能计入连接耗时。补丁按文件记录边缘位置、可用的缓存及版本标识。每轮 `Patch probe summary` 分来源统计成功样本的完整和范围请求中位耗时、P95 及首次错误。共享时间耗尽产生的截断或未执行请求独立计入预算问题，同样阻止放行。保留原始诊断，勿公开环境变量、临时签名地址或凭据。

### 中断和回退

- 第一阶段失败时禁止公开。核对实际服务版本、Pages 提交、来源和首发失败记录，修复后用同一批产物重试。相同的预部署可重入。若决定撤销且尚未公开，可对仅增加补丁的预部署提交执行 `git revert`，通过验证后重新部署，原公开入口保持可用。
- 草稿中断后用相同输入重跑。核对 ID、标签、说明、已上传各项长度和摘要，只补缺失文件。内容冲突、同名重复、非完整上传状态一律停止，不自动覆盖或删除。若已公开则从公开验收续做，禁止重新发布同一标签。
- 本地切换异常时按相反顺序恢复原件。进程被强制终止留下 `.cache/patch-switch/` 时禁止继续提交或部署。保留现场，在干净的同提交工作树按以上步骤重建，比对 `old/` 与 `next/`，只在确认没有独有内容后清理本次残留。
- 已公开后若站点切换异常，保持 GitHub 正式资产不动。必要时先分别恢复到含新旧补丁的预部署版本，禁止恢复到缺少新补丁的更早版本。核对三处来源后重新完成第 5、6 步。若需要撤回正式版，应单独评估并确认，禁止自动重写发布历史。

原流量服务已归档停用，无须部署。Mac 打包时将已签名应用及辅助服务的 CDHash 写入外部构建记录，签署时另签与更新包摘要绑定的 TUN 接续授权。旧客户端仍可按原格式验证更新。变更辅助服务时应在一次性托管 Mac 上验证首次注册、重新载入、转发和清理。

## 兼容边界
- `2.0.x` 支持应用内直接升级；macOS `1.8.21` 通过 `docs/mac/latest-mac-arm64.json` 直接升级；Windows `1.x` 首次升级通过新 EXE 安装器完成并自动备份旧目录。
- 下载说明须保留 Windows 未知发布者与 macOS 首次放行指引；Windows 1.x 历史发布资产按原样只读保护。

## 双机开发与同步约定
- **随仓自动同步（单一事实源）**：仓库规则 `AGENTS.md`、发版文档 `docs/release-packaging.md`、跨端换行策略 `.gitattributes` 与自动化脚本 `scripts/` 均提交在 `main`，双机每次开工前先 `git pull --ff-only origin main` 即可同步。
- **提交前必填检查**：任一机器只要修改 `src/renderer/**`、`src/shared/**` 或 `site/**`，推送前须运行 `npm run site:build && npm run validate:repo && npm run format:check`，避免触发 CI `Check generated files against commit` 失败。
- **发布主机收尾**：单平台实机验证完成后优先推送 `fix/*` 或 `feature/*` 分支交由发布主机统一审查、合并、执行 `npm run site:screenshots`（如需更新截图版本号或视觉画面）并走完上方第 1–6 步发版与官网部署闭环。
