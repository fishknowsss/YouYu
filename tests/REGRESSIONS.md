# 历史故障与回归检查

基线为 `a287ca1`（2.4.9）。现行 236 项均有对应检查。其中 52 项观察到旧行为失败、修复后通过。其余项目只根据断言和当前版本的执行结果评估，不能据此预测线上故障率。

第一轮找到 219 项对应检查。此前待核实的 33 项均已在[双端全量验证](https://github.com/fishknowsss/YouYu/actions/runs/52168696303)逐项核实。代理、隧道、系统权限和卸载见 [Windows 核心](https://github.com/fishknowsss/YouYu/actions/runs/52168696303/job/161318514864)，登录启动、桌宠及左右贴靠见[窗口](https://github.com/fishknowsss/YouYu/actions/runs/52168696303/job/161318514781)，安装、回退及工作目录见[分发](https://github.com/fishknowsss/YouYu/actions/runs/52168696303/job/161318514762)，干净安装和 Worker 见[通用检查](https://github.com/fishknowsss/YouYu/actions/runs/52168696303/job/161318436646)。31 行映射到 27 个不同的 Go 测试或子测试，另两行核对贴靠和安装构建日志。仅统计有通过记录的执行，其他任务中按条件跳过的同名测试不算通过。

| 范围 | 旧版或回放 | 本机只验当前实现 | 托管环境验证 | 仍有缺口 |
|---|---:|---:|---:|---:|
| 启停、系统代理与恢复 | 6 | 22 | 12 | 0 |
| 订阅、策略与配置 | 11 | 40 | 1 | 0 |
| 更新、安装和卸载 | 10 | 18 | 13 | 0 |
| 流量、测速、诊断和持久化 | 10 | 25 | 0 | 0 |
| 窗口、桌宠、交互和网站 | 13 | 37 | 8 | 0 |
| 内核、构建与验收工具 | 2 | 5 | 3 | 0 |

## 如何阅读

- 从主干 528 条提交、标签、[更新日志](../CHANGELOG.md)、[交接记录](../LOG.md)及其归档、[Issue #16](https://github.com/fishknowsss/YouYu/issues/16)提取可辨认的故障。来源指修复提交或记录版本。早期只写版本号的提交无法还原所有故障，表中条目不代表全部线上事故。
- 一行计一个能独立观察的失败行为。同一原因跨版本出现时合并。用户数据、策略和平台入口分别失效时拆开。纯需求变化不计。现有和新增检查合并评估，不按测试数量、参数组合或故障频率加权。
- 旧版指在隔离目录中对修复提交的父版本运行相应测试，保留正式逻辑，仅移植相关测试和夹具。回放指在当前代码中还原单个旧逻辑，或用旧文件验证新规则，也包括模拟旧站点直接返回静态资源。两类都要求实际触发对应失败。接口缺失、编译失败、旧内核不匹配导致的无关超时不计。
- 已跑指本机运行了对应测试。托管指主要证据取自 [Validate](../.github/workflows/validate.yml) 的实际平台、浏览器或安装步骤。缺口表示只有部分覆盖或仍需人工观察。退役的 39 项单列，不把删除旧实现当作 CI 拦截。计入这部分，全部 275 项中有 236 项对应检查，占 85.8%。
- 这份索引记录本次审计。CI 运行实际检查，不依赖表中文字、测试名称或 Git 历史。新增回归优先扩充相应断言或共用输入。界面交互以实窗或组件状态为准。

## 复核入口

- `npm run check:local -- --no-cache` 运行静态检查、跨层契约、Go 和 Worker 测试、Windows 交叉编译及站点核对。`node scripts/verify-local.mjs --ci-checks` 另做两个 Worker 的干构建。
- `npm run test:race` 从当前源码打包并核对内核。普通 Go 测试没有打包内核时会跳过部分活核场景。双端 `runtime` 校验 Mihomo 源码和出站，`core` 校验安装载荷与业务竞态，`window` 构建并核对本端渲染资源。窗口检查使用临时档案，会聚焦测试窗口。
- 例如复核 `e99e9eb`，在临时目录导出其父版本的 `native/mygo`，只换入该提交的 `internal/update/download_test.go`，从模块根目录运行 `go test -count=1 -run '^TestResumeWhenOnlyOneSourceIsReachable$' ./internal/update`。旧版两个单源场景都中断。当前版均从原偏移继续。
- 复核 `eecd210` 时，可用 Go 的 `-overlay` 分别还原 `ai_routing.go` 中对名称的裁剪、`settings.go` 中对收藏的裁剪、`mihomo_config.go` 中关闭增强 DNS 时省略监听器的分支。对应的配置与读盘检查无需真实订阅或系统代理。

## 启停、系统代理与恢复

| 来源 | 故障 | 证据 | 检查入口或限制 |
|---|---|---|---|
| 1.5.9 | 停止后旧恢复任务重启内核 | 已跑 | [`TestLiveStopIntentSurvivesUpdateAndRecovery`](../native/mygo/internal/biz/repair_test.go) |
| 1.5.9 | 停止没取消尚未完成的启动 | 已跑 | [`TestStopCancelsPendingStart`](../native/mygo/internal/biz/subscription_test.go) |
| 1.5.9 | Windows 退出时覆盖用户改过的代理字段 | 托管 | [`TestWindowsProxyRestoresOnlyOwnedFields`](../native/mygo/internal/biz/platform_windows_test.go) |
| 1.5.11 | 修复丢失原运行意图 | 已跑 | [`TestLiveRepair`](../native/mygo/internal/biz/repair_test.go) |
| 1.6.10 | 空代理值、部分写入失败后未回滚 | 托管 | [`TestWindowsProxyPartialClaimRollsBackWithFreshContext`](../native/mygo/internal/biz/platform_windows_test.go) |
| 1.6.10 | 通过 PATH 搜索裸命令导致错误调用 | 已跑 | [`check-native-paths.go`](../scripts/check-native-paths.go) 只检查字面量 |
| 1.7.7 | 旧选点任务回滚覆盖新手选 | 已跑 | [`TestLiveAutomaticChoice`](../native/mygo/internal/biz/auto_selection_test.go) |
| 1.7.10 | 临时抖动触发来回换线 | 已跑 | [`TestSelectionQualityExpiresAvoidsFlappingAndSeparatesTests`](../native/mygo/internal/biz/node_quality_test.go) |
| 1.8.0 | 更换监听端口后未保留手动修改 | 已跑 | [`TestLivePortRestartRespectsManualChange`](../native/mygo/internal/biz/repair_test.go) |
| [#16](https://github.com/fishknowsss/YouYu/issues/16) | Windows 子进程退出码或句柄丢失 | 托管 | [`TestWindowsCoreHandleLifetime`](../native/mygo/internal/biz/platform_windows_test.go) |
| 1.8.5 | Windows 主进程退出后内核残留 | 托管 | [`TestWindowsJobClosesWithParent`](../native/mygo/internal/biz/platform_windows_test.go) |
| 2.0 | Mac 意外退出后内核残留 | 已跑 | [`TestLiveMacOwnerExit`](../native/mygo/internal/biz/listeners_darwin_test.go) |
| 2.0 | 端口被其他进程占用时误认成自己的监听器 | 已跑 | [`TestLiveMacPortCollision`](../native/mygo/internal/biz/listeners_darwin_test.go) |
| 72e5247 | 混合端口只试 TCP 导致 UDP 不可用 | 托管 | [`TestWindowsRuntimePortsBlockedUDP`](../native/mygo/internal/biz/ports_windows_test.go) |
| 529b46b | 两组自动端口连续冲突后无法启动 | 已跑 | [`TestRuntimePortsBothSequencesBlocked`](../native/mygo/internal/biz/ports_test.go) |
| 85cfecc | 并行启动抢占尚未绑定的端口 | 已跑 | [`TestOverlappingLaunchesReserveAllListenersUntilAdmission`](../native/mygo/internal/biz/ports_test.go) |
| 2.0.1 | Mac 重启反复访问密钥服务 | 已跑 | [`TestDarwinDeviceKeyCacheAvoidsHelperPromptOnRestart`](../native/mygo/internal/biz/platform_darwin_test.go) |
| 2.1.1 | TUN 监控依赖主窗、停止后未释放 | 已跑 | [`TestMacTUNMonitorIndependentOfSnapshotAndCancelable`](../native/mygo/internal/biz/tunnel_session_test.go) |
| 2.1.1 | TUN 退出被健康探测阻塞 | 已跑 | [`TestStopLockedCancelsInFlightSampleAndTryCheckTunnelHealthIsCancelable`](../native/mygo/internal/biz/service_lifecycle_test.go) |
| 2.1.1 | Windows 隧道执行目录不受保护 | 托管 | [`TestStagedCoreVerificationACLAndJunctionRejection`](../native/mygo/internal/tunwin/relay_windows_test.go) |
| 2.1.1 | 隧道接受了非目标调用进程 | 托管 | [`TestTunnelRejectsOtherPipeClientAndCancellation`](../native/mygo/internal/tunwin/pipe_windows_test.go) |
| 2.1.5 | Windows 代理恢复顺序错误 | 托管 | [`TestWindowsRetryableRenameErrorsAndReverseRestoreOrder`](../native/mygo/internal/biz/platform_windows_test.go) |
| 2.1.5 | 仅隧道仍修改系统代理 | 已跑 | [`TestSystemProxyEnabledToggleAndDarwinTUNOnlyAvoidsRedundantCalls`](../native/mygo/internal/biz/tunnel_session_test.go) |
| 2.2.3 | 虚拟网卡进入局域网地址或出口列表 | 托管 | [`TestWindowsRetryableRenameErrorsAndReverseRestoreOrder`](../native/mygo/internal/biz/platform_windows_test.go) |
| 2.2.3 | Windows 代理绕过范围过宽 | 托管 | [`TestWindowsRetryableRenameErrorsAndReverseRestoreOrder`](../native/mygo/internal/biz/platform_windows_test.go) |
| 2.3.5 | Mac 中断恢复时覆盖用户改动 | 已跑 | [`TestDarwinPlatformSwiftNetworksetupAndIsolatedChecks`](../native/mygo/internal/biz/platform_darwin_test.go) |
| 2.3.5 | Mac 普通启停反复弹出鉴权窗口 | 已跑 | [verify-networksetup](../native/mygo/product/platform.swift) 检查正常启停零授权调用。缓存命中及后台恢复、换网、续接均不得请求交互授权。只模拟系统授权返回值，不触发真实提权 |
| 2.3.6 | 已停止时修复后自动连接 | 已跑 | [`TestStoppedRepairSuppressesLaunchOnce`](../native/mygo/internal/biz/continuity_test.go) |
| 8e9fd65 | 删除最后一个订阅后失去恢复入口 | 旧版 | [`proHome`](../tests/renderer/proHome.test.tsx) |
| 2.3.7 | Windows 重试恢复时再次占用已恢复的字段 | 托管 | [`TestWindowsRetryReleasesCompletedFields`](../native/mygo/internal/biz/platform_windows_test.go) |
| 2.3.7 | 隧道停止补偿失败不可重试 | 已跑 | [`TestTunnelCompensationRetry`](../native/mygo/internal/biz/repair_test.go) |
| 2.3.7 | 取消更新后忽略手动停止 | 已跑 | [`TestLiveFailedCancelThenManualStop`](../native/mygo/internal/biz/repair_test.go) |
| 2.3.8 | Windows 自动检测和 PAC 残留 | 托管 | [`TestWindowsAutomaticProxyRoundtrip`](../native/mygo/internal/biz/wininet_windows_test.go) |
| 590a35c | HTTPS 与 WSS 等首包时被提前断开 | 旧版 | [`TestLiveSlowProxyHandshake`](../native/mygo/internal/biz/proxy_stream_test.go) |
| a58b135 | 修复误报恢复成功并重新连接 | 旧版 | [`TestLiveRetryStopJournal`](../native/mygo/internal/biz/repair_test.go) |
| b48c0e1 | 更新交接期间旧窗口误消费重启标记 | 旧版 | [`TestLiveRestartRecordOwnership`](../native/mygo/internal/biz/repair_test.go) |
| b48c0e1 | 取消更新扰动现有代理 | 旧版 | [`TestLiveCanceledUpdateKeepsConnection`](../native/mygo/internal/biz/repair_test.go) |
| b48c0e1 | 代理归属检查期间的停止意图丢失 | 旧版 | [`TestLiveStopWhileCheckingUpdateOwnership`](../native/mygo/internal/biz/repair_test.go) |
| 2.4.5 | 关窗后隧道故障无人恢复 | 已跑 | [`TestMacTunnelMonitorRestoresWithoutWindow`](../native/mygo/internal/biz/service_lifecycle_test.go) |
| 2.4.5 | 内核异常退出后无法再次启动 | 已跑 | [`TestLiveUnexpectedExitAllowsRetry`](../native/mygo/internal/biz/service_lifecycle_test.go) |

## 订阅、策略与配置

| 来源 | 故障 | 证据 | 检查入口或限制 |
|---|---|---|---|
| 1.5.10 | 订阅健康检查保留不安全的 HTTP 探测地址 | 已跑 | [`TestBuildMihomoConfigIPDirectDoHAndSecurityBounds`](../native/mygo/internal/biz/service_test.go) |
| 1.5.10 | 恢复缓存时生成不同节点、分组和规则 | 已跑 | [`TestLiveBootAdmission`](../native/mygo/internal/biz/subscription_perf_test.go) |
| 1.5.11 | 托盘菜单重复放置修复动作 | 已跑 | [`TestTrayRepairActionInMainMenuOnly`](../native/mygo/tray_menu_test.go) |
| 1.8.6 | 同一运行实例暂时读不到节点时丢失列表 | 旧版 | [`TestSnapshotRetainsOnlyCurrentCatalogDuringOutage`](../native/mygo/internal/biz/node_memory_test.go) 回归在 `e669a0b` 的业务逻辑上复现。临时失败、失效、恢复和托盘操作边界 |
| 1.7.7 | 优选地区失败后未回退到健康候选 | 已跑 | [`TestLiveAutomaticChoice`](../native/mygo/internal/biz/auto_selection_test.go) |
| 1.8.6 | 更换订阅失败覆盖旧缓存 | 已跑 | [`TestFailedSubscriptionNeverReplacesCache`](../native/mygo/internal/biz/subscription_test.go) |
| 1.8.6 | 运行中换订阅失败丢失旧连接 | 已跑 | [`TestLiveRunningSourceRollbackAndSameBody`](../native/mygo/internal/biz/delivery_test.go) |
| 1.8.6 | 混合订阅未刷新外部列表 | 已跑 | [`TestLiveRefreshExternalLists`](../native/mygo/internal/biz/provider_refresh_test.go) |
| 1.8.7 | 节点读取失败把运行中的代理显示为已停止 | 已跑 | [`TestManualNodeMemoryAcrossDisconnectedProxyErrorAndRestart`](../native/mygo/internal/biz/node_memory_test.go) |
| 1.8.7 | 局域网和本机域名被外部规则接管 | 已跑 | [`TestRulesetOrderingAntiExit78AndDNS`](../native/mygo/internal/biz/smart_routing_test.go) |
| 9661e46 | 裁剪客户端出站或漏掉 gVisor | 已跑 | [`validate:mihomo`](../scripts/validate-mihomo-runtime.mjs) 检查二进制、25 种出站和混合配置 |
| 8f803f4 | WireGuard 首包丢失 | 已跑 | [`TestYouYuWireGuard`](../resources/mihomo/config/youyu_wireguard_test.go) |
| ed6f5e2 | 外部节点未就绪就报告连接成功 | 已跑 | [`TestLiveConditionalRefresh`](../native/mygo/internal/biz/subscription_perf_test.go) |
| 2.1.1 | 订阅重定向泄露源地址或降级 | 已跑 | [`TestSubscriptionRedirectDoesNotLeakSourceOrDowngrade`](../native/mygo/internal/biz/subscription_test.go) |
| 2.1.1 | 外部订阅指向内网、跨源复用规则 | 已跑 | [`TestSSRFProductionBlockingAndProviderScoping`](../native/mygo/internal/biz/subscription_validation_test.go) |
| 2.1.1 | 仅隧道下未走本地已验证代理回退 | 已跑 | [`TestTUNOnlySubscriptionFallbackPrefersLocalMihomoProxy`](../native/mygo/internal/biz/tunnel_session_test.go) |
| 2.1.1 | 残留外部子规则或失效规则集引用 | 已跑 | [`TestRuleProvidersUseDisambiguatedTargetAndSubRulesSanitized`](../native/mygo/internal/biz/smart_routing_test.go) |
| 2.1.1 | 自定义规则顺序被覆盖 | 已跑 | [`TestUserRulesNormalizationPriorityAndOfflinePersistence`](../native/mygo/internal/biz/user_rules_test.go) |
| 2.1.1 | 运行中新建订阅重复创建 | 已跑 | [`TestSaveSubscriptionProfileWhileRunningCreatesOnce`](../native/mygo/internal/biz/subscription_profiles_test.go) |
| 2.1.1 | 删除订阅时锁住请求或误报切换故障 | 已跑 | [`TestDeleteSubscriptionProfileUnlockedFetchAndDegradeError`](../native/mygo/internal/biz/subscription_profiles_test.go) |
| 2.1.1 | 同名节点或共享策略组的健康记录互相覆盖 | 已跑 | [`TestHealthScopeAndRollback`](../native/mygo/internal/biz/node_health_test.go) |
| 2.1.1 | 首个节点失败就放弃整个地区 | 已跑 | [`TestStrictRegionSelectionSkipsFailingCandidate`](../native/mygo/internal/biz/auto_selection_test.go) |
| 2.1.1 | 单条手动节点被判定无订阅 | 已跑 | [`nodeFavoritesAndShortcuts`](../tests/renderer/nodeFavoritesAndShortcuts.test.tsx) |
| 2.1.1 | 订阅更换后复用原线路的测试结果 | 已跑 | [`TestLiveSubscriptionRouteIdentity`](../native/mygo/internal/biz/route_identity_test.go) |
| f872661 | 普通英文单词误判为国家代码 | 旧版 | [`TestTrayRegionMatcherCaseSensitivityAndDedicatedLines`](../native/mygo/tray_menu_test.go) |
| 2.2.3 | 连接快捷规则误选代理内核进程 | 已跑 | [`connectionsPage`](../tests/renderer/connectionsPage.test.tsx) |
| 2.3.5 | 重启或断开时手选节点被自动选择覆盖 | 已跑 | [`TestManualNodeMemoryAcrossDisconnectedProxyErrorAndRestart`](../native/mygo/internal/biz/node_memory_test.go) |
| 2.3.5 | 再次启动丢失套餐缓存 | 已跑 | [`TestSubscriptionUserinfoPersistenceLocalAndCloud`](../native/mygo/internal/biz/subscription_profiles_test.go) |
| 2.3.6 | 简洁模式重连覆盖原模式和节点 | 已跑 | [`appBehavior`](../tests/renderer/appBehavior.test.tsx) |
| 2.3.7 | 重启时清理仍然共享的订阅文件 | 已跑 | [`TestSubscriptionCleanupProtectsScopedAndUnmanagedFiles`](../native/mygo/internal/biz/subscription_cleanup_test.go) |
| 2.3.7 | 套餐信息写入失败后不能重试 | 已跑 | [`TestQuotaRecoversFromEitherWriteFailureAndCannotTrapExit`](../native/mygo/internal/biz/subscription_cleanup_test.go) |
| aa48a56 | 取消订阅或偏好提交后依旧切换配置 | 旧版 | [`TestLiveCanceledSettingsBeforeCommit`](../native/mygo/internal/biz/subscription_perf_test.go) |
| 2.4.0 | 旧云订阅迁移丢失、本机流量文件被改写 | 已跑 | [`TestStrategyBCloudSubscriptionMigrationAndReadOnlyTraffic`](../native/mygo/internal/biz/cloud_migration_test.go) |
| 2.4.0 | 英文正常节点被公告过滤 | 已跑 | [`TestNoticeFilterNarrowedEnglishPatterns`](../native/mygo/internal/biz/arch_governance_test.go) |
| 2.4.0 | 部分超时的节点仍评为最快 | 已跑 | [`TestAutoBatchRejectsFlakyAndExposesUnstable`](../native/mygo/internal/biz/auto_selection_test.go) |
| 2.4.0 | 验证或地区限制页误判为可用 | 已跑 | [`TestConnectivityClassificationAndTrace`](../native/mygo/internal/biz/service_test.go) |
| eecd210 | 节点名空格被删除、自动分组目标无效 | 回放 | [`TestGeneratedRoutingReferences`](../native/mygo/internal/biz/smart_routing_test.go) |
| eecd210 | 提供商名空格导致 use 引用失效 | 回放 | [`TestGeneratedRoutingReferences`](../native/mygo/internal/biz/smart_routing_test.go) |
| 590a35c | 同名导入组接管内置策略 | 回放 | [`TestGeneratedRoutingReferences`](../native/mygo/internal/biz/smart_routing_test.go) |
| eecd210 | 保存时去掉手选节点两端空格 | 回放 | [`TestWindowPreferenceRoundTrip`](../native/mygo/internal/biz/window_request_test.go) |
| eecd210 | 重新读盘时合并仅空格不同的收藏 | 回放 | [`TestWindowPreferenceRoundTrip`](../native/mygo/internal/biz/window_request_test.go) |
| eecd210 | 关闭增强 DNS 后监听器消失 | 回放 | [`TestGeneratedRoutingReferences`](../native/mygo/internal/biz/smart_routing_test.go) |
| eecd210 | 订阅 401 误判为登记失败 | 回放 | [`TestLiveUpgradeSubscriptionAndRepair`](../native/mygo/internal/biz/repair_test.go) |
| 2.4.1 | 被拒绝的订阅修复仍报告成功或替换缓存 | 已跑 | [`TestLiveUpgradeSubscriptionAndRepair`](../native/mygo/internal/biz/repair_test.go) |
| 2be1172 | 虚拟 DNS 导致公网订阅被当成内网 | 回放 | [`TestSubscriptionVirtualDNS`](../native/mygo/internal/biz/subscription_dns_test.go) |
| 2.4.5 | 本地配置重复导入或回退时版本不对 | 已跑 | [`TestLiveYAMLReimportOfflineAndRollback`](../native/mygo/internal/biz/subscription_continuity_test.go) |
| 2.4.5 | 同名节点跨订阅串用选择和用量 | 已跑 | [`TestSubscriptionTransactionAndIsolation`](../native/mygo/internal/biz/subscription_continuity_test.go) |
| 2.4.5 | 立即切换误断独立或未改变的连接 | 已跑 | [`TestSwitchExcludesIndependentAndUnchangedRoutes`](../native/mygo/internal/biz/route_switch_test.go) |
| 2.4.5 | 切换代理后旧出口显示在直连模式 | 已跑 | [`TestLiveDirectRouteEpoch`](../native/mygo/internal/biz/route_identity_test.go) |
| 2.4.5 | 本地端口被误显示为系统接管 | 已跑 | [`TestTrayLocalOnlyAndDirect`](../native/mygo/desktop_test.go) |
| 2.4.5 | Mac 终端代理命令不正确 | 已跑 | [`smartRoutingAndDualTrackUx`](../tests/renderer/smartRoutingAndDualTrackUx.test.tsx) |
| 2.4.5 | 真实剪贴板导入失败 | 托管 | [托管 Chromium](../scripts/check-site.mjs) 使用临时剪贴板和合成订阅，检查点击后实际保存。桌面系统的权限提示另验 |

## 更新、安装和卸载

| 来源 | 故障 | 证据 | 检查入口或限制 |
|---|---|---|---|
| 1.5.9 | 安装交接失败后没有可重试入口 | 已跑 | [`updateInstallingNotice`](../tests/renderer/updateInstallingNotice.test.tsx) |
| 1.6.0 | 检查或下载卡在不可用代理 | 已跑 | [`TestDeadAndHangingLocalProxyFallbackToDirect`](../native/mygo/internal/update/update_test.go) |
| 1.7.0 | 安装前未重新确认新版本 | 回放 | [TestInstallRechecksDownloadedReleaseBeforeStaging](../native/mygo/updates_test.go) 在 87e90e3 下载后撤回、替换或查询失败均会进入安装准备。补验签名补丁撤回和完整包回退时再次复核 |
| 1.7.4 | 慢速但有数据时无法恢复代理路径 | 已跑 | [`TestPreviouslyFastDirectCanYieldToProxy`](../native/mygo/internal/update/routes_test.go) |
| 1.7.7 | 安装器只确认交接而未校验新窗口启动 | 托管 | [`TestWindowsInstallLifecycle`](../native/mygo/internal/install/lifecycle_windows_test.go) |
| 1.7.12 | 无法区分版本检查与安装器启动失败 | 已跑 | [`updateInstallingNotice`](../tests/renderer/updateInstallingNotice.test.tsx) |
| 2.0 | 下载 GitHub 资源时改变不相关的主线路 | 已跑 | [`TestLiveReleaseRecovery`](../native/mygo/internal/biz/route_recovery_test.go) |
| 2.0 | WebView 写入未结束就交接安装目录 | 托管 | [`TestWindowsPostInstallProfileRelease`](../native/mygo/product_windows_test.go) |
| 2.0 | 超时后清除未知浏览器档案 | 托管 | [`TestWebViewUnknownOwnerPreserved`](../native/mygo/internal/install/webview_windows_test.go) |
| 2.0 | 浏览器先于子进程退出导致过早回收 | 托管 | [`TestBrowserExitDoesNotRetireLiveDescendants`](../native/mygo/internal/install/webview_windows_test.go) |
| 2.0.2 | 无法接续旧安装或还原旧目录 | 托管 | [`TestLegacyInstallDirectoryCanBeRestored`](../native/mygo/internal/install/location_windows_test.go) |
| 2.0.2 | 错误接管旧版或其他用户的登录项 | 托管 | [`TestPreviousLoginOwner`](../native/mygo/startup_windows_test.go) |
| 2.0.5 | 空目录或仅含系统文件的目录被拒绝 | 托管 | [`TestMoveLegacyAsideHandlesEmptyAndLeftoverDirs`](../native/mygo/internal/install/location_windows_test.go) |
| 2.0.5 | 残留文件导致误判已有安装 | 已跑 | [`TestInspectIfPresentToleratesExtraFilesAndRejectsNonDir`](../native/mygo/internal/install/install_test.go) |
| 2.1.1 | 更新签名损坏或正文截断时无法切换来源 | 已跑 | [`TestFallbackOnCorrupt200SignatureAndTruncatedDownload`](../native/mygo/internal/update/update_test.go) |
| 2.1.1 | 退出回调重入导致死锁 | 已跑 | [`TestInstallUpdateSyncQuitReentryNoDeadlock`](../native/mygo/updates_test.go) |
| 2.1.1 | 托盘检查中误报已是最新 | 已跑 | [`TestTrayUpdateFeedbackDoesNotMisreportBusyStates`](../native/mygo/tray_menu_test.go) |
| 2dc9318 | 附属许可文件变化阻断旧 Mac 升级 | 旧版 | [`TestExtractLicenseForwardCompat`](../native/mygo/internal/bundle/bundle_test.go) |
| 8fa7a0c | Windows 工作目录占用自身安装目录 | 托管 | [`TestWindowsInstallLifecycle`](../native/mygo/internal/install/lifecycle_windows_test.go) |
| 8fa7a0c | 安装失败掩盖具体原因 | 已跑 | [`TestFormatCommittedUpdateErrorSurfacesConcreteCause`](../native/mygo/internal/install/install_test.go) |
| 8fa7a0c | 首启确认前提前迁移设置破坏回滚 | 已跑 | [`TestSettingsStoreDefersUpgradeUntilInstallConfirmed`](../native/mygo/internal/biz/service_test.go) |
| cab3389 | Windows 退出残留进程导致更新被锁 | 托管 | [`TestIsDeadlockedExitCandidate`](../native/mygo/internal/install/install_test.go) |
| 2.2.3 | 短临时路径使下载包未被清理 | 托管 | [`TestCleanDownloadMatchesShortTempPath`](../native/mygo/internal/install/location_windows_test.go) |
| a58b135 | 恢复网络失败后下载无法重试 | 已跑 | [`TestInterruptedDownloadAfterRejectedExit`](../native/mygo/updates_test.go) |
| b48c0e1 | 退出早于下载注册时取消丢失 | 已跑 | [`TestQuitBeforeUpdateCancellationRegistration`](../native/mygo/updates_test.go) |
| b48c0e1 | 过期进度重新激活已中止的下载 | 旧版 | [`appLifecycle`](../tests/renderer/appLifecycle.test.tsx) |
| 8542fe9 | 安装交接误唤起已有实例 | 回放 | [`TestInstallationCannotActivateExistingInstance`](../native/mygo/instance_test.go) |
| 4b3a806 | 跨源续传丢失前缀且进度倒退 | 旧版 | [`TestResumeAcrossSources`](../native/mygo/internal/update/download_test.go) |
| e99e9eb | 单源可达时中断无法续传 | 旧版 | [`TestResumeWhenOnlyOneSourceIsReachable`](../native/mygo/internal/update/download_test.go) |
| 2.4.6 | 慢首包或中途停顿无法切换 | 已跑 | [`TestSlowSourceHandoff`](../native/mygo/internal/update/download_test.go) |
| 2.4.7 | 退出重启后丢弃已下载进度 | 已跑 | [`TestResumeCrashRecovery`](../native/mygo/internal/update/resume_test.go) |
| 2.4.7 | 仅第一次检查速度，后续降速不再重选 | 已跑 | [`TestAdaptiveSlowdownAfterHealthyStart`](../native/mygo/internal/update/adaptive_test.go) |
| f86cb31 | 官网忽略补丁断点，返回完整的 200 响应 | 回放 | [`range`](../cloudflare/youyu-site/test/range.test.mjs) |
| f86cb31 | 首源忽略 Range 时直接丢弃断点 | 旧版 | [`TestRestorePrefersRangeBeforeRestart`](../native/mygo/internal/update/delivery_test.go) |
| 81865a7 | 固定五分钟导致持续低速补丁回退整包 | 已跑 | [`TestPatchBudgetAllowsLowSpeedWithoutConsumingFallback`](../native/mygo/internal/update/delivery_test.go) |
| 2.4.8 | 两个来源卡在同一慢代理 | 已跑 | [`TestAdaptiveProxyRecovery`](../native/mygo/internal/update/adaptive_test.go) |
| 4ce376e | 空响应错误触发过长重选冷却 | 回放 | [`TestEmptyProbeDoesNotDelayAlternateSource`](../native/mygo/internal/update/routes_test.go) |
| 758339d | 手拼临时路径混用分隔符 | 回放 | [`check-native-paths.go`](../scripts/check-native-paths.go) |
| 384aa7f | 卸载助手迟迟未就绪或残留自身 | 托管 | [`TestRetiringMappedImage`](../native/mygo/internal/install/cleanup_windows_test.go) |
| 08f32e0 | 卸载冲突回退丢失原文件或快捷方式 | 托管 | [`TestRetiringMappedImage/rollback`](../native/mygo/internal/install/cleanup_windows_test.go) |
| a287ca1 | 目录名含成对百分号时错误展开快捷方式 | 托管 | [`TestRetiringMappedImage/rollback`](../native/mygo/internal/install/cleanup_windows_test.go) |

## 流量、测速、诊断和持久化

| 来源 | 故障 | 证据 | 检查入口或限制 |
|---|---|---|---|
| 1.6.5 | 批量测速期间无法切换节点 | 已跑 | [`desktopBusiness`](../tests/renderer/desktopBusiness.test.ts) |
| 2.3.7 | 独立测速重复点击、取消后旧结果写入 | 已跑 | [`testingInteractions`](../tests/renderer/testingInteractions.test.tsx) |
| 1.5.9 | 崩溃后重复恢复或丢失用量 | 已跑 | [`TestLocalLedgerRecovery`](../native/mygo/internal/biz/traffic_recovery_test.go) |
| 1.6.5 | 运行中不能中止连通性测试 | 已跑 | [`TestLiveConnectivityCancel`](../native/mygo/internal/biz/node_health_test.go) |
| 1.6.5 | 单节点测速阻塞其他操作 | 已跑 | [`TestLiveSingleDelayDoesNotBlockOtherActions`](../native/mygo/internal/biz/provider_delay_test.go) |
| 1.6.6 | 重复日志挤掉关键上下文 | 已跑 | [`TestDiagnosticBufferOrder`](../native/mygo/internal/biz/diagnostics_test.go) |
| 1.6.6 | 单条日志无限膨胀 | 已跑 | [`TestDiagnosticBoundaries`](../native/mygo/internal/biz/diagnostics_test.go) |
| 1.6.10 | 注册表命令和乱码显示在界面 | 已跑 | [`appBehavior`](../tests/renderer/appBehavior.test.tsx) |
| 1.7.7 | 记录内核日志时暴露目标或节点 | 已跑 | [`TestKernelIdentifiersStayOutOfJournalAndReports`](../native/mygo/internal/biz/events_test.go) |
| 1.8.0 | 辅助窗口越权执行主窗命令 | 已跑 | [`TestDesktopPermissions`](../native/mygo/desktop_test.go) |
| 1.8.0 | 恢复旧用量时重复计入同一增量 | 已跑 | [`TestLiveLocalUsageRecovery`](../native/mygo/internal/biz/traffic_recovery_test.go) |
| 1.8.7 | 日志总条数被当成本次错误数 | 已跑 | [`appBehavior`](../tests/renderer/appBehavior.test.tsx) |
| 2.0 | 桌宠偏好损坏拖垮整份数据迁移 | 已跑 | [`TestPetPreferencesAreOptional`](../native/mygo/internal/biz/migration_test.go) |
| 2.0 | 数据迁移中断留下半成品或覆盖未来版本 | 已跑 | [`TestMigrationIsAtomicAndRejectsFutureSchema`](../native/mygo/internal/biz/migration_test.go) |
| 2.0 | 配置损坏时无法导出诊断 | 已跑 | [`TestDiagnosticExportAfterSettingsFailure`](../native/mygo/internal/biz/diagnostics_test.go) |
| 2.1.1 | 带空格或中文的用户路径脱敏不完整 | 已跑 | [`TestDiagnosticsSpaceUsernameAndExportTargetIPRedaction`](../native/mygo/internal/biz/diagnostics_test.go) |
| 2.1.5 | Windows 文件临时占用使写入失败 | 已跑 | [`TestWriteFileAtomicRetriesTransientWindowsErrors`](../native/mygo/internal/biz/settings_recovery_test.go) |
| a958aff | 直接读取旧设置忘记隐藏桌宠 | 旧版 | [`TestLegacyHiddenPetMigratesToDesktopPetDisabled`](../native/mygo/internal/biz/settings_recovery_test.go) |
| 54fb192 | 导入旧档案时单独丢失桌宠隐藏偏好 | 旧版 | [`TestLegacyHiddenPetMigratesToDesktopPetDisabled`](../native/mygo/internal/biz/settings_recovery_test.go) |
| 2.3.7 | 停止前丢失较慢的最终流量读数 | 已跑 | [`TestTrafficSlowFinalSample`](../native/mygo/internal/biz/traffic_tracker_test.go) |
| 2.3.7 | 停止时忽略已有较新的有效读数 | 已跑 | [`TestTrafficLastReadingOnStop`](../native/mygo/internal/biz/traffic_tracker_test.go) |
| 2.3.7 | 换线瞬间流量记到新节点 | 已跑 | [`TestLiveNodeTrafficBoundary`](../native/mygo/internal/biz/route_recovery_test.go) |
| 2.3.7 | 直连模式流量记到手选节点 | 已跑 | [`TestLiveModeTrafficBoundary`](../native/mygo/internal/biz/route_recovery_test.go) |
| 2.3.7 | 跨日结算带入前一日用量 | 已跑 | [`TestTrafficStoreBeijingDayRollover`](../native/mygo/internal/biz/service_test.go) |
| 369618e | 同时钟刻度的乱序采样遗漏新读数 | 回放 | [`TestTrafficObservationOrderAcrossResetAndRestart`](../native/mygo/internal/biz/traffic_tracker_test.go) |
| 369618e | 重置后重放旧计数 | 回放 | [`TestTrafficObservationOrderAcrossResetAndRestart`](../native/mygo/internal/biz/traffic_tracker_test.go) |
| 006e6c7 | 新一轮测速继承旧批次进度 | 旧版 | [`testingInteractions`](../tests/renderer/testingInteractions.test.tsx) |
| 006e6c7 | 同名节点的独立请求被替换或串用 | 旧版 | [`appBehavior`](../tests/renderer/appBehavior.test.tsx) |
| 5a1de6f | 离开首页丢失后台历史和零值 | 旧版 | [`proHome`](../tests/renderer/proHome.test.tsx) |
| 5a1de6f | 请求挂起时复活过期速度 | 旧版 | [`proHome`](../tests/renderer/proHome.test.tsx) |
| 2.3.8 | 后台速率读取意外影响流量统计 | 已跑 | [`TestLiveRatesDoNotSampleOrRecordUsage`](../native/mygo/internal/biz/traffic_tracker_test.go) |
| 2be1172 | 关窗重开后无法恢复测试进度 | 旧版 | [`testingInteractions`](../tests/renderer/testingInteractions.test.tsx) |
| 2be1172 | 长 IPv6 出口显示和复制不一致 | 旧版 | [`proHome`](../tests/renderer/proHome.test.tsx) |
| 2.4.5 | 外部提供商替换同名节点后沿用旧测试 | 已跑 | [`TestLiveProviderRouteIdentity`](../native/mygo/internal/biz/route_identity_test.go) |
| 2.4.5 | 连接列表传输增量错配或丢失计数 | 已跑 | [`TestLargeConnectionFrameAndCounterDelta`](../native/mygo/internal/biz/controller_stats_test.go) |

## 窗口、桌宠、交互和网站

| 来源 | 故障 | 证据 | 检查入口或限制 |
|---|---|---|---|
| 1.6.1 | 侧栏选中项悬停对比度过低 | 已跑 | [真实悬停和背景取样](../scripts/check-site.mjs) 两种主题下检查文字对比度 |
| 1.6.6 | 各页标题和操作区高度不一致 | 已跑 | [实窗六页](../native/mygo/product_check.go) 比较标题区起点和可见操作区范围，允许页面内容改变高度 |
| 1.8.0 | 测试页空结果在深浅主题对比度不足 | 已跑 | [`accessibilityStyles`](../tests/renderer/accessibilityStyles.test.ts) |
| 1.8.1 | 桌宠预览出现冗余操作 | 已跑 | [`petPlayback`](../tests/renderer/petPlayback.test.tsx) |
| 1.5.11 | 保存成功提示进入首页错误区 | 已跑 | [`appBehavior`](../tests/renderer/appBehavior.test.tsx) |
| 1.6.2 | 桌宠覆盖本屏全屏应用 | 托管 | [`TestMatchingFullscreenAndClearStabilization`](../native/mygo/fullscreen_windows_test.go) |
| 1.6.2 | 资源管理器重建后出现独立桌宠预览 | 托管 | [TestWindowsProductProcess/pet](../native/mygo/product_windows_test.go) 验证原生样式和重建通知。[托管机任务栏检查](../scripts/check-taskbar.ps1) 确认 Explorer 换进程前后主窗按钮可见，关闭主窗后桌宠仍可见且应用按钮消失 |
| 1.6.3 | 切换页面时上下边界跳动 | 已跑 | [`checkDesktopAppearance`](../native/mygo/appearance_check.go) |
| 1.6.4 | 设置行距不齐或默认窗口额外滚动 | 已跑 | [`checkDesktopAppearance`](../native/mygo/appearance_check.go) |
| 1.6.9 | 不同系统字体的中文字形基线不齐 | 托管 | [双端原生窗口](../native/mygo/product_check.go) 等字体就绪，测量节点和测试页并排按钮的中文文本框偏移与裁切，不判定单字笔画 |
| 1.6.9 | 侧栏版本号裁切 | 已跑 | [`checkProductWindow`](../native/mygo/product_check.go) 双端实窗测量可见范围 |
| 1.6.9 | 更新交接期间状态提示消失 | 已跑 | [`updateInstallingNotice`](../tests/renderer/updateInstallingNotice.test.tsx) |
| 1.6.9 | 异步入口遗漏 Promise 处理 | 已跑 | [`no-floating-promises`](../scripts/eslint.config.js) 只防裸调用 |
| 1.6.10 | 错误卡遮挡七击入口 | 已跑 | [`appBehavior`](../tests/renderer/appBehavior.test.tsx) |
| 1.7.12 | 地区回退误显示需要修复 | 已跑 | [`appBehavior`](../tests/renderer/appBehavior.test.tsx) |
| 1.7.13 | 内核就绪后简洁页还在转圈 | 已跑 | [`appBehavior`](../tests/renderer/appBehavior.test.tsx) |
| 1.8.0 | 首次读取失败被显示为已停止 | 已跑 | [`appLifecycle`](../tests/renderer/appLifecycle.test.tsx) |
| 1.8.0 | 动态模块加载失败无恢复入口 | 已跑 | [`rendererErrorBoundary`](../tests/renderer/rendererErrorBoundary.test.tsx) |
| 1.8.0 | 诊断日志强制拖回底部 | 已跑 | [`appBehavior`](../tests/renderer/appBehavior.test.tsx) |
| 1.8.0 | 键盘选择器与全局快捷键冲突 | 已跑 | [`settingsSelect`](../tests/renderer/settingsSelect.test.tsx) |
| 1.8.4 | 重载或改变窗口大小时丢失缩放 | 已跑 | [`desktopViewport`](../tests/renderer/desktopViewport.test.ts) |
| mac-v1.8.21 | 首拖时工具栏高度补偿错误 | 已跑 | [AppKit 首次调整宽度](../native/mygo/interaction_darwin.go) 检查实际高度和还原后的边界，未操纵鼠标 |
| mac-v1.8.21 | 桌宠页最后一列裁切 | 已跑 | [`checkDesktopAppearance`](../native/mygo/appearance_check.go) |
| 2.0 | 主窗图标绘制前显示 | 已跑 | [`desktopFirstPaint`](../tests/renderer/desktopFirstPaint.test.ts) |
| a747952 | WebKit 首帧未完成就放行或误超时 | 已跑 | [`TestFirstPaintConfirmation`](../native/mygo/product_check_test.go) |
| 2.0 | Windows 首次关窗未正确休眠 | 托管 | [`TestWindowsMainHibernateFromClose`](../native/mygo/product_windows_test.go) |
| 2.0.3 | 官网演示的网络状态和应用脱节 | 已跑 | [`devApi`](../tests/renderer/devApi.test.ts) |
| 2.1.1 | 关闭窗口快捷键未遵从退出偏好 | 已跑 | [`TestCloseOrHideMainRespectsQuitSetting`](../native/mygo/desktop_test.go) |
| 2.1.1 | 弹窗下的按钮和快捷键仍能触发 | 已跑 | [`appLifecycle`](../tests/renderer/appLifecycle.test.tsx) |
| 2.1.5 | 关闭的连接因旧轮询回包短暂复现 | 已跑 | [`connectionsPage`](../tests/renderer/connectionsPage.test.tsx) |
| 2.2.0 | 设置更新进度挤动按钮 | 已跑 | [`checkUpdateLayout`](../native/mygo/appearance_check.go) |
| 2.2.3 | Windows 图标在高 DPI 下发虚 | 托管 | [`TestThemeSourceAndWindowIconScaling`](../native/mygo/native_chrome_windows_test.go) |
| 2.2.3 | Windows 标题栏颜色与主题脱节 | 托管 | [`TestResolveNativeDarkMode`](../native/mygo/native_chrome_windows_test.go) |
| 2.3.8 | 菜单栏读数宽度抖动 | 已跑 | [`checkPlatformLayout`](../native/mygo/interaction_darwin.go) 实窗测量菜单项宽度 |
| 2.3.9 | 长节点名在缩放后被菜单裁切 | 已跑 | [`TestPetMenuLayout`](../native/mygo/pet_menu_test.go) |
| 2.3.9 | 外接屏拔插后桌宠无法归位 | 已跑 | [`TestPetScreenRecovery`](../native/mygo/pet_position_test.go) |
| 80afb92 | 唤起主窗时仅连通就误报成功 | 已跑 | [`TestInstanceReplyRequired`](../native/mygo/instance_test.go) |
| 8542fe9 | 重复登录启动意外唤起窗口 | 托管 | [`TestWindowsProductProcess/login`](../native/mygo/product_windows_test.go) |
| a58b135 | 初始完整快照被进度消息提前取代 | 旧版 | [`appLifecycle`](../tests/renderer/appLifecycle.test.tsx) |
| a58b135 | 主题预览保存失败未回退 | 旧版 | [`appLifecycle`](../tests/renderer/appLifecycle.test.tsx) |
| a58b135 | 旧动作结果覆盖新状态 | 旧版 | [`desktopBusiness`](../tests/renderer/desktopBusiness.test.ts) |
| b48c0e1 | 乱序提交丢失必要刷新 | 旧版 | [`desktopBusiness`](../tests/renderer/desktopBusiness.test.ts) |
| aa48a56 | 首个快照挂起后重试无法恢复 | 旧版 | [`appLifecycle`](../tests/renderer/appLifecycle.test.tsx) |
| aa48a56 | 取消或恢复不返回导致操作永久繁忙 | 旧版 | [`appOperationRunner`](../tests/renderer/appOperationRunner.test.ts) |
| b81e0f7 | 不兼容的进度条选择器使样式失效 | 旧版 | [`accessibilityStyles`](../tests/renderer/accessibilityStyles.test.ts) |
| b81e0f7 | 浮层按钮层叠错误及滚动条粗细 | 已跑 | [真实浏览器](../scripts/check-site.mjs) 浮层按钮对齐、点击命中和连接表滚动条计算样式 |
| 2.4.1 | 修复遮罩与标题栏重叠 | 已跑 | [`verifyCoreRecovery`](../native/mygo/interaction_check.go) |
| 2.4.1 | 设置标题字重异常 | 已跑 | [`checkDesktopAppearance`](../native/mygo/appearance_check.go) |
| 3a750e3 | 保存回包使连点后的偏好反跳 | 旧版 | [`appBehavior`](../tests/renderer/appBehavior.test.tsx) |
| 3a750e3 | 端口修改失败未恢复实际端口 | 旧版 | [`appBehavior`](../tests/renderer/appBehavior.test.tsx) |
| 3a750e3 | 模式切换慢回包覆盖新模式 | 旧版 | [`appBehavior`](../tests/renderer/appBehavior.test.tsx) |
| 3a750e3 | 流量刷新引发设置重绘 | 旧版 | [`appLifecycle`](../tests/renderer/appLifecycle.test.tsx) |
| 3a750e3 | 连接页重新进入时短暂空白 | 旧版 | [`connectionsPage`](../tests/renderer/connectionsPage.test.tsx) |
| 2.4.3 | Windows 贴靠后切换视图丢失位置 | 托管 | [`test:window:ci`](../.github/workflows/validate.yml) 仅托管 Windows 发送贴靠快捷键 |
| 85cfecc | 连接页底边不齐 | 已跑 | [`checkDesktopAppearance`](../native/mygo/appearance_check.go) |
| 831946a | 缺失根路径多尺寸图标 | 已跑 | [`publication`](../tests/tooling/publication.test.mjs) |
| e2707be | Windows 下载链接优先级错误 | 旧版 | [`publication`](../tests/tooling/publication.test.mjs) |
| 2353904 | 官网桌宠初次加载的真实键盘和拖动交互 | 已跑 | [官网交互](../scripts/check-site.mjs) 冷加载、回车唤出、指针位移、退出及焦点归还 |

## 内核、构建与验收工具

| 来源 | 故障 | 证据 | 检查入口或限制 |
|---|---|---|---|
| d54d587 | 声明更新依赖但实际链接旧版本 | 已跑 | [`validate:mihomo`](../scripts/validate-mihomo-runtime.mjs) 逐项比对二进制模块与锁文件 |
| 7c7d3af | Windows 复用进程号导致误判子进程 | 托管 | [`TestWindowsProductProcessIdentity`](../native/mygo/product_windows_test.go) |
| 68ef773 | 并发检查耗尽托管机资源 | 已跑 | [并发上限](tooling/checkPool.test.mjs) 1、2 和 64 核模拟，保证任务和失败均不丢失。非极端资源压力测试 |
| d077a02 | 测试夹具只占 TCP 导致 UDP 冲突 | 已跑 | [`TestPortPairFixtureReservesBothProtocols`](../native/mygo/internal/biz/ports_test.go) |
| 11ffc62 | Mac 健康测试错误依赖宿主平台 | 已跑 | [`TestTunnelMonitorUsesAdapterPlatform`](../native/mygo/internal/biz/tunnel_session_test.go) 同一宿主机分别验证两种平台适配器 |
| 4764bde | Wrangler 与 Workers 类型依赖不兼容 | 托管 | [`npm ci`](../.github/workflows/validate.yml) 安装及两个 Worker 的严格类型检查与干构建 |
| 3fb3b6e | 失效的 Go 引用阻断 Mac 编译 | 已跑 | [`vet`](../scripts/desktop.mjs) 编译本机和 youyucheck 两套文件 |
| 9d9a2de | 已锁定的依赖后来披露安全问题 | 旧版 | [`npm audit`](../.github/workflows/validate.yml) 全量 npm 依赖含开发工具。旧锁文件检出公告，当前锁文件通过 |
| 357226e | 隔离验收重启后遗留测试进程 | 托管 | [`quitTestApp`](../native/mygo/update_darwin_test.go) 退出后按隔离可执行文件真实路径跨应用标识检查残留 |
| 322e0aa | 托管机首次冷启动偶发超时 | 回放 | [冷启动和重开](renderer/appLifecycle.test.tsx) 使用真实计时器延迟首读 10.5 秒、重开 5.5 秒。按旧配置运行时钩子在 10 秒超时，单独恢复钩子预算后测试在 5 秒超时。现行两项均为 15 秒。Windows 另检查 [React 启动错误](renderer/appBehavior.test.tsx)和原生首帧。模拟慢读覆盖超时条件，无法还原当时的宿主负载 |

## 已退出当前架构的故障

| 来源 | 故障 | 证据 | 检查入口或限制 |
|---|---|---|---|
| 1.5.11 | Microsoft Store 回环豁免没有回读 | 退役 | 旧完整网络修复 |
| 1.5.11 | 登记等待圆环不转 | 退役 | 旧登记界面 |
| 1.6.5 | 三项 Steam 探测同时超时放大误判 | 退役 | 已撤掉原三项组合 |
| 1.7.0 | 已下载状态阻止继续检查更新 | 退役 | 新版按检查所得候选下载安装 |
| 1.7.2 | 旧版提权未传安装交接记录 | 退役 | 旧 Windows 安装器 |
| 1.7.2 | 缺少 NSIS 模板依赖 | 退役 | 旧打包工具 |
| 1.7.8 | 自动模式启动强制日本优先 | 退役 | 与当前禁止启动自动选点的约定冲突 |
| 1.7.8 | MSYS 误判 tar 盘符 | 退役 | 旧 Git Bash 打包入口 |
| 1.7.13 | 成功更新因窗口确认晚被旧监督器误报失败 | 退役 | 旧监督器 |
| 1.8.0 | 启动时仍残留过期更新租约 | 退役 | Electron 更新租约 |
| 1.5.9 | 设备失效后残留远程订阅 | 退役 | 远程设备身份 |
| 1.5.9 | 切换身份时远程配置和上报队列串用 | 退役 | 云端身份切换 |
| 1.5.9 | Worker 激活与登记并发幂等、限流错误 | 退役 | 登记后台 |
| 1.6.0 | 未连接云服务时代理出错无法回退直连 | 退役 | 旧云连接策略 |
| 1.6.0 | Electron 网络错误丢失嵌套错误码 | 退役 | Node 传输实现 |
| 1.6.1 | 同名用户重新登记返回冲突 | 退役 | 云端登记 |
| 1.6.1 | 重新激活失败仍覆盖有效身份 | 退役 | 云端登记 |
| 1.6.1 | 切换用户继承前一人的流量基线 | 退役 | 云端上报 |
| 1.6.3 | 右睡字形和轨迹被二次镜像 | 退役 | 原字形动画已换为图集 |
| 1.6.4 | 任务计划 XML 省略默认值时每次覆盖旧任务 | 退役 | 旧任务写入机制 |
| 1.6.7 | 管理后台表格和令牌验证导致跳动 | 退役 | 云后台 |
| 1.6.10 | 本地化注册表命令输出解码错误 | 退役 | 旧 reg.exe 代理写入 |
| 1.7.5 | 全局规则继承和远端重置不同步 | 退役 | 云端策略 |
| 1.7.7 | 云端未授权客户端写出个人覆盖 | 退役 | 云端策略 |
| 1.7.7 | PowerShell 跨版本模块路径冲突 | 退役 | 已移除的更新监督器 |
| 1.7.7 | ASAR 打入 Worker 构建残留 | 退役 | Electron 打包 |
| 1.7.9 | CLIXML 输出导致监督器退出 | 退役 | 旧更新监督器 |
| 1.7.11 | 提权后丢失环境变量传入的安装参数 | 退役 | 旧安装链 |
| [#16](https://github.com/fishknowsss/YouYu/issues/16) | PowerShell 助手拼接多行命令失败 | 退役 | 旧管理员提升助手，进程退出码另计 |
| 1.8.0 | 云端配置新旧协议降级错误 | 退役 | 云端协议 |
| 1.8.0 | 云通知确认失败或误清新通知 | 退役 | 云通知 |
| mac-v1.8.21 | 云流量毫秒时间格式不兼容 | 退役 | 旧上报接口 |
| mac-v1.8.21 | 云同步临时失败错误标红首页 | 退役 | 后台云同步 |
| 2.0 | 玻璃着色器妨碍首帧和点击 | 退役 | WebGL 材质 |
| 2.1.1 | 云配置启动时不自动连接或换区后不重选 | 退役 | 云配置启动 |
| 2.3.8 | 管理端通知回执陈旧、失败重试丢失 | 退役 | 云后台 |
| 2.3.8 | 全局配置继承覆盖用户选择 | 退役 | 云后台 |
| 2.3.8 | 专用 Codex 启动方式与系统代理冲突 | 退役 | 旧专用入口 |
| 2.4.8 | PowerShell 卸载脚本冷启动超过十秒 | 退役 | 2.4.9 改用原生助手，现有路径另计 |
