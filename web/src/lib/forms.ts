// What has to be filled in for each kind of channel, notification account and so on. Labels are source texts.
import type { Row } from './api'

export interface Item {
  k: string // path inside the configuration, e.g. frame.mode
  l: string
  t?: 'str' | 'num' | 'bool' | 'pick' | 'kv' | 'text' | 'sql' | 'ref' | 'refs' | 'picks' | 'list' | 'secret' | 'json'
  o?: [string, string][]
  ref?: string
  cols?: { k: string; l: string; t?: 'num'; w?: number }[] // for list
  h?: string
  d?: any
  req?: boolean
  if?: (c: Row) => boolean
  ph?: string
}
const S = (k: string, l: string, o: Partial<Item> = {}): Item => ({ k, l, ...o })
const N = (k: string, l: string, o: Partial<Item> = {}): Item => ({ k, l, t: 'num', ...o })
const B = (k: string, l: string, o: Partial<Item> = {}): Item => ({ k, l, t: 'bool', ...o })
const P = (k: string, l: string, o: [string, string][], x: Partial<Item> = {}): Item => ({ k, l, t: 'pick', o, ...x })
const X = (k: string, l: string, o: Partial<Item> = {}): Item => ({ k, l, t: 'secret', ...o })

// ───────────── access channels ─────────────

const reg = (c: Row) => c.register?.mode || 'text'
const register: Item[] = [
  P('register.mode', '注册包', [['text', '整包就是设备编号（文本）'], ['hex', '整包就是设备编号（十六进制）'], ['regex', '用正则取（文本）'], ['hexregex', '用正则取（十六进制）'], ['json', 'JSON 里取'], ['script', '由解析脚本识别'], ['none', '没有注册包']], { d: 'text', h: '设备连上后先发的那一包，平台靠它认出是哪台设备。' }),
  S('register.pattern', '取值规则', { if: (c) => ['regex', 'hexregex', 'json'].includes(reg(c)), ph: '^REG:(?P<code>\\w+),(?P<key>\\w+)', h: '正则用命名分组 code（编号）、key（密钥）、product（产品标识）；JSON 填字段名，如 code=imei,key=pwd。' }),
  S('register.answer', '注册成功后回复', { ph: 'OK 或 hex:0d0a' }),
  S('device', '固定设备编号', { h: '填了以后，这个通道上的连接都算这台设备，不看注册包。' }),
]
const frame: Item[] = [
  P('frame.mode', '分包方式', [['none', '不分包，收到一次算一包'], ['delimiter', '按结束符'], ['length', '按长度字段'], ['fixed', '固定长度']], { d: 'none' }),
  S('frame.delimiter', '结束符（十六进制）', { if: (c) => c.frame?.mode === 'delimiter', ph: '0d0a', req: true }),
  B('frame.keep', '解析时保留结束符', { if: (c) => c.frame?.mode === 'delimiter' }),
  S('frame.header', '起始标记（十六进制）', { if: (c) => ['length', 'fixed', 'delimiter'].includes(c.frame?.mode), ph: '68', h: '前面多余的字节会跳过。' }),
  N('frame.offset', '长度字段从第几个字节开始', { if: (c) => c.frame?.mode === 'length', h: '从 0 数起' }),
  P('frame.bytes', '长度字段占几个字节', [['1', '1'], ['2', '2'], ['4', '4']], { if: (c) => c.frame?.mode === 'length', d: 1 }),
  B('frame.little', '低字节在前', { if: (c) => c.frame?.mode === 'length' }),
  N('frame.adjust', '整包长度 = 字段值 +', { if: (c) => c.frame?.mode === 'length' }),
  N('frame.size', '每包长度（字节）', { if: (c) => c.frame?.mode === 'fixed', req: true }),
  N('frame.gap', '静默多久算一包结束（毫秒）', { if: (c) => (c.frame?.mode || 'none') === 'none', h: '0 表示不等待' }),
]
const beat: Item[] = [
  S('beat.text', '心跳包内容', { ph: 'PING 或 hex:c0', h: '几种心跳用 | 分开。收到后只刷新在线时间。' }), S('beat.answer', '回复心跳', { ph: 'PONG' }),
  N('idle', '多久没数据就断开（秒）', { d: 300 }), N('maxConns', '最多连接数', { h: '0 表示不限' }),
]
const queries: Item = { k: 'queries', l: '定时询问', t: 'list', cols: [{ k: 'data', l: '发送内容（文本或 hex:…）' }, { k: 'every', l: '间隔（秒）', t: 'num', w: 120 }], h: '只应答、不主动上报的设备，由平台定时发询问帧。' }
const serial: Item[] = [
  P('baud', '波特率', ['1200', '2400', '4800', '9600', '19200', '38400', '57600', '115200'].map((x) => [x, x]), { d: 9600 }), P('parity', '校验', [['N', '无'], ['E', '偶'], ['O', '奇']], { d: 'N' }),
  P('data', '数据位', [['7', '7'], ['8', '8']], { d: 8 }), P('stop', '停止位', [['1', '1'], ['2', '2']], { d: 1 }),
]
const modbus: Item[] = [
  N('timeout', '单次超时（毫秒）', { d: 1000 }), N('retries', '重试次数', { d: 1 }), N('maxRegs', '一次最多读几个寄存器', { d: 120, h: '有的设备限制 32 或 64' }), N('regGap', '相隔几个以内合并读取', { d: 8 }),
  B('write16', '写单个寄存器也用功能码 16'),
]

export const channelForms: Record<string, { addr: string; hint: string; items: Item[]; browse?: boolean }> = {
  tcp_server: { addr: ':9100', hint: '填 :端口，设备连到这个端口', items: [...register, ...frame, ...beat, queries] },
  udp_server: { addr: ':9101', hint: '填 :端口', items: [...register, ...beat.slice(0, 3)] },
  tcp_client: { addr: '192.168.1.20:8899', hint: '填设备或串口服务器的 地址:端口', items: [S('device', '设备编号', { h: '这条连接对应的设备。留空时看注册包。' }), ...register.slice(0, 3), ...frame, ...beat.slice(0, 3), queries] },
  modbus_tcp: { addr: '192.168.1.30:502', hint: '填 地址:端口', items: [B('rtu', 'TCP 里跑的是 RTU 帧（串口服务器透传）'), ...modbus] },
  modbus_rtu: { addr: 'COM3', hint: '服务器上的串口，如 COM3 或 /dev/ttyS1；也可以填串口服务器的 地址:端口', items: [...serial, ...modbus] },
  modbus_dtu: { addr: ':9102', hint: '填 :端口，DTU 连到这个端口', items: [...register, ...beat, ...modbus] },
  modbus_tcp_server: { addr: ':9103', hint: '填 :端口，设备或网关主动连过来，按 Modbus TCP 通信', items: [...register, ...beat, ...modbus] },
}

// ───────────── products and devices ─────────────

export const productConfig: Item[] = [
  N('timeout', '指令超时（秒）', { d: 15 }), P('queue', '设备不在线时的指令', [['', '直接报失败'], ['true', '存起来，上线后下发']]),
  { k: 'topics.up', l: '自定义上行主题', t: 'picks', h: '设备不能改主题时填写，{product}、{device} 会换成产品标识和设备编号。', if: (c) => ['mqtt', undefined].includes(c.$transport) }, S('topics.down', '自定义下行主题', { ph: 'dev/{device}/cmd', if: (c) => ['mqtt', undefined].includes(c.$transport) }),
  S('subProduct', '陌生子设备自动建到哪个产品', { if: (c) => c.$node === 'gateway', h: '填产品标识，该产品要打开“允许自动建档”。' }), P('subPrefix', '子设备编号', [['true', '网关编号-地址'], ['false', '直接用地址']], { d: 'true', if: (c) => c.$node === 'gateway' }),
]
export const deviceConfig: Item[] = [N('timeout', '指令超时（秒）', { h: '0 表示用产品上的设置' })]

// ───────────── notifications ─────────────

const robot: Item[] = [S('url', 'Webhook 地址', { req: true, ph: 'https://' }), X('secret', '签名密钥', { h: '机器人安全设置里选了“加签”时填写' }), B('atAll', '@所有人')]
export const notifyForms: Record<string, Item[]> = {
  inbox: [], mqtt: [S('topic', '主题', { h: '留空用 notify。实际主题是 out/1/主题。' })],
  email: [S('host', '发信服务器', { req: true, ph: 'smtp.exmail.qq.com' }), N('port', '端口', { d: 465 }), P('tls', '加密方式', [['ssl', 'SSL'], ['starttls', 'STARTTLS'], ['none', '不加密']], { d: 'ssl' }), S('user', '账号', { req: true }), X('password', '密码或授权码', { req: true }), S('from', '发件人', { h: '留空用账号' })],
  dingtalk: robot, feishu: robot, wecom: [robot[0], robot[2]],
  webhook: [S('url', '地址', { req: true, ph: 'https://' }), { k: 'headers', l: '请求头', t: 'kv' }, X('secret', '签名密钥', { h: '填了以后请求头带 X-Timestamp 和 X-Signature' })],
}

// ───────────── jobs ─────────────

export const jobForms: Record<string, Item[]> = {
  clean: [], scene: [{ k: 'scene', l: '场景', t: 'ref', ref: 'scene', req: true }],
  http: [S('url', '地址', { req: true, ph: 'https://' }), P('method', '方法', ['GET', 'POST', 'PUT', 'DELETE'].map((x) => [x, x]), { d: 'GET' }), { k: 'headers', l: '请求头', t: 'kv' }, { k: 'body', l: '请求内容', t: 'text' }],
}
