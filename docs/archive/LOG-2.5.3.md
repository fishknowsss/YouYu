# YouYu 2.5.3 开发与发布记录

## 2.5.3 客户端改动

- 简洁视图沿用 380×420。右下设置在窗内完成，鱿鱼收至标题栏后只作标识。节点胶囊原位展开七行，保留上方启停入口。断开预选、搜索、批量与单点延迟复用已有业务接口，带宽和高级管理留在专业视图。恢复系统网络优先。
- 两端共用专业视图的开关、分段、主次按钮和搜索样式。本机核对明暗主题、快速反向、键盘焦点、减少动态效果、4096 节点、竞态、载荷及休眠。实窗验证预选后重连和在线换回原线路。候选[双端检查](https://github.com/fishknowsss/YouYu/actions/runs/52737327391)通过。Windows 竞态首轮在 1 秒内未收到偏好写入通知，同次备份和桌宠布局也变慢。原检查重跑通过，两项并发测试在[独立 Windows](https://github.com/fishknowsss/YouYu/actions/runs/52738562639) 和本机各 40 轮均通过。
- 主干 Mac 首轮在批量测试休眠重开时等待首帧超过 3 秒，文档开始加载前已用 1.34 秒。同一源码的候选耗时 1.10 秒，[主干原检查](https://github.com/fishknowsss/YouYu/actions/runs/52741822402)复测耗时 1.32 秒，后续 10 次唤醒均通过。WebKit 启动前等待在 0.10–1.50 秒之间波动，保留原时限与断言。

## 发布

- [2.5.3](https://github.com/fishknowsss/YouYu/releases/tag/v2.5.3)（2026-12-30，`55ccf1b`）通过双端 12 项检查和[托管 Mac TUN](https://github.com/fishknowsss/YouYu/actions/runs/52743477843)。[构建与签名](https://github.com/fishknowsss/YouYu/actions/runs/52743805119)后按 37 段取回封存包，整体摘要匹配。预部署新增七个补丁。本机两次探测因连接及传输超时未连续通过，未放宽检查。[托管双端](https://github.com/fishknowsss/YouYu/actions/runs/52747132259)和[发布工作流](https://github.com/fishknowsss/YouYu/actions/runs/52747884360)在相同部署上各自完成 20 个补丁的三源完整与续传连续两轮检查。
- 公开七项文件与封存原件逐字节一致。[双端公开安装、跨版升级、回退、续传和 Windows 卸载](https://github.com/fishknowsss/YouYu/actions/runs/52748307248)通过。保留 2.5.2 补丁。[官方渠道与 Chrome 下载验收](https://github.com/fishknowsss/YouYu/actions/runs/52748366333)覆盖两端的首屏和下载区。
