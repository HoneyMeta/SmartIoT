// Package crud turns the tables of package model into API endpoints: list, read, create, update, delete, export and import,
// with tenant isolation, data scopes, validation, credential masking and the operation log in one place.
package crud

import (
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/schema"

	"smartiot/internal/model"
	"smartiot/internal/web"
)

type Field struct {
	Name   string `json:"name"`
	Label  string `json:"label"`
	Type   string `json:"type"` // str num bool time json textarea image images file files refs code cron color perms lines size secretjson secretmap
	Enum   string `json:"enum,omitempty"`
	Ref    string `json:"ref,omitempty"`
	Hint   string `json:"hint,omitempty"`
	Def    any    `json:"def,omitempty"`
	Req    bool   `json:"req,omitempty"`
	List   bool   `json:"list,omitempty"`
	Search bool   `json:"search,omitempty"`
	RO     bool   `json:"ro,omitempty"`
	Fixed  bool   `json:"fixed,omitempty"` // editable only when creating
	Secret bool   `json:"secret,omitempty"`
	Max    int    `json:"max,omitempty"`

	speak bool // the platform writes the text, so it is translated for the reader

	col   string
	index []int
	typ   reflect.Type
	big   bool // a long text: Oracle and SQL Server can neither sort nor compare it
}

// Entity describes one table to the API.
type Entity struct {
	Name     string
	Label    string
	Group    string // permission group
	Model    any    // pointer to the struct
	Order    string // default "id desc"
	Ops      string // r read, c create, u update, d delete, x export, i import; default "rcudxi"
	Platform bool   // platform tenant only
	Global   bool   // table has no tenant column
	Shared   bool   // rows with shared = true are readable by every tenant
	NoDept   bool   // data scope of roles does not apply, only the tenant

	// Before runs inside the transaction and may change row. old is nil when creating, row is nil when deleting.
	Before func(c *web.Ctx, tx *gorm.DB, old, row any) error
	// After runs inside the transaction once the row is written.
	After func(c *web.Ctx, tx *gorm.DB, old, row any) error
	// Commit runs after the transaction has been committed.
	Commit func(old, row any)
	// Filter adds conditions to every query.
	Filter func(c *web.Ctx, q *gorm.DB) *gorm.DB
	// Also widens the data scope of readers: rows matching the condition are visible although the role does not cover them.
	Also func(c *web.Ctx) (cond string, args []any)
	// Extra adds computed values to the rows of a list.
	Extra func(c *web.Ctx, rows []map[string]any) error

	Fields []*Field
	table  string
	typ    reflect.Type
	byName map[string]*Field
	label  string // column that names a row
}

func (e *Entity) has(op byte) bool { return strings.IndexByte(e.Ops, op) >= 0 }

// Field returns a field by its JSON name.
func (e *Entity) Field(name string) *Field { return e.byName[name] }

var parsed sync.Map

func (e *Entity) init(g *gorm.DB) error {
	if e.Order == "" {
		e.Order = "id desc"
	}
	if e.Ops == "" {
		e.Ops = "rcudxi"
	}
	s, err := schema.Parse(e.Model, &parsed, g.NamingStrategy)
	if err != nil {
		return err
	}
	e.table, e.typ, e.byName = s.Table, s.ModelType, map[string]*Field{}
	var dept *Field // belongs at the end of every form
	e.Global = e.Global || s.LookUpField("TenantID") == nil
	for _, sf := range s.Fields {
		tag, ok := sf.Tag.Lookup("ui")
		name := strings.Split(sf.Tag.Get("json"), ",")[0]
		if name == "deptId" && !ok && !e.NoDept && !e.Global && e.has('u') && e.byBase() {
			tag, ok = "所属部门;ref=dept;hint=角色按部门限制数据范围时，决定谁能看到", true
		}
		if !ok || name == "" || name == "-" {
			continue
		}
		f := &Field{Name: name, col: sf.DBName, index: sf.StructField.Index, typ: sf.FieldType}
		f.big = f.typ == jsonType || strings.EqualFold(string(sf.DataType), "text")
		if err := f.parse(tag); err != nil {
			return fmt.Errorf("%s.%s: %w", e.Name, name, err)
		}
		if f.typ.Kind() == reflect.String && sf.Size > 0 && f.Type != "textarea" && f.Type != "code" {
			f.Max = sf.Size
		}
		e.byName[name] = f
		if name == "deptId" {
			dept = f
			continue
		}
		e.Fields = append(e.Fields, f)
	}
	if dept != nil {
		e.Fields = append(e.Fields, dept)
	}
	for _, n := range []string{"name", "title", "code", "no", "iccid", "version"} {
		if f := e.byName[n]; f != nil {
			e.label = f.col
			break
		}
	}
	return nil
}

var timeType, jsonType = reflect.TypeOf(time.Time{}), reflect.TypeOf(model.JSON{})

func (f *Field) parse(tag string) error {
	// The hint comes last and may contain semicolons itself.
	tag, hint, _ := strings.Cut(tag, ";hint=")
	f.Hint = hint
	parts := strings.Split(tag, ";")
	f.Label = parts[0]
	t := f.typ
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch {
	case t == timeType:
		f.Type = "time"
	case t == jsonType:
		f.Type = "json"
	case t.Kind() == reflect.Bool:
		f.Type = "bool"
	case t.Kind() == reflect.String:
		f.Type = "str"
	default:
		f.Type = "num"
	}
	for _, p := range parts[1:] {
		k, v, _ := strings.Cut(p, "=")
		switch k {
		case "req":
			f.Req = true
		case "list":
			f.List = true
		case "search":
			f.Search = true
		case "ro":
			f.RO = true
		case "fixed":
			f.Fixed = true
		case "secret":
			f.Secret = true
		case "tr":
			f.speak = true
		case "type":
			f.Type = v
		case "enum":
			if model.Enums[v] == nil {
				return fmt.Errorf("unknown enum %q", v)
			}
			f.Enum = v
		case "ref":
			f.Ref = v
		case "hint":
			f.Hint = v
		case "def":
			f.Def = def(t, v)
		default:
			return fmt.Errorf("unknown ui option %q", p)
		}
	}
	return nil
}

func def(t reflect.Type, s string) any {
	switch t.Kind() {
	case reflect.Bool:
		return s == "true"
	case reflect.String:
		return s
	case reflect.Float32, reflect.Float64:
		var f float64
		_, _ = fmt.Sscan(s, &f)
		return f
	}
	var n int64
	_, _ = fmt.Sscan(s, &n)
	return n
}
