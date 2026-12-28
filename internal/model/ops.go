package model

import "time"

// ───────────── rules, alerts, notification, bridge ─────────────

// Scene is an automation. Mode "form" uses Triggers/Conds/Actions; mode "flow" uses the Graph drawn in the visual editor.
type Scene struct {
	Base
	Recycle
	Name     string     `gorm:"size:128" json:"name" ui:"场景名称;req;list;search"`
	Mode     string     `gorm:"size:16" json:"mode" ui:"编辑方式;enum=scene_mode;list;def=form"`
	Triggers JSON       `json:"triggers" ui:"触发条件;type=json"`
	Conds    JSON       `json:"conds" ui:"执行条件;type=json"`
	Actions  JSON       `json:"actions" ui:"执行动作;type=json"`
	Graph    JSON       `json:"graph" ui:"流程图;type=json"`
	SilentS  int        `json:"silentS" ui:"静默时间（秒）;hint=触发一次后，这段时间内不再触发"`
	Enabled  bool       `json:"enabled" ui:"启用;list;def=true"`
	Runs     int64      `json:"runs" ui:"执行次数;ro;list"`
	LastAt   *time.Time `json:"lastAt" ui:"上次执行;ro;list"`
	Remark   string     `gorm:"size:500" json:"remark" ui:"备注;list"`
}

type SceneLog struct {
	ID        int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID  int64     `gorm:"index" json:"tenantId"`
	SceneID   int64     `gorm:"index" json:"sceneId" ui:"场景;ref=scene;list"`
	DeviceID  int64     `json:"deviceId" ui:"触发设备;ref=device;list"`
	Reason    string    `gorm:"size:500" json:"reason" ui:"触发原因;list;search;tr"`
	OK        bool      `json:"ok" ui:"成功;list"`
	Steps     JSON      `json:"steps" ui:"执行过程;type=json;tr"`
	CreatedAt time.Time `gorm:"index" json:"createdAt" ui:"时间;list"`
}

type AlertRule struct {
	Base
	Name        string `gorm:"size:128" json:"name" ui:"告警名称;req;list;search"`
	Level       string `gorm:"size:16" json:"level" ui:"级别;enum=alert_level;list;req;def=warn"`
	ProductID   int64  `gorm:"index" json:"productId" ui:"产品;ref=product;req;list"`
	Devices     JSON   `json:"devices" ui:"指定设备;type=refs;ref=device;hint=留空对产品下所有设备生效"`
	Trigger     JSON   `json:"trigger" ui:"触发条件;type=json"`
	ForS        int    `json:"forS" ui:"持续多久才告警（秒）"`
	Recover     JSON   `json:"recover" ui:"恢复条件;type=json;hint=留空：触发条件不再满足就算恢复"`
	Notify      JSON   `json:"notify" ui:"通知方式;type=refs;ref=notify_template"`
	Users       JSON   `json:"users" ui:"通知人;type=refs;ref=user"`
	DeviceUsers JSON   `json:"deviceUsers" ui:"设备通知人;type=json"`
	OpenLimit   int    `gorm:"not null;default:0" json:"openLimit" ui:"暂停重复提醒的未处理数;def=0;hint=本规则未处理告警达到该值时暂停重复提醒，0 表示不限"`
	RepeatLimit int    `gorm:"not null;default:0" json:"repeatLimit" ui:"最多重复提醒次数;def=0;hint=不含首次、恢复和升级通知，0 表示不限次数"`
	RepeatS     int    `json:"repeatS" ui:"未处理时重复通知间隔（秒）;hint=0 表示只通知一次"`
	UpgradeS    int    `json:"upgradeS" ui:"多久没处理就升级（秒）;hint=0 表示不升级"`
	UpUsers     JSON   `json:"upUsers" ui:"升级通知人;type=refs;ref=user"`
	SceneIDs    JSON   `json:"sceneIds" ui:"同时执行场景;type=refs;ref=scene"`
	Enabled     bool   `json:"enabled" ui:"启用;list;def=true"`
	Remark      string `gorm:"size:500" json:"remark" ui:"备注"`
}

type Alert struct {
	ID          int64      `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID    int64      `gorm:"index" json:"tenantId"`
	DeptID      int64      `json:"deptId"`
	RuleID      int64      `gorm:"index:idx_alert" json:"ruleId" ui:"告警规则;ref=alert_rule"`
	DeviceID    int64      `gorm:"index:idx_alert" json:"deviceId" ui:"设备;ref=device;list"`
	Name        string     `gorm:"size:128" json:"name" ui:"告警名称;list;search"`
	Level       string     `gorm:"size:16;index" json:"level" ui:"级别;enum=alert_level;list"`
	Detail      string     `gorm:"size:500" json:"detail" ui:"内容;list;search;tr"`
	Data        JSON       `json:"data" ui:"触发时的数据;type=json"`
	Status      string     `gorm:"size:16;index" json:"status" ui:"处理状态;enum=alert_status;list"`
	Count       int        `json:"count" ui:"次数;list"`
	Upgraded    bool       `json:"upgraded" ui:"已升级"`
	RepeatCount int        `gorm:"not null;default:0" json:"repeatCount" ui:"已重复提醒次数;ro"`
	NotifiedAt  *time.Time `json:"notifiedAt"`
	RecoverAt   *time.Time `json:"recoverAt" ui:"恢复时间;list"`
	Handler     string     `gorm:"size:64" json:"handler" ui:"处理人;list;search"`
	HandledAt   *time.Time `json:"handledAt" ui:"处理时间"`
	Result      string     `gorm:"size:500" json:"result" ui:"处理结果"`
	CreatedAt   time.Time  `gorm:"index" json:"createdAt" ui:"发生时间;list"`
	UpdatedAt   time.Time  `json:"updatedAt"`
}

// NotifyChannel holds the account of one provider: e-mail, chat robots, webhook …
type NotifyChannel struct {
	Base
	Name    string `gorm:"size:128" json:"name" ui:"渠道名称;req;list;search"`
	Kind    string `gorm:"size:32" json:"kind" ui:"渠道类型;enum=notify_kind;list;req"`
	Config  JSON   `json:"config" ui:"账号参数;type=secretjson"`
	Enabled bool   `json:"enabled" ui:"启用;list;def=true"`
	Remark  string `gorm:"size:500" json:"remark" ui:"备注;list"`
}

type NotifyTemplate struct {
	Base
	Name      string `gorm:"size:128" json:"name" ui:"模板名称;req;list;search"`
	ChannelID int64  `gorm:"index" json:"channelId" ui:"通知渠道;ref=notify_channel;req;list"`
	Biz       string `gorm:"size:32" json:"biz" ui:"用途;enum=notify_biz;list;def=alert"`
	Title     string `gorm:"size:200" json:"title" ui:"标题;hint=可用 ${device}、${alert}、${level}、${time}、${detail} 等变量"`
	Content   Text   `json:"content" ui:"内容;type=textarea"`
	ExtID     string `gorm:"size:128" json:"-"`
	Params    JSON   `json:"-"`
	Extra     string `gorm:"size:500" json:"extra" ui:"固定接收人;hint=邮箱或成员账号，多个用逗号隔开"`
	Enabled   bool   `json:"enabled" ui:"启用;list;def=true"`
}

type NotifyLog struct {
	ID         int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID   int64     `gorm:"index" json:"tenantId"`
	ChannelID  int64     `json:"channelId" ui:"渠道;ref=notify_channel;list"`
	TemplateID int64     `json:"templateId" ui:"模板;ref=notify_template;list"`
	To         string    `gorm:"size:255" json:"to" ui:"接收人;list;search"`
	Title      string    `gorm:"size:200" json:"title" ui:"标题;list;search;tr"`
	Content    Text      `json:"content" ui:"内容"`
	OK         bool      `json:"ok" ui:"成功;list"`
	Result     string    `gorm:"size:500" json:"result" ui:"返回结果;list;tr"`
	CreatedAt  time.Time `gorm:"index" json:"createdAt" ui:"时间;list"`
}

func (Scene) TableName() string          { return "iot_scene" }
func (SceneLog) TableName() string       { return "iot_scene_log" }
func (AlertRule) TableName() string      { return "iot_alert_rule" }
func (Alert) TableName() string          { return "iot_alert" }
func (NotifyChannel) TableName() string  { return "iot_notify_channel" }
func (NotifyTemplate) TableName() string { return "iot_notify_template" }
func (NotifyLog) TableName() string      { return "iot_notify_log" }

// All lists every table for schema creation.
func All() []any {
	return []any{
		&Tenant{}, &Dept{}, &User{}, &Role{}, &Session{}, &APIKey{}, &Dict{}, &Setting{}, &OpLog{}, &Notice{}, &Message{}, &File{}, &Job{}, &Lease{}, &Schema{},
		&Category{}, &Product{}, &TSLItem{}, &Script{}, &DeviceGroup{}, &Device{}, &HistoryRemoval{}, &DeviceEvent{}, &RawLog{}, &Command{}, &TSPoint{},
		&Channel{}, &PollPoint{},
		&Scene{}, &SceneLog{}, &AlertRule{}, &Alert{}, &NotifyChannel{}, &NotifyTemplate{}, &NotifyLog{},
	}
}
