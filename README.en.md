<div align="center">

<img src="docs/images/banner-en.webp" alt="SmartIoT: an open-source IoT platform in a single program" width="100%" />

<h3>An open-source IoT platform in a single program</h3>

<p>
  <a href="#quick-start">Quick start</a> ·
  <a href="#connect-your-first-device">First device</a> ·
  <a href="#features">Features</a> ·
  <a href="#open-source-and-commercial-edition">Editions</a> ·
  <a href="#documentation">Documentation</a> ·
  <a href="CHANGELOG.md">Changelog</a>
</p>

<p>
  <a href="https://github.com/HoneyMeta/SmartIoT/releases"><img src="https://img.shields.io/github/v/release/HoneyMeta/SmartIoT?style=flat-square&color=blue" alt="Release" /></a>
  <a href="https://github.com/HoneyMeta/SmartIoT/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/HoneyMeta/SmartIoT/ci.yml?branch=main&style=flat-square&label=CI" alt="CI" /></a>
  <img src="https://img.shields.io/badge/Go-1.27-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.27" />
  <img src="https://img.shields.io/badge/Vue-3-42b883?style=flat-square&logo=vuedotjs&logoColor=white" alt="Vue 3" />
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-green?style=flat-square" alt="License" /></a>
</p>

<p>
  <a href="README.md"><img src="https://img.shields.io/badge/简体中文-d9d9d9?style=flat-square" alt="简体中文" /></a>
  <a href="README.en.md"><img src="https://img.shields.io/badge/English-155EEF?style=flat-square" alt="English" /></a>
</p>

<a href="https://www.honeymeta.com/"><img src="https://img.shields.io/badge/Commercial%20edition-Contact%20us-D9822B?style=for-the-badge" alt="Commercial edition: contact us" /></a>

</div>

**SmartIoT** puts sensors, meters, pumps and development boards on one web page: live values and history charts, remote control, alerts to a chat group or by e-mail, and scenes that let devices react to each other.

It is a single program written in Go. The web pages, an MQTT broker and an SQLite database are built in. Download it, unpack it, run it. The data stays on your own machine, and there is **no limit on the number of devices**.

> **0.1 is the first public release.** So far it has only been tested with simulators and automated tests, **not with real devices**. Please try it in a test environment first. If you connect a real device, tell us the model and the result in the [issues](https://github.com/HoneyMeta/SmartIoT/issues), whether it worked or not.

<p align="center"><img src="docs/images/home-en.webp" alt="Overview page" width="92%" /></p>

## Quick start

### Run the program

1. Download the package for your system from [Releases](https://github.com/HoneyMeta/SmartIoT/releases) and unpack it.
2. Start the program: double-click `smartiot.exe` on Windows, or run `./smartiot` in a terminal on Linux and macOS.
3. On the first start, the window shows the password of the administrator `admin`. It is also in `data/admin-password.txt`.
4. Open <http://localhost:8080>, sign in and change the password. The button at the top right switches the language.

To start it with the system, run `smartiot install` and then `smartiot start` as administrator.

### Docker, with PostgreSQL

```bash
git clone https://github.com/HoneyMeta/SmartIoT.git
cd SmartIoT
cp .env.example .env          # set the database password and the secret
docker compose up -d --build
docker compose logs smartiot  # shows the administrator password
```

### Build from source

You need Go 1.27 and Node.js 22.12 or later.

```bash
cd web && npm ci && npm run build && cd ..
go build -o smartiot ./cmd/smartiot
./smartiot
```

[smartiot.example.yaml](smartiot.example.yaml) lists the settings. Every setting can also be an environment variable, for example `SMARTIOT_DB_DSN`.

## Connect your first device

You don't need hardware to try it. Let your computer act as a temperature sensor:

1. Open “Products & access → Product”, choose “New from template”, pick the temperature and humidity sensor, enter `th` as the identifier, and release the product.
2. Open “Device → Device” and create a device with the code `TH-001` for this product.
3. On the page of the device, copy its secret from the “More” menu and put it into the command below.

Report over HTTP:

```bash
curl -X POST http://localhost:8080/d/th/TH-001/property \
  -H "X-Device-Secret: DEVICE_SECRET" -d '{"temp": 21.5, "hum": 40}'
```

Or over MQTT:

```bash
mosquitto_pub -h localhost -u TH-001 -P DEVICE_SECRET \
  -t iot/th/TH-001/up/property -m '{"temp": 21.5, "hum": 40}'
```

The values are now on the page of the device. For real boards, start with [examples](examples/README.md): Arduino (UNO R4, ESP8266, ESP32), Raspberry Pi and Air780E.

**Modbus devices**: create a Modbus TCP or Modbus RTU (serial) channel, create a product from a template such as the pump with frequency converter or the three-phase meter, enter the register addresses in the point table, and use the test read to see the values.

<p align="center"><img src="docs/images/points-en.webp" alt="Modbus point table" width="92%" /></p>

## Features

| | |
|---|---|
| **Device access** | Built-in MQTT broker (3.1, 3.1.1, 5.0, with TLS and WebSocket), HTTP, TCP and UDP with your own framing, registration and heartbeat packets |
| **Industrial data** | Modbus TCP and Modbus RTU, reading and writing registers, with scaling, byte order and test reads |
| **Private protocols** | Decode packets with a few lines of JavaScript in the browser, try them on a real packet, and save; no restart |
| **Device management** | 14 product templates, thing models, gateways with sub-devices, groups, batch creation, device shadow, command log, raw packets, recycle bin |
| **Data** | Live values, history charts, statistics by time span, Excel export |
| **Alerts** | Value out of range, event received, offline, no data; with duration, recovery condition, repeated reminders and escalation |
| **Scenes** | Drag-and-drop flows: conditions, branches, delays, device control, notifications, HTTP calls, scripts |
| **Notifications** | Inbox, e-mail, webhook, MQTT, and group robots of DingTalk, WeCom and Feishu |
| **Accounts** | Users, roles, departments, data scope, audit log, sessions |
| **Open API** | HTTP API, WebSocket push and MQTT subscription; API keys with permissions, allowed addresses and rate limits |
| **User interface** | Chinese and English, dark mode |

<table>
  <tr>
    <td width="50%"><img src="docs/images/device-en.webp" alt="Live data and charts of a device" /><br /><sub>Live data and charts of a device; values that can be set are changed right here</sub></td>
    <td width="50%"><img src="docs/images/scene-en.webp" alt="Scene" /><br /><sub>A scene: when the assembly area gets too warm, start the fan and tell the person on duty</sub></td>
  </tr>
  <tr>
    <td><img src="docs/images/alert-rule-en.webp" alt="Alert rule" /><br /><sub>Alert rule</sub></td>
    <td><img src="docs/images/access-en.webp" alt="How to connect" /><br /><sub>Every product shows how to connect, and why a device was refused</sub></td>
  </tr>
</table>

## Architecture

```mermaid
flowchart LR
  A["Boards, sensors, gateways"] -- "MQTT / HTTP" --> G
  B["DTUs, private protocols"] -- "TCP / UDP" --> G
  C["PLCs, meters, drives"] -- "Modbus TCP / RTU" --> G
  subgraph S["smartiot (one program)"]
    G["Access and decode scripts"] --> M["Thing model, device shadow"]
    M --> H[("SQLite or PostgreSQL")]
    M --> R["Alert rules, scenes"]
    M --> W["Web pages, HTTP API, WebSocket"]
    R -- "commands" --> G
  end
  R --> N["Chat groups, e-mail, webhook"]
  W --> U["Browser, your systems"]
```

The server uses Go and GORM, the web pages Vue 3, TypeScript and Element Plus.

## Open-source and commercial edition

You can use the open-source edition in production free of charge, with any number of devices. Both editions have the same database structure, so existing devices and data can be kept when you move to the commercial edition.

| | Open source | Commercial edition adds |
|---|---|---|
| Device access | MQTT, HTTP, TCP, UDP, decode scripts | CoAP, vehicle terminals (JT/T 808), external EMQX, authorization codes per device |
| Industrial data | Modbus TCP, Modbus RTU | Siemens S7, OPC UA, BACnet, IEC 104, DL/T 645, edge gateway |
| Device management | Products, thing models, groups, commands, history charts, recycle bin | Sharing and assignment, maps and tracks, firmware updates over the air |
| Rules and alerts | Alert rules, scenes | Work orders, maintenance, data bridges |
| Notifications | Inbox, e-mail, webhook, group robots | SMS, voice calls, WeChat official account and mini program |
| Visualisation | Overview, device charts | SCADA pages, dashboards, 3D, reports |
| Video and AI | None | GB28181, ONVIF, vehicle video, AI assistant, AI protocol adapter |
| Accounts | One organisation with users, roles, departments and API keys | Multi-tenancy, third-party sign-in |
| Databases | SQLite, PostgreSQL | MySQL, SQL Server, Oracle, Dameng, KingbaseES, time-series databases, several servers |
| Phones and boards | Example programs for boards | Mobile app, mini program, complete ESP32 firmware |
| Other | Open API | Scheduled backups, object storage, link to SmartMOM, SIM cards, smart speakers, support |

For the commercial edition, or to use SmartIoT in a closed-source product, contact us at [www.honeymeta.com](https://www.honeymeta.com/) or dev@honeymeta.com.

## Documentation

The manuals are in Chinese for now.

| Document | Content |
|---|---|
| [Deployment](docs/zh/deploy.md) | Installation, settings, databases, HTTPS, backup, updates, lost password |
| [Device protocol](docs/zh/device-protocol.md) | MQTT topics, HTTP paths, message formats, gateways and sub-devices |
| [Decode scripts](docs/zh/scripts.md) | Decoding private protocols with JavaScript, available functions |
| [API](docs/zh/api.md) | Reading data, sending commands and receiving alerts from other systems |
| [Board examples](examples/README.md) | Arduino, Raspberry Pi, Air780E |

## What has been tested

| | |
|---|---|
| Automated tests | Pass on SQLite and PostgreSQL; CI runs them for every commit |
| Walk-through | With simulated devices: reports over HTTP and MQTT, Modbus reads and writes, an alert to a group robot, a scene that controls a device, and every page in Chinese and English |
| Real devices | **None yet.** Tested models will be listed here |

## Contributing

Report problems and ideas in the [issues](https://github.com/HoneyMeta/SmartIoT/issues). Please read [CONTRIBUTING.md](CONTRIBUTING.md) before you send code. Report security problems privately, see [SECURITY.md](SECURITY.md).

Our other open-source projects: [SmartMOM](https://github.com/HoneyMeta/SmartMOM), MOM / MES for discrete manufacturing, and [SimFactory](https://github.com/HoneyMeta/SimFactory), a virtual factory.

## License

[AGPL-3.0](LICENSE). You may use, change and distribute SmartIoT free of charge. If you distribute a changed version, or let others use it over a network, you must publish your changes under the same license. Third-party components are listed in [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md).

Copyright © 2026 HoneyMeta Technology (Zhengzhou) Co., Ltd.
