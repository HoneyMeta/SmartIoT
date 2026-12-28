// Package rule runs automations: scenes (as a form or as a drawn flow) and device alerts.
package rule

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"smartiot/internal/core"
	"smartiot/internal/expr"
	"smartiot/internal/notify"
	"smartiot/internal/web"
)

// Msg is what flows through a scene: kind, device, props, event, data, at, vars.
type Msg map[string]any

func (m Msg) sub(k string) map[string]any { x, _ := m[k].(map[string]any); return x }

// clone copies the message deep enough that branches do not see each other's changes.
func (m Msg) clone() Msg {
	out := make(Msg, len(m))
	for k, v := range m {
		if x, ok := v.(map[string]any); ok {
			c := make(map[string]any, len(x))
			for a, b := range x {
				c[a] = b
			}
			v = c
		}
		out[k] = v
	}
	return out
}

// Cond is one condition.
type Cond struct {
	Type   string `json:"type"`   // prop (default) | event | state | time | expr | var
	Device int64  `json:"device"` // 0 = the device that caused the run
	Prop   string `json:"prop"`   // property, event parameter or variable
	Op     string `json:"op"`     // > >= < <= == != between outside contains in changed
	Value  any    `json:"value"`
	Value2 any    `json:"value2"`
	State  string `json:"state"` // online | offline
	From   string `json:"from"`  // 08:00
	To     string `json:"to"`
	Days   []int  `json:"days"` // 1 = Monday … 7 = Sunday
	Expr   string `json:"expr"`

	ex       *expr.Expr
	from, to int
}

// Group combines conditions.
type Group struct {
	Match string `json:"match"` // all (default) | any
	Items []Cond `json:"items"`
}

var opNames = map[string]string{">": ">", ">=": "≥", "<": "<", "<=": "≤", "==": "=", "!=": "≠", "between": "在范围内", "outside": "超出范围", "contains": "包含", "in": "属于", "changed": "有变化"}

func clock(s string) (int, error) {
	t, err := time.Parse("15:04", strings.TrimSpace(s))
	if err != nil {
		return 0, web.Bad("时间“%s”不对，要写成 08:00 这样", s)
	}
	return t.Hour()*60 + t.Minute(), nil
}

// compile checks the conditions once, so that mistakes show when a rule is saved and not when it runs.
func (g *Group) compile() error {
	if g.Match != "" && g.Match != "all" && g.Match != "any" {
		return web.Bad("条件的组合方式不对：%s", g.Match)
	}
	for i := range g.Items {
		c := &g.Items[i]
		switch c.Type {
		case "", "prop", "event", "var":
			if c.Prop == "" {
				return web.Bad("有条件还没选属性")
			}
			if opNames[c.Op] == "" {
				return web.Bad("条件的比较方式不对：%s", c.Op)
			}
			if c.Op != "changed" && c.Value == nil {
				return web.Bad("条件 %s 还没填比较值", c.Prop)
			}
			if (c.Op == "between" || c.Op == "outside") && c.Value2 == nil {
				return web.Bad("条件 %s 要填两个值", c.Prop)
			}
		case "state":
			if c.State != "online" && c.State != "offline" {
				return web.Bad("设备状态条件不对")
			}
		case "time":
			var err error
			if c.From == "" && c.To == "" && len(c.Days) == 0 {
				return web.Bad("时间条件还没填")
			}
			c.from, c.to = 0, 24*60
			if c.From != "" {
				if c.from, err = clock(c.From); err != nil {
					return err
				}
			}
			if c.To != "" {
				if c.to, err = clock(c.To); err != nil {
					return err
				}
			}
			for _, d := range c.Days {
				if d < 1 || d > 7 {
					return web.Bad("星期要在 1 到 7 之间")
				}
			}
		case "expr":
			e, err := expr.Parse(c.Expr)
			if err != nil {
				return web.Bad("表达式不对：%s", err.Error())
			}
			c.ex = e
		default:
			return web.Bad("条件类型不对：%s", c.Type)
		}
	}
	return nil
}

// props lists the properties of the trigger device that the conditions look at.
func (g *Group) props() []string {
	var out []string
	for _, c := range g.Items {
		if (c.Type == "" || c.Type == "prop") && c.Device == 0 {
			out = append(out, c.Prop)
		}
		if c.ex != nil {
			out = append(out, c.ex.Vars()...)
		}
	}
	return out
}

// env is what conditions can look at.
type env struct {
	c       *core.Core
	tenant  int64
	dev     *core.Device
	msg     Msg
	changed map[string]any
	now     time.Time
}

func (e *env) device(id int64) *core.Device {
	if id == 0 || e.dev != nil && e.dev.ID == id {
		return e.dev
	}
	d, err := e.c.ByID(id)
	if err != nil || d.TenantID != e.tenant {
		return nil
	}
	return d
}

func (e *env) prop(d *core.Device, name string) (any, bool) {
	if d == e.dev {
		if v, ok := e.msg.sub("props")[name]; ok {
			return v, true
		}
	}
	if d == nil {
		return nil, false
	}
	return d.Get(name)
}

func (e *env) lookup(name string) (any, bool) {
	for _, k := range []string{"vars", "data"} {
		if v, ok := e.msg.sub(k)[name]; ok {
			return v, true
		}
	}
	return e.prop(e.dev, name)
}

func compare(op string, v, a, b any) (bool, error) {
	switch op {
	case "between", "outside":
		lo, err := expr.Compare(">=", v, a)
		if err != nil {
			return false, err
		}
		hi, err := expr.Compare("<=", v, b)
		if err != nil {
			return false, err
		}
		return (lo && hi) == (op == "between"), nil
	case "contains":
		return strings.Contains(notify.Text(v), notify.Text(a)), nil
	case "in":
		l, ok := a.([]any)
		if !ok {
			for _, s := range strings.FieldsFunc(notify.Text(a), func(r rune) bool { return r == ',' || r == '，' }) {
				l = append(l, strings.TrimSpace(s))
			}
		}
		for _, x := range l {
			if ok, err := expr.Compare("==", v, x); err == nil && ok {
				return true, nil
			}
		}
		return false, nil
	}
	return expr.Compare(op, v, a)
}

// eval checks one condition. known is false while a value it needs has never been reported.
func (c *Cond) eval(e *env) (hit, known bool, text string) {
	switch c.Type {
	case "state":
		d := e.device(c.Device)
		if d == nil {
			return false, false, ""
		}
		on := d.State() == "online"
		return on == (c.State == "online"), true, d.Name() + map[bool]string{true: " 在线", false: " 离线"}[on]
	case "time":
		m := e.now.Hour()*60 + e.now.Minute()
		day := (int(e.now.Weekday())+6)%7 + 1
		in := m >= c.from && m < c.to
		if c.from > c.to { // over midnight
			in = m >= c.from || m < c.to
			if m < c.to {
				day = (day+5)%7 + 1 // the early hours belong to the day before
			}
		}
		return in && (len(c.Days) == 0 || slices.Contains(c.Days, day)), true, e.now.Format("15:04")
	case "expr":
		ok, err := c.ex.True(e.lookup)
		if err != nil {
			return false, false, ""
		}
		return ok, true, c.Expr
	}
	var v any
	var ok bool
	d := e.device(c.Device)
	switch c.Type {
	case "event":
		v, ok = e.msg.sub("data")[c.Prop]
	case "var":
		v, ok = e.msg.sub("vars")[c.Prop]
	default:
		v, ok = e.prop(d, c.Prop)
	}
	if !ok {
		return false, false, ""
	}
	if c.Op == "changed" {
		_, hit = e.changed[c.Prop]
		return hit, true, describe(d, c, v)
	}
	hit, err := compare(c.Op, v, c.Value, c.Value2)
	return hit, err == nil, describe(d, c, v)
}

// describe writes a condition with its current value: 温度 86 °C（> 80）.
func describe(d *core.Device, c *Cond, v any) string {
	name, unit, val := c.Prop, "", notify.Text(v)
	if c.Type != "event" && c.Type != "var" && d != nil {
		if p := d.P().TSL.Prop(c.Prop); p != nil {
			name = p.Name
			if p.Unit != "" {
				unit = " " + p.Unit
			}
			val = p.Show(v)
		}
	}
	lim := ""
	switch c.Op {
	case "changed":
		return name + " " + val + unit
	case "between", "outside":
		lim = fmt.Sprintf("%s %s～%s", opNames[c.Op], notify.Text(c.Value), notify.Text(c.Value2))
	default:
		lim = opNames[c.Op] + " " + notify.Text(c.Value)
	}
	return fmt.Sprintf("%s %s%s（%s）", name, val, unit, lim)
}

// eval checks the group. text explains the conditions that are met.
func (g *Group) eval(e *env) (hit, known bool, text string) {
	if len(g.Items) == 0 {
		return true, true, ""
	}
	any := g.Match == "any"
	var texts []string
	all, one, unknown := true, false, false
	for i := range g.Items {
		h, k, t := g.Items[i].eval(e)
		if !k {
			unknown = true
			all = false
			continue
		}
		if h {
			one = true
			if t != "" {
				texts = append(texts, t)
			}
		} else {
			all = false
		}
	}
	text = strings.Join(texts, "；")
	if any {
		return one, one || !unknown, text
	}
	if unknown {
		// One condition that is certainly not met decides the whole group.
		for i := range g.Items {
			if h, k, _ := g.Items[i].eval(e); k && !h {
				return false, true, ""
			}
		}
		return false, false, ""
	}
	return all, true, text
}

func parse[T any](doc []byte, v *T) error {
	if len(doc) == 0 || string(doc) == "null" {
		return nil
	}
	if err := json.Unmarshal(doc, v); err != nil {
		return web.Bad("内容格式不对：%s", err.Error())
	}
	return nil
}
