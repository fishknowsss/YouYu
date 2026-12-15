# YouYu 2.0 开发与交接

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
