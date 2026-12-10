# Windows 功能保真与 MyGo 迁移验收

复查日期：2026-10-23。基线：`d2304b42d392e03b7ce4d418a50b57694f9446b9`，Windows 标准公开版 `1.8.4`。

本文件记录迁移契约；机器可检查的逐模块归属、API 成员、行为要求和现有测试指针在 [mygo-parity.json](mygo-parity.json)。当前已核对 25 个领域、全部 67 个主进程 TypeScript 文件、31 个主窗口 API 成员，以及通知和桌宠 API。

状态说明：此处的 `pending` 记录双平台联合验收。2026-12-03 的 Mac 已实现范围、单平台验证及待验项见 [Mac 本机交付](mygo-migration.md)，Windows 计划见 [实施计划](windows-mygo-plan.md)。界面能显示、原 TypeScript 单元测试通过、Go Ping 成功，分别只记录在对应验证层。

## 全功能保留清单

| 领域 | 必须保留的行为 | 源码入口 / 现有测试 |
| --- | --- | --- |
| 应用生命周期与退出 | 先启动内核再设代理；先恢复代理再停内核；失败回滚与停止意图阻止过期任务复活；关闭到托盘、单实例、重开参数、重启恢复及退出清理顺序 | [index.ts](../src/main/index.ts) / [lifecycle.test.ts](../tests/main/lifecycle.test.ts) |
| 窗口与通知布局 | 按屏幕与工作区计算窗口尺寸和缩放，首次加载、重载与辅助窗口隔离；通知跟随桌宠所在屏幕，主屏回退、过期隐藏、不抢焦点 | [mainWindow.ts](../src/main/mainWindow.ts) / [windowSizing.test.ts](../tests/main/windowSizing.test.ts) |
| 桌宠窗口与动作 | 24 个状态、动作序列、鼠标穿透、拖拽、各边缘姿态、位置持久化、键盘和菜单；双击恢复主窗口、用户隐藏意图、同屏全屏抑制与恢复、跨屏坐标和 DPI | [petWindowPolicy.ts](../src/main/petWindowPolicy.ts) / [petWindowPolicy.test.ts](../tests/main/petWindowPolicy.test.ts) |
| 窗口权限、参数与操作取消 | main / pet / notice 分配最小能力，验证主 frame 和可信来源；参数边界、requestId、取消、并发去重与过期结果丢弃；MyGo 仅绑定服务并不自动等同这些权限 | [trustedIpcMain.ts](../src/main/trustedIpcMain.ts) / [trustedIpcMain.test.ts](../tests/main/trustedIpcMain.test.ts) |
| 快照、版本与错误 | 快照字段、状态和用户可见错误原文口径保持兼容；公开 standard 通道 | [appSnapshot.ts](../src/main/appSnapshot.ts) / [appSnapshot.test.ts](../tests/main/appSnapshot.test.ts) |
| 配置持久化与默认订阅 | 原子写入、损坏恢复、字段迁移、规则与功能开关，0/6/12/24 小时刷新；公开订阅为空，真实订阅不入仓库；窗口位置不进入无关用户数据 | [settings.ts](../src/main/storage/settings.ts) / [settings.test.ts](../tests/main/settings.test.ts) |
| Mihomo 进程与运行时端口 | 独立进程、端口分配和占用回读、控制器鉴权与就绪检测、崩溃处理、子进程清理；固定版本、哈希、来源与 GPL 许可证；Mac 运行时另行核验 | [process.ts](../src/main/mihomo/process.ts) / [mihomoRuntime.test.ts](../tests/main/mihomoRuntime.test.ts) |
| 订阅解析与规则生成 | rule/global/direct；智能规则和订阅规则兼容；代理组、Provider、地区和过滤规则；保留关键域名分流、Microsoft Store 与 Steam 相关策略，响应大小上限 | [config.ts](../src/main/mihomo/config.ts) / [config.test.ts](../tests/main/config.test.ts) |
| 订阅同步与远端订阅修订 | 后台刷新、取消、修订变化、运行中重建与同步权限；失效旧订阅不得覆盖新用户 | [subscriptionCoordinator.ts](../src/main/subscriptionCoordinator.ts) / [subscriptionCoordinator.test.ts](../tests/main/subscriptionCoordinator.test.ts) |
| 节点选择与健康 | 测速中仍可选节点；自动优选地区与回退提示；缓存、周期健康、冷却和取消；切换后清理旧连接与 DNS 缓存；故障时保留有效结果 | [nodeSelectionCoordinator.ts](../src/main/nodeSelectionCoordinator.ts) / [nodeSelectionCoordinator.test.ts](../tests/main/nodeSelectionCoordinator.test.ts) |
| 控制器请求与日志流 | 本地控制器鉴权、连接统计、关闭连接、流式日志与订阅释放 | [api.ts](../src/main/mihomo/api.ts) / [mihomoApi.test.ts](../tests/main/mihomoApi.test.ts) |
| 15 项连通性检查 | 15 项目标、Steam 顺序探测与其余有界并发、取消、策略链、DoH 和出口归属；未启动时的限制、HTTP/受限状态口径与首页 13/9 成功阈值 | [connectivity.ts](../src/main/connectivity.ts) / [connectivity.test.ts](../tests/main/connectivity.test.ts) |
| 系统代理所有权与恢复 | 只恢复 YouYu 自己修改且仍归属自己的字段，不覆盖用户后改配置；启动时恢复残留、设置后回读校验；macOS 需按网络服务适配，沿用行为不照搬注册表 | [systemProxy.ts](../src/main/platform/systemProxy.ts) / [systemProxy.test.ts](../tests/main/systemProxy.test.ts) |
| 安全网络修复 | 先关闭并确认代理、再停内核、再清理缓存与系统状态；恢复有效运行意图；设置页不重启客户端、托盘修复后重开；不重置 Winsock/TCP-IP/DHCP；WinHTTP、DNS 和 Store 回环属于 Windows 专属，Mac 提供对应平台处理 | [networkRepair.ts](../src/main/networkRepair.ts) / [networkRepair.test.ts](../tests/main/networkRepair.test.ts) |
| 提权与当前用户边界 | TUN 按需提权、取消、一次性认证、超时、目标进程与当前用户校验；Windows PowerShell 5.1 原生模块环境约束；Mac 使用平台特权机制 | [elevatedProcess.ts](../src/main/platform/elevatedProcess.ts) / [elevatedProcess.test.ts](../tests/main/elevatedProcess.test.ts) |
| 开机启动 | 托盘开关、登录用户身份、任务清理、隐藏启动及旧安装路径修正 | [startupTask.ts](../src/main/platform/startupTask.ts) / [startupTask.test.ts](../tests/main/startupTask.test.ts) |
| 使用登记、切换身份与安全存储 | 稳定设备键、旧用户流量结清后切换；激活前失败保留旧用户，激活后保留新身份；保留 HKCU DeviceKey、旧 userData 与 safeStorage 密文迁移路径；不得用新 AppID 静默生成新设备 | [registration.ts](../src/main/traffic/registration.ts) / [trafficRegistration.test.ts](../tests/main/trafficRegistration.test.ts) |
| 设备请求认证 | 精确沿用方法、路径和 query、时间戳、可选 requestId、正文 SHA256 与 HMAC-SHA256 规范 | [deviceAuth.ts](../src/main/deviceAuth.ts) / [trafficReporter.test.ts](../tests/main/trafficReporter.test.ts) |
| 流量统计、日志恢复与上报 | 持久化幂等批次与失败补报，崩溃前增量恢复、确认后才结算；北京时间自然日、今日和累计独立基线、节点流量和使用时长、身份归属和乱序响应保护 | [store.ts](../src/main/traffic/store.ts) / [trafficStore.test.ts](../tests/main/trafficStore.test.ts) |
| 远端配置与通知已读 | 全局与用户覆盖优先级、可编辑权限、身份绑定缓存与必需配置未就绪阻止启动；3 分钟轮询、聚焦/重开/联网唤醒与12秒合并、通知修订与到期、各设备已读 | [remoteConfig.ts](../src/main/remoteConfig.ts) / [remoteConfig.test.ts](../tests/main/remoteConfig.test.ts) |
| 受限网络访问与回退 | 直连和实际运行端口代理路由、CONNECT、可恢复失败分类、请求取消与响应大小上限；不得打印凭据或完整认证 URL，不写死代理端口 | [networkFallback.ts](../src/main/networkFallback.ts) / [networkFallback.test.ts](../tests/main/networkFallback.test.ts) |
| 诊断导出 | 最多200条脱敏 UTF-8 记录、计数、错误分类、默认下载目录与用户取消 | [diagnostics.ts](../src/main/diagnostics.ts) / [diagnostics.test.ts](../tests/main/diagnostics.test.ts) |
| 更新检查、下载与旧包拦截 | 通道隔离、代理/直连回退、差分/全量、进度与完整性校验；安装前复查最新版，过时已下载包改下新版；失败保留可重试状态 | [updateCoordinator.ts](../src/main/updateCoordinator.ts) / [updateCoordinator.test.ts](../tests/main/updateCoordinator.test.ts) |
| 更新安装交接与重开确认 | 清理后约2秒交接、SID/会话/路径绑定一次性凭据、有效期与失败恢复；安装失败保留文件和按钮、重开确认与运行意图恢复；新更新格式和旧版过渡须单独设计 | [updateInstallHandoff.ts](../src/main/updateInstallHandoff.ts) / [updateInstallHandoff.test.ts](../tests/main/updateInstallHandoff.test.ts) |
| Codex 特定连接恢复 | 仅命中 codex.exe + OpenAI 域名 + 初始 TCP 无响应条件，有采样阈值和冷却；Mac 进程识别另验 | [codexConnectionRecovery.ts](../src/main/codexConnectionRecovery.ts) / [codexConnectionRecovery.test.ts](../tests/main/codexConnectionRecovery.test.ts) |

## 本次复查发现的迁移约束

1. Windows 标准版的完整能力是保真目标。此前已确认只做 macOS / Windows、带桌宠、标准公开版；内部和无桌宠通道的构建流程继续保留在原 Electron 路线，不自动扩展 MyGo 产品范围。
2. 主窗口、桌宠和定向通知是三个权限角色。`DesktopPetApi` 只暴露六项能力，通知只获取最小快照并确认通知；MyGo 默认允许应用页面访问已绑定 Go 服务。第二阶段已在实验控制器中按实际 `CallerWindow` / `CallerPage` 检查权限，真实业务接入时继续沿用此约束。
3. 设备身份是已有用户数据的一部分。Windows `DeviceKey` 在当前用户注册表中，用户凭据由 Electron `safeStorage` 保护；MyGo 的 AppID、用户数据路径和安全存储实现不同。上线前必须有旧版导出/导入或过渡版本方案，保留设备键、待报流量与身份归属，不能把新安装当成无历史的新设备。
4. 退出、重启、修复和更新的清理顺序属于产品行为：恢复并确认代理后才停 Mihomo；恢复失败不能报告已停止。取消和过期任务不得重新启动代理，用户手动改变的代理设置不得被覆盖。
5. 设置页修复与托盘修复有不同的重开语义；Windows 的 WinHTTP、商店回环、注册表、PowerShell 5.1、UAC 和 Job Object 保留 Windows 实现，macOS 使用对应平台机制。不会照搬 Windows 命令到 Mac。
6. 更新不能直接替换为 MyGo 默认更新器。原版有受保护的按计算机安装目录、提权交接、通道元数据、失败恢复和更新后重开确认；须专门完成安装模型、旧版接管及更新签名方案。
7. 流量上报必须精确兼容 Worker：HMAC 的方法/路径/query/正文哈希、时间戳和请求 ID；批次 ID 需落盘且确认后结算。日期使用北京时间，今日和累计基线分别计算。
8. 未改动云端服务、系统代理、真实订阅、设备身份或生产更新通道。第二阶段已有原生窗口控制器、角色桥接与模拟通知确认同步，用户于 2026-10-24 确认完成手动交互验证；Windows、全屏、多屏、长周期桌宠行为和通知持久化/云端上报仍需逐项验收。第三阶段已有独立真实内核与本地设置闭环，完整领域状态仍待后续业务接入，详情见迁移记录。

## 项目规范的适用边界

| 规范 | 本轮与后续处理 |
| --- | --- |
| UI 与文案 | 沿用现有组件、自然中文和布局；不在 UI 放实现说明；不新加工具提示式说明或细小灰字。 |
| 版本与打包 | 本轮已明确不打包、不发布；版本随合入 main 到 1.8.4，不另增补丁版本。原发布规则继续适用于正式客户端交付。 |
| 发布同步 | 新版规则已随 main 合入：README、CHANGELOG、官网同时更新，site:build、validate:repo 与真实 Electron test:window 为发布门禁。 |
| Windows PowerShell | 本轮未改更新器/安装器脚本。未来涉及这些文件时必须真实验证 5.1、完整 npm test 与干净 Actions runner，按规则清除两项继承模块环境，不能放宽超时或禁用默认文件并行。 |
| 公开与私有产物 | 空订阅公开资产与本地私有双包分开；team-builds 只保留当前两包；禁止将私有订阅或安装包提交/上传。 |
| 网络与供应链 | Electron/Mihomo 下载、上传及远端资产核验前执行既有网络预检；保留已验证代理环境，核对固定版本、哈希、许可证和源码归档。 |
| 发布门禁 | 精确 main 提交的 Validate 成功后才显式推版本 tag；精确 tag 的 Build Windows 成功后再发布；最终走 release:verify:remote。 |
| Git 工作区 | main 增量已快进合入 mygo；本轮开发产物保持本地未提交，不覆盖原有业务改动。 |

## 验证层级与推进条件

- 清单层：`npm --prefix experiments/mygo-smoke run audit` 校验源码归属、路径、三个窗口接口；上游新增模块/API 会要求补充清单。
- 原行为层：复用原测试验证生命周期、配置、权限、流量、身份等契约；这里通过的是现有 Windows/TypeScript 逻辑。
- 原生界面与桥接层：`npm --prefix experiments/mygo-smoke run check` 在真实 Mac WKWebView 中检查最小窗口、缩放、重载、各页面、辅助页面及真实角色权限/窗口/通知生命周期，共 28 组；`run interact` 提供独立真实鼠标补验入口。
- 业务层：下一阶段逐项接入 Go 服务，设置单独的行为对照验收；用真实代理、TUN 和更新结果验收对应能力。
- 双平台交付层：Windows 实机与 macOS 实机各自验收，再完成安装、旧数据迁移及发布闭环。

基线的精确提交已在 GitHub Actions 上通过 [Validate](https://github.com/fishknowsss/YouYu/actions/runs/39935850868) 和 [Build Windows](https://github.com/fishknowsss/YouYu/actions/runs/39936353857)。它们是 Windows 原版的基线证据；MyGo 验证结果另见 [迁移记录](mygo-migration.md)。
