# 解析脚本

设备用自己的报文格式时，在产品里写一段 JavaScript，把报文变成属性和事件，把平台的指令变成报文。改脚本不用动设备，保存后马上生效。

位置：产品详情 → 解析脚本。右边可以贴一包真实报文试运行。产品的“编解码方式”要选“解析脚本”。

## 1 两个函数

| 函数 | 用在哪里 | 什么时候调用 |
|---|---|---|
| `decode(b, ctx)` | 产品的解析脚本 | 收到设备的每一包 |
| `encode(cmd, ctx)` | 产品的解析脚本 | 平台要给设备下发指令 |

每次调用应在 0.2 秒内完成，超过 1 秒算失败；超时以后的一分钟内，上限降为 0.2 秒。脚本不能访问网络和文件。返回的内容最多嵌套 40 层、20 万个值，不能自己引用自己；`NaN` 和无穷大会变成 `null`。每次调用之间不要用全局变量存数据：平台会同时开多份脚本，它们的变量互不相通。

**谁可以写脚本**：平台限制脚本的运行时间，不限制它占用的内存。写得不好的脚本可能占用很多内存，影响整个平台。所以“解析脚本”和“场景”的新增、修改权限只给信得过的人。

## 2 decode：报文变成属性和事件

`b` 是收到的字节数组，`b[0]` 是第一个字节。`ctx` 里有：

| 项 | 内容 |
|---|---|
| `ctx.device` | 设备编号。还没认出设备时为空 |
| `ctx.addr` | 子设备地址 |
| `ctx.topic` | MQTT 主题，或 HTTP 路径的最后一段 |
| `ctx.remote` | 设备的网络地址 |
| `ctx.props` | 设备现在的属性值，例如 `ctx.props.temp` |

返回一个对象，或对象的数组。对象里可以有这些项，按需要组合：

| 项 | 作用 |
|---|---|
| `props: {temp: 21.5}` | 上报属性，标识和物模型一致 |
| `event: "fault", data: {code: 3}` | 上报事件 |
| `reply: {no: "…", ok: true, msg: "", data: {}}` | 对指令的回答。协议里没有指令编号时不写 `no`，平台认为是最近一条指令的回答 |
| `info: {version: "1.2.0", iccid: "…"}` | 设备信息 |
| `beat: true` | 心跳，只刷新在线时间 |
| `register: "DEV-001", key: "密钥"` | 注册包：设备编号，以及协议里带的密钥（可不写）。用于 TCP、UDP 通道 |
| `answer: [0x06]` | 要马上回给设备的字节 |
| `device: "2"` | 这份数据属于哪台子设备（地址或编号） |
| `ts: 1766480000000` | 数据的时间，毫秒。不写就用收到的时间 |

返回 `null` 表示这一包不是有效数据，平台忽略它。

### 例子：带校验的二进制协议

报文 `AA 55 | 类型 | 长度 | 数据 | 校验和`，温度在前，单位 0.1 度，低字节在前：

```js
function decode(b, ctx) {
  if (b.length < 5 || b[0] !== 0xAA || b[1] !== 0x55) return null;
  if (sum8(b.slice(0, -1)) !== b[b.length - 1]) return null;      // 校验不对
  switch (b[2]) {
    case 0x01: // 登录
      return { register: text(b.slice(4, 4 + b[3])), answer: [0xAA, 0x55, 0x81, 0x00, 0x80] };
    case 0x02: // 数据
      return { props: { temp: i16le(b, 4) / 10, hum: b[6], running: bit(b[7], 0) } };
    case 0x03: // 故障
      return { event: "fault", data: { code: b[4] } };
  }
  return null;
}
```

### 例子：文本协议

```js
// T=21.5;H=40;S=1
function decode(b) {
  const p = {};
  for (const x of text(b).trim().split(";")) {
    const [k, v] = x.split("=");
    if (k === "T") p.temp = Number(v);
    if (k === "H") p.hum = Number(v);
    if (k === "S") p.running = v === "1";
  }
  return { props: p };
}
```

### 例子：一包里有多台子设备

```js
function decode(b) {
  const out = [];
  for (let i = 1; i + 3 <= b.length; i += 3) {
    out.push({ device: String(b[i]), props: { temp: i16(b, i + 1) / 10 } });
  }
  return out;
}
```

## 3 encode：指令变成报文

`cmd` 里有：

| 项 | 内容 |
|---|---|
| `cmd.kind` | `property` 设置属性，`service` 调用功能 |
| `cmd.ident` | 功能的标识。设置属性时为空 |
| `cmd.params` | 设置属性时是 `{sw: true, setp: 25}`，调用功能时是输入参数 |
| `cmd.no` | 指令编号。协议里有流水号时可以带上，回答时对应 |
| `cmd.addr` | 子设备地址 |

返回字节数组或文本。返回数组时每个元素是 0 到 255。不支持的指令用 `throw new Error("原因")`，网页上会显示这个原因。

```js
function encode(cmd, ctx) {
  if (cmd.kind === "property" && "setp" in cmd.params) {
    const body = concat([0xAA, 0x55, 0x10, 0x02], p16le(Math.round(cmd.params.setp * 10)));
    return concat(body, sum8(body));
  }
  if (cmd.kind === "service" && cmd.ident === "reboot") return hex("AA 55 11 00 10");
  throw new Error("设备不支持这个指令");
}
```

平台认为什么时候算执行成功：设备回答了 `reply`；或者设备上报的属性已经等于要设置的值；都没有时，超过“指令超时”算失败。

## 4 可以用的函数

普通 JavaScript 的语法和 `Math`、`JSON`、`Date`、字符串、数组函数都能用。另外有：

| 函数 | 作用 |
|---|---|
| `u8(b, i)`、`i8(b, i)` | 从第 `i` 个字节读无符号、有符号的 8 位整数 |
| `u16`、`i16`、`u32`、`i32`、`f32`、`f64` | 同上，16、32 位整数和浮点数，高字节在前 |
| `u16le`、`i16le`、`u32le`、`i32le`、`f32le` | 同上，低字节在前 |
| `bcd(b, i, n)` | 从第 `i` 个字节起读 `n` 个字节的 BCD 码，得到文本，例如 `"202612"` |
| `bit(x, n)` | `x` 的第 `n` 位是不是 1，最低位是 0 |
| `p16(x)`、`p32(x)`、`pf32(x)` | 数变成字节，高字节在前 |
| `p16le(x)`、`p32le(x)` | 数变成字节，低字节在前 |
| `concat(a, b, …)` | 把数组和单个字节接起来 |
| `hex("01 03 0A")`、`toHex(b)` | 十六进制文本和字节互换 |
| `text(b)`、`bytes("abc")` | UTF-8 文本和字节互换 |
| `base64(b)`、`unbase64(s)` | Base64 |
| `crc16(b)` | Modbus 校验，返回两个字节，低字节在前，可以直接接在报文后面 |
| `crc16ccitt(b)`、`sum8(b)`、`xor8(b)` | CCITT 校验（初值 FFFF）、累加和、异或，返回一个数 |
| `md5(x)`、`sha1(x)`、`sha256(x)` | 摘要，返回十六进制小写文本 |
| `hmacMd5(密钥, x)`、`hmacSha1`、`hmacSha256` | 带密钥的摘要 |
| `encrypt(算法, 密钥, 数据, 初始向量)`、`decrypt(…)` | 算法有 `aes-ecb`、`aes-cbc`、`aes-ctr`、`des-ecb`、`des-cbc`、`des3-ecb`、`des3-cbc`，ecb 和 cbc 用 PKCS#7 填充 |
| `xml(s)` | XML 文本变成对象 |
| `log(…)` | 写调试信息，试运行时能看到 |

读取位置超出报文长度时，平台会报“报文只有几个字节”，这一包作废，不会影响后面的。

## 5 查问题

1. 设备详情 → 报文与调试，能看到每一包的原文和解析结果。
2. 把原文复制到“解析脚本”右边试运行，看 `log` 的输出和提示。
3. 提示“物模型里没有这些标识”时，检查 `props` 里的名字和物模型是否一致，大小写也要一样。
4. TCP 设备收到的内容不完整或几包粘在一起时，先在接入通道里设好分包方式，再看脚本。
