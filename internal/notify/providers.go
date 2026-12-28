package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"strconv"
	"strings"
	"time"

	"smartiot/internal/i18n"
	"smartiot/internal/web"
)

// Config holds the account of a channel. Every kind uses its part.
type Config struct {
	// e-mail
	Host     string `json:"host"`
	Port     int    `json:"port"`
	TLS      string `json:"tls"` // ssl | starttls | none
	User     string `json:"user"`
	Password string `json:"password"`
	From     string `json:"from"`

	Secret string `json:"secret"`

	// robots and webhooks
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	AtAll   bool              `json:"atAll"`

	Topic string `json:"topic"`
}

// Msg is one rendered message for one kind of address.
type Msg struct {
	Tenant  int64
	Title   string
	Content string
	Link    string
	Lang    string
	Vars    map[string]any
}

func httpJSON(ctx context.Context, tenant int64, method, u string, head map[string]string, body []byte, out any) error {
	r, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	r.Header.Set("Content-Type", "application/json; charset=utf-8")
	for k, v := range head {
		if strings.EqualFold(k, "host") {
			r.Host = v
			continue
		}
		r.Header.Set(k, v)
	}
	p, err := web.Outbound(tenant).Do(r)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // the URL may contain a token
		}
		return err
	}
	defer p.Body.Close()
	b, err := io.ReadAll(io.LimitReader(p.Body, 1<<20))
	if err != nil {
		return err
	}
	if p.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d %s", p.StatusCode, web.Cut(string(b), 300))
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("answer is not JSON: %s", web.Cut(string(b), 200))
	}
	return nil
}

func post(ctx context.Context, tenant int64, u string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	var out struct {
		ErrCode *int   `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
		Code    *int   `json:"code"` // Feishu
		Msg     string `json:"msg"`
	}
	if err := httpJSON(ctx, tenant, "POST", u, nil, b, &out); err != nil {
		return err
	}
	if out.ErrCode != nil && *out.ErrCode != 0 {
		return refused{*out.ErrCode, out.ErrMsg}
	}
	if out.Code != nil && *out.Code != 0 {
		return refused{*out.Code, out.Msg}
	}
	return nil
}

// refused is the error answer of a provider.
type refused struct {
	code int
	msg  string
}

func (r refused) Error() string { return fmt.Sprintf("%d %s", r.code, r.msg) }

func hmac256(key []byte, s string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(s))
	return m.Sum(nil)
}

// ───────────── e-mail ─────────────

func noLine(s string) string { return strings.NewReplacer("\r", " ", "\n", " ").Replace(s) }

// Attachment is a file of an e-mail.
type Attachment struct {
	Name string
	Data []byte
}

func mailBody(c *Config, to []string, m *Msg, files []Attachment) []byte {
	var b bytes.Buffer
	from := c.From
	if from == "" {
		from = c.User
	}
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMessage-ID: <%s@%s>\r\nMIME-Version: 1.0\r\n", noLine(from), noLine(strings.Join(to, ", ")),
		mime.BEncoding.Encode("UTF-8", noLine(m.Title)), time.Now().Format(time.RFC1123Z), web.NewToken(12), "smartiot")
	enc := func(d []byte) {
		s := base64.StdEncoding.EncodeToString(d)
		for len(s) > 76 {
			b.WriteString(s[:76] + "\r\n")
			s = s[76:]
		}
		b.WriteString(s + "\r\n")
	}
	kind := "text/plain"
	if strings.HasPrefix(strings.TrimSpace(m.Content), "<") {
		kind = "text/html"
	}
	if len(files) == 0 {
		fmt.Fprintf(&b, "Content-Type: %s; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n", kind)
		enc([]byte(m.Content))
		return b.Bytes()
	}
	mark := web.NewToken(16)
	fmt.Fprintf(&b, "Content-Type: multipart/mixed; boundary=%s\r\n\r\n--%s\r\nContent-Type: %s; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n", mark, mark, kind)
	enc([]byte(m.Content))
	for _, f := range files {
		n := mime.BEncoding.Encode("UTF-8", noLine(f.Name))
		fmt.Fprintf(&b, "--%s\r\nContent-Type: application/octet-stream; name=\"%s\"\r\nContent-Disposition: attachment; filename=\"%s\"\r\nContent-Transfer-Encoding: base64\r\n\r\n", mark, n, n)
		enc(f.Data)
	}
	fmt.Fprintf(&b, "--%s--\r\n", mark)
	return b.Bytes()
}

func mail(ctx context.Context, c *Config, to []string, m *Msg, files []Attachment) error {
	if c.Host == "" {
		return errors.New("没有填邮件服务器")
	}
	port := c.Port
	if port == 0 {
		port = map[string]int{"starttls": 587, "none": 25}[c.TLS]
		if port == 0 {
			port = 465
		}
	}
	conn, err := web.Dial(ctx, m.Tenant, "tcp", net.JoinHostPort(c.Host, strconv.Itoa(port)))
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(40 * time.Second))
	tc := &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12}
	if c.TLS == "" || c.TLS == "ssl" {
		conn = tls.Client(conn, tc)
	}
	s, err := smtp.NewClient(conn, c.Host)
	if err != nil {
		return err
	}
	defer s.Close()
	if c.TLS == "starttls" {
		if err := s.StartTLS(tc); err != nil {
			return err
		}
	}
	if c.User != "" && c.Password != "" {
		var a smtp.Auth = smtp.PlainAuth("", c.User, c.Password, c.Host)
		if c.TLS == "none" {
			a = plainAuth{c.User, c.Password}
		}
		if ok, mech := s.Extension("AUTH"); ok && !strings.Contains(mech, "PLAIN") && strings.Contains(mech, "LOGIN") {
			a = &loginAuth{user: c.User, pass: c.Password}
		}
		if err := s.Auth(a); err != nil {
			return err
		}
	}
	from := c.From
	if i := strings.LastIndexByte(from, '<'); i >= 0 {
		from = strings.TrimRight(from[i+1:], "> ")
	}
	if from == "" {
		from = c.User
	}
	if err := s.Mail(from); err != nil {
		return err
	}
	for _, t := range to {
		if err := s.Rcpt(t); err != nil {
			return fmt.Errorf("%s: %w", t, err)
		}
	}
	w, err := s.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(mailBody(c, to, m, files)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return s.Quit()
}

// plainAuth allows the PLAIN method without TLS, for mail servers inside a plant that offer nothing else.
type plainAuth struct{ user, pass string }

func (a plainAuth) Start(*smtp.ServerInfo) (string, []byte, error) {
	return "PLAIN", []byte("\x00" + a.user + "\x00" + a.pass), nil
}
func (a plainAuth) Next([]byte, bool) ([]byte, error) { return nil, nil }

type loginAuth struct {
	user, pass string
	step       int
}

func (a *loginAuth) Start(*smtp.ServerInfo) (string, []byte, error) { return "LOGIN", nil, nil }
func (a *loginAuth) Next(_ []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	a.step++
	switch a.step {
	case 1:
		return []byte(a.user), nil
	case 2:
		return []byte(a.pass), nil
	}
	return nil, errors.New("unexpected question of the mail server")
}

// ───────────── group robots ─────────────

func dingRobot(ctx context.Context, c *Config, phones []string, m *Msg) error {
	u := c.URL
	if c.Secret != "" {
		ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
		u += "&timestamp=" + ts + "&sign=" + url.QueryEscape(base64.StdEncoding.EncodeToString(hmac256([]byte(c.Secret), ts+"\n"+c.Secret)))
	}
	text := "### " + m.Title + "\n\n" + strings.ReplaceAll(m.Content, "\n", "\n\n")
	for _, p := range phones {
		text += " @" + p
	}
	if m.Link != "" {
		text += "\n\n[" + i18n.T(m.Lang, "查看") + "](" + m.Link + ")"
	}
	return post(ctx, m.Tenant, u, map[string]any{"msgtype": "markdown", "markdown": map[string]string{"title": m.Title, "text": text},
		"at": map[string]any{"atMobiles": phones, "isAtAll": c.AtAll}})
}

func wecomRobot(ctx context.Context, c *Config, phones []string, m *Msg) error {
	at := append([]string{}, phones...)
	if c.AtAll {
		at = append(at, "@all")
	}
	text := m.Title + "\n" + m.Content
	if m.Link != "" {
		text += "\n" + m.Link
	}
	return post(ctx, m.Tenant, c.URL, map[string]any{"msgtype": "text", "text": map[string]any{"content": web.Cut(text, 2000), "mentioned_mobile_list": at}})
}

func feishuRobot(ctx context.Context, c *Config, m *Msg) error {
	text := m.Title + "\n" + m.Content
	if m.Link != "" {
		text += "\n" + m.Link
	}
	if c.AtAll {
		text += "\n<at user_id=\"all\"></at>"
	}
	b := map[string]any{"msg_type": "text", "content": map[string]string{"text": text}}
	if c.Secret != "" {
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		b["timestamp"], b["sign"] = ts, base64.StdEncoding.EncodeToString(hmac256([]byte(ts+"\n"+c.Secret), ""))
	}
	return post(ctx, m.Tenant, c.URL, b)
}

func webhook(ctx context.Context, c *Config, m *Msg) error {
	b, err := json.Marshal(map[string]any{"title": m.Title, "content": m.Content, "link": m.Link, "vars": m.Vars, "at": time.Now().UnixMilli()})
	if err != nil {
		return err
	}
	h := map[string]string{}
	for k, v := range c.Headers {
		h[k] = v
	}
	if c.Secret != "" {
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		h["X-Timestamp"], h["X-Signature"] = ts, hex.EncodeToString(hmac256([]byte(c.Secret), ts+"."+string(b)))
	}
	return httpJSON(ctx, m.Tenant, "POST", c.URL, h, b, nil)
}
