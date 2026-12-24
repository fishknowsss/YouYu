# 2026-12-24，2.3.5 正式发布完成

`v2.3.5` 指向 `54fb192e6be90af22be9a7c095a64aed29e1f385`，主干 Validate `51533174065`（`checks` 42s、`windows-cleanup` 1m23s、`desktop (macos-15)` 7m24s、`desktop (windows-latest)` 8m37s）、Build Desktop `51534645065`（macOS 3m7s、Windows 4m20s、Ed25519 签名封存 10s）与 Publish GitHub Release `51535460933`（39s）均一次通过。

线上 `v2.3.5` 固定 7 项公开资产（Windows EXE `32,923,136` 字节、Mac DMG `19,598,499` 字节、Mac 更新归档 `24,362,377` 字节、两份 Ed25519 更新描述、Mihomo `v1.19.28` 对应源码 `1,064,993` 字节与 `SHA256SUMS.txt`）已通过云端与本机 `release:verify`、`release:archive`（保留 2.2.3、2.3.0、2.3.5 与 1.x 回退档，同步 `docs/mac/latest-mac-arm64.json`）及 `release:verify:remote` 核验，`https://youyu.fishknowsss.com/`（含 14 张 `v2.3.5` 双主题截图与演示页）与 `https://dl.fishknowsss.com/` 边缘缓存已同步就绪。

# 2026-12-24，2.3.5 macOS 免弹窗代理、节点记忆、套餐持久化、界面精调与托盘重构

基于 `main`（`b8865ee`）经 `feature/v2.3.5-overhaul`（含 `f308a34` 900×600 1:1 原生清晰窗修复）并行完成 4 大模块合入与实机验收：

- **macOS 零弹窗系统代理与双端托盘**：`product/platform.swift` 默认改走硬编码 `/usr/sbin/networksetup`（覆盖 HTTP/HTTPS/SOCKS/PAC/自动发现）+ 只读 `SCPreferences` 服务名解析与回读核验，完整保留 `ownership.plist` 与 `restoreFields`；权限不足时优雅降级 `SCPreferences`，且 `restore`/`rebind`/`resume` 严格禁止交互弹窗；新增 `verify-networksetup` 与 `platform_darwin_test.go` 隔离单测。`tray_menu.go` 同步精简双端托盘（移除「复制终端代理命令」「移到右下角」、「切换节点」首项改「自动节点」、「设置…」移至「检查更新…」下方、「打开界面」移至「退出 YouYu」上方）。
- **节点记忆、套餐持久化与设置契约**：修复 `service_dispatch.go` 未连接/异常分支硬编码回退自动策略的 bug，启动与重启忠实恢复 `SelectedNode`；全端文案统一「自动节点」并经 `legacyAutoTarget = "自动选择"` 兼容旧订阅；新增 `subscription-userinfo.json`（按订阅源 SHA-256 摘要索引）持久化云端与本地单/多订阅套餐配额；跨层契约新增 `desktopPetEnabled`（默认开启，与桌面进程双向防回环同步）、`delayTestTarget`（`auto`/`gstatic`/`cloudflare`）、`delayTestTimeoutMs`（`1500`/`2000`/`3000`/`5000`）与 `resetSettings`（仅重置常规/外观/网络/桌宠偏好，绝不清空订阅/收藏/规则/节点/流量/云绑定）。
- **首页、节点、连接、测试与设置重构**：`ProHome` 放大顶栏模式分段控件、压低地图与吞吐占比并重做定宽 Y/X 坐标轴、升级今日/累计双维上下行可视化，订阅区锁定 `74px` 固定高度、进度条反转实心表示剩余流量并按到期周期日均预算柔和三档着色；`NavIcon` 节点图标换为地球经纬线、`NodeSelect` 去套餐显示并将延迟/带宽统一为等尺寸线性双图标按钮、`TestPage` 未测改 `-` 且单行重测改无外框旋转刷新图标；`Connections` 顶部合并「活动连接 | 自定义规则」双子标签并移除 `NetworkTab` 重复规则区；`GeneralTab` 新增桌面宠物开关与原生 `<dialog>` 二次确认「恢复推荐默认」。
- **规范同步与全量验证**：同步更新 `AGENTS.md` 固化 v2.3.5 架构红线与本地 Agent 交接清单；本地全量通过 `typecheck`、`lint`、`format:check`、`vet`、`npm test`（Vitest 41 文件 359 用例 + Go 全包）、`test:worker`（126/126）、Windows amd64 交叉编译/vet、`test:race`、`test:payload`、`YOUYU_VERIFY_APPEARANCE=1 test:window`（900×600 明暗全页实窗验收）、`test:hibernate`（10 轮平均 173ms）、`site:build`、`site:screenshots` 与 `validate:repo`。
