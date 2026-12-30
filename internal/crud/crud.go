package crud

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"smartiot/internal/db"
	"smartiot/internal/i18n"
	"smartiot/internal/model"
	"smartiot/internal/secret"
	"smartiot/internal/web"
)

// Registry holds the entities of the running server.
type Registry struct {
	app  *web.App
	ents map[string]*Entity
}

func New(app *web.App) *Registry {
	r := &Registry{app: app, ents: map[string]*Entity{}}
	app.Handle("GET /api/meta", web.Login, r.meta)
	app.Handle("GET /api/recycle/{entity}", web.Login, r.route('d', r.recycled))
	app.Handle("POST /api/recycle/{entity}/{id}/restore", web.Login, r.route('d', r.restore))
	app.Handle("DELETE /api/recycle/{entity}/{id}", web.Login, r.route('d', r.purge))
	app.Handle("GET /api/e/{entity}", web.Login, r.route('r', r.list))
	app.Handle("GET /api/e/{entity}/options", web.Login, r.options)
	app.Handle("GET /api/e/{entity}/export", web.Login, r.route('x', r.export))
	app.Handle("GET /api/e/{entity}/template", web.Login, r.route('i', r.template))
	app.Handle("POST /api/e/{entity}/import", web.Login, r.route('i', r.importXLSX))
	app.Handle("POST /api/e/{entity}/delete", web.Login, r.route('d', r.deleteMany))
	app.Handle("GET /api/e/{entity}/{id}", web.Login, r.route('r', r.get))
	app.Handle("POST /api/e/{entity}", web.Login, r.route('c', r.create))
	app.Handle("PUT /api/e/{entity}/{id}", web.Login, r.route('u', r.update))
	app.Handle("DELETE /api/e/{entity}/{id}", web.Login, r.route('d', r.deleteOne))
	return r
}

var opNames = map[byte][2]string{'r': {"read", "查看"}, 'c': {"create", "新增"}, 'u': {"update", "修改"}, 'd': {"delete", "删除"}, 'x': {"export", "导出"},
	'i': {"import", "导入"}}

// Add registers an entity and its permissions.
func (r *Registry) Add(e *Entity) {
	if err := e.init(r.app.DB); err != nil {
		panic("crud: " + err.Error())
	}
	if r.ents[e.Name] != nil {
		panic("crud: duplicate entity " + e.Name)
	}
	r.ents[e.Name] = e
	for i := 0; i < len(e.Ops); i++ {
		n := opNames[e.Ops[i]]
		if e.Platform {
			r.app.PlatformPerm(e.Group, e.Name+":"+n[0], n[1]+e.Label)
		} else {
			r.app.Perm(e.Group, e.Name+":"+n[0], n[1]+e.Label)
		}
	}
}

// Check verifies that every ref points to a registered entity. Call it once after all Add calls.
func (r *Registry) Check() error {
	for _, e := range r.ents {
		for _, f := range e.Fields {
			if f.Ref != "" && (r.ents[f.Ref] == nil || r.ents[f.Ref].label == "") {
				return fmt.Errorf("%s.%s refers to %s, which is unknown or has no name", e.Name, f.Name, f.Ref)
			}
		}
	}
	return nil
}

func (r *Registry) Entity(name string) *Entity { return r.ents[name] }

type handler func(c *web.Ctx, e *Entity) (any, error)

func (r *Registry) route(op byte, h handler) web.Handler {
	return func(c *web.Ctx) (any, error) {
		e := r.ents[c.R.PathValue("entity")]
		if e == nil || !e.has(op) {
			return nil, web.Err(404, "没有这个接口")
		}
		if !c.User.Can(e.Name+":"+opNames[op][0]) || (e.Platform && !c.User.Platform()) {
			return nil, web.ErrDenied
		}
		return h(c, e)
	}
}

// Query starts a query on the entity, limited to what the caller may see.
func (r *Registry) Query(c *web.Ctx, e *Entity, tx *gorm.DB, write bool) *gorm.DB {
	if tx == nil {
		tx = c.DB()
	}
	q := tx.Model(e.Model)
	if e.Filter != nil {
		q = e.Filter(c, q)
	}
	if e.Global {
		return q
	}
	p := c.User
	if e.NoDept || !e.byBase() {
		if e.Shared && !write {
			return q.Where("(tenant_id = ? OR shared = ?)", p.TenantID, true)
		}
		return q.Where("tenant_id = ?", p.TenantID)
	}
	if e.Shared && !write {
		own := p.Narrow(tx.Session(&gorm.Session{NewDB: true}), "")
		return q.Where(own.Or("shared = ?", true))
	}
	if e.Also != nil && !write && p.Scope != "all" {
		cond, args := e.Also(c)
		own := p.Narrow(tx.Session(&gorm.Session{NewDB: true}), "")
		return q.Where("tenant_id = ?", p.TenantID).Where(own.Or(cond, args...))
	}
	return p.Narrow(q, "")
}

func (e *Entity) byBase() bool {
	_, ok := reflect.New(e.typ).Interface().(model.Row)
	return ok
}

type row = map[string]any

func (r *Registry) filters(c *web.Ctx, e *Entity, q *gorm.DB) (*gorm.DB, error) {
	if kw := c.Q("q"); kw != "" {
		var ors []string
		var args []any
		for _, f := range e.Fields {
			if f.Search {
				ors = append(ors, f.col+" LIKE ? ESCAPE '!'")
				args = append(args, db.Like(kw))
			}
		}
		if len(ors) > 0 {
			q = q.Where("("+strings.Join(ors, " OR ")+")", args...)
		}
	}
	for k, vs := range c.R.URL.Query() {
		if !strings.HasPrefix(k, "f.") || len(vs) == 0 || vs[0] == "" {
			continue
		}
		name, op, _ := strings.Cut(k[2:], ".")
		var col string
		var f *Field
		if f = e.byName[name]; f != nil {
			col = f.col
		} else if name == "id" || name == "createdAt" {
			col, f = map[string]string{"id": "id", "createdAt": "created_at"}[name], &Field{Type: map[string]string{"id": "num", "createdAt": "time"}[name]}
		} else {
			return nil, web.Bad("没有字段 %s", name)
		}
		if f.Secret {
			return nil, web.Bad("没有字段 %s", name)
		}
		if op == "in" || (op == "" && strings.Contains(vs[0], ",") && f.Type != "str") {
			var l []any
			for _, s := range strings.Split(vs[0], ",") {
				v, err := f.value(s)
				if err != nil {
					return nil, err
				}
				l = append(l, v)
			}
			q = q.Where(col+" IN ?", l)
			continue
		}
		if f.big && op != "like" { // some databases do not compare long texts, but they search in them
			not := ""
			if op == "ne" {
				not = " NOT"
			}
			q = q.Where(col+not+" LIKE ? ESCAPE '!'", db.Escape(vs[0]))
			continue
		}
		v, err := f.value(vs[0])
		if err != nil {
			return nil, err
		}
		switch op {
		case "":
			q = q.Where(col+" = ?", v)
		case "like":
			q = q.Where(col+" LIKE ? ESCAPE '!'", db.Like(vs[0]))
		case "from":
			q = q.Where(col+" >= ?", v)
		case "to":
			q = q.Where(col+" <= ?", v)
		case "ne":
			q = q.Where(col+" <> ?", v)
		default:
			return nil, web.Bad("筛选方式不对：%s", op)
		}
	}
	return q, nil
}

func (f *Field) value(s string) (any, error) {
	switch f.Type {
	case "num":
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return n, nil
		}
		n, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return nil, web.Bad("%s要填数字", f.Label)
		}
		return n, nil
	case "bool":
		return s == "true" || s == "1", nil
	case "time":
		t, ok := web.ParseTime(s)
		if !ok {
			return nil, web.Bad("%s的时间格式不对", f.Label)
		}
		return t, nil
	}
	return s, nil
}

func (r *Registry) order(c *web.Ctx, e *Entity) string {
	s := c.Q("sort")
	desc := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	col := ""
	if f := e.byName[s]; f != nil && !f.Secret && !f.big {
		col = f.col
	} else if s == "id" || s == "createdAt" {
		col = map[string]string{"id": "id", "createdAt": "created_at"}[s]
	}
	if col == "" {
		return e.Order
	}
	dir := ""
	if desc {
		dir = " desc"
	}
	if col == "id" { // SQL Server refuses a column that is named twice
		return "id" + dir
	}
	return col + dir + ", id" + dir
}

func (r *Registry) find(c *web.Ctx, e *Entity, offset, limit int) (total int64, items any, err error) {
	q, err := r.filters(c, e, r.Query(c, e, nil, false))
	if err != nil {
		return 0, nil, err
	}
	if err = q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return
	}
	list := reflect.New(reflect.SliceOf(e.typ))
	err = q.Session(&gorm.Session{}).Model(e.Model).Order(r.order(c, e)).Offset(offset).Limit(limit).Find(list.Interface()).Error
	return total, list.Interface(), err
}

func (r *Registry) list(c *web.Ctx, e *Entity) (any, error) {
	off, lim := c.Page()
	total, items, err := r.find(c, e, off, lim)
	if err != nil {
		return nil, err
	}
	rows, refs, err := r.render(c, e, items)
	if err != nil {
		return nil, err
	}
	return row{"total": total, "rows": rows, "refs": refs}, nil
}

// render converts structs to maps, hides credentials and looks up the names of referenced rows.
func (r *Registry) render(c *web.Ctx, e *Entity, items any) ([]map[string]any, map[string]map[string]string, error) {
	b, err := json.Marshal(items)
	if err != nil {
		return nil, nil, err
	}
	rows := []map[string]any{}
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.UseNumber()
	if err := d.Decode(&rows); err != nil {
		return nil, nil, err
	}
	want := map[string]map[int64]bool{}
	need := func(ref string, v any) {
		n, _ := v.(json.Number)
		id, _ := n.Int64()
		if id > 0 {
			if want[ref] == nil {
				want[ref] = map[int64]bool{}
			}
			want[ref][id] = true
		}
	}
	for _, x := range rows {
		for _, f := range e.Fields {
			if f.speak && c.Lang == "en-US" {
				x[f.Name] = i18n.Any(c.Lang, x[f.Name])
			}
			switch {
			case f.Secret:
				if s, _ := x[f.Name].(string); s != "" {
					x[f.Name] = secret.Mask
				}
			case f.Type == "secretjson" && x[f.Name] != nil:
				doc, _ := json.Marshal(x[f.Name])
				x[f.Name] = json.RawMessage(secret.MaskJSON(doc))
			}
		}
	}
	if e.Extra != nil {
		if err := e.Extra(c, rows); err != nil {
			return nil, nil, err
		}
	}
	for _, x := range rows { // after Extra: what it took out must not come back as a name
		for _, f := range e.Fields {
			switch {
			case f.Ref != "" && f.Type == "refs":
				l, _ := x[f.Name].([]any)
				for _, v := range l {
					need(f.Ref, v)
				}
			case f.Ref != "":
				need(f.Ref, x[f.Name])
			}
		}
	}
	refs := map[string]map[string]string{}
	for ref, set := range want {
		ids := make([]int64, 0, len(set))
		for id := range set {
			ids = append(ids, id)
		}
		m, err := r.Labels(c.DB(), ref, ids)
		if err != nil {
			return nil, nil, err
		}
		refs[ref] = m
	}
	return rows, refs, nil
}

// Labels returns id → name.
func (r *Registry) Labels(g *gorm.DB, ref string, ids []int64) (map[string]string, error) {
	e, out := r.ents[ref], map[string]string{}
	for len(ids) > 0 {
		n := min(len(ids), 500)
		var l []struct {
			ID    int64
			Label string
		}
		if err := g.Model(e.Model).Select("id, "+e.label+" AS label").Where("id IN ?", ids[:n]).Scan(&l).Error; err != nil {
			return nil, err
		}
		for _, x := range l {
			out[strconv.FormatInt(x.ID, 10)] = x.Label
		}
		ids = ids[n:]
	}
	return out, nil
}

// options feeds drop-downs: anyone signed in may pick names of rows inside their own data scope.
func (r *Registry) options(c *web.Ctx) (any, error) {
	e := r.ents[c.R.PathValue("entity")]
	if e == nil || e.label == "" || (e.Platform && !c.User.Platform()) {
		return nil, web.Err(404, "没有这个接口")
	}
	q := r.Query(c, e, nil, false)
	if kw := c.Q("q"); kw != "" {
		q = q.Where(e.label+" LIKE ? ESCAPE '!'", db.Like(kw))
	}
	if ids := c.Q("ids"); ids != "" {
		var l []int64
		for _, s := range strings.Split(ids, ",") {
			l = append(l, c.Int64(s))
		}
		q = q.Where("id IN ?", l)
	}
	for k, vs := range c.R.URL.Query() {
		if f := e.byName[strings.TrimPrefix(k, "f.")]; strings.HasPrefix(k, "f.") && f != nil && !f.Secret && vs[0] != "" {
			v, err := f.value(vs[0])
			if err != nil {
				return nil, err
			}
			q = q.Where(f.col+" = ?", v)
		}
	}
	// Preserve the column name until after scanning. With an alias GORM
	// cannot infer the field type, so MySQL text may become base64 in JSON.
	cols := "id, " + e.label
	for _, n := range []string{"code", "key", "username", "parentId", "productId", "version"} {
		if f := e.byName[n]; f != nil && f.col != e.label {
			cols += ", " + f.col
		}
	}
	rows := []map[string]any{}
	if err := q.Select(cols).Order(e.Order).Limit(500).Find(&rows).Error; err != nil {
		return nil, err
	}
	name := map[string]string{} // column → name in the API; Oracle gives the columns in capitals
	for n, f := range e.byName {
		name[strings.ToLower(f.col)] = n
	}
	name[strings.ToLower(e.label)] = "label"
	for i, x := range rows {
		y := make(map[string]any, len(x))
		for k, v := range x {
			k = strings.ToLower(k)
			if n := name[k]; n != "" {
				k = n
			}
			if raw, ok := v.([]byte); ok && k == "label" {
				v = string(raw)
			}
			y[k] = v
		}
		rows[i] = y
	}
	return rows, nil
}

func (r *Registry) load(c *web.Ctx, e *Entity, tx *gorm.DB, id int64, write bool) (any, error) {
	v := reflect.New(e.typ).Interface()
	res := r.Query(c, e, tx, write).Model(e.Model).Where("id = ?", id).Find(v)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, web.ErrNotFound
	}
	return v, nil
}

// Load fetches one row that the caller may see (write: may change) into dst's type.
func (r *Registry) Load(c *web.Ctx, name string, id int64, write bool) (any, error) {
	return r.load(c, r.ents[name], nil, id, write)
}

func (r *Registry) get(c *web.Ctx, e *Entity) (any, error) {
	v, err := r.load(c, e, nil, c.ID(), false)
	if err != nil {
		return nil, err
	}
	l := reflect.MakeSlice(reflect.SliceOf(e.typ), 0, 1)
	l = reflect.Append(l, reflect.ValueOf(v).Elem())
	rows, refs, err := r.render(c, e, l.Interface())
	if err != nil {
		return nil, err
	}
	return row{"row": rows[0], "refs": refs}, nil
}

// apply copies the editable fields of the request into v and returns the changed columns.
func (r *Registry) apply(c *web.Ctx, e *Entity, tx *gorm.DB, v any, in map[string]json.RawMessage, creating bool) ([]string, error) {
	rv := reflect.ValueOf(v).Elem()
	var cols []string
	for _, f := range e.Fields {
		raw, ok := in[f.Name]
		if f.RO || (f.Fixed && !creating) {
			continue
		}
		fv := rv.FieldByIndex(f.index)
		if !ok {
			if creating && f.Def != nil {
				fv.Set(reflect.ValueOf(f.Def).Convert(fv.Type()))
			}
			if creating && f.Req && fv.IsZero() {
				return nil, web.Bad("请填写%s", f.Label)
			}
			continue
		}
		if err := f.set(fv, raw); err != nil {
			return nil, err
		}
		if f.Req && fv.IsZero() {
			return nil, web.Bad("请填写%s", f.Label)
		}
		if f.Max > 0 && !f.Secret && utf8.RuneCountInString(fv.String()) > f.Max {
			return nil, web.Bad("%s太长，最多 %d 个字", f.Label, f.Max)
		}
		if f.Enum != "" && fv.String() != "" && !model.EnumHas(f.Enum, fv.String()) {
			return nil, web.Bad("%s的选项不对", f.Label)
		}
		if err := r.checkRef(c, e, tx, f, fv); err != nil {
			return nil, err
		}
		cols = append(cols, f.col)
	}
	return cols, nil
}

func (f *Field) set(fv reflect.Value, raw json.RawMessage) error {
	bad := web.Bad("%s的格式不对", f.Label)
	s := strings.TrimSpace(string(raw))
	if f.Secret {
		var x string
		if json.Unmarshal(raw, &x) != nil {
			return bad
		}
		if x != secret.Mask {
			fv.SetString(secret.Enc(x))
		}
		return nil
	}
	if f.Type == "secretjson" {
		if !json.Valid(raw) {
			return bad
		}
		if s == "null" {
			fv.SetZero()
			return nil
		}
		old := fv.Interface().(model.JSON)
		fv.Set(reflect.ValueOf(model.JSON(secret.EncJSON(raw, old))))
		return nil
	}
	if f.Type == "time" {
		var x string
		if s == "null" || s == `""` {
			fv.SetZero()
			return nil
		}
		if json.Unmarshal(raw, &x) != nil {
			return bad
		}
		t, ok := web.ParseTime(x)
		if !ok {
			return bad
		}
		if fv.Kind() == reflect.Pointer {
			fv.Set(reflect.ValueOf(&t))
		} else {
			fv.Set(reflect.ValueOf(t))
		}
		return nil
	}
	if s == "null" || (s == `""` && fv.Kind() != reflect.String) {
		fv.SetZero()
		return nil
	}
	// Forms send numbers as text now and then.
	if f.Type == "num" && strings.HasPrefix(s, `"`) {
		s = strings.TrimSpace(strings.Trim(s, `"`))
	}
	if err := json.Unmarshal([]byte(s), fv.Addr().Interface()); err != nil {
		return bad
	}
	if fv.Kind() == reflect.String && f.Type == "str" {
		fv.SetString(strings.TrimSpace(fv.String()))
	}
	return nil
}

// checkRef makes sure that a referenced row exists and belongs to the caller's tenant.
func (r *Registry) checkRef(c *web.Ctx, e *Entity, tx *gorm.DB, f *Field, fv reflect.Value) error {
	if f.Ref == "" {
		return nil
	}
	var ids []int64
	if f.Type == "refs" {
		if err := fv.Interface().(model.JSON).To(&ids); err != nil {
			return web.Bad("%s的格式不对", f.Label)
		}
	} else if n := fv.Int(); n != 0 {
		ids = []int64{n}
	}
	if len(ids) == 0 {
		return nil
	}
	uniq := map[int64]bool{}
	for _, id := range ids {
		uniq[id] = true
	}
	t := r.ents[f.Ref]
	q := tx.Model(t.Model).Where("id IN ?", ids)
	if !t.Global {
		if t.Shared {
			q = q.Where("(tenant_id = ? OR shared = ?)", c.User.TenantID, true)
		} else {
			q = q.Where("tenant_id = ?", c.User.TenantID)
		}
	}
	var n int64
	if err := q.Count(&n).Error; err != nil {
		return err
	}
	if int(n) != len(uniq) {
		return web.Bad("%s选的记录不存在", f.Label)
	}
	return nil
}

func (r *Registry) create(c *web.Ctx, e *Entity) (any, error) {
	var in map[string]json.RawMessage
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	v, err := r.Insert(c, e, in)
	if err != nil {
		return nil, err
	}
	return row{"id": idOf(v)}, nil
}

// Insert creates one row from request values.
func (r *Registry) Insert(c *web.Ctx, e *Entity, in map[string]json.RawMessage) (any, error) {
	v := reflect.New(e.typ).Interface()
	err := c.DB().Transaction(func(tx *gorm.DB) error {
		if _, err := r.apply(c, e, tx, v, in, true); err != nil {
			return err
		}
		if b, ok := v.(model.Row); ok {
			b := b.GetBase()
			b.TenantID, b.CreatedBy, b.UpdatedBy = c.User.TenantID, c.User.Username, c.User.Username
			if b.DeptID == 0 {
				b.DeptID = c.User.DeptID
			}
			if raw, ok := in["deptId"]; ok {
				if err := r.setDept(c, tx, b, raw); err != nil {
					return err
				}
			}
		}
		if e.Before != nil {
			if err := e.Before(c, tx, nil, v); err != nil {
				return err
			}
		}
		if err := tx.Create(v).Error; err != nil {
			return dup(e, err)
		}
		if e.After != nil {
			if err := e.After(c, tx, nil, v); err != nil {
				return err
			}
		}
		return c.Log(tx, "create", e.Name, idOf(v), fmt.Sprintf("新增%s：%s", e.Label, r.nameOf(e, v)), nil)
	})
	if err != nil {
		return nil, err
	}
	if e.Commit != nil {
		e.Commit(nil, v)
	}
	return v, nil
}

func (r *Registry) setDept(c *web.Ctx, tx *gorm.DB, b *model.Base, raw json.RawMessage) error {
	var id int64
	if json.Unmarshal(raw, &id) != nil || id == 0 {
		return nil
	}
	var n int64
	if err := tx.Model(&model.Dept{}).Where("id = ? AND tenant_id = ?", id, c.User.TenantID).Count(&n).Error; err != nil {
		return err
	}
	if n == 0 {
		return web.Bad("%s选的记录不存在", "所属部门")
	}
	b.DeptID = id
	if !c.User.Sees(b) && c.User.Scope == "depts" {
		return web.Err(403, "不能放到你看不到的部门")
	}
	return nil
}

func dup(e *Entity, err error) error {
	if !db.IsDuplicate(err) {
		return err
	}
	for _, f := range e.Fields {
		if f.Fixed || f.Name == "code" || f.Name == "name" {
			return web.Err(409, "%s重复", f.Label)
		}
	}
	return web.Err(409, "已经有相同的记录")
}

func (r *Registry) update(c *web.Ctx, e *Entity) (any, error) {
	var in map[string]json.RawMessage
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	var old, v any
	err := c.DB().Transaction(func(tx *gorm.DB) error {
		var err error
		if old, err = r.load(c, e, db.Lock(tx), c.ID(), true); err != nil {
			return err
		}
		v = clone(old)
		cols, err := r.apply(c, e, tx, v, in, false)
		if err != nil {
			return err
		}
		if b, ok := v.(model.Row); ok {
			b.GetBase().UpdatedBy, b.GetBase().UpdatedAt = c.User.Username, time.Now()
			if raw, ok := in["deptId"]; ok {
				if err := r.setDept(c, tx, b.GetBase(), raw); err != nil {
					return err
				}
			}
			cols = append(cols, "updated_by", "updated_at", "dept_id")
		}
		if e.Before != nil {
			if err := e.Before(c, tx, old, v); err != nil {
				return err
			}
		}
		diff := r.diff(e, old, v)
		// Before may have changed more columns than the request did.
		set := map[string]bool{}
		for _, k := range cols {
			set[k] = true
		}
		for _, d := range diff {
			set[e.byName[d["field"].(string)].col] = true
		}
		cols = cols[:0]
		for k := range set {
			cols = append(cols, k)
		}
		sort.Strings(cols)
		if len(cols) > 0 {
			if err := tx.Model(v).Select(cols).Updates(v).Error; err != nil {
				return dup(e, err)
			}
		}
		if e.After != nil {
			if err := e.After(c, tx, old, v); err != nil {
				return err
			}
		}
		if len(diff) == 0 {
			return nil
		}
		return c.Log(tx, "update", e.Name, idOf(v), fmt.Sprintf("修改%s：%s", e.Label, r.nameOf(e, v)), diff)
	})
	if err != nil {
		return nil, err
	}
	if e.Commit != nil {
		e.Commit(old, v)
	}
	return nil, nil
}

func (r *Registry) diff(e *Entity, old, v any) []row {
	a, b := reflect.ValueOf(old).Elem(), reflect.ValueOf(v).Elem()
	var out []row
	for _, f := range e.Fields {
		x, y := a.FieldByIndex(f.index).Interface(), b.FieldByIndex(f.index).Interface()
		jx, _ := json.Marshal(x)
		jy, _ := json.Marshal(y)
		if string(jx) == string(jy) {
			continue
		}
		if f.Secret || f.Type == "secretjson" || f.Type == "secretmap" {
			x, y = secret.Mask, secret.Mask
		} else if len(jx)+len(jy) > 4000 {
			x, y = "…", "…"
		}
		out = append(out, row{"field": f.Name, "label": f.Label, "old": x, "new": y})
	}
	return out
}

func (r *Registry) deleteOne(c *web.Ctx, e *Entity) (any, error) {
	return nil, r.remove(c, e, []int64{c.ID()})
}

func (r *Registry) deleteMany(c *web.Ctx, e *Entity) (any, error) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if len(in.IDs) == 0 || len(in.IDs) > 1000 {
		return nil, web.Bad("一次删除 1 到 1000 条")
	}
	return nil, r.remove(c, e, in.IDs)
}

func (r *Registry) remove(c *web.Ctx, e *Entity, ids []int64) error {
	var olds []any
	err := c.DB().Transaction(func(tx *gorm.DB) error {
		for _, id := range ids {
			old, err := r.load(c, e, db.Lock(tx), id, true)
			if err != nil {
				return err
			}
			if err := r.prepareRecycle(c, tx, e, old); err != nil {
				return err
			}
			if e.Before != nil {
				if err := e.Before(c, tx, old, nil); err != nil {
					return err
				}
			}
			if err := r.inUse(e, tx, id); err != nil {
				return err
			}
			if err := removeRow(tx, e, id); err != nil {
				return err
			}
			if e.After != nil {
				if err := e.After(c, tx, old, nil); err != nil {
					return err
				}
			}
			if err := c.Log(tx, "delete", e.Name, id, fmt.Sprintf("删除%s：%s", e.Label, r.nameOf(e, old)), nil); err != nil {
				return err
			}
			olds = append(olds, old)
		}
		return nil
	})
	if err == nil && e.Commit != nil {
		for _, o := range olds {
			e.Commit(o, nil)
		}
	}
	return err
}

// inUse blocks deleting a row that another configuration table still points to. History tables do not block.
func (r *Registry) inUse(e *Entity, tx *gorm.DB, id int64) error {
	for _, o := range r.ents {
		if o.Global || !o.has('c') {
			continue
		}
		for _, f := range o.Fields {
			if f.Ref != e.Name || f.Type == "refs" {
				continue
			}
			var n int64
			if err := tx.Model(o.Model).Where(f.col+" = ?", id).Count(&n).Error; err != nil {
				return err
			}
			if n > 0 {
				return web.Err(409, "还有 %d 条%s在用它，不能删除", n, o.Label)
			}
		}
	}
	return nil
}

func (r *Registry) nameOf(e *Entity, v any) string {
	for _, n := range []string{"name", "title", "code", "no", "iccid"} {
		if f := e.byName[n]; f != nil {
			return reflect.ValueOf(v).Elem().FieldByIndex(f.index).String()
		}
	}
	return fmt.Sprintf("#%d", idOf(v))
}

func idOf(v any) int64 { return reflect.ValueOf(v).Elem().FieldByName("ID").Int() }

func clone(v any) any {
	n := reflect.New(reflect.TypeOf(v).Elem())
	n.Elem().Set(reflect.ValueOf(v).Elem())
	return n.Interface()
}

func (r *Registry) meta(c *web.Ctx) (any, error) {
	enums := map[string][]model.Opt{}
	for k, l := range model.Enums {
		o := make([]model.Opt, len(l))
		for i, x := range l {
			o[i] = x
			o[i].Label = i18n.T(c.Lang, x.Label)
		}
		enums[k] = o
	}
	if c.Q("only") == "enums" { // the phone app has its own forms
		return row{"enums": enums}, nil
	}
	ents := row{}
	for n, e := range r.ents {
		if e.Platform && !c.User.Platform() {
			continue
		}
		fields := make([]Field, len(e.Fields))
		for i, f := range e.Fields {
			fields[i] = *f
			fields[i].Label, fields[i].Hint = i18n.T(c.Lang, f.Label), i18n.T(c.Lang, f.Hint)
		}
		ops := ""
		for i := 0; i < len(e.Ops); i++ {
			if c.User.Can(n + ":" + opNames[e.Ops[i]][0]) {
				ops += string(e.Ops[i])
			}
		}
		ents[n] = row{"label": i18n.Many(c.Lang, e.Label), "one": i18n.T(c.Lang, e.Label), "fields": fields, "ops": ops, "base": !e.Global && e.byBase()}
	}
	var depts int64
	if err := c.DB().Model(&model.Dept{}).Where("tenant_id = ?", c.User.TenantID).Count(&depts).Error; err != nil {
		return nil, err
	}
	return row{"entities": ents, "enums": enums, "depts": depts > 0}, nil
}
