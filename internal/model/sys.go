package model

import "time"

// ───────────── tenants, organisation, accounts ─────────────

type Tenant struct {
	ID        int64      `gorm:"primaryKey;autoIncrement" json:"id"`
	Code      string     `gorm:"size:64;uniqueIndex" json:"code"`
	Name      string     `gorm:"size:128" json:"name"`
	Contact   string     `gorm:"size:64" json:"contact" ui:"联系人;list"`
	Phone     string     `gorm:"size:32" json:"phone" ui:"联系电话;list"`
	ExpireAt  *time.Time `json:"expireAt" ui:"到期时间;list"`
	Enabled   bool       `json:"enabled" ui:"启用;list;def=true"`
	Title     string     `gorm:"size:128" json:"title"`
	Logo      string     `gorm:"size:255" json:"logo" ui:"标志图片;type=image"`
	Remark    string     `gorm:"size:500" json:"remark" ui:"备注;type=textarea"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
}

type Dept struct {
	Base
	ParentID int64  `gorm:"index" json:"parentId" ui:"上级部门;ref=dept"`
	Name     string `gorm:"size:128" json:"name" ui:"部门名称;req;list;search"`
	Leader   string `gorm:"size:64" json:"leader" ui:"负责人;list"`
	Phone    string `gorm:"size:32" json:"phone" ui:"联系电话;list"`
	Sort     int    `json:"sort" ui:"排序;list"`
	Enabled  bool   `json:"enabled" ui:"启用;list;def=true"`
}

type User struct {
	Base
	Username  string     `gorm:"size:64;uniqueIndex" json:"username" ui:"账号;req;list;search;fixed"`
	Name      string     `gorm:"size:64" json:"name" ui:"姓名;req;list;search"`
	Password  string     `gorm:"size:128" json:"-"`
	Phone     string     `gorm:"size:32;index" json:"phone" ui:"手机号;list;search"`
	Email     string     `gorm:"size:128" json:"email" ui:"邮箱;list"`
	Avatar    string     `gorm:"size:255" json:"avatar" ui:"头像;type=image"`
	Roles     JSON       `json:"roles" ui:"角色;type=refs;ref=role;list"`
	Enabled   bool       `json:"enabled" ui:"启用;list;def=true"`
	Lang      string     `gorm:"size:16" json:"lang" ui:"界面语言;enum=lang"`
	LastLogin *time.Time `json:"lastLogin" ui:"最近登录;ro;list"`
	LastIP    string     `gorm:"size:64" json:"lastIp" ui:"最近登录地址;ro"`
	PwdAt     *time.Time `json:"pwdAt" ui:"改密时间;ro"`
	Remark    string     `gorm:"size:500" json:"remark" ui:"备注;type=textarea"`
}

type Role struct {
	Base
	Code    string `gorm:"size:64;index" json:"code" ui:"角色编码;req;list;search"`
	Name    string `gorm:"size:64" json:"name" ui:"角色名称;req;list;search"`
	Perms   JSON   `json:"perms" ui:"功能权限;type=perms"`
	Scope   string `gorm:"size:16" json:"scope" ui:"数据范围;enum=scope;list;def=all"`
	Depts   JSON   `json:"depts" ui:"指定部门;type=refs;ref=dept;hint=数据范围选“指定部门”时生效"`
	Enabled bool   `json:"enabled" ui:"启用;list;def=true"`
	Remark  string `gorm:"size:500" json:"remark" ui:"备注;list;type=textarea"`
}

type Session struct {
	ID        int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	Hash      string    `gorm:"size:64;uniqueIndex" json:"-"`
	UserID    int64     `gorm:"index" json:"userId"`
	TenantID  int64     `gorm:"index" json:"tenantId"`
	Username  string    `gorm:"size:64" json:"username"`
	Client    string    `gorm:"size:32" json:"client"` // web | app | mini
	IP        string    `gorm:"size:64" json:"ip"`
	Agent     string    `gorm:"size:255" json:"agent"`
	SeenAt    time.Time `json:"seenAt"`
	ExpireAt  time.Time `gorm:"index" json:"expireAt"`
	CreatedAt time.Time `json:"createdAt"`
}

type APIKey struct {
	Base
	Name     string     `gorm:"size:128" json:"name" ui:"名称;req;list;search"`
	AppID    string     `gorm:"size:64;uniqueIndex" json:"appId" ui:"AppID;ro;list"`
	Hash     string     `gorm:"size:64" json:"-"`
	Perms    JSON       `json:"perms" ui:"功能权限;type=perms"`
	IPs      string     `gorm:"size:500" json:"ips" ui:"来源地址白名单;hint=多个用逗号隔开，留空不限"`
	Rate     int        `json:"rate" ui:"每分钟调用上限;hint=0 表示不限"`
	ExpireAt *time.Time `json:"expireAt" ui:"到期时间;list"`
	Enabled  bool       `json:"enabled" ui:"启用;list;def=true"`
	LastUsed *time.Time `json:"lastUsed" ui:"最近调用;ro;list"`
}

type Dict struct {
	Base
	Type    string `gorm:"size:64;index" json:"type" ui:"字典类型;req;list;search"`
	Value   string `gorm:"size:128" json:"value" ui:"字典值;req;list;search"`
	Label   string `gorm:"size:128" json:"label" ui:"显示名称;req;list;search"`
	Color   string `gorm:"size:32" json:"color" ui:"颜色;type=color"`
	Sort    int    `json:"sort" ui:"排序;list"`
	Enabled bool   `json:"enabled" ui:"启用;list;def=true"`
	Remark  string `gorm:"size:500" json:"remark" ui:"备注"`
}

type Setting struct {
	ID        int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID  int64     `gorm:"uniqueIndex:idx_setting" json:"tenantId"`
	Key       string    `gorm:"size:64;uniqueIndex:idx_setting" json:"key"`
	Value     Text      `json:"value"`
	UpdatedBy string    `gorm:"size:64" json:"updatedBy"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type OpLog struct {
	ID        int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID  int64     `gorm:"index" json:"tenantId"`
	DeptID    int64     `json:"deptId"`
	Username  string    `gorm:"size:64;index" json:"username" ui:"操作人;list;search"`
	Kind      string    `gorm:"size:16;index" json:"kind" ui:"类型;enum=log_kind;list"`
	Entity    string    `gorm:"size:64;index" json:"entity" ui:"对象;list"`
	RowID     int64     `json:"rowId" ui:"记录号;list"`
	Title     string    `gorm:"size:255" json:"title" ui:"内容;list;search;tr"`
	Detail    JSON      `json:"detail" ui:"改动明细;type=json"`
	IP        string    `gorm:"size:64" json:"ip" ui:"来源地址;list"`
	OK        bool      `json:"ok" ui:"成功;list"`
	CreatedAt time.Time `gorm:"index" json:"createdAt" ui:"时间;list"`
}

type Notice struct {
	Base
	Title   string     `gorm:"size:200" json:"title" ui:"标题;req;list;search"`
	Kind    string     `gorm:"size:16" json:"kind" ui:"类型;enum=notice_kind;list;def=notice"`
	Content Text       `json:"content" ui:"内容;req;type=textarea"`
	Pinned  bool       `json:"pinned" ui:"置顶;list"`
	StartAt *time.Time `json:"startAt" ui:"开始显示"`
	EndAt   *time.Time `json:"endAt" ui:"结束显示"`
	Enabled bool       `json:"enabled" ui:"发布;list;def=true"`
}

// Message is a personal in-app message.
type Message struct {
	ID        int64      `gorm:"primaryKey;autoIncrement" json:"id"`
	TenantID  int64      `gorm:"index" json:"tenantId"`
	UserID    int64      `gorm:"index:idx_msg_user" json:"userId"`
	Title     string     `gorm:"size:200" json:"title"`
	Content   Text       `json:"content"`
	Kind      string     `gorm:"size:16" json:"kind"`
	Link      string     `gorm:"size:255" json:"link"`
	ReadAt    *time.Time `gorm:"index:idx_msg_user" json:"readAt"`
	CreatedAt time.Time  `gorm:"index" json:"createdAt"`
}

type File struct {
	Base
	Name   string `gorm:"size:255" json:"name" ui:"文件名;ro;list;search"`
	Path   string `gorm:"size:255" json:"path"`
	Store  string `gorm:"size:16" json:"store" ui:"存储位置;ro;list"` // local | s3
	Size   int64  `json:"size" ui:"大小;ro;list;type=size"`
	Mime   string `gorm:"size:128" json:"mime" ui:"类型;ro;list"`
	Hash   string `gorm:"size:64" json:"hash"`
	Public bool   `json:"public" ui:"公开;list"`
}

// Job is a scheduled task.
type Job struct {
	Base
	Name    string     `gorm:"size:128" json:"name" ui:"任务名称;req;list;search"`
	Kind    string     `gorm:"size:32" json:"kind" ui:"任务类型;enum=job_kind;list;req"`
	Cron    string     `gorm:"size:64" json:"cron" ui:"执行时间;req;list;type=cron"`
	Params  JSON       `json:"params" ui:"参数;type=json"`
	Enabled bool       `json:"enabled" ui:"启用;list;def=true"`
	LastAt  *time.Time `json:"lastAt" ui:"上次执行;ro;list"`
	LastOK  bool       `json:"lastOk" ui:"上次成功;ro;list"`
	LastMsg string     `gorm:"size:500" json:"lastMsg" ui:"上次结果;ro;list;tr"`
}

// Lease elects the node that runs the scheduled work.
type Lease struct {
	Name     string    `gorm:"primaryKey;size:64" json:"name"`
	Node     string    `gorm:"size:128" json:"node"`
	ExpireAt time.Time `json:"expireAt"`
}

// Schema records applied data migrations.
type Schema struct {
	Version   int       `gorm:"primaryKey;autoIncrement:false" json:"version"`
	Name      string    `gorm:"size:128" json:"name"`
	CreatedAt time.Time `json:"createdAt"`
}

func (Tenant) TableName() string  { return "sys_tenant" }
func (Dept) TableName() string    { return "sys_dept" }
func (User) TableName() string    { return "sys_user" }
func (Role) TableName() string    { return "sys_role" }
func (Session) TableName() string { return "sys_session" }

func (APIKey) TableName() string  { return "sys_api_key" }
func (Dict) TableName() string    { return "sys_dict" }
func (Setting) TableName() string { return "sys_setting" }
func (OpLog) TableName() string   { return "sys_op_log" }
func (Notice) TableName() string  { return "sys_notice" }
func (Message) TableName() string { return "sys_message" }
func (File) TableName() string    { return "sys_file" }
func (Job) TableName() string     { return "sys_job" }
func (Lease) TableName() string   { return "sys_lease" }
func (Schema) TableName() string  { return "sys_schema" }
