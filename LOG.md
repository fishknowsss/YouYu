# YouYu 开发与交接

当前公开版本为 [2.5.3](https://github.com/fishknowsss/YouYu/releases/tag/v2.5.3)。开发入口见 [README](README.md#日常迭代)，发布流程见[打包与发布](docs/release-packaging.md)。

## 未发布

- [发布流程](docs/release-packaging.md#从客户端提交连续执行)支持从精确客户端提交自动衔接和按回执恢复。并行取回封存文件和托管重建补丁，正式归档再独立重建。托管双端保留连续两轮三源验收，公开后补验安装与回退，官网就绪后核对真实 Chrome 下载。仅改工程流程，不发客户端。
- [2.5.3 只读演练](https://github.com/fishknowsss/YouYu/actions/runs/52754099208)全部 12 项通过。对照包含两端无缓存构建、历史七个补丁、公开包升级、1 MiB 续传、Windows 卸载和官网四个入口。并行实现首版在 Windows 误用 MSYS tar，调整 PATH 又影响 shell，最终由 Node 使用原生工具启动。没有重签、写生产或重新发布。
- [同场构建对照](https://github.com/fishknowsss/YouYu/actions/runs/52754840024)使用相同客户端和三基底。带内核本机全检关闭工具缓存从 56.61 秒到 46.40 秒。755 条 Go 通过与 12 条条件跳过逐名相同，原 485 条 Vitest 全保留，另增 4 条。原主干一次热测重绑端口提示占用，单项 15 轮和原全量两轮复测通过，未确认占用来源。

- 订阅和备份保存失败只回收本次新增且无引用的原文。手动修复先复核内核，单次 DNS 刷新失败不再中断正常连接。线路质量定时写盘移出流量结算锁，换订阅前保存旧线路记录。
- 只对两端明确的中转名称推断落地地区，实测出口优先。保留混合订阅的保守过滤和手选策略。规则在导入时规范化，改普通偏好不再重复处理整张规则表。
- Windows 启动保留无关的普通文件，更新和卸载仍要求明确归属。Mac 重开验收收到窗口恢复不透明的通知后再检查窗口和页面，保留原时限。
- 预部署前复查依赖。公开后的七项资产和加速源核验拆为可独立重跑的只读任务。

## 2.5.3 客户端改动

- 简洁视图沿用 380×420。右下设置在窗内完成，鱿鱼收至标题栏后只作标识。节点胶囊原位展开七行，保留上方启停入口。断开预选、搜索、批量与单点延迟复用已有业务接口，带宽和高级管理留在专业视图。恢复系统网络优先。
- 两端共用专业视图的开关、分段、主次按钮和搜索样式。本机核对明暗主题、快速反向、键盘焦点、减少动态效果、4096 节点、竞态、载荷及休眠。实窗验证预选后重连和在线换回原线路。候选[双端检查](https://github.com/fishknowsss/YouYu/actions/runs/52737327391)通过。Windows 竞态首轮在 1 秒内未收到偏好写入通知，同次备份和桌宠布局也变慢。原检查重跑通过，两项并发测试在[独立 Windows](https://github.com/fishknowsss/YouYu/actions/runs/52738562639) 和本机各 40 轮均通过。
- 主干 Mac 首轮在批量测试休眠重开时等待首帧超过 3 秒，文档开始加载前已用 1.34 秒。同一源码的候选耗时 1.10 秒，[主干原检查](https://github.com/fishknowsss/YouYu/actions/runs/52741822402)复测耗时 1.32 秒，后续 10 次唤醒均通过。WebKit 启动前等待在 0.10–1.50 秒之间波动，保留原时限与断言。

## 下一轮产品设计

- 保留「复制终端命令」，支持仅本地端口用户。终端兼容性按实际客户端验证，不能从没有遥测推断无人使用。
- 保留多源下载、增量与整包回退。旧补丁格式退场前先核对仍在使用的基底和历史升级，商业签名与补丁存储迁移另行决策。

## 2.5.2 客户端改动

- 冷启动接管失败时保留上次可用的订阅和端口。关闭 TUN 后重载失败，仅在旧配置、网卡和系统代理归属仍可信时无交互恢复，否则停机。慢采样不能拖住切线或倒写流量。
- 节点改名时同步维护内联节点与外部提供方的中转引用。公告节点仅在仍被引用时作为隐藏依赖保留。保留自托管订阅与外部提供方各自的访问限制。
- Mac TUN 支持从已识别的中断安装恢复，连续回退时保留实际运行版本。新版助手身份有变化，首次手动启用可能需要重新授权。实际系统隧道已在一次性托管 Mac 上验证。
- 更新下载处理临时目录别名和空读。Windows 保留未知文件，构建时用实际安装树核对卸载范围。支持名称中带 &、方括号或加号的 Windows 网卡。
- 设置提前说明恢复条件，Mac 终端命令同时提供大小写变量。官网演示与桌面共用订阅地址和自定义规则校验，网段按网络地址去重。
- 刷新订阅不会启动已断开的代理。订阅内容和线路不变时保留测试结果，离线拿不到完整节点时，等内核加载后再比较增减。节点地址相同但 TLS 等实际配置变化时，清除旧出口和测量。
- 选点或应用设置失败时，按实际改动倒序恢复。快照等待切换或回滚完成，期间继续统计流量。旧请求晚到时不能覆盖新线路的出口和测速。批量断连只处理切换前已有的连接。
- 通过自动子组手选节点时，主窗和托盘均显示手动策略。TUN 启动期间换网后要复核实际出口网卡，并保留原端口和选点。规则测试只填进程名时不再按域名匹配。
- 同一地址的不同订阅共享套餐信息，独立保存节点数和刷新时间。重复导入备份时按编号与来源匹配，保留分项用量及回退点。
- 4096 个节点重连时，目录响应量从 210564 降至 105472 字节，内存分配减少约 31%。耗时区间重叠，尚不能确认重连更快。

## 开发与验证

- 2.5.1 未公开。预部署时 [开发依赖检查](https://github.com/fishknowsss/YouYu/actions/runs/52734015360) 两次拦下 minimatch 11.0.13。保留原标签，撤回预部署补丁，更新 ESLint 依赖链后以 2.5.2 重新构建和签名。

- 按场景整理旧版回归，保留测试名称与索引。窗口接口按 Go 语法树和 TS 类型核对，规则直接比对客户端生成结果与下载服务。Windows 本地交叉检查另编译并检查注入浏览器事件的正式变体。

- 新工作树运行 `npm run dev:setup`。日常用 `check:changed` 选择检查，提交前用 `check:fast`，提交后用 `check:merge` 核对可快进的候选。局部结果不能代替全量验证。
- 本机无打包内核的三轮热缓存对照中，完整检查中位数从 18.48 秒降至 11.11 秒。带内核的 Go 单次对照从 60.48 秒降至 40.93 秒。有内核时两种调度均通过 726 条、按条件跳过 12 条，逐名一致。
- 连接页测试曾跨过 1.2 秒轮询周期，把已经断开的模拟连接重新显示。现在分别核对即时移除和下一次无旧游标的完整刷新。Windows 线路恢复从第三次失败起计时，新请求和旧连接末段都须在 3 秒内完成。
- Mac 临时镜像挂载遇到[文件锁冲突](https://github.com/fishknowsss/YouYu/actions/runs/52577171622)时，仅对 `EAGAIN` 改挂逐字节核对的私有副本。原件损坏、副本不同或仍被锁均会失败。[双端全量验收](https://github.com/fishknowsss/YouYu/actions/runs/52582393100)首轮 12 项通过。
- Windows 三次超时按托管环境波动结案。规则重载时[等待主题写入](https://github.com/fishknowsss/YouYu/actions/runs/52380824252/job/162020811638)超过 1 秒，同提交复验通过，[两项并发测试](https://github.com/fishknowsss/YouYu/actions/runs/52382146321)各 40 轮均通过。[安装首启](https://github.com/fishknowsss/YouYu/actions/runs/52382897088)限时 25 秒，同标签重建用时 8.04 秒，[独立冷启](https://github.com/fishknowsss/YouYu/actions/runs/52387186778/job/162042300832)用时 6.72 秒。[唤醒超时](https://github.com/fishknowsss/YouYu/actions/runs/52580531765)时检出和构建也同步变慢，随后全量验收 10 次唤醒最慢 614 毫秒。

## 最近发布

- [2.5.3](https://github.com/fishknowsss/YouYu/releases/tag/v2.5.3)（2026-12-30，`55ccf1b`）通过双端 12 项检查和[托管 Mac TUN](https://github.com/fishknowsss/YouYu/actions/runs/52743477843)。[构建与签名](https://github.com/fishknowsss/YouYu/actions/runs/52743805119)后按 37 段取回封存包，整体摘要匹配。预部署新增七个补丁。本机两次探测因连接及传输超时未连续通过，未放宽检查。[托管双端](https://github.com/fishknowsss/YouYu/actions/runs/52747132259)和[发布工作流](https://github.com/fishknowsss/YouYu/actions/runs/52747884360)在相同部署上各自完成 20 个补丁的三源完整与续传连续两轮检查。
- 公开七项文件与封存原件逐字节一致。[双端公开安装、跨版升级、回退、续传和 Windows 卸载](https://github.com/fishknowsss/YouYu/actions/runs/52748307248)通过。保留 2.5.2 补丁。[官方渠道与 Chrome 下载验收](https://github.com/fishknowsss/YouYu/actions/runs/52748366333)覆盖两端的首屏和下载区。
- [2.5.2](https://github.com/fishknowsss/YouYu/releases/tag/v2.5.2)（2026-12-30，`85a0330`）通过[双端 12 项检查](https://github.com/fishknowsss/YouYu/actions/runs/52734654295)和[真实 Mac TUN](https://github.com/fishknowsss/YouYu/actions/runs/52735194645)。[构建与签名](https://github.com/fishknowsss/YouYu/actions/runs/52735575093)后预部署七个补丁，18 个新旧补丁在三源连续两轮完整与续传验收通过后公开。
- [发布工作流](https://github.com/fishknowsss/YouYu/actions/runs/52739235971)公开后，加速源的 Windows 更新描述在 75 秒内仍指向 2.5.0。七项公开文件与封存原件逐字节相同。待两端描述与签名原件相同后，在本机和[独立托管任务](https://github.com/fishknowsss/YouYu/actions/runs/52740098748/job/163230864815)用原门禁复验通过，未重发。[双端安装、跨版更新、回退、续传和 Windows 卸载](https://github.com/fishknowsss/YouYu/actions/runs/52739638375)通过。保留 2.5.0 补丁。
- [2.5.0](docs/archive/LOG-2.5.0.md)（2026-12-29，`c54a6b9`）更新首页航线、节点与连接列表、设置和官网。[七项资产发布](https://github.com/fishknowsss/YouYu/actions/runs/52386723090)后，已核对[双端升级、回退、断点续传和 Windows 卸载](https://github.com/fishknowsss/YouYu/actions/runs/52387186778)。保留 2.4.13 补丁。

## 历史入口

- [逐版更新记录](CHANGELOG.md)覆盖 2.0.0 以来所有已发布版本。[工程归档](docs/archive/)保留各版决策和验收细节。
- [本机提速清单与对照数据](docs/archive/LOG-2.5.0.md#未发布本机开发与验证提速)保留 30 项改动的明细。[历史回归检查](tests/REGRESSIONS.md)可按故障类型查找用例。
