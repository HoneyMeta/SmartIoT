<div align="center">

<img src="docs/images/banner-zh.webp" alt="蜂元智能 IoT（SmartIoT）：一个程序就能跑起来的开源物联网平台" width="100%" />

<h3>一个程序就能跑起来的开源物联网平台</h3>

<p>
  <a href="#快速开始">快速开始</a> ·
  <a href="#接入第一台设备">接入第一台设备</a> ·
  <a href="#能做什么">能做什么</a> ·
  <a href="#开源版和商业版">开源版和商业版</a> ·
  <a href="#文档">文档</a> ·
  <a href="CHANGELOG.md">更新记录</a>
</p>

<p>
  <a href="https://github.com/HoneyMeta/SmartIoT/releases"><img src="https://img.shields.io/github/v/release/HoneyMeta/SmartIoT?style=flat-square&color=blue" alt="Release" /></a>
  <a href="https://github.com/HoneyMeta/SmartIoT/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/HoneyMeta/SmartIoT/ci.yml?branch=main&style=flat-square&label=CI" alt="CI" /></a>
  <img src="https://img.shields.io/badge/Go-1.27-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.27" />
  <img src="https://img.shields.io/badge/Vue-3-42b883?style=flat-square&logo=vuedotjs&logoColor=white" alt="Vue 3" />
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-green?style=flat-square" alt="License" /></a>
</p>

<p>
  <a href="README.md"><img src="https://img.shields.io/badge/简体中文-155EEF?style=flat-square" alt="简体中文" /></a>
  <a href="README.en.md"><img src="https://img.shields.io/badge/English-d9d9d9?style=flat-square" alt="English" /></a>
</p>

<a href="https://www.honeymeta.com/"><img src="https://img.shields.io/badge/%E8%8E%B7%E5%8F%96%E5%95%86%E4%B8%9A%E7%89%88-%E8%81%94%E7%B3%BB%E6%88%91%E4%BB%AC-D9822B?style=for-the-badge" alt="获取商业版：联系我们" /></a>

</div>

**蜂元智能 IoT（SmartIoT）** 把传感器、电表、水泵、开发板接到一个网页上：看实时数据和历史曲线，远程控制，出问题时发到钉钉、企业微信或飞书群，还能设好条件让设备自动联动。

它是一个 Go 写的单文件程序，网页、MQTT 服务和 SQLite 数据库都在里面。下载、解压、运行，就能用。数据留在您自己的机器上，**设备数量不限**。

> **0.1 是第一个公开版本。** 目前只用模拟器和自动化测试验证过，**还没有接过真实设备**。请先在测试环境里用，接了真实设备后无论成不成功，都欢迎到 [Issues](https://github.com/HoneyMeta/SmartIoT/issues) 告诉我们型号和结果。

<p align="center"><img src="docs/images/home-zh.webp" alt="总览页" width="92%" /></p>

## 快速开始

### 直接运行

1. 在 [Releases](https://github.com/HoneyMeta/SmartIoT/releases) 下载对应系统的压缩包并解压。
2. 运行程序。Windows 双击 `smartiot.exe`；Linux 和 macOS 在终端里执行 `./smartiot`。
3. 第一次启动时，窗口里会显示管理员 `admin` 的密码（也写在 `data/admin-password.txt`）。
4. 浏览器打开 <http://localhost:8080> 登录，然后修改密码。

想让它开机自动运行：用管理员身份执行 `smartiot install`，再执行 `smartiot start`。

### 用 Docker（带 PostgreSQL）

```bash
git clone https://github.com/HoneyMeta/SmartIoT.git
cd SmartIoT
cp .env.example .env          # 填好数据库密码和密钥
docker compose up -d --build
docker compose logs smartiot  # 里面有管理员密码
```

### 从源码编译

需要 Go 1.27 和 Node.js 22.12 以上。

```bash
cd web && npm ci && npm run build && cd ..
go build -o smartiot ./cmd/smartiot
./smartiot
```

端口、数据库、HTTPS、备份和升级见 [部署说明](docs/zh/deploy.md)。

国内访问 GitHub 慢时，可以从 [Gitee 镜像](https://gitee.com/honeymeta/SmartIoT) 拉源码。安装包只在 GitHub 的 Releases 里。

## 接入第一台设备

手边没有硬件也能试，用电脑冒充一台温湿度传感器：

1. 登录后打开“产品与接入 → 产品”，点“从模板新建”，选“温湿度传感器”，产品标识填 `th`，建好后点“发布”。
2. 打开“设备 → 设备”，新建一台设备，设备编号填 `TH-001`，产品选刚才那个。
3. 在设备详情页的“更多 → 连接信息和密钥”里复制设备密钥，替换下面命令里的 `设备密钥`。

用 HTTP 上报：

```bash
curl -X POST http://localhost:8080/d/th/TH-001/property \
  -H "X-Device-Secret: 设备密钥" -d '{"temp": 21.5, "hum": 40}'
```

或者用 MQTT 上报：

```bash
mosquitto_pub -h localhost -u TH-001 -P 设备密钥 \
  -t iot/th/TH-001/up/property -m '{"temp": 21.5, "hum": 40}'
```

回到设备详情页，数据已经在上面了。真实的开发板可以从 [examples](examples/README.md) 开始，里面有 Arduino（UNO R4、ESP8266、ESP32）、树莓派和合宙 Air780E 的示例程序。

**接 Modbus 设备**：在“接入通道”里新建一个 Modbus TCP 或 Modbus RTU（串口）通道，用“变频水泵”“三相电表”这类模板建产品，在采集点表里填寄存器地址，点“试读”就能看到读回来的值。

<p align="center"><img src="docs/images/points-zh.webp" alt="Modbus 采集点表" width="92%" /></p>

## 能做什么

| | |
|---|---|
| **设备接入** | 内置 MQTT 服务（3.1、3.1.1、5.0，支持 TLS 和 WebSocket），HTTP，TCP、UDP（自定义分包、注册包、心跳包） |
| **工业采集** | Modbus TCP、Modbus RTU，读写寄存器，支持缩放、字节序和试读 |
| **私有协议** | 在网页里写一段 JavaScript 解析报文，贴一包真实报文就能试运行，保存后马上生效 |
| **设备管理** | 14 个产品模板，物模型，网关和子设备，分组，批量建档，设备影子，指令记录，原始报文查看，回收站 |
| **数据** | 实时值、历史曲线、按时间段统计，导出 Excel |
| **告警** | 数值越限、收到事件、离线、长时间没数据；支持持续时间、恢复条件、重复提醒、没人处理就通知上级 |
| **场景联动** | 拖拽式流程：条件判断、分支、延时、控制设备、发通知、调用接口、运行脚本 |
| **通知** | 站内消息、邮件、HTTP 推送、MQTT，钉钉、企业微信、飞书群机器人 |
| **账号和权限** | 用户、角色、部门、数据范围、操作日志、登录设备管理 |
| **开放接口** | HTTP 接口、WebSocket 实时推送、MQTT 订阅，用接口密钥控制权限、来源地址和调用频率 |
| **界面** | 中文和英文，深色模式 |

<table>
  <tr>
    <td width="50%"><img src="docs/images/device-zh.webp" alt="设备实时数据和曲线" /><br /><sub>设备的实时数据和曲线，能设置的量可以直接在这里改</sub></td>
    <td width="50%"><img src="docs/images/scene-zh.webp" alt="场景联动" /><br /><sub>场景联动：装配区温度过高时打开风机，并通知值班的人</sub></td>
  </tr>
  <tr>
    <td><img src="docs/images/alert-rule-zh.webp" alt="告警规则" /><br /><sub>告警规则</sub></td>
    <td><img src="docs/images/access-zh.webp" alt="接入说明" /><br /><sub>每个产品都有自己的接入说明，连不上的设备会写明原因</sub></td>
  </tr>
</table>

## 结构

```mermaid
flowchart LR
  A["开发板、传感器、网关"] -- "MQTT / HTTP" --> G
  B["DTU、私有协议设备"] -- "TCP / UDP" --> G
  C["PLC、电表、变频器"] -- "Modbus TCP / RTU" --> G
  subgraph S["smartiot（一个程序）"]
    G["接入和解析脚本"] --> M["物模型、设备影子"]
    M --> H[("SQLite 或 PostgreSQL")]
    M --> R["告警规则、场景联动"]
    M --> W["网页、HTTP 接口、WebSocket"]
    R -- "控制指令" --> G
  end
  R --> N["钉钉、企业微信、飞书、邮件、HTTP 推送"]
  W --> U["浏览器、您的系统"]
```

后端是 Go 和 GORM，前端是 Vue 3、TypeScript 和 Element Plus。

## 开源版和商业版

开源版可以免费用在正式环境里，不限设备数量。两个版本的数据库结构相同，以后换到商业版，已有的设备和数据可以继续用。

| | 开源版 | 商业版另外还有 |
|---|---|---|
| 设备接入 | MQTT、HTTP、TCP、UDP、自定义解析脚本 | CoAP、车载终端 JT/T 808、外接 EMQX、逐台设备授权码 |
| 工业采集 | Modbus TCP、Modbus RTU | 西门子 S7、OPC UA、BACnet、IEC 104、DL/T 645，边缘网关 |
| 设备管理 | 产品、物模型、分组、指令、历史曲线、回收站 | 设备分享和分配、地图和轨迹、远程升级 |
| 规则和告警 | 告警规则、场景联动 | 工单、维保、数据桥接 |
| 通知 | 站内、邮件、HTTP 推送、群机器人 | 短信、语音电话、公众号、小程序 |
| 可视化 | 总览、设备曲线 | 组态、大屏、3D、报表 |
| 视频和 AI | 无 | 国标 GB28181、ONVIF、车载视频，AI 助手，AI 协议适配 |
| 账号 | 一个组织，用户、角色、部门、接口密钥 | 多租户、第三方登录 |
| 数据库 | SQLite、PostgreSQL | MySQL、SQL Server、Oracle、达梦、人大金仓，时序数据库，多台部署 |
| 手机和板卡 | 板卡接入示例 | 手机 App、小程序、完整的 ESP32 固件 |
| 其他 | 开放接口 | 自动备份、对象存储、对接蜂元智能 MOM、物联网卡、智能音箱、技术支持 |

需要商业版，或者要把 SmartIoT 用进闭源产品，请到 [www.honeymeta.com](https://www.honeymeta.com/) 联系我们，或发邮件到 dev@honeymeta.com。

## 文档

| 文档 | 内容 |
|---|---|
| [部署说明](docs/zh/deploy.md) | 安装、配置、数据库、HTTPS、备份、升级、忘记密码 |
| [设备接入协议](docs/zh/device-protocol.md) | MQTT 主题、HTTP 路径、报文格式、网关和子设备 |
| [解析脚本](docs/zh/scripts.md) | 用 JavaScript 解析私有协议，可以用的函数 |
| [开发接口](docs/zh/api.md) | 让别的系统读数据、下发指令、接收告警 |
| [开发板示例](examples/README.md) | Arduino、树莓派、Air780E |

## 测试情况

| 项目 | 情况 |
|---|---|
| 自动化测试 | 在 SQLite 和 PostgreSQL 上都通过，每次提交由 CI 再跑一遍 |
| 功能走查 | 用模拟设备走通：HTTP 和 MQTT 上报、Modbus 读写、告警到群机器人、场景联动，并打开过所有页面（中文和英文） |
| 真实设备 | **还没有**。接了以后会把型号写在这里 |

## 参与

发现问题或想要某个功能，请提 [Issue](https://github.com/HoneyMeta/SmartIoT/issues)。提交代码前请看 [CONTRIBUTING.md](CONTRIBUTING.md)。安全问题请不要公开提交，按 [SECURITY.md](SECURITY.md) 里的方式告诉我们。

我们的其他开源项目：[蜂元智能 MOM（SmartMOM）](https://github.com/HoneyMeta/SmartMOM)，面向离散制造的 MOM / MES；[SimFactory](https://github.com/HoneyMeta/SimFactory)，智能仿真工厂。

## 许可

本项目用 [AGPL-3.0](LICENSE) 许可发布。您可以免费使用、修改和分发。把改过的版本分发给别人，或者通过网络提供给别人使用时，要按同样的许可公开您的修改。用到的第三方组件见 [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md)。

Copyright © 2026 蜂元科技（郑州）有限责任公司
