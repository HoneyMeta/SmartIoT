# 更新记录

## 0.1.1（2026-12-30）

- 修正：新安装的平台还没有设备时，首页空白并弹出“Cannot read properties of null”。

Fixed: on a new installation without any device, the start page stayed empty and showed "Cannot read properties of null".

## 0.1.0（2026-12-28）

第一个公开版本。

- 设备接入：MQTT、HTTP、TCP、UDP，JavaScript 解析脚本，网关和子设备。
- 工业采集：Modbus TCP、Modbus RTU。
- 设备管理：14 个产品模板、物模型、分组、批量建档、设备影子、指令记录、历史曲线、回收站。
- 告警规则、场景联动，站内、邮件、HTTP 推送、MQTT 和群机器人通知。
- 用户、角色、部门、接口密钥、操作日志。
- 数据库：SQLite、PostgreSQL。
- 中文和英文界面，深色模式。

**已知的限制**：只用模拟器和自动化测试验证过，还没有接过真实设备；解析脚本和场景脚本限制了运行时间，没有限制内存，所以只把编写权限给信得过的人；场景记录里自动生成的说明只有中文。

First public release. Tested with simulators only, not with real devices. See [README.en.md](README.en.md) for the features.
