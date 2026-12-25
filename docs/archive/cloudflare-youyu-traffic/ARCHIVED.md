# youyu-traffic（已停服归档冻结）

- **停服日期**：2026-12-26
- **状态**：已下线并冻结，仅供历史架构与协议参考，**严禁重新部署**。
- **线上处置**：
  - 已通过 `wrangler delete youyu-traffic` 删除线上 Worker，同步停用 `17 */6 * * *` 清理 Cron 触发器并解绑 `youyu-api.fishknowsss.com` 自定义域名；
  - 线上 D1（`youyu_traffic`）全部 21 张表已完整离线归档至仓库外私密目录；
  - 本目录内原 `wrangler.toml` 已重命名为 `wrangler.toml.archived` 并注销生产路由与定时触发器，GitHub Actions 部署工作流已移除。
- **客户端状态**：YouYu 客户端已切换为纯本机运行、零云端请求；升级时对旧云端下发订阅自动复制保存为普通本机订阅（策略 B）。
