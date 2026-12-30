package crud

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"

	"smartiot/internal/i18n"
	"smartiot/internal/model"
	"smartiot/internal/web"
)

const maxExport = 50000

func (f *Field) exportable() bool {
	switch f.Type {
	case "json", "secretjson", "secretmap", "code", "perms", "image", "images", "file", "lines":
		return false
	}
	return !f.Secret
}

func (f *Field) importable() bool { return f.exportable() && !f.RO && f.Type != "refs" }

func (r *Registry) export(c *web.Ctx, e *Entity) (any, error) {
	total, items, err := r.find(c, e, 0, maxExport)
	if err != nil {
		return nil, err
	}
	if total > maxExport {
		return nil, web.Bad("一次最多导出 %d 条，请先筛选", maxExport)
	}
	rows, refs, err := r.render(c, e, items)
	if err != nil {
		return nil, err
	}
	var fields []*Field
	head := []any{}
	for _, f := range e.Fields {
		if f.exportable() {
			fields = append(fields, f)
			head = append(head, i18n.T(c.Lang, f.Label))
		}
	}
	data := make([][]any, 0, len(rows))
	for _, x := range rows {
		l := make([]any, len(fields))
		for i, f := range fields {
			l[i] = f.display(c.Lang, x[f.Name], refs[f.Ref])
		}
		data = append(data, l)
	}
	if err := c.Log(nil, "export", e.Name, 0, fmt.Sprintf("导出%s %d 条", e.Label, len(rows)), nil); err != nil {
		return nil, err
	}
	return SendXLSX(c, e.Label, head, data)
}

func (f *Field) display(lang string, v any, names map[string]string) any {
	if v == nil {
		return ""
	}
	if f.Ref != "" {
		if l, ok := v.([]any); ok {
			var s []string
			for _, x := range l {
				s = append(s, names[fmt.Sprint(x)])
			}
			return strings.Join(s, ", ")
		}
		return names[fmt.Sprint(v)]
	}
	if f.Enum != "" {
		for _, o := range model.Enums[f.Enum] {
			if o.Value == v {
				return i18n.T(lang, o.Label)
			}
		}
	}
	switch x := v.(type) {
	case bool:
		if x {
			return i18n.T(lang, "是")
		}
		return i18n.T(lang, "否")
	case json.Number:
		n, _ := x.Float64()
		return n
	case string:
		if f.Type == "time" {
			if t, err := time.Parse(time.RFC3339, x); err == nil {
				return t.Local().Format("2006-01-02 15:04:05")
			}
		}
		return safeCell(x)
	}
	return fmt.Sprint(v)
}

// safeCell stops spreadsheet programs from running device-supplied text as a formula.
func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		if _, err := strconv.ParseFloat(s, 64); err != nil {
			return "'" + s
		}
	}
	return s
}

// SendXLSX writes a one-sheet workbook as the response.
func SendXLSX(c *web.Ctx, name string, head []any, rows [][]any) (any, error) {
	b, err := XLSX(head, rows)
	if err != nil {
		return nil, err
	}
	file := fmt.Sprintf("%s_%s.xlsx", i18n.Many(c.Lang, name), time.Now().Format("20060102150405"))
	c.W.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.W.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(file))
	if _, err := c.W.Write(b); err != nil {
		return nil, err
	}
	return web.Done, nil
}

// XLSX makes a one-sheet workbook with a bold first row. Text that a spreadsheet would run as a formula is made harmless.
func XLSX(head []any, rows [][]any) ([]byte, error) {
	x := excelize.NewFile()
	defer x.Close()
	const sheet = "Sheet1"
	w, err := x.NewStreamWriter(sheet)
	if err != nil {
		return nil, err
	}
	bold, err := x.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		return nil, err
	}
	for i := range head {
		if err := w.SetColWidth(i+1, i+1, 18); err != nil {
			return nil, err
		}
	}
	if err := w.SetRow("A1", head, excelize.RowOpts{StyleID: bold}); err != nil {
		return nil, err
	}
	for i, l := range rows {
		cell, err := excelize.CoordinatesToCellName(1, i+2)
		if err != nil {
			return nil, err
		}
		for j, v := range l {
			if s, ok := v.(string); ok {
				l[j] = safeCell(s)
			}
		}
		if err := w.SetRow(cell, l); err != nil {
			return nil, err
		}
	}
	if err := w.Flush(); err != nil {
		return nil, err
	}
	b, err := x.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func (r *Registry) template(c *web.Ctx, e *Entity) (any, error) {
	head, note := []any{}, []any{}
	for _, f := range e.Fields {
		if !f.importable() {
			continue
		}
		head = append(head, i18n.T(c.Lang, f.Label))
		var s []string
		if f.Req {
			s = append(s, i18n.T(c.Lang, "必填"))
		}
		if f.Enum != "" {
			var o []string
			for _, x := range model.Enums[f.Enum] {
				o = append(o, i18n.T(c.Lang, x.Label))
			}
			s = append(s, strings.Join(o, " / "))
		} else if f.Type == "bool" {
			s = append(s, i18n.T(c.Lang, "是")+" / "+i18n.T(c.Lang, "否"))
		} else if f.Hint != "" {
			s = append(s, i18n.T(c.Lang, f.Hint))
		}
		note = append(note, strings.Join(s, "; "))
	}
	if len(note) > 0 {
		note[0] = "#" + fmt.Sprint(note[0])
	}
	return SendXLSX(c, e.Label, head, [][]any{note})
}

type rowError struct {
	Row   int    `json:"row"`
	Error string `json:"error"`
}

func (r *Registry) importXLSX(c *web.Ctx, e *Entity) (any, error) {
	c.R.Body = limit(c)
	file, _, err := c.R.FormFile("file")
	if err != nil {
		return nil, web.Bad("请选择文件")
	}
	defer file.Close()
	x, err := excelize.OpenReader(file, excelize.Options{UnzipSizeLimit: 200 << 20, UnzipXMLSizeLimit: 50 << 20})
	if err != nil {
		return nil, web.Bad("文件打不开，请用 .xlsx 格式")
	}
	defer x.Close()
	rows, err := x.GetRows(x.GetSheetName(0))
	if err != nil {
		return nil, web.Bad("文件打不开，请用 .xlsx 格式")
	}
	raw, err := x.GetRows(x.GetSheetName(0), excelize.Options{RawCellValue: true})
	if err != nil {
		return nil, web.Bad("文件打不开，请用 .xlsx 格式")
	}
	if len(rows) < 2 {
		return nil, web.Bad("文件里没有数据")
	}
	if len(rows) > 10001 {
		return nil, web.Bad("一次最多导入 %d 行", 10000)
	}
	cols := make([]*Field, len(rows[0]))
	found := false
	for i, h := range rows[0] {
		for _, f := range e.Fields {
			if f.importable() && (strings.TrimSpace(h) == f.Label || strings.TrimSpace(h) == i18n.T(c.Lang, f.Label)) {
				cols[i], found = f, true
			}
		}
	}
	if !found {
		return nil, web.Bad("第一行要是字段名称，请先下载模板")
	}
	refs := map[string]map[string]int64{}
	ok, errs := 0, []rowError{}
	for n, l := range rows[1:] {
		if len(l) == 0 || strings.HasPrefix(l[0], "#") || strings.TrimSpace(strings.Join(l, "")) == "" {
			continue
		}
		// A date typed into a cell is a number that looks different on every computer.
		for i, f := range cols {
			if f != nil && f.Type == "time" && i < len(l) && n+1 < len(raw) && i < len(raw[n+1]) {
				if v, err := strconv.ParseFloat(raw[n+1][i], 64); err == nil && v > 1 && v < 3e6 {
					if t, err := excelize.ExcelDateToTime(v, false); err == nil {
						l[i] = t.Round(time.Second).Format("2006-01-02 15:04:05")
					}
				}
			}
		}
		in, err := r.parseRow(c, cols, l, refs)
		if err == nil {
			_, err = r.Insert(c, e, in)
		}
		if err != nil {
			if len(errs) < 200 {
				errs = append(errs, rowError{Row: n + 2, Error: c.ErrText(err)})
			}
			continue
		}
		ok++
	}
	return row{"ok": ok, "failed": errs}, nil
}

func (r *Registry) parseRow(c *web.Ctx, cols []*Field, l []string, refs map[string]map[string]int64) (map[string]json.RawMessage, error) {
	in := map[string]json.RawMessage{}
	put := func(f *Field, v any) {
		b, _ := json.Marshal(v)
		in[f.Name] = b
	}
	for i, s := range l {
		if i >= len(cols) || cols[i] == nil {
			continue
		}
		f := cols[i]
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		switch {
		case f.Ref != "":
			id, err := r.refID(c, f, s, refs)
			if err != nil {
				return nil, err
			}
			put(f, id)
		case f.Enum != "":
			v := s
			for _, o := range model.Enums[f.Enum] {
				if s == o.Label || s == i18n.T(c.Lang, o.Label) {
					v = o.Value
				}
			}
			put(f, v)
		case f.Type == "bool":
			switch strings.ToLower(s) {
			case "是", "yes", "true", "1", "y":
				put(f, true)
			case "否", "no", "false", "0", "n":
				put(f, false)
			default:
				return nil, web.Bad("%s要填“是”或“否”", f.Label)
			}
		case f.Type == "num":
			n, err := strconv.ParseFloat(s, 64)
			if err != nil {
				return nil, web.Bad("%s要填数字", f.Label)
			}
			put(f, n)
		default:
			put(f, s)
		}
	}
	return in, nil
}

// refID finds a referenced row by its name, code or key inside the caller's tenant.
func (r *Registry) refID(c *web.Ctx, f *Field, s string, cache map[string]map[string]int64) (int64, error) {
	if cache[f.Ref] == nil {
		cache[f.Ref] = map[string]int64{}
	}
	if id, ok := cache[f.Ref][s]; ok {
		return id, nil
	}
	t := r.ents[f.Ref]
	cond, args := t.label+" = ?", []any{s}
	for _, n := range []string{"code", "key", "username"} {
		if x := t.byName[n]; x != nil && x.col != t.label {
			cond += " OR " + x.col + " = ?"
			args = append(args, s)
		}
	}
	var ids []int64
	if err := r.Query(c, t, nil, false).Where("("+cond+")", args...).Limit(2).Pluck("id", &ids).Error; err != nil {
		return 0, err
	}
	switch len(ids) {
	case 0:
		return 0, web.Bad("%s里没有“%s”", t.Label, s)
	case 1:
		cache[f.Ref][s] = ids[0]
		return ids[0], nil
	}
	return 0, web.Bad("%s里有多条“%s”，请改用编码", t.Label, s)
}
