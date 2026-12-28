package model

import "time"

// ───────────── products and devices ─────────────

type Category struct {
	Base
	ParentID int64  `gorm:"index" json:"parentId" ui:"上级分类;ref=category"`
	Name     string `gorm:"size:128" json:"name" ui:"分类名称;req;list;search"`
	Sort     int    `json:"sort" ui:"排序;list"`
	Remark   string `gorm:"size:500" json:"remark" ui:"备注;list"`
}

type Product struct {
	Base
	Recycle
	Key           string `gorm:"size:64;uniqueIndex" json:"key" ui:"产品标识;list;search;fixed;hint=设备接入时用，留空自动生成，建好后不能改"`
	Name          string `gorm:"size:128" json:"name" ui:"产品名称;req;list;search"`
	CategoryID    int64  `gorm:"index" json:"categoryId" ui:"产品分类;ref=category;list"`
	ChildProducts JSON   `json:"childProducts" ui:"允许的子产品;type=refs;ref=product;hint=仅适用于网关，留空沿用原有接入范围"`
	NodeType      string `gorm:"size:16" json:"nodeType" ui:"设备类型;enum=node_type;list;req;def=direct"`
	Transport     string `gorm:"size:16" json:"transport" ui:"接入方式;enum=transport;list;req;def=mqtt"`
	Codec         string `gorm:"size:32" json:"codec" ui:"数据格式;enum=codec;list;req;def=json"`
	Network       string `gorm:"size:16" json:"network" ui:"联网方式;enum=network"`
	AuthMode      string `gorm:"size:16" json:"authMode" ui:"认证方式;enum=auth_mode;def=device;hint=一型一密的设备首次连上时自动建档"`
	Secret        string `gorm:"size:500" json:"secret" ui:"产品密钥;secret"`
	AutoCreate    bool   `json:"autoCreate" ui:"允许自动建档;hint=设备带着正确的产品密钥首次连上时自动创建设备"`
	OfflineS      int    `json:"offlineS" ui:"离线判定（秒）;def=180;hint=没有长连接的设备，超过这么久没数据算离线"`
	Vendor        string `gorm:"size:128" json:"vendor" ui:"厂商"`
	Model         string `gorm:"size:128" json:"model" ui:"型号"`
	Image         string `gorm:"size:255" json:"image" ui:"产品图片;type=image"`
	TSL           JSON   `json:"tsl" ui:"物模型;type=json;ro"`
	TSLVer        int    `json:"tslVer" ui:"物模型版本;ro"`
	Config        JSON   `json:"config" ui:"接入参数;type=json"`
	Status        string `gorm:"size:16" json:"status" ui:"状态;enum=product_status;ro;list;def=draft"`
	Shared        bool   `json:"-"`
	Remark        string `gorm:"size:500" json:"remark" ui:"备注;type=textarea"`
}

// Script is a decode/encode script of a product. Version history is kept; only one is active.
type Script struct {
	Base
	RetiredAt RetiredTime `gorm:"index" json:"-"`
	ProductID int64       `gorm:"index" json:"productId" ui:"产品;ref=product;req;list"`
	Name      string      `gorm:"size:128" json:"name" ui:"脚本名称;req;list;search"`
	Kind      string      `gorm:"size:16" json:"kind" ui:"用途;enum=script_kind;list;req;def=codec"`
	Code      Text        `json:"code" ui:"脚本;type=code"`
	Active    bool        `json:"active" ui:"生效;list"`
	Remark    string      `gorm:"size:500" json:"remark" ui:"说明;list"`
}

type DeviceGroup struct {
	Base
	ParentID int64  `gorm:"index" json:"parentId" ui:"上级分组;ref=device_group"`
	Name     string `gorm:"size:128" json:"name" ui:"分组名称;req;list;search"`
	Sort     int    `json:"sort" ui:"排序;list"`
	Remark   string `gorm:"size:500" json:"remark" ui:"备注;list"`
}

type Device struct {
	Base
	Recycle
	Code      string     `gorm:"size:64;uniqueIndex" json:"code" ui:"设备编号;list;search;fixed;hint=留空自动生成，建好后不能改"`
	Name      string     `gorm:"size:128" json:"name" ui:"设备名称;req;list;search"`
	ProductID int64      `gorm:"index" json:"productId" ui:"产品;ref=product;req;list"`
	GroupID   int64      `gorm:"index" json:"groupId" ui:"分组;ref=device_group;list"`
	GatewayID int64      `gorm:"index" json:"gatewayId" ui:"所属网关;ref=device"`
	ChannelID int64      `gorm:"index" json:"channelId" ui:"采集通道;ref=channel;hint=由平台主动采集的设备才选"`
	SubAddr   string     `gorm:"size:64" json:"subAddr" ui:"子设备地址;hint=在同一个网关里不能重复；Modbus 设备填从站号"`
	Secret    string     `gorm:"size:500" json:"secret" ui:"设备密钥;secret;ro"`
	State     string     `gorm:"size:16;index" json:"state" ui:"状态;enum=device_state;ro;list;def=never"`
	Enabled   bool       `json:"enabled" ui:"启用;list;def=true"`
	LastSeen  *time.Time `gorm:"index" json:"lastSeen" ui:"最近上报;ro;list"`
	StateAt   *time.Time `json:"stateAt" ui:"状态变化时间;ro"`
	ActiveAt  *time.Time `json:"activeAt" ui:"激活时间;ro"`
	Node      string     `gorm:"size:128" json:"node" ui:"接入节点;ro"`
	IP        string     `gorm:"size:64" json:"ip" ui:"来源地址;ro"`
	Firmware  string     `gorm:"size:64" json:"firmware" ui:"固件版本;ro;list"`
	ICCID     string     `gorm:"size:32;index" json:"iccid" ui:"物联网卡 ICCID;search"`
	RSSI      int        `json:"rssi" ui:"信号强度;ro"`
	Lng       float64    `json:"lng" ui:"经度"`
	Lat       float64    `json:"lat" ui:"纬度"`
	Address   string     `gorm:"size:255" json:"address" ui:"安装位置;search"`
	Reported  JSON       `json:"reported" ui:"上报值;ro;type=json"`
	Desired   JSON       `json:"desired" ui:"期望值;ro;type=json"`
	Summary   JSON       `json:"summary" ui:"设备摘要;ro;type=json"`
	Config    JSON       `json:"config" ui:"接入参数;type=json;hint=覆盖产品上的同名参数"`
	Tags      string     `gorm:"size:255" json:"tags" ui:"标签;search"`
	Image     string     `gorm:"size:255" json:"image" ui:"图片;type=image"`
	Remark    string     `gorm:"size:500" json:"remark" ui:"备注;type=textarea"`
}

type DeviceEvent struct {
	ID        int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID  int64     `gorm:"index" json:"tenantId"`
	DeptID    int64     `json:"deptId"`
	DeviceID  int64     `gorm:"index:idx_dev_event" json:"deviceId" ui:"设备;ref=device;list"`
	Ident     string    `gorm:"size:64;index" json:"ident" ui:"事件标识;list;search"`
	Name      string    `gorm:"size:128" json:"name" ui:"事件名称;list;search;tr"`
	Level     string    `gorm:"size:16" json:"level" ui:"级别;enum=event_level;list"`
	Data      JSON      `json:"data" ui:"内容;type=json;list"`
	CreatedAt time.Time `gorm:"index:idx_dev_event" json:"createdAt" ui:"时间;list"`
}

// RawLog keeps recent raw messages of devices that have message logging switched on.
type RawLog struct {
	ID        int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID  int64     `gorm:"index" json:"tenantId"`
	DeviceID  int64     `gorm:"index:idx_raw" json:"deviceId"`
	Dir       string    `gorm:"size:8" json:"dir"` // up | down
	Transport string    `gorm:"size:16" json:"transport"`
	Topic     string    `gorm:"size:255" json:"topic"`
	Payload   Text      `json:"payload"`
	Hex       bool      `json:"hex"`
	Result    JSON      `json:"result"`
	Error     string    `gorm:"size:500" json:"error"`
	CreatedAt time.Time `gorm:"index:idx_raw" json:"createdAt"`
}

type Command struct {
	ID        int64      `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID  int64      `gorm:"index" json:"tenantId"`
	DeptID    int64      `json:"deptId"`
	No        string     `gorm:"size:40;uniqueIndex" json:"no" ui:"指令单号;list;search"`
	DeviceID  int64      `gorm:"index:idx_cmd_dev" json:"deviceId" ui:"设备;ref=device;list"`
	Kind      string     `gorm:"size:16" json:"kind" ui:"类型;enum=cmd_kind;list"`
	Ident     string     `gorm:"size:64" json:"ident" ui:"标识;list;search"`
	Params    JSON       `json:"params" ui:"参数;type=json;list"`
	Status    string     `gorm:"size:16;index" json:"status" ui:"状态;enum=cmd_status;list"`
	Source    string     `gorm:"size:16" json:"source" ui:"来源;enum=cmd_source;list"`
	Username  string     `gorm:"size:64" json:"username" ui:"操作人;list;search"`
	Ref       string     `gorm:"size:64" json:"ref" ui:"对方单号;search"`
	Tries     int        `json:"tries" ui:"下发次数;list"`
	TimeoutS  int        `json:"timeoutS" ui:"超时（秒）"`
	Result    JSON       `json:"result" ui:"设备回复;type=json"`
	Error     string     `gorm:"size:500" json:"error" ui:"失败原因;list;tr"`
	SentAt    *time.Time `json:"sentAt" ui:"下发时间"`
	DoneAt    *time.Time `json:"doneAt" ui:"完成时间;list"`
	CreatedAt time.Time  `gorm:"index:idx_cmd_dev" json:"createdAt" ui:"创建时间;list"`
}

// TSPoint is the history table used when no dedicated time-series database is configured.
type TSPoint struct {
	DeviceID int64     `gorm:"primaryKey;autoIncrement:false"`
	Ident    string    `gorm:"primaryKey;size:64"`
	TS       int64     `gorm:"primaryKey;autoIncrement:false"` // unix milliseconds
	Num      *float64  // numeric and boolean values
	Str      *string   `gorm:"size:1000"`
	At       time.Time `gorm:"index"`
}

// Channel is one access channel: a listener, or a connection that the platform opens to devices.
type Channel struct {
	Base
	Name      string `gorm:"size:128" json:"name" ui:"通道名称;req;list;search"`
	Kind      string `gorm:"size:32" json:"kind" ui:"通道类型;enum=channel_kind;list;req"`
	Addr      string `gorm:"size:255" json:"addr" ui:"地址;req;list;hint=监听填 :端口，主动连接填 地址:端口"`
	ProductID int64  `json:"productId" ui:"默认产品;ref=product;list"`
	Config    JSON   `json:"config" ui:"通道参数;type=secretjson"`
	Enabled   bool   `json:"enabled" ui:"启用;list;def=true"`
	State     string `gorm:"size:16" json:"state" ui:"运行状态;enum=run_state;ro;list"`
	Error     string `gorm:"size:500" json:"error" ui:"错误;ro;list;tr"`
	Conns     int    `json:"conns" ui:"连接数;ro;list"`
	Remark    string `gorm:"size:500" json:"remark" ui:"备注"`
}

// PollPoint maps one register / node / tag to a property. It belongs to a product (template) or to one device.
type PollPoint struct {
	Base
	RetiredAt RetiredTime `gorm:"index" json:"-"`
	ProductID int64       `gorm:"index" json:"productId" ui:"产品;ref=product;list"`
	DeviceID  int64       `gorm:"index" json:"deviceId" ui:"设备;ref=device;hint=只对这一台设备生效；留空对产品下所有设备生效"`
	Ident     string      `gorm:"size:64" json:"ident" ui:"物模型标识;req;list;search"`
	Slave     int         `json:"slave" ui:"从站号;list;hint=0 表示用设备上的子设备地址"`
	Addr      string      `gorm:"size:255" json:"addr" ui:"地址;req;list;hint=例如 hr:0（保持寄存器）、ir:10（输入寄存器）、coil:3（线圈）、di:5（离散输入）"`
	DataType  string      `gorm:"size:16" json:"dataType" ui:"数据类型;enum=point_type;list;def=uint16"`
	ByteOrder string      `gorm:"size:8" json:"byteOrder" ui:"字节序;enum=byte_order;list;def=ABCD"`
	Bit       int         `json:"bit" ui:"取位;def=-1;hint=-1 表示不取位"`
	Len       int         `json:"len" ui:"长度;hint=字符串占几个寄存器"`
	Scale     float64     `json:"scale" ui:"缩放;list;def=1"`
	Offset    float64     `json:"offset" ui:"偏移;list"`
	PeriodS   int         `json:"periodS" ui:"采集周期（秒）;list;def=30"`
	Writable  bool        `json:"writable" ui:"可写;list"`
	OnChange  bool        `json:"onChange" ui:"变化才上报"`
	Deadband  float64     `json:"deadband" ui:"死区;hint=变化小于这个值不上报"`
	Enabled   bool        `json:"enabled" ui:"启用;list;def=true"`
	Remark    string      `gorm:"size:255" json:"remark" ui:"说明;list"`
}

func (Category) TableName() string    { return "iot_category" }
func (Product) TableName() string     { return "iot_product" }
func (Script) TableName() string      { return "iot_script" }
func (DeviceGroup) TableName() string { return "iot_device_group" }
func (Device) TableName() string      { return "iot_device" }
func (DeviceEvent) TableName() string { return "iot_device_event" }
func (RawLog) TableName() string      { return "iot_raw_log" }
func (Command) TableName() string     { return "iot_command" }
func (TSPoint) TableName() string     { return "iot_ts" }
func (Channel) TableName() string     { return "iot_channel" }
func (PollPoint) TableName() string   { return "iot_poll_point" }

// TSLItem belongs to one tenant and contains one validated reusable definition.
type TSLItem struct {
	ID        int64  `gorm:"primaryKey"`
	TenantID  int64  `gorm:"uniqueIndex:idx_tsl_item"`
	Kind      string `gorm:"size:20;uniqueIndex:idx_tsl_item"`
	Ident     string `gorm:"size:64;uniqueIndex:idx_tsl_item"`
	OwnerID   int64
	Spec      JSON
	CreatedAt time.Time
}

func (TSLItem) TableName() string { return "iot_tsl_item" }
