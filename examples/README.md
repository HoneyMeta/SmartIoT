# 开发板接入示例

四套示例使用同一份 [产品文件](product.json) 和标准 MQTT 协议。测试开关 `sw` 只保存在程序内存，运行时间 `uptime` 按秒上报。示例不会给继电器或电机通电。四套示例都通过了软件测试，还没有在真实开发板上运行过。

## 准备

1. 在产品列表导入 `product.json`。默认标识为 `demo_board`。如已存在，请先换用未占用的标识，客户端也要对应更改。
2. 选择认证方式再发布。默认一机一密，需先创建设备。测试首次连接自动建档时，将该测试产品改为一型一密并启用自动创建设备。给每块板分配不同的设备编号。自动建档使用产品凭据，请勿与生产产品共用。
3. 在产品的接入说明中核对地址和端口。优先使用 TLS 和与域名匹配的服务器证书。测试程序只读取运行时配置。不要在仓库、构建参数、串口日志或终端历史中写入接入凭据和无线密码。

配置是私有 JSON 对象。所有示例共用以下字段。

| 字段 | 用途 |
| --- | --- |
| `host` | MQTT 服务器主机名，不含协议和端口 |
| `port` | 可选的整数端口，使用 TLS 时默认 8883 |
| `product`、`device` | 实际产品标识、全平台唯一的设备编号 |
| `secret` | 与认证方式匹配的接入凭据 |
| `lab` | Arduino、Air780E 和树莓派默认关闭。仅在隔离实验网络明确置为 `true` 时使用明文 MQTT，默认端口 1883。明文方式会在链路上传输凭据 |

## 运行

### Arduino UNO R4 WiFi、NodeMCU ESP8266、ESP32

从 `arduino` 目录运行 `pio run`，也可分别选择 `-e uno_r4_wifi`、`-e esp8266` 或 `-e esp32`。已在 PlatformIO 6.2.0 下编译。ESP32 打包工具还需同一 Python 环境有 `intelhex`。若使用 Arduino IDE，打开 `SmartIoT/SmartIoT.ino` 并安装 `platformio.ini` 指定的板卡支持、ArduinoJson 和 PubSubClient。

烧录对应固件后，通过受信任的本地工具从 USB 串口发送一行配置，波特率为 115200。另需 `ssid` 和 `wifi` 字段，开放网络的 `wifi` 为空。ESP32 和 ESP8266 的 TLS 连接还需 `ca` 可信根证书 PEM，可用 `ntp` 指定校时服务器。UNO R4 WiFi 请先把服务器的根证书配置到联网模块。断电后需重新提供配置。

### 树莓派

在 `raspberry-pi` 目录用 Python 3.10 或更高版本的虚拟环境执行 `python -m pip install -r requirements.txt`。配置通过标准输入提供，例如 `python main.py < /run/smartiot/board.local.json`。文件应在工作区外且仅运行账号可读。可选 `caFile` 为私有 CA 文件路径。按 Ctrl+C 会断开连接。

### 合宙 Air780E

使用带有 MQTT、TLS 和 fskv 的 LuatOS。将 `air780e/main.lua` 和 `air780e/board.lua` 随应用下载到模组。使用受控的生产配置流程将上述配置作为表写入 fskv 的 `smartiot` 项。将服务器 CA 放在模组的 `/luadb/server_ca.crt`，TLS 模式要求支持强制证书校验。确认物联网卡已开通网络。程序等待蜂窝接口可用，再连接并自动重订阅。

## 验收

- 首次连接后查询设备列表。同一编号应只有一条记录，能看到开关状态与运行时间，每 30 秒刷新一次。
- 向 `sw` 写入布尔值，查看同一个指令编号的成功回执和新值。重复指令编号应返回原结果，不应再次执行。各示例只在内存中保留最近的若干个编号。
- 断网再接通，检查自动重连、恢复上报、再次控制和设备记录数。断电后开关默认复位。请记录板型、网络、固件版本、测试时间和失败步骤。

## 软件回归

- `python -m unittest` 在树莓派示例目录运行。将 `SMARTIOT_BOARD_PYTHON` 设为已安装依赖的解释器，在仓库根目录运行 `go test -count=1 -run '^TestBoard' ./internal/server`，使用临时数据库和本地 MQTT 服务测试模型导入、首次建档、指令回执、重连和去重建档。
- 安装 `lupa` 后运行 `python examples/test/air780e.py`，在 Lua 虚拟机里替代模组网络和存储接口。`examples/test/arduino.cpp` 用本机 C++17 编译器执行，头文件目录指向 `SmartIoT` 与 ArduinoJson 的 `src`。
- 以上检查不能替代实物的通电、无线接入、物联网卡、GPIO 和长时间运行测试。
