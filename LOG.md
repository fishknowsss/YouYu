# YouYu 开发与交接

> 仅保留最近版本记录（2.3.5 及以后）。[2.3.0](docs/archive/LOG-2.3.0.md) 已归档。2.0.0–2.0.5 已归档至 [docs/archive/LOG-2.0.md](docs/archive/LOG-2.0.md)，2.1.0–2.1.6 已归档至 [docs/archive/LOG-2.1.md](docs/archive/LOG-2.1.md)，2.2.0–2.2.3 已归档至 [docs/archive/LOG-2.2.md](docs/archive/LOG-2.2.md)。

# 2026-12-24，2.3.7 云服务跟进

- 静态官网与云服务分别发布。线上 Worker 旧版 1e8ede1f 的业务源码与 b488702 一致，缺少新版地址校验。交付流程补入差异核对和本机 Wrangler 发布路径。
- 无数据库迁移。保留历史异常地址，按实际生效来源提示管理员修复。设备同步遇到异常地址保留上次有效配置，避免误切全局或本地。管理后台改版，补齐切换用户和锁定时的请求隔离、地址遮罩、跨筛选批选提示和超额用量。
- 临时 D1 与共享 Go 客户端验证两种平台参数下的配置、权限、通知、重放和上报去重。实窗发现延迟排序会改变测速行位置，验收改为跟踪同一节点，仍核对请求数、可操作性和取消结果。桌面发行包不变。

# 2026-12-24，2.3.7 双端稳定性与测速

- 以 main 5db6f8b 为基线。停止先撤销连接意图。网络接管恢复失败时保留日志、所有权与必要监听，端口、配置、唤醒和更新不重连。修复或更新前只读核验，重新接管前复查恢复后的代理。Mac 按服务处理改名、删除和关闭中间态，Windows 独立回滚注册表与通知。
- 订阅提交和回滚按运行、共享与已保存来源清理派生文件。独立套餐缓存写入失败可重试且不阻止退出。停止采样共享时间预算，跨日与重载结算使用最后可核验的读数。
- 单节点延迟按请求和来源隔离，批次只发布本轮进度，取消不提交中间值。三个页面共用一个按需带宽任务，实际出站来自连接链。短样本标识、正文上限、时间预算与计量口径见 README。
- 首页分开显示今日和累计环图，吞吐断点按真实时间处理。地图使用 Natural Earth 陆地矢量和固定示意起点。更新状态移至右侧，设置三页行距对齐。首页 24 条预览改用认证控制器，连接页保留详情。
- 复核补齐跨网络位置延期恢复、Windows 部分成功后逐字段释放、取消先于任务注册、旧快照覆盖单测、锁盘退出后重查孤立原文、同毫秒套餐写入与延期迁移。跨模式只分配可核实的节点用量，内核采样带原始计数时刻。
- 内核复用统计时钟，随连接数调整回收目标。Apple M5 Pro 实核回环 5000 条连接，正式提交的 24 行预览中位耗时从 26.703 降至 0.243 ms，控制器响应从约 3.47 MB 缩至 5.12 KB，完整详情从 30.747 降至 12.356 ms。连续读取详情后 RSS 增约 20 MiB。冷连和重载耗时波动较大。
- 隔离实窗核对 380×420 与 900×600、明暗外观、全屏、休眠、更新、跨视图和重载回滚。4096 节点实窗复现旧占位元素消失引起 WebKit 滚动归零，保持内容总高度后通过滚动、筛选、焦点、切线与停止验证。代理和授权故障使用临时偏好及替身。
- 首轮 Windows 核心测试暴露了停止前同时间戳回包丢失和 TUN 替身拒绝补偿。改用进程级请求序号判断采样次序，并验证启动失败后仅补偿一次。连续 24 次切线回环结算与总量相符。分支 51568454837 和主线 51581092073 均通过全部 8 项，包含双端竞态、实窗、安装与回退。
- v2.3.7 指向 369618e。Build Desktop 51582118333 完成双端干净构建和签名，Publish GitHub Release 51583173730 公开 7 项资产。发布机核对签名、摘要、GitHub 全部文件、加速源清单与双端更新描述。归档与下载逐文件一致，保留 2.3.5 至 2.3.7，旧版 Mac 更新描述同步。未换装本机应用。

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
