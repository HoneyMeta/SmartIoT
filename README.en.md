<div align="center">

<img src="docs/images/banner-en.gif" alt="SmartIoT: an open-source IoT platform in a single program" width="100%" />

<h3>An open-source IoT platform in a single program</h3>

<p>
  <a href="#see-and-control-every-device">Why SmartIoT</a> ·
  <a href="#screenshots">Screenshots</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#connect-your-first-device">First device</a> ·
  <a href="#open-source-and-commercial-edition">Editions</a> ·
  <a href="#documentation">Documentation</a> ·
  <a href="https://github.com/HoneyMeta/SmartMOM">SmartMOM</a>
</p>

<p>
  <a href="https://github.com/HoneyMeta/SmartIoT/stargazers"><img src="https://img.shields.io/github/stars/HoneyMeta/SmartIoT?style=flat-square&logo=github&color=yellow" alt="Stars" /></a>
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

**SmartIoT** is an open-source IoT platform. It puts sensors, meters, pumps, PLCs and development boards on one web page: live values and history charts, remote control, alerts to a chat group or by e-mail, and scenes that let devices react to each other.

It is a single program written in Go, about 16 MB to download. The web pages, an MQTT broker and a database are built in. Download it, unpack it, run it. The data stays on your own machine, and there is no limit on the number of devices.

> **Please try it in a test environment first.** So far it has only been tested with simulated devices and automated tests, **not with real devices**. If you connect a real device, tell us the model and the result in the [issues](https://github.com/HoneyMeta/SmartIoT/issues), whether it worked or not.

<p align="center">
  <img src="docs/images/architecture-en.webp" alt="SmartIoT architecture" width="100%" />
</p>

---

## See and control every device

Equipment is spread over pump rooms, switch rooms and workshops, every gauge is read on the spot, and a fault is noticed when somebody happens to walk by. SmartIoT brings these devices together:

* **All devices on one page.** See which ones are online, and their temperature, pressure or power right now. Every value has a history chart, statistics by time span and an Excel export.
* **Somebody hears about a problem.** Values out of range, devices offline and missing data raise alerts. An alert can require a minimum duration, go to the next person when nobody handles it, and close itself when the value recovers.
* **Devices react by themselves.** Draw the conditions as a flow: when the assembly area gets too warm, start the fan and tell the person on duty.
* **Remote control leaves a record.** You can look up who sent which command, when, and whether the device answered.

## What is different here?

### 1. One program, no stack of services to install first
Many IoT platforms need a database, a cache, a message broker and a web server before you see the sign-in page. SmartIoT has the MQTT broker, the web pages and SQLite in one program. Double-click it on Windows, or install it as a service that starts with the system. When there is more data, switch to PostgreSQL.

### 2. Private protocols are handled in the browser
A device that speaks its own protocol needs no plugin and no new build. Write a few lines of JavaScript on a web page, paste a real packet to try them, and save; they take effect at once. Framing, registration and heartbeat packets of TCP and UDP devices are set up on web pages too.

### 3. It says why a device can't connect
Most of the time spent on a new device goes into the question "why is there no data?". Refused connections are listed with the reason: unknown device code, missing or wrong secret, disabled device. Every product shows how to connect, and every device keeps its raw packets, so there is no need to guess from a network trace.

### 4. Try it without any hardware
One command lets your computer act as a temperature sensor. It takes a few minutes to go from the first connection to a chart: see [Connect your first device](#connect-your-first-device).

---

## Screenshots

<p align="center">
  <img src="docs/images/home-en.webp" alt="Overview page" width="100%" />
  <br /><b>Overview</b>: devices online, alerts and the latest data
</p>

| | |
|---|---|
| ![Live data and charts of a device](docs/images/device-en.webp) | ![Scene](docs/images/scene-en.webp) |
| **Device**: live data and charts; values that can be set are changed right here | **Scene**: when it gets too warm, start the fan and tell the person on duty |
| ![Alert rule](docs/images/alert-rule-en.webp) | ![How to connect](docs/images/access-en.webp) |
| **Alert rule**: condition, duration, recovery and escalation | **How to connect**: address, topics and sample messages of each product |

---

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

<details>
<summary><b>Build from source</b></summary>

You need Go 1.27 and Node.js 22.12 or later.

```bash
cd web && npm ci && npm run build && cd ..
go build -o smartiot ./cmd/smartiot
./smartiot
```

[smartiot.example.yaml](smartiot.example.yaml) lists the settings. Every setting can also be an environment variable, for example `SMARTIOT_DB_DSN`.

</details>

## Connect your first device

Let your computer act as a temperature sensor:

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

The values are now on the page of the device.

**Boards**: start with [examples](examples/README.md): Arduino (UNO R4, ESP8266, ESP32), Raspberry Pi and Air780E.

**Modbus devices**: create a Modbus TCP or Modbus RTU (serial) channel, create a product from a template such as the pump with frequency converter or the three-phase meter, enter the register addresses in the point table, and use the test read to see the values.

<p align="center"><img src="docs/images/points-en.webp" alt="Modbus point table" width="88%" /></p>

---

## All features

<details>
<summary><b>Show the full list</b></summary>

| Module | Features |
|---|---|
| **Device access** | • Built-in MQTT broker: 3.1, 3.1.1, 5.0, with TLS and WebSocket<br>• HTTP; TCP and UDP with your own framing, registration and heartbeat packets<br>• Refused connections with the reason |
| **Industrial data** | • Modbus TCP and Modbus RTU (serial), reading and writing registers<br>• Scaling, byte order, test reads |
| **Private protocols** | • Decode scripts in JavaScript, tried on a real packet in the browser, effective at once |
| **Device management** | • 14 product templates, thing models, gateways with sub-devices, groups, batch creation<br>• Device shadow, command log, raw packets, recycle bin |
| **Data** | • Live values, history charts, statistics by time span, Excel export |
| **Alerts** | • Value out of range, event received, offline, no data<br>• Duration, recovery condition, repeated reminders, escalation |
| **Scenes** | • Drag-and-drop flows: conditions, branches, delays, device control, notifications, HTTP calls, scripts |
| **Notifications** | • Inbox, e-mail, webhook, MQTT, and group robots of DingTalk, WeCom and Feishu |
| **Accounts** | • Users, roles, departments, data scope, audit log, sessions |
| **Open API** | • HTTP API, WebSocket push and MQTT subscription<br>• API keys with permissions, allowed addresses and rate limits |
| **User interface** | • Chinese and English, dark mode |

</details>

<details>
<summary><b>Source code layout</b></summary>

The server uses Go and GORM, the web pages Vue 3, TypeScript and Element Plus.

| Directory | Content |
|---|---|
| `cmd/smartiot` | The program |
| `internal/access` | MQTT, HTTP, TCP and UDP access |
| `internal/poll` | Modbus |
| `internal/codec`, `internal/expr` | Decode scripts and formulas |
| `internal/core`, `internal/iot` | Device runtime, thing model, commands, history |
| `internal/rule`, `internal/notify` | Alert rules, scenes, notifications |
| `internal/server` | API and automated tests |
| `web/` | Web pages, built into the program |
| `examples/` | Example programs for boards |

</details>

<details>
<summary><b>What is new in v0.1.1 (2026-12-30)</b></summary>

- Fixed: on a new installation without any device, the start page stayed empty and showed an error. **Please update from 0.1.0**: stop the program, replace the program file and start it again. The data stays as it is.
- Before every release, all pages are now opened once on a platform without any data.

See [CHANGELOG.md](CHANGELOG.md) for the full history.

</details>

---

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
| Other | Open API | Scheduled backups, object storage, link to SmartMOM, SIM cards, smart speakers |
| Support | Community (GitHub issues) | Technical support |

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
| New installation | Every page opened before there was any data, without errors |
| Walk-through | With simulated devices: reports over HTTP and MQTT, Modbus reads and writes, an alert to a group robot, a scene that controls a device, and every page in Chinese and English |
| Real devices | **None yet.** Tested models will be listed here |

## Roadmap and contributing

- **Roadmap**: connect real devices and publish the models and results, renew the web interface, limit the memory of decode and scene scripts, translate the manuals into English.
- **Contributing**: report problems and ideas in the [issues](https://github.com/HoneyMeta/SmartIoT/issues). Please read [CONTRIBUTING.md](CONTRIBUTING.md) before you send code. Report security problems privately, see [SECURITY.md](SECURITY.md).
- **Our other open-source projects**: [SmartMOM](https://github.com/HoneyMeta/SmartMOM), MOM / MES for discrete manufacturing, and [SimFactory](https://github.com/HoneyMeta/SimFactory), a virtual factory.

## License

Copyright (C) 2026 HoneyMeta Technology (Zhengzhou) Co., Ltd.

[AGPL-3.0](LICENSE). You may use, change and distribute SmartIoT free of charge. If you distribute a changed version, or let others use it over a network, you must publish your changes under the same license. Third-party components are listed in [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md).
