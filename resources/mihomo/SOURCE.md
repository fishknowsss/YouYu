# Mihomo 源码与构建

Windows x64 和 macOS Apple Silicon 使用同一份 [MetaCubeX/mihomo v1.19.28 源码](https://github.com/MetaCubeX/mihomo/tree/cbd11db1e13a75d8e680e0fe7742c95be4cba2be)，作为独立程序运行。上游提交、压缩包长度与 SHA256 在 [manifest.json](manifest.json) 固定。许可证见 [GPL 3.0](LICENSE-GPL-3.0.txt)。

YouYu 从该提交构建客户端专用版本。两端都使用 `with_gvisor` 构建，保留上游全部 25 种出站类型、原始出站解析器和本地转发能力。仅从监听解析器中裁去 12 种未使用的服务端监听，并移除对应监听文件。应用的 TUN 默认栈和授权方式不变。修正 `adapter/outbound/wireguard.go` 的启动时序，在交出首个连接前同步启动用户态设备，避免异步启动时丢弃首包。[回环测试](config/youyu_wireguard_test.go)在两个用户态 WireGuard 节点之间验证双向收发。具体差异以 [构建脚本](../../native/mygo/product/build-mihomo-lean.mjs) 中的列表为准。同一份源码在原有认证控制器中增加按节点下载测速，实现在 [hub/route](hub/route/youyu_bandwidth.go)。单次只访问固定的 HTTPS 测速地址，按选择的出站连接，不调整分组，不另开端口。[仅代理更新](hub/route/youyu_update.go)复用认证控制器，仅向固定的官方更新主机开放 443 端口连接。按当前分组解析到具体代理节点，拒绝直连和未解析的组。TLS 和签名校验仍由应用完成。严格地区策略在切换前用所选出站访问固定的 Cloudflare 跟踪地址，仅返回两位地区码。[节点清单](hub/route/youyu_catalog.go)合并读取分组、来源、节点名和最近延迟，静态清单再次读取时只传实时选点和分组延迟。外部节点清单沿用[已接纳内容的摘要](component/resource/youyu_content.go)判断来源变化，同名同地址节点修改 TLS 等参数后也会更新测试结果的归属。[分组索引](tunnel/youyu_routes.go)在内核更新配置时一次生成，实时选点仍从对应分组读取。界面需要的连接数使用现有连接表计数，与流量总量随同一请求返回，不附带连接明细。按请求取消测速，不将主动取消记录为节点失效。[连接摘要](hub/route/youyu_connections.go)只读统计总量、活动数、分组、下载进度与拨号故障信号，立即切换时先通过 `GET /connections/desktop?switch=1` 固定连接标识与原策略链，确认新旧出口不同后通过 `DELETE /connections/group?ids=1` 批量关闭符合条件的旧连接。平滑切换不读取这个清单。流量采样不返回等待首包的连接清单，不补查特定应用的进程，不主动关闭用户连接。连通测试按本机源端口查实际线路。[被动故障提示](tunnel/youyu_health.go)只计分组的 TCP 最终连接结果，单连接内部重试不重复计数，在 60 秒滑动窗口内同时感知短时连续失败与高失败率间歇抖动（连续 3 次成功或换用健康叶子节点后恢复）。首次达标时只经已有标准输出发送固定提示，主程序再通过认证控制器取回分组、时间与窗口统计核对。保留周期采样，不记录目的地址。主程序通过标准输入交给内核配置。[配置解析](config/youyu_policy.go)直接读取应用生成的大型 JSON 节点和规则，运行设置仍由原 YAML 解析器处理。其他格式保留原有解析路径。该模式解析失败时返回 78，完成首轮节点与规则加载并进入可转发状态后输出就绪提示，释放初始配置原文，忽略 SIGHUP 以免重载已失效的配置。热更新仍走认证控制器。改动和本地 TLS 测试同属 GPL 3.0，随内核对应源码一起分发。应用目录下只有一份内核。开启 TUN 时，受限的中继进程使用同一个文件。

[AnyTLS 会话管理](transport/anytls/session/youyu_pool.go)允许同一客户端在新建连接期间接手刚归还的空闲会话。每个会话只交给一个等待者，取消范围仅限该次新拨号。桌面端的节点测速和故障复测独立建连，跳过空闲池，完成后关闭测试会话。普通转发和桌面探测共用原有 TLS 与节点配置。流回收回调在接收端可见前安装，本地主动关闭时先发送关闭帧再交还或释放会话。对端版本和关闭状态使用原子读写。[本地 TLS 回环用例](hub/route/youyu_anytls_test.go)验证旧会话可用而新握手受阻时的行为。线路统计识别经过包装的超时错误。

隐藏的地区分流测速组使用 `youyu-reuse-health` 复用相同节点的健康记录。构建时在 `adapter/outboundgroup/parser.go` 仅对明确启用此选项的隐藏测速组关闭重复的启动和周期探测，保留拨号失败后的按需复测。

[系统 DNS 优先](dns/youyu_system.go)仅用于首项为系统解析的直连解析组。域名不存在时保留系统结果。超时、拒绝或服务失败时，普通域名可使用加密备用解析，常见内网后缀和单标签名仅使用系统解析。刷新时同步清理服务器列表和回答缓存，并隔离换网前尚未结束的查询。

[AnyTLS 调试记录](transport/anytls/youyu_diagnostic.go)区分可识别的域名解析、TCP、TLS、首包写入失败和会话复用。首包写入单独计时，取消拨号时关闭仍在写首包的连接，成功交付后解除取消回调。新增记录不含目标地址或认证信息，首包写入成功不能证明服务端已接受认证。

增强 DNS 保留磁盘缓存。新分配的 [Fake IP 映射](component/profile/cachefile/youyu_fakeip.go) 将域名、反向地址和分配位置一次提交，地址复用时同步移除旧映射。失败时返回 SERVFAIL，避免向应用交付无法反查的地址。

本地认证控制器按需返回前 24 条活动连接，详情接口保留全部展示字段，采样时间取自内核读取计数器的时刻。256–100000 条连接时可凭游标增量读取，保留的连接只传标识和计数，新连接传完整信息。服务端只保留上一批标识，12 秒无请求即释放。游标失效返回完整数据。桌面主内核复用每秒统计时钟调整 Go 内存软上限。不足 128 条连接时沿用 48 MiB，从 128 条起每满 128 条增加 13 MiB，最高 768 MiB，连接减少后自动回落。该值是垃圾回收目标，不会提前分配对应内存。独立 TUN 中继不参与调整。

同一秒级统计时钟在内核内存中保留最近 60 秒的上下行速率，按实际采样间隔计算。仅主窗首页通过认证控制器请求这段历史。窗口隐藏、切页、休眠销毁后不需要后台 IPC，系统睡眠期间的缺失值不补画。重置计数器或重新启动内核时丢弃旧样本。该缓冲不包含节点、目的地址或连接详情，不参与流量记账与上报。

现有流量采样只对下载专组内发往 `release-assets.githubusercontent.com` 的 TCP 连接额外汇总最近一次传输的节点、开始时间和已下载字节数。该摘要只供本机主程序判断后续下载是否需要换路，不含链接、进程或连接标识，不发送给页面。

在 macOS 上，[主进程退出处理](youyu_parent_darwin.go)通过独立的匿名管道感知主程序异常退出，让受管内核结束。正常停止仍由主程序先还原代理。配置校验和 TUN 中继不使用此管道。

## 核验与复现

使用 Go 1.27.5 或更高版本，在仓库根目录安装开发依赖后运行 `npm run build:core` 和 `npm run validate:mihomo`。核验包含上游压缩包、实际裁剪后的对应源码包、构建脚本、许可证和当前平台内核。已安装的程序不需要在启动时下载内核。

解包固定上游提交后，双端统一使用 [go.mod](deps/go.mod) 和 [go.sum](deps/go.sum) 覆盖上游依赖清单。更新时在实际裁剪后的源码目录执行指定版本的 `go get`、`go mod tidy` 和 `go mod verify`，将核验过的两份文件同步到 `deps/`。构建和回环测试使用 `-mod=readonly`。本机缓存、双端 CI 及对应源码包校验都覆盖这两份文件。`npm run validate:mihomo` 还会从可执行文件读取实际链接的模块，核对版本、替换关系和摘要。

源码包的 `mihomo/test` 是独立模块。构建同时写入 [测试依赖锁和 Docker 适配器](deps/test/)，纳入缓存和源码包校验。普通 `go test .` 只访问回环模拟服务，`validate:mihomo` 另行编译带 `integration` 标签的协议测试。Docker SDK 不链接进内核。更新依赖时也需在归档解包后的这个子目录单独检查依赖图、替换规则、`go mod tidy -diff` 和 `go mod verify`。

需要运行上游协议集成测试或基准时，按解包后的 `test/README.md` 在隔离环境准备经审核的本地镜像，将 `MIHOMO_IMAGE_<NAME>` 设为相应的 `sha256` 镜像 ID，再显式执行 `make test` 或 `make benchmark`。这些测试需要 Docker 和外部 DNS，不自动拉取镜像。已失效的 XTLS Direct 用例按当前内核支持范围改为 Trojan 经 Xray TLS 和 VLESS Vision。

2.x 的公开 Release 须随附 `YouYu-<应用版本>-Mihomo-v1.19.28-source.tar.gz`。归档来自实际编译的目录，包含裁剪后的源码、实际使用的 go.mod 和 go.sum、构建说明 YouYu-build.txt、构建脚本及锁定清单。解压后可按说明在 mihomo 目录中重建。用于分发的内核若经过系统代码签名，最终文件摘要须以分发清单为准。`Mihomo-source.json` 保留签名前的构建记录。

旧 1.x Windows 原版二进制及其来源对照保留在 [v1.8.7](https://github.com/fishknowsss/YouYu/tree/v1.8.7/resources/mihomo/win-x64)。
