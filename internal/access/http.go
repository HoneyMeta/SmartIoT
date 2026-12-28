package access

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"smartiot/internal/core"
	"smartiot/internal/web"
)

// Devices without a permanent connection use HTTP: POST /d/{product key}/{device code}/{kind} with the same kinds and bodies as the MQTT
// topics. The answer carries the commands that wait for the device. Sign-in: Basic, Digest, or the headers below.

var kinds = map[string]bool{"property": true, "event": true, "reply": true, "info": true, "beat": true, "sub": true, "raw": true,
	"time": true, "shadow": true, "down": true, "data": true}

func (g *Gate) httpRoutes() {
	g.App.Handle("POST /d/{product}/{device}/{kind}", web.Public, g.httpDevice)
	g.App.Handle("GET /d/{product}/{device}/{kind}", web.Public, g.httpDevice)
}

const realm = "SmartIoT"

var nonceKey = func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }()

func nonce(t time.Time) string {
	ts := strconv.FormatInt(t.Unix(), 16)
	m := hmac.New(sha256.New, nonceKey)
	m.Write([]byte(ts))
	return ts + "-" + hex.EncodeToString(m.Sum(nil))[:32]
}

func nonceOK(s string) bool {
	ts, _, _ := strings.Cut(s, "-")
	n, err := strconv.ParseInt(ts, 16, 64)
	if err != nil {
		return false
	}
	t := time.Unix(n, 0)
	return hmac.Equal([]byte(nonce(t)), []byte(s)) && time.Since(t) < 5*time.Minute
}

func md5hex(s string) string { h := md5.Sum([]byte(s)); return hex.EncodeToString(h[:]) }

// Digest reads the parameters of an Authorization: Digest header.
func Digest(s string) map[string]string {
	m := map[string]string{}
	for s != "" {
		k, rest, ok := strings.Cut(s, "=")
		if !ok {
			break
		}
		k = strings.ToLower(strings.Trim(k, " ,"))
		if strings.HasPrefix(rest, `"`) {
			v, r, _ := strings.Cut(rest[1:], `"`)
			m[k], s = v, r
		} else {
			v, r, _ := strings.Cut(rest, ",")
			m[k], s = strings.TrimSpace(v), r
		}
	}
	return m
}

// DigestResponse computes the response value of HTTP digest authentication (RFC 2617); SIP uses the same.
func DigestResponse(p map[string]string, user, pass, method string) string {
	ha1 := md5hex(user + ":" + p["realm"] + ":" + pass)
	ha2 := md5hex(method + ":" + p["uri"])
	if p["qop"] != "" {
		return md5hex(strings.Join([]string{ha1, p["nonce"], p["nc"], p["cnonce"], p["qop"], ha2}, ":"))
	}
	return md5hex(ha1 + ":" + p["nonce"] + ":" + ha2)
}

// httpLogin signs a device in: Basic, Digest, X-Device-Secret (the secret or "<seconds>:<signature>"), or ?k= in the URL.
func (g *Gate) httpLogin(r *http.Request, product, code string) (*core.Device, error) {
	cr := core.Credentials{ProductKey: product, Code: code}
	if a := r.Header.Get("Authorization"); strings.HasPrefix(a, "Digest ") {
		p := Digest(a[7:])
		d, err := g.Core.ByCode(code)
		if err != nil {
			return nil, err
		}
		if d.Secret() == "" || !nonceOK(p["nonce"]) || p["username"] != code || p["realm"] != realm || p["uri"] != r.URL.RequestURI() ||
			subtle.ConstantTimeCompare([]byte(DigestResponse(p, code, d.Secret(), r.Method)), []byte(p["response"])) != 1 {
			return nil, core.ErrBadLogin
		}
		cr.Password = d.Secret() // proven without being sent
	} else if u, pw, ok := r.BasicAuth(); ok {
		if u != code {
			return nil, core.ErrBadLogin
		}
		cr.Password = pw
	} else if v := r.Header.Get("X-Device-Secret"); v != "" {
		cr.Password = v
	} else {
		cr.Password = r.URL.Query().Get("k")
	}
	if r.TLS != nil && len(r.TLS.PeerCertificates) > 0 {
		cr.Cert = r.TLS.PeerCertificates[0].Subject.CommonName == code
	}
	return g.Core.Login(cr)
}

func (g *Gate) httpDevice(c *web.Ctx) (any, error) {
	kind := c.R.PathValue("kind")
	if !kinds[kind] {
		return nil, web.ErrNotFound
	}
	d, err := g.httpLogin(c.R, c.R.PathValue("product"), c.R.PathValue("device"))
	if err != nil && (c.R.Header.Get("Authorization") != "" || c.R.Header.Get("X-Device-Secret") != "" || c.Q("k") != "") { // the first request of Digest comes without
		g.strange(0, 0, "http", core.Credentials{ProductKey: c.R.PathValue("product"), Code: c.R.PathValue("device"), Password: "?"}, c.IP(), nil, err)
	}
	switch {
	case errors.Is(err, core.ErrBadLogin) || errors.Is(err, core.ErrUnknownDevice):
		c.W.Header().Add("WWW-Authenticate", fmt.Sprintf(`Digest realm="%s", qop="auth", nonce="%s", algorithm=MD5`, realm, nonce(time.Now())))
		c.W.Header().Add("WWW-Authenticate", fmt.Sprintf(`Basic realm="%s"`, realm))
		return nil, web.Err(401, "设备认证失败")
	case errors.Is(err, core.ErrDisabled):
		return nil, web.Err(403, "设备已禁用")
	case err != nil:
		return nil, err
	}
	b, err := c.Body()
	if err != nil {
		return nil, err
	}
	ans, cmds, err := g.pull(d, kind, b, From{Transport: "http", Topic: c.R.URL.Path, Remote: c.IP()})
	if err != nil {
		return nil, web.Bad("报文解析失败：%s", err.Error())
	}
	if kind == "raw" && len(cmds) == 0 {
		// Private formats get exactly what the script answered.
		c.W.Header().Set("Content-Type", "application/octet-stream")
		c.W.WriteHeader(200)
		_, _ = c.W.Write(ans)
		return web.Done, nil
	}
	out := map[string]any{"ok": true, "commands": cmds}
	if len(ans) > 0 && json.Valid(ans) {
		out["data"] = json.RawMessage(ans)
	}
	return out, nil
}

// pull handles one request of a device that fetches its commands itself.
func (g *Gate) pull(d *core.Device, kind string, b []byte, f From) (answer []byte, cmds []any, err error) {
	cmds = []any{}
	f.Kind = kind
	if kind == "data" {
		f.Kind = ""
	}
	if kind == "down" {
		g.beat(d)
	} else if answer, err = g.ask(d, b, f); err != nil {
		return nil, nil, err
	}
	l, err := g.Core.Take(d, 20)
	if err != nil {
		return nil, nil, err
	}
	for _, dl := range l {
		x, err := g.Encode(d, dl)
		g.Core.Trace(d, "down", f.Transport, f.Topic, x, nil, err)
		if err != nil {
			g.Core.Reply(d, dl.No, false, nil, err.Error())
			continue
		}
		if json.Valid(x) {
			cmds = append(cmds, json.RawMessage(x))
		} else {
			cmds = append(cmds, map[string]any{"no": dl.No, "hex": hex.EncodeToString(x)})
		}
	}
	return answer, cmds, nil
}
