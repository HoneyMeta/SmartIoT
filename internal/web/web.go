// Package web is the HTTP layer: routing, sessions, permissions, data scopes, errors and the operation log.
package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"smartiot/internal/conf"
	"smartiot/internal/db"
	"smartiot/internal/i18n"
	"smartiot/internal/model"
)

// Error is an error that is safe to show. Msg is Chinese source text and gets translated on output.
type Error struct {
	Status int
	Msg    string
	Args   []any
	Data   any
}

func (e *Error) Error() string { return fmt.Sprintf(e.Msg, e.Args...) }

// Err builds an error for the client.
func Err(status int, msg string, args ...any) *Error {
	return &Error{Status: status, Msg: msg, Args: args}
}

// Bad is a 400 error.
func Bad(msg string, args ...any) *Error { return Err(400, msg, args...) }

var (
	ErrLogin    = Err(401, "请先登录")
	ErrDenied   = Err(403, "没有权限")
	ErrNotFound = Err(404, "记录不存在")
)

// Handler returns the value to encode as JSON. Return Done when the response is already written.
type Handler func(c *Ctx) (any, error)

type done struct{}

// Done tells the router that the handler wrote the response itself.
var Done = done{}

type App struct {
	Conf *conf.Config
	DB   *gorm.DB
	Mux  *http.ServeMux
	// Root is the handler of every request; it is Mux unless a cluster passes some requests on.
	Root     http.Handler
	auth     authCache
	activity activity
	// OnUserChange tells the other nodes to drop cached accounts.
	OnUserChange func()

	permMu sync.Mutex
	perms  map[string]PermInfo
}

type PermInfo struct {
	Code  string `json:"code"`
	Label string `json:"label"`
	Group string `json:"group"`
	// Platform permissions belong to the platform tenant only.
	Platform bool `json:"platform,omitempty"`
}

func New(c *conf.Config, db *gorm.DB) *App {
	a := &App{Conf: c, DB: db, Mux: http.NewServeMux(), perms: map[string]PermInfo{}}
	a.auth.init()
	a.Root = a.Mux
	return a
}

// Perm declares a permission so that it can be granted to roles.
func (a *App) Perm(group, code, label string) {
	a.permMu.Lock()
	defer a.permMu.Unlock()
	a.perms[code] = PermInfo{Code: code, Label: label, Group: group}
}

// PlatformPerm declares a permission that only the platform tenant can use.
func (a *App) PlatformPerm(group, code, label string) {
	a.permMu.Lock()
	defer a.permMu.Unlock()
	a.perms[code] = PermInfo{Code: code, Label: label, Group: group, Platform: true}
}

func (a *App) Perms() []PermInfo {
	a.permMu.Lock()
	defer a.permMu.Unlock()
	out := make([]PermInfo, 0, len(a.perms))
	for _, p := range a.perms {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Group != out[j].Group {
			return out[i].Group < out[j].Group
		}
		return out[i].Code < out[j].Code
	})
	return out
}

const (
	Public = ""  // no login
	Login  = "@" // any signed-in user
)

// Handle registers a route. perm is Public, Login or a permission code; several codes separated by | mean any of them.
func (a *App) Handle(pattern, perm string, h Handler) {
	a.Mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) { a.serve(w, r, pattern, perm, h) })
}

func (a *App) serve(w http.ResponseWriter, r *http.Request, pattern, perm string, h Handler) {
	c := &Ctx{W: w, R: r, App: a, Lang: i18n.Pick(r)}
	start := time.Now()
	defer func() {
		if !c.stream {
			a.activity.observe(pattern, start, time.Now(), c.status)
		}
	}()
	defer func() {
		if x := recover(); x != nil {
			if x == http.ErrAbortHandler {
				panic(x)
			}
			slog.Error("request failed", "path", r.URL.Path, "panic", x, "stack", string(debug.Stack()))
			c.fail(errors.New("internal error"))
		}
	}()
	if perm != Public {
		p, err := a.authenticate(r)
		if err != nil {
			c.fail(err)
			return
		}
		c.User = p.In(c.Lang)
		if perm != Login && !p.CanAny(perm) {
			c.fail(ErrDenied)
			return
		}
	}
	v, err := h(c)
	if err != nil {
		c.fail(err)
		return
	}
	if v == any(Done) {
		c.stream = true
		return
	}
	c.JSON(200, v)
}

// Ctx is one request.
type Ctx struct {
	W      http.ResponseWriter
	R      *http.Request
	App    *App
	User   *Principal
	Lang   string
	body   []byte
	read   bool
	status int
	stream bool
}

func (c *Ctx) Context() context.Context { return c.R.Context() }
func (c *Ctx) DB() *gorm.DB             { return c.App.DB.WithContext(c.R.Context()) }

func (c *Ctx) JSON(status int, v any) {
	c.status = status
	c.W.Header().Set("Content-Type", "application/json; charset=utf-8")
	c.W.Header().Set("Cache-Control", "no-store")
	c.W.WriteHeader(status)
	if v == nil {
		v = map[string]bool{"ok": true}
	}
	if err := json.NewEncoder(c.W).Encode(v); err != nil {
		slog.Debug("response not sent", "path", c.R.URL.Path, "err", err)
	}
}

// resolve turns any error into one that is safe to show.
func (c *Ctx) resolve(err error) *Error {
	var e *Error
	switch {
	case errors.As(err, &e):
		return e
	case errors.Is(err, gorm.ErrRecordNotFound):
		return ErrNotFound
	case db.IsDuplicate(err):
		return Err(409, "编码重复")
	}
	slog.Error("request failed", "path", c.R.URL.Path, "err", err)
	return Err(500, "服务器出错了，请查看服务器日志")
}

func (c *Ctx) text(e *Error) string {
	args := make([]any, len(e.Args))
	for i, a := range e.Args {
		switch x := a.(type) {
		case string:
			a = c.T(x)
		case error:
			a = c.T(x.Error())
		}
		args[i] = a
	}
	if len(args) == 0 {
		return c.T(e.Msg)
	}
	return fmt.Sprintf(i18n.T(c.Lang, e.Msg), args...)
}

// T translates a text of the platform for the caller, also one that was put together from several.
func (c *Ctx) T(s string) string { return i18n.Text(c.Lang, s) }

// ErrText is the translated message of an error.
func (c *Ctx) ErrText(err error) string { return c.text(c.resolve(err)) }

func (c *Ctx) fail(err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	e := c.resolve(err)
	out := map[string]any{"error": c.text(e)}
	if e.Data != nil {
		out["data"] = e.Data
	}
	c.JSON(e.Status, out)
}

// Body returns the request body, at most 8 MB.
func (c *Ctx) Body() ([]byte, error) {
	if !c.read {
		b, err := io.ReadAll(http.MaxBytesReader(c.W, c.R.Body, 8<<20))
		if err != nil {
			return nil, Bad("请求内容太大或没传完整")
		}
		c.body, c.read = b, true
	}
	return c.body, nil
}

// hasZero finds the character that several databases cannot store. In "\\u0000" the backslash belongs to the text.
func hasZero(b []byte) bool {
	for {
		i := bytes.Index(b, []byte(`\u0000`))
		if i < 0 {
			return false
		}
		n := 0
		for n < i && b[i-1-n] == '\\' {
			n++
		}
		if n%2 == 0 {
			return true
		}
		b = b[i+6:]
	}
}

// Bind decodes the JSON body.
func (c *Ctx) Bind(v any) error {
	b, err := c.Body()
	if err != nil {
		return err
	}
	if len(b) == 0 {
		return nil
	}
	if hasZero(b) {
		return Bad("请求内容格式不对：%s", `\u0000`)
	}
	if err := json.Unmarshal(b, v); err != nil {
		return Bad("请求内容格式不对：%s", err.Error())
	}
	return nil
}

func (c *Ctx) ID() int64 { return c.Int64(c.R.PathValue("id")) }

func (c *Ctx) Int64(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

func (c *Ctx) Q(k string) string   { return strings.TrimSpace(c.R.URL.Query().Get(k)) }
func (c *Ctx) QInt(k string) int64 { return c.Int64(c.Q(k)) }

// Page reads page and size (at most 1000 rows).
func (c *Ctx) Page() (offset, limit int) {
	p, s := int(c.QInt("page")), int(c.QInt("size"))
	if s <= 0 {
		s = 20
	}
	s = min(s, 1000)
	return max(p-1, 0) * s, s
}

// Time reads a query parameter: RFC 3339, "2006-01-02 15:04:05", "2006-01-02" or unix milliseconds.
func (c *Ctx) Time(k string) (time.Time, bool) { return ParseTime(c.Q(k)) }

func ParseTime(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && len(s) >= 12 {
		return time.UnixMilli(n), true
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true
	}
	for _, f := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02", "2006/1/2 15:04:05", "2006/1/2 15:04", "2006/1/2"} {
		if t, err := time.ParseInLocation(f, s, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// IP is the client address. Forwarding headers count only when the direct peer is a local proxy.
func (c *Ctx) IP() string { return ClientIP(c.R) }

func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip != nil && (ip.IsLoopback() || ip.IsPrivate()) {
		if f := r.Header.Get("X-Real-IP"); net.ParseIP(f) != nil {
			return f
		}
		if f := r.Header.Get("X-Forwarded-For"); f != "" {
			parts := strings.Split(f, ",")
			if s := strings.TrimSpace(parts[len(parts)-1]); net.ParseIP(s) != nil {
				return s
			}
		}
	}
	return host
}

// Log writes an operation log entry in the given transaction (nil = the normal connection).
func (c *Ctx) Log(tx *gorm.DB, kind, entity string, id int64, title string, detail any) error {
	if tx == nil {
		tx = c.DB()
	}
	l := model.OpLog{Kind: kind, Entity: entity, RowID: id, Title: cut(title, 250), Detail: model.ToJSON(detail), IP: c.IP(), OK: true, CreatedAt: time.Now()}
	if c.User != nil {
		l.TenantID, l.DeptID, l.Username = c.User.TenantID, c.User.DeptID, c.User.Username
	}
	return tx.Create(&l).Error
}

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// Cut shortens s to n characters.
func Cut(s string, n int) string { return cut(s, n) }
