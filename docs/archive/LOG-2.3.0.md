# 2026-12-24，2.3.0 正式发布完成

`v2.3.0` 指向 `ea9ea7d52f1e9a8586a0b9fca8370d2436c23f56`，主干 Validate `51479873012`（`checks` 58s、`windows-cleanup` 1m25s、`desktop (windows-latest)` 7m11s、`desktop (macos-15)` 7m46s）、Build Desktop `51481197712`（Windows 4m26s、macOS 4m33s、Ed25519 签名封存 14s）与 Publish GitHub Release `51482090465`（39s）均一次通过。

线上 `v2.3.0` 固定 7 项公开资产（Windows EXE `32,906,752` 字节、Mac DMG `19,334,264` 字节、Mac 更新归档 `24,319,579` 字节、两份 Ed25519 更新描述、Mihomo `v1.19.28` 对应源码 `1,064,993` 字节与 `SHA256SUMS.txt`）已通过云端与本机 `release:verify`、`release:archive`（保留 2.2.2、2.2.3、2.3.0 与 1.x 回退档，同步 `docs/mac/latest-mac-arm64.json`）及 `release:verify:remote` 核验，`https://youyu.fishknowsss.com/`（含 14 张 `v2.3.0` 截图与 `InterVariable.woff2` 交互演示）与 `https://dl.fishknowsss.com/` 边缘缓存已同步就绪。

# 2026-12-24，2.3.0 内部 UI 深度统一、离线双端字体与冗余功能清理

基于 `main`（`2ec3e6d`）经 `feature/v2.3-ui-overhaul` 分支并行完成 5 大模块开发、实窗视觉核验与快进合入：

- **设计系统、6 页底边齐平与离线 OFL 双端字体**：移除 `.workspace.fill-space` 底部 `22px` 占位并将桌宠网格改为 `padding: 0 1px`，实现 6 页底边像素级齐平（885×590 全页 `bottom: 574px`、零溢出）；在 `tokens.css` / `material.css` 建立同心圆角阶梯（`16/12/8/6/999px`）、`< 1.5dppx` `1px` 低透边框与 `>= 1.5dppx` `0.5px` 细棱线分层以及统一细圆角滚动条；内置离线 `InterVariable.woff2`（344 KB，OFL）与 Windows 专用 `YouYuSansSC.woff2`（源自 Noto Sans SC Variable v2.004，2.07 MB，8,000 常用简繁字 + `400..700` 连续字重，通过 `virtual:youyu-platform-fonts` 仅随 Windows 构建打包），补齐 SIL OFL 1.1 声明与 `bundle_test.go` `.woff2` 校验，保持旧版 Mac 2.0.0–2.1.1 更新白名单兼容。
- **彻底清理策略组选点与离线规则查询**：删除 `policy_groups.go`、`rule_match.go` 并全链路清理 Go/IPC/Controller/演示/测试中的 `selectGroupNode`、`policyGroups`、`PolicyGroupView`、`GroupSelections`、`matchRule`、`RuleMatchResult`；完整保留 `.mrs` 智能分流、`userRules`、`ProxyNode.Delay` `omitzero`、`internal/tunwin`、7 连击云服务开关及旧版 `settings.json` 平滑反序列化兼容。
- **专业视图首页深度重构**：顶栏精简为当前节点/模式/启停三块并去除 `.power-dot` 与状态胶囊，补齐启动/自动启动平滑加载与连接成功微反馈；`WorldRouteMap.tsx` 升级为基于本地锚点与出口坐标的自适应 `viewBox` 平滑缩放并降低中段高度占比；实时吞吐补齐定宽 Y 轴标尺与 `-60s/-30s/现在` X 轴；升级订阅套餐可视化通栏（无数据时零留白收起）与 `最常`/`最长` 节点使用；活动连接与诊断改为原位上弹毛玻璃覆盖层（零重排、支持点击外部与 `Esc` 收起），修复 `@media (max-width: 720px)` 在桌面缩放窗下的误触问题。
- **节点、连接、测试与设置精细对齐**：节点页移除策略组栏、搜索框左置、无框左置收藏星、悬浮轻提示 `.node-inline-toast` 与副栏 `自动选点`；连接页 4 项操作升级为统一 `16×16` 描边 SVG 图标按钮；测试页移除规则查询栏回归纯粹 15 站点单屏测试；`UpdateControl.tsx` 下载进度与速率内嵌左侧容器底槽（右侧按钮 `0.0px` 位移），4 个设置分页全量对齐零多余滚动。
- **本地全量验证**：`typecheck`、`lint`、`format:check`、`vet`、`npm test`（Vitest 41 文件 351 用例 + Go 全包）、`test:worker`（126/126）、Windows amd64 交叉编译/vet、`test:race`、`test:payload`、`YOUYU_VERIFY_APPEARANCE=1 test:window`（明暗 12 页实窗验收）、`test:hibernate`（10 轮平均 155ms）、`site:build`、`site:screenshots` 与 `validate:repo` 全部通过。
