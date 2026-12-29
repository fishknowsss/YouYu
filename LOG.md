# YouYu 开发与交接

当前公开版本为 [2.5.0](https://github.com/fishknowsss/YouYu/releases/tag/v2.5.0)。客户端改动尚未随新版本发布，开发工具已在主干生效。开发入口见 [README](README.md#日常迭代)，发布流程见[打包与发布](docs/release-packaging.md)。

## 未发布的客户端改动

- 刷新订阅不会启动已断开的代理。订阅内容和线路不变时保留测试结果，离线拿不到完整节点时，等内核加载后再比较增减。节点地址相同但 TLS 等实际配置变化时，清除旧出口和测量。
- 选点或应用设置失败时，按实际改动倒序恢复。快照等待切换或回滚完成，期间继续统计流量。旧请求晚到时不能覆盖新线路的出口和测速。批量断连只处理切换前已有的连接。
- 通过自动子组手选节点时，主窗和托盘均显示手动策略。TUN 启动期间换网后要复核实际出口网卡，并保留原端口和选点。规则测试只填进程名时不再按域名匹配。
- 同一地址的不同订阅共享套餐信息，独立保存节点数和刷新时间。重复导入备份时按编号与来源匹配，保留分项用量及回退点。
- 4096 个节点重连时，目录响应量从 210564 降至 105472 字节，内存分配减少约 31%。耗时区间重叠，尚不能确认重连更快。

## 开发与验证

- 新工作树运行 `npm run dev:setup`。日常用 `check:changed` 选择检查，提交前用 `check:fast`，提交后用 `check:merge` 核对可快进的候选。局部结果不能代替全量验证。
- 本机无打包内核的三轮热缓存对照中，完整检查中位数从 18.48 秒降至 11.11 秒。带内核的 Go 单次对照从 60.48 秒降至 40.93 秒。有内核时两种调度均通过 726 条、按条件跳过 12 条，逐名一致。
- 连接页测试曾跨过 1.2 秒轮询周期，把已经断开的模拟连接重新显示。现在分别核对即时移除和下一次无旧游标的完整刷新。Windows 线路恢复从第三次失败起计时，新请求和旧连接末段都须在 3 秒内完成。
- Mac 临时镜像挂载遇到[文件锁冲突](https://github.com/fishknowsss/YouYu/actions/runs/52577171622)时，仅对 `EAGAIN` 改挂逐字节核对的私有副本。原件损坏、副本不同或仍被锁均会失败。[双端全量验收](https://github.com/fishknowsss/YouYu/actions/runs/52582393100)首轮 12 项通过。
- Windows 三次超时按托管环境波动结案。规则重载时[等待主题写入](https://github.com/fishknowsss/YouYu/actions/runs/52380824252/job/162020811638)超过 1 秒，同提交复验通过，[两项并发测试](https://github.com/fishknowsss/YouYu/actions/runs/52382146321)各 40 轮均通过。[安装首启](https://github.com/fishknowsss/YouYu/actions/runs/52382897088)限时 25 秒，同标签重建用时 8.04 秒，[独立冷启](https://github.com/fishknowsss/YouYu/actions/runs/52387186778/job/162042300832)用时 6.72 秒。[唤醒超时](https://github.com/fishknowsss/YouYu/actions/runs/52580531765)时检出和构建也同步变慢，随后全量验收 10 次唤醒最慢 614 毫秒。

## 最近发布

- [2.5.0](docs/archive/LOG-2.5.0.md)（2026-12-29，`c54a6b9`）更新首页航线、节点与连接列表、设置和官网。[七项资产发布](https://github.com/fishknowsss/YouYu/actions/runs/52386723090)后，已核对[双端升级、回退、断点续传和 Windows 卸载](https://github.com/fishknowsss/YouYu/actions/runs/52387186778)。保留 2.4.13 补丁。
- [2.4.13](docs/archive/LOG-2.4.13.md)（2026-12-28，`491b710`）为检查更新和安装前复核增加错峰备用请求，仅代理模式保持原限制。这次发布后，补丁改为先预部署，三源连续两轮验收后再公开。[公开包回验](https://github.com/fishknowsss/YouYu/actions/runs/52216634982)通过。
- [2.4.12](docs/archive/LOG-2.4.12.md)（2026-12-28，`a6cc27b`）Windows 卸载只清理已确认归属的文件。更早版本升级须使用完整安装包，避免旧助手误删同目录文件。[卸载与回退验收](https://github.com/fishknowsss/YouYu/actions/runs/52208007303)通过。

## 历史入口

- [逐版更新记录](CHANGELOG.md)覆盖 2.0.0 以来所有已发布版本。[工程归档](docs/archive/)保留各版决策和验收细节。
- [本机提速清单与对照数据](docs/archive/LOG-2.5.0.md#未发布本机开发与验证提速)保留 30 项改动的明细。[历史回归检查](tests/REGRESSIONS.md)可按故障类型查找用例。
