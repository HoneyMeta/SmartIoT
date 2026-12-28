package model

// Opt is one choice of an enumeration. Tag is the colour hint of the web pages.
type Opt struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Tag   string `json:"tag,omitempty"`
}

// Enums are the choices behind `enum=` in the ui tags.
var Enums = map[string][]Opt{
	"lang":  {{"zh-CN", "简体中文", ""}, {"en-US", "English", ""}},
	"scope": {{"all", "全部数据", ""}, {"dept_tree", "本部门及下级", ""}, {"dept", "本部门", ""}, {"custom", "指定部门", ""}, {"self", "仅本人创建", ""}},
	"log_kind": {{"login", "登录", ""}, {"create", "新增", "success"}, {"update", "修改", "warning"}, {"delete", "删除", "danger"}, {"action", "操作", ""},
		{"export", "导出", "info"}},
	"notice_kind": {{"notice", "通知", ""}, {"announce", "公告", "warning"}},
	"job_kind": {{"clean", "清理过期数据", ""}, {"http", "调用 HTTP 地址", ""},
		{"scene", "执行场景", ""}, {"command", "下发指令", ""}},

	"node_type": {{"direct", "直连设备", ""}, {"gateway", "网关设备", ""}, {"sub", "网关子设备", ""}},
	"transport": {{"mqtt", "MQTT", ""}, {"tcp", "TCP", ""}, {"udp", "UDP", ""}, {"http", "HTTP", ""}, {"modbus", "Modbus", ""},
		{"other", "其他", ""}},
	"codec": {{"json", "平台标准 JSON", ""}, {"modbus", "Modbus 点表", ""}, {"script", "解析脚本", ""}, {"points", "采集点表", ""}, {"raw", "原样保存", ""}},
	"network": {{"wifi", "Wi-Fi", ""}, {"cell", "4G / 5G", ""}, {"nb", "NB-IoT", ""}, {"eth", "以太网", ""}, {"lora", "LoRa", ""}, {"ble", "蓝牙", ""},
		{"zigbee", "ZigBee", ""}, {"rs485", "RS485", ""}, {"other", "其他", ""}},
	"auth_mode":      {{"device", "一机一密", ""}, {"product", "一型一密", ""}, {"cert", "设备证书", ""}, {"none", "不认证", "warning"}},
	"product_status": {{"draft", "开发中", "info"}, {"released", "已发布", "success"}},
	"script_kind":    {{"codec", "报文解析", ""}, {"filter", "数据处理", ""}},
	"device_state":   {{"never", "未激活", "info"}, {"online", "在线", "success"}, {"offline", "离线", "warning"}, {"disabled", "已禁用", "danger"}},
	"event_level":    {{"info", "信息", "info"}, {"warn", "告警", "warning"}, {"fault", "故障", "danger"}},
	"cmd_kind":       {{"property", "设置属性", ""}, {"service", "调用功能", ""}, {"raw", "原始报文", ""}},
	"cmd_status": {{"pending", "等待下发", "info"}, {"sent", "已下发", ""}, {"ok", "成功", "success"}, {"failed", "失败", "danger"},
		{"timeout", "超时", "warning"}},
	"cmd_source": {{"web", "网页", ""}, {"api", "接口", ""}, {"rule", "场景", ""}, {"shadow", "离线补发", ""}},
	"channel_kind": {{"tcp_server", "TCP 监听", ""}, {"udp_server", "UDP 监听", ""}, {"tcp_client", "TCP 主动连接", ""},
		{"modbus_tcp", "Modbus TCP 主动采集", ""}, {"modbus_rtu", "Modbus RTU 串口采集", ""}, {"modbus_dtu", "Modbus DTU 透传监听", ""},
		{"modbus_tcp_server", "Modbus TCP 设备主动连接", ""}},
	"run_state": {{"stopped", "已停止", "info"}, {"running", "运行中", "success"}, {"error", "出错", "danger"}},
	"point_type": {{"bool", "布尔", ""}, {"int16", "int16", ""}, {"uint16", "uint16", ""}, {"int32", "int32", ""}, {"uint32", "uint32", ""},
		{"int64", "int64", ""}, {"uint64", "uint64", ""}, {"float32", "float32", ""}, {"float64", "float64", ""}, {"bcd16", "BCD 4 位", ""},
		{"bcd32", "BCD 8 位", ""}, {"string", "字符串", ""}},
	"byte_order": {{"ABCD", "ABCD（高字节在前）", ""}, {"CDAB", "CDAB（字交换）", ""}, {"BADC", "BADC（字节交换）", ""}, {"DCBA", "DCBA（低字节在前）", ""}},

	"scene_mode":  {{"form", "表单", ""}, {"flow", "流程图", ""}},
	"alert_level": {{"info", "提示", "info"}, {"warn", "一般", "warning"}, {"serious", "严重", "danger"}, {"critical", "紧急", "danger"}},
	"alert_status": {{"open", "未处理", "danger"}, {"recovered", "已恢复待确认", "warning"}, {"doing", "处理中", ""}, {"closed", "已处理", "success"},
		{"ignored", "已忽略", "info"}},
	"notify_kind": {{"inbox", "站内消息", ""}, {"email", "邮件", ""}, {"dingtalk", "钉钉群机器人", ""}, {"wecom", "企业微信群机器人", ""}, {"feishu", "飞书群机器人", ""}, {"webhook", "HTTP 推送", ""}, {"mqtt", "MQTT 推送", ""}},
	"notify_biz":  {{"alert", "设备告警", ""}, {"code", "验证码", ""}, {"scene", "场景", ""}},
}

// EnumHas reports whether value is a choice of the enumeration.
func EnumHas(enum, value string) bool {
	for _, o := range Enums[enum] {
		if o.Value == value {
			return true
		}
	}
	return false
}
