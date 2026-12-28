package core

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"smartiot/internal/model"
	"smartiot/internal/web"
)

// TSL is the thing model of a product.
type TSL struct {
	Properties []Prop    `json:"properties"`
	Services   []Service `json:"services"`
	Events     []Event   `json:"events"`

	props map[string]*Prop
	svcs  map[string]*Service
	evs   map[string]*Event
}

type Prop struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	NameEn   string            `json:"nameEn,omitempty"`
	Type     string            `json:"type"` // int float bool enum text object array time
	Unit     string            `json:"unit,omitempty"`
	Min      *float64          `json:"min,omitempty"`
	Max      *float64          `json:"max,omitempty"`
	Step     *float64          `json:"step,omitempty"`
	Digits   *int              `json:"digits,omitempty"`
	Enum     map[string]string `json:"enum,omitempty"`
	TrueName string            `json:"trueName,omitempty"`
	FalsName string            `json:"falseName,omitempty"`
	MaxLen   int               `json:"maxLen,omitempty"`
	Fields   []Prop            `json:"fields,omitempty"` // object members
	Item     *Prop             `json:"item,omitempty"`   // array element
	Write    bool              `json:"write,omitempty"`
	History  *bool             `json:"history,omitempty"` // default true
	Chart    bool              `json:"chart,omitempty"`   // shown as a curve on the device page
	Monitor  bool              `json:"monitor,omitempty"` // shown first on the device page
	Formula  string            `json:"formula,omitempty"` // computed from other properties, e.g. (voltage*current)/1000
	Icon     string            `json:"icon,omitempty"`
	Desc     string            `json:"desc,omitempty"`
	Optional bool              `json:"optional,omitempty"` // input of a service that may be left out
	Sort     int               `json:"sort,omitempty"`
}

// Keep reports whether the property goes into the history.
func (p *Prop) Keep() bool { return p.History == nil || *p.History }

type Service struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	NameEn string `json:"nameEn,omitempty"`
	Input  []Prop `json:"input,omitempty"`
	Output []Prop `json:"output,omitempty"`
	Async  bool   `json:"async,omitempty"`
	Danger bool   `json:"danger,omitempty"` // the pages ask for confirmation
	Desc   string `json:"desc,omitempty"`
}

type Event struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	NameEn string `json:"nameEn,omitempty"`
	Level  string `json:"level"`
	Output []Prop `json:"output,omitempty"`
	Desc   string `json:"desc,omitempty"`
}

var identRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

var propTypes = map[string]bool{"int": true, "float": true, "bool": true, "enum": true, "text": true, "object": true, "array": true, "time": true}

// ParseTSL decodes and checks a thing model.
func ParseTSL(doc model.JSON) (*TSL, error) {
	t := &TSL{}
	if err := doc.To(t); err != nil {
		return nil, web.Bad("物模型格式不对：%s", err.Error())
	}
	return t, t.build()
}

func (t *TSL) build() error {
	t.props, t.svcs, t.evs = map[string]*Prop{}, map[string]*Service{}, map[string]*Event{}
	seen := map[string]bool{}
	id := func(s, name string) error {
		if !identRe.MatchString(s) {
			return web.Bad("标识“%s”不对：要以字母或下划线开头，只能有字母、数字、下划线", s)
		}
		if seen[s] {
			return web.Bad("标识“%s”重复", s)
		}
		if strings.TrimSpace(name) == "" {
			return web.Bad("“%s”还没填名称", s)
		}
		seen[s] = true
		return nil
	}
	for i := range t.Properties {
		p := &t.Properties[i]
		if err := id(p.ID, p.Name); err != nil {
			return err
		}
		if err := p.check(0); err != nil {
			return err
		}
		t.props[p.ID] = p
	}
	for i := range t.Services {
		s := &t.Services[i]
		if err := checkEnglish(s.ID, s.NameEn); err != nil {
			return err
		}
		if err := id(s.ID, s.Name); err != nil {
			return err
		}
		if err := checkAll(append(append([]Prop{}, s.Input...), s.Output...)); err != nil {
			return err
		}
		t.svcs[s.ID] = s
	}
	for i := range t.Events {
		e := &t.Events[i]
		if err := checkEnglish(e.ID, e.NameEn); err != nil {
			return err
		}
		if err := id(e.ID, e.Name); err != nil {
			return err
		}
		if !model.EnumHas("event_level", e.Level) {
			e.Level = "info"
		}
		if err := checkAll(e.Output); err != nil {
			return err
		}
		t.evs[e.ID] = e
	}
	return nil
}

func checkAll(l []Prop) error {
	for i := range l {
		if !identRe.MatchString(l[i].ID) {
			return web.Bad("标识“%s”不对：要以字母或下划线开头，只能有字母、数字、下划线", l[i].ID)
		}
		if err := l[i].check(1); err != nil {
			return err
		}
	}
	return nil
}

func checkEnglish(id, name string) error {
	if utf8.RuneCountInString(name) > 128 || strings.ContainsAny(name, "\n\r\x00") {
		return web.Bad("“%s”的英文名称须为一行，最多 128 个字符", id)
	}
	return nil
}

func (p *Prop) check(depth int) error {
	if err := checkEnglish(p.ID, p.NameEn); err != nil {
		return err
	}
	if !propTypes[p.Type] {
		return web.Bad("“%s”的数据类型不对：%s", p.ID, p.Type)
	}
	if p.Min != nil && p.Max != nil && *p.Min > *p.Max {
		return web.Bad("“%s”的最小值比最大值大", p.ID)
	}
	if p.Type == "enum" && len(p.Enum) == 0 {
		return web.Bad("“%s”还没填枚举项", p.ID)
	}
	if depth > 3 {
		return web.Bad("“%s”嵌套太深", p.ID)
	}
	for i := range p.Fields {
		if !identRe.MatchString(p.Fields[i].ID) {
			return web.Bad("标识“%s”不对：要以字母或下划线开头，只能有字母、数字、下划线", p.Fields[i].ID)
		}
		if err := p.Fields[i].check(depth + 1); err != nil {
			return err
		}
	}
	if p.Item != nil {
		if p.Item.ID == "" {
			p.Item.ID = p.ID
		}
		return p.Item.check(depth + 1)
	}
	return nil
}

func (t *TSL) Prop(id string) *Prop       { return t.props[id] }
func (t *TSL) Service(id string) *Service { return t.svcs[id] }
func (t *TSL) Event(id string) *Event     { return t.evs[id] }

// Num converts any scalar to a number.
func Num(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case float32:
		return Num(float64(x))
	case int:
		return float64(x), true
	case int8:
		return float64(x), true
	case int16:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint8:
		return float64(x), true
	case uint16:
		return float64(x), true
	case uint32:
		return float64(x), true
	case uint64:
		return float64(x), true
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	}
	return 0, false
}

func round(f float64, d int) float64 {
	p := math.Pow10(d)
	return math.Round(f*p) / p
}

// Coerce converts a reported or requested value to the declared type. strict also enforces the range (used for commands;
// a reading outside its range is still a reading and is kept).
func (p *Prop) Coerce(v any, strict bool) (any, error) {
	bad := func(why string) error { return web.Bad("%s的值不对：%s", p.Name, why) }
	if v == nil {
		return nil, bad("null")
	}
	switch p.Type {
	case "int", "float":
		f, ok := Num(v)
		if !ok {
			return nil, bad(fmt.Sprint(v))
		}
		if p.Type == "int" {
			if strict && f != math.Trunc(f) {
				return nil, bad(fmt.Sprint(v))
			}
			f = math.Round(f)
		} else if p.Digits != nil {
			f = round(f, *p.Digits)
		}
		if strict && ((p.Min != nil && f < *p.Min) || (p.Max != nil && f > *p.Max)) {
			return nil, web.Bad("%s超出范围：%v", p.Name, f)
		}
		return f, nil
	case "bool":
		switch x := v.(type) {
		case bool:
			return x, nil
		case string:
			switch strings.ToLower(strings.TrimSpace(x)) {
			case "1", "true", "on", "yes", "open":
				return true, nil
			case "0", "false", "off", "no", "close", "closed":
				return false, nil
			}
			return nil, bad(x)
		}
		if f, ok := Num(v); ok {
			return f != 0, nil
		}
		return nil, bad(fmt.Sprint(v))
	case "enum":
		s := scalar(v)
		if _, ok := p.Enum[s]; !ok && strict {
			return nil, bad(s)
		}
		return s, nil
	case "text", "time":
		s := scalar(v)
		n := p.MaxLen
		if n <= 0 {
			n = 1000
		}
		if utf8.RuneCountInString(s) > n {
			if strict {
				return nil, web.Bad("%s太长，最多 %d 个字", p.Name, n)
			}
			s = web.Cut(s, n)
		}
		return s, nil
	case "object":
		m, ok := v.(map[string]any)
		if !ok {
			return nil, bad(fmt.Sprintf("%T", v))
		}
		out := map[string]any{}
		for i := range p.Fields {
			f := &p.Fields[i]
			if x, ok := m[f.ID]; ok {
				y, err := f.Coerce(x, strict)
				if err != nil {
					return nil, err
				}
				out[f.ID] = y
			}
		}
		if len(p.Fields) == 0 {
			return m, nil
		}
		return out, nil
	case "array":
		l, ok := v.([]any)
		if !ok {
			return nil, bad(fmt.Sprintf("%T", v))
		}
		if p.Item == nil {
			return l, nil
		}
		out := make([]any, len(l))
		for i, x := range l {
			y, err := p.Item.Coerce(x, strict)
			if err != nil {
				return nil, err
			}
			out[i] = y
		}
		return out, nil
	}
	return v, nil
}

func scalar(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case map[string]any, []any:
		b, _ := json.Marshal(x)
		return string(b)
	}
	return fmt.Sprint(v)
}

// Args checks the parameters of a service call.
func Args(defs []Prop, in map[string]any) (map[string]any, error) {
	out := map[string]any{}
	for i := range defs {
		d := &defs[i]
		v, ok := in[d.ID]
		if !ok || v == nil || v == "" && d.Type != "text" {
			if d.Optional {
				continue
			}
			return nil, web.Bad("请填写%s", d.Name)
		}
		x, err := d.Coerce(v, true)
		if err != nil {
			return nil, err
		}
		out[d.ID] = x
	}
	return out, nil
}

// Show writes a value the way people read it: names of choices instead of codes, and the declared number of digits.
func (p *Prop) Show(v any) string {
	switch p.Type {
	case "enum":
		if n, ok := p.Enum[scalar(v)]; ok {
			return n
		}
	case "bool":
		if b, ok := v.(bool); ok {
			if b && p.TrueName != "" {
				return p.TrueName
			}
			if !b && p.FalsName != "" {
				return p.FalsName
			}
			if b {
				return "是"
			}
			return "否"
		}
	case "float":
		if f, ok := Num(v); ok && p.Digits != nil {
			return strconv.FormatFloat(f, 'f', *p.Digits, 64)
		}
	}
	return scalar(v)
}
