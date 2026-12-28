# 部署说明

本文写给安装和维护平台的人。

## 1 端口

| 端口 | 协议 | 用途 | 对谁开放 |
|---|---|---|---|
| 8080 | TCP | 网页、接口、设备 HTTP 接入 | 用户，以及用 HTTP 上报的设备 |
| 1883 | TCP | 设备 MQTT | 设备 |
| 8083 | TCP | MQTT over WebSocket | 用网页连 MQTT 时才需要 |

自己建的 TCP、UDP、Modbus 接入通道，端口在通道里填，也要在防火墙里放行。

## 2 安装

### 2.1 直接运行

下载压缩包，解压后运行 `smartiot`（Windows 是 `smartiot.exe`）。数据放在程序旁边的 `data` 目录里。

第一次启动时，窗口里显示管理员 `admin` 的密码，同时写在 `data/admin-password.txt`。改过密码以后，下次启动时这个文件会自动删除。也可以用环境变量 `SMARTIOT_ADMIN_PASSWORD` 指定第一次启动时的密码。

### 2.2 装成系统服务

用管理员身份（Linux 用 `sudo`）在程序所在的目录里执行：

| 命令 | 作用 |
|---|---|
| `smartiot install` | 装成服务，开机自动运行 |
| `smartiot start`、`smartiot stop` | 启动、停止 |
| `smartiot status` | 是否在运行 |
| `smartiot uninstall` | 去掉服务，不删数据 |

装成服务以后，配置文件用程序旁边的 `smartiot.yaml`。服务装好后不要移动程序目录；要移动时，先 `uninstall`，移动后再 `install`。

### 2.3 Docker

```bash
cp .env.example .env
docker compose up -d --build
docker compose logs smartiot
```

`.env` 里要填数据库密码和 `SECRET`。镜像在本机编译，要能连上 Docker Hub、npm 和 Go 模块的下载站。下载慢时，在 `.env` 里设置 `GOPROXY` 和 `NPM_REGISTRY`，文件里有例子。

## 3 配置

把 `smartiot.example.yaml` 改名为 `smartiot.yaml`，放在程序旁边，或者用 `-c` 指定位置：`smartiot -c /etc/smartiot.yaml`。改完要重启。文件里的相对路径从配置文件所在的目录算起。

每一项都可以改用环境变量，环境变量优先：

| 配置项 | 环境变量 | 默认值 | 说明 |
|---|---|---|---|
| `data` | `SMARTIOT_DATA` | `data` | 数据目录 |
| `listen` | `SMARTIOT_LISTEN` | `:8080` | 网页和接口的端口 |
| `url` | `SMARTIOT_URL` | 无 | 平台对外的网址，通知里的链接用它 |
| `https` | `SMARTIOT_HTTPS` | 无 | HTTPS 端口，例如 `:8443`，要同时填证书 |
| `cert_file`、`key_file` | `SMARTIOT_CERT_FILE`、`SMARTIOT_KEY_FILE` | 无 | PEM 证书和私钥，文件更新后自动生效 |
| `secret` | `SMARTIOT_SECRET` | 自动生成 | 加密保存各种密码，至少 32 位。自动生成时放在 `data/secret.key` |
| `db.driver` | `SMARTIOT_DB_DRIVER` | `sqlite` | `sqlite` 或 `postgres` |
| `db.dsn` | `SMARTIOT_DB_DSN` | 无 | PostgreSQL 的连接地址 |
| `mqtt.listen` | `SMARTIOT_MQTT_LISTEN` | `:1883` | MQTT 端口 |
| `mqtt.ws` | `SMARTIOT_MQTT_WS` | `:8083` | MQTT over WebSocket 端口 |
| `mqtt.tls` | `SMARTIOT_MQTT_TLS` | 无 | 加密的 MQTT 端口，例如 `:8883`，用上面的证书 |

历史数据、日志、回收站的保留天数在网页的“系统设置”里改。

## 4 数据库

默认用 SQLite，数据在 `data/smartiot.db`，不用安装别的东西，适合试用和设备不多的场合。

设备多，或者要长期正式使用时，请用 PostgreSQL 13 以上（在 17、18 上测过）。先建好空的数据库，平台第一次启动时自己建表：

```sql
CREATE USER smartiot PASSWORD '密码';
CREATE DATABASE smartiot OWNER smartiot;
```

```yaml
db:
  driver: postgres
  dsn: postgres://smartiot:密码@127.0.0.1:5432/smartiot
```

密码里有特殊字符时，要写成 `%40` 这样的编码。已有的 SQLite 数据不会自动搬到 PostgreSQL，所以请在正式使用之前定好用哪一种。

历史数据每个数值约占 150 字节。例如 100 台设备，每台 10 个属性，每分钟上报一次，一年约 80 GB。数据多时请减少上报频率或缩短保留天数。

## 5 HTTPS

在公网上使用时一定要加密。两种做法任选一种：

- 填 `https`、`cert_file` 和 `key_file`，平台自己提供 HTTPS。
- 放在 Nginx、Caddy 等反向代理后面。`/ws` 是 WebSocket，代理要转发 `Upgrade` 和 `Connection` 请求头。

设备走公网时，MQTT 也请用加密端口（`mqtt.tls`）。

## 6 备份

要备份的有两样：

1. **数据库**。SQLite：先停止平台，再复制整个 `data` 目录。PostgreSQL：用 `pg_dump`，不用停。
2. **`data` 目录**，特别是 `data/secret.key`。没有它，数据库里保存的邮箱密码、机器人地址等就解不开。在配置里自己填了 `secret` 的，把它另外存一份。

恢复时把两样都放回原处，再启动平台。

## 7 升级

1. 按上一节备份。
2. 停止平台，用新的程序文件替换旧的，再启动。用 Docker 时，执行 `git pull` 和 `docker compose up -d --build`。

新版本第一次启动时会自动改数据库的表结构，改完后旧版本不一定还能用，所以升级前一定要备份。各版本的变化见 [CHANGELOG.md](../../CHANGELOG.md)。

## 8 忘记管理员密码

在程序所在的目录里执行 `smartiot password admin`，会显示一个新密码，平台不用停。用 Docker 时执行 `docker compose exec smartiot smartiot password admin`。

## 9 出了问题

- 启动失败时，原因在窗口里和 `data/logs` 里，日志每天一个文件，保留 14 天。
- 提示端口被占用时，换一个端口，或关掉占用它的程序。
- 设备连不上时，先看产品的“接入方式”页右边“没连上的设备”，里面写着被拒绝的原因。
- 数据不对时，看设备的“报文与调试”，里面有每一包的原文和解析结果。
