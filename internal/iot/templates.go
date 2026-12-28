package iot

import (
	"embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"smartiot/internal/web"
)

// Product templates: thing model, script and point table of common devices, to start from. tools/templates.py writes the files.
//
//go:embed templates/*.json templates-en.json
var templateFS embed.FS

type template struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Desc     string `json:"desc"`
	Sort     int    `json:"sort"`
	productFile
}

var templates, templatesEN = map[string]*template{}, map[string]*template{}

func templatesIn(lang string) map[string]*template {
	if lang == "en-US" {
		return templatesEN
	}
	return templates
}

func init() {
	l, err := templateFS.ReadDir("templates")
	if err != nil {
		panic(err)
	}
	var en struct{ Texts, Code map[string]string }
	b, err := templateFS.ReadFile("templates-en.json")
	if err == nil {
		err = json.Unmarshal(b, &en)
	}
	if err != nil {
		panic("templates-en.json: " + err.Error())
	}
	var tr func(k string, v any) any
	tr = func(k string, v any) any {
		switch x := v.(type) {
		case string:
			if t := en.Texts[x]; t != "" {
				return t
			}
			if k == "code" {
				for a, b := range en.Code {
					x = strings.ReplaceAll(x, a, b)
				}
			}
			return x
		case []any:
			for i := range x {
				x[i] = tr(k, x[i])
			}
		case map[string]any:
			for n := range x {
				x[n] = tr(n, x[n])
			}
		}
		return v
	}
	for _, f := range l {
		b, err := templateFS.ReadFile("templates/" + f.Name())
		if err != nil {
			panic(err)
		}
		t := &template{}
		if err := json.Unmarshal(b, t); err != nil {
			panic(fmt.Sprintf("template %s: %v", f.Name(), err))
		}
		templates[t.Key] = t
		var doc any
		_ = json.Unmarshal(b, &doc)
		b, _ = json.Marshal(tr("", doc))
		t = &template{}
		if err := json.Unmarshal(b, t); err != nil {
			panic(fmt.Sprintf("template %s in English: %v", f.Name(), err))
		}
		templatesEN[t.Key] = t
	}
}

func (s *Service) listTemplates(c *web.Ctx) (any, error) {
	l := []map[string]any{}
	for _, t := range templatesIn(c.Lang) {
		l = append(l, map[string]any{"key": t.Key, "name": t.Name, "category": t.Category, "desc": t.Desc, "sort": t.Sort, "transport": t.Product["transport"],
			"codec": t.Product["codec"], "script": len(t.Scripts) > 0, "points": len(t.Points)})
	}
	sort.Slice(l, func(i, j int) bool { return l[i]["sort"].(int) < l[j]["sort"].(int) })
	return l, nil
}

func (s *Service) getTemplate(c *web.Ctx) (any, error) {
	t := templatesIn(c.Lang)[c.R.PathValue("key")]
	if t == nil {
		return nil, web.ErrNotFound
	}
	return t, nil
}

// useTemplate creates a product from a template. The body can set other values, name and key first of all.
func (s *Service) useTemplate(c *web.Ctx) (any, error) {
	t := templatesIn(c.Lang)[c.R.PathValue("key")]
	if t == nil {
		return nil, web.ErrNotFound
	}
	in := map[string]any{}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	f := t.productFile
	f.Product = map[string]any{"name": t.Name}
	for k, v := range t.Product {
		f.Product[k] = v
	}
	for k, v := range in {
		f.Product[k] = v
	}
	return s.insertProduct(c, &f)
}
