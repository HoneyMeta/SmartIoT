package server

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

// readCaptcha reads the number in the picture: it undoes the wave and compares with the letters of the font.
func readCaptcha(t *testing.T, data string) string {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(data, "data:image/png;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	const w, h = 48, 20
	for shift := range 14 {
		var on [h][w]bool
		for y := range h {
			dx := []int{0, 1, 2, 3, 3, 2, 1, 0, -1, -2, -3, -3, -2, -1}[(y+shift)%14]
			for x := range w {
				if px := x*3 + 1 - dx; px >= 0 && px < w*3 {
					c := color.RGBAModel.Convert(img.At(px, y*3+1)).(color.RGBA)
					on[y][x] = c.R < 130
				}
			}
		}
		out := ""
		for i := range 4 {
		search:
			for d := '0'; d <= '9'; d++ {
				for ox := range 3 {
					for oy := range 6 {
						g := image.NewGray(image.Rect(0, 0, w, h))
						f := font.Drawer{Dst: g, Src: image.White, Face: basicfont.Face7x13, Dot: fixed.P(4+i*11+ox, 12+oy)}
						f.DrawString(string(d))
						same := true
						for y := 0; y < h && same; y++ {
							for x := 4 + i*11; x < min(4+i*11+11, w); x++ {
								same = same && (g.GrayAt(x, y).Y > 0) == on[y][x]
							}
						}
						if same {
							out += string(d)
							break search
						}
					}
				}
			}
		}
		if len(out) == 4 {
			return out
		}
	}
	t.Fatal("the picture could not be read")
	return ""
}

// captcha solves one and adds the answer to a request.
func (c *client) captcha(b obj) obj {
	x := c.ok("GET", "/api/captcha", nil)
	b["captchaId"], b["captcha"] = x["id"], readCaptcha(c.t, fmt.Sprint(x["image"]))
	return b
}

func TestOwnPages(t *testing.T) {
	r := boot(t)
	role := r.add("role", obj{"name": "看", "code": "look", "scope": "all", "perms": []string{"device:read"}, "enabled": true})
	r.add("user", obj{"username": "eye", "name": "看的人", "password": "User-12345", "roles": []int64{role}, "enabled": true})
	c := r.as("eye", "User-12345")

	names := func(c *client, path, key string) (out []string) {
		for _, x := range c.ok("GET", path, nil)["list"].([]any) {
			out = append(out, fmt.Sprint(x.(obj)[key]))
		}
		return
	}
	if l := names(c, "/api/perms", "code"); len(l) != 1 || l[0] != "device:read" {
		t.Fatalf("perms: %v", l)
	}
	if all := len(names(r.client, "/api/perms", "code")); all < 60 {
		t.Fatalf("%d perms", all)
	}
	if l := c.ok("GET", "/api/settings", nil)["list"].([]any); len(l) != 0 {
		t.Fatalf("settings: %v", l)
	}
	c.fails(403, "PUT", "/api/settings", obj{"title": "x"})

	r.add("dict", obj{"type": "site", "value": "a", "label": "一厂", "sort": 2, "enabled": true})
	r.add("dict", obj{"type": "site", "value": "b", "label": "二厂", "sort": 1, "enabled": true})
	if l, _ := c.ok("GET", "/api/dicts", nil)["site"].([]any); len(l) != 2 || at(l, 0, "label") != "二厂" {
		t.Fatalf("dicts: %v", l)
	}
	r.add("notice", obj{"title": "停机检修", "content": "周六", "kind": "notice", "enabled": true})
	r.add("notice", obj{"title": "以后", "content": "x", "kind": "notice", "enabled": true, "startAt": time.Now().Add(time.Hour).Format("2006-01-02 15:04:05")})
	if l := names(c, "/api/notices", "title"); len(l) != 1 || l[0] != "停机检修" {
		t.Fatalf("notices: %v", l)
	}

	// Messages: read one, then all.
	eye := num(c.ok("GET", "/api/me", nil)["userId"])
	for i := range 3 {
		if err := r.s.Sys.Notify(1, []int64{eye, 9999}, "alert", fmt.Sprint("消息 ", i), "x", "/alerts"); err != nil {
			t.Fatal(err)
		}
	}
	m := c.ok("GET", "/api/messages?size=2", nil)
	if num(m["total"]) != 3 || num(m["unread"]) != 3 || len(m["rows"].([]any)) != 2 {
		t.Fatalf("messages: %v", m)
	}
	c.ok("POST", "/api/messages/read", obj{"ids": []any{at(m, "rows", 0, "id")}})
	if m = c.ok("GET", "/api/messages?unread=true", nil); num(m["total"]) != 2 {
		t.Fatalf("messages: %v", m)
	}
	c.ok("POST", "/api/messages/read", obj{})
	if m = c.ok("GET", "/api/messages", nil); num(m["unread"]) != 0 {
		t.Fatalf("messages: %v", m)
	}

	// A key of the interface: only what its owner may do, only from the addresses given, only so many calls a minute.
	c.fails(403, "POST", "/api/apikeys", obj{"name": "k", "perms": []string{"device:read"}})
	k := r.ok("POST", "/api/apikeys", obj{"name": "k", "perms": []string{"device:read"}, "ips": "127.0.0.1", "rate": 5, "enabled": true})
	call := func(path, secret string) int {
		st, _ := (&client{t: t, base: r.base}).raw("GET", path, nil, "X-App-Id", fmt.Sprint(k["appId"]), "X-App-Secret", secret)
		return st
	}
	sec := fmt.Sprint(k["secret"])
	if a, b, d := call("/api/e/device", sec), call("/api/e/product", sec), call("/api/e/device", "wrong"); a != 200 || b != 403 || d != 401 {
		t.Fatal(a, b, d)
	}
	full := 0
	for range 10 {
		if call("/api/e/device", sec) == 429 {
			full++
		}
	}
	if full == 0 {
		t.Fatal("no limit on calls")
	}
	r.ok("PUT", fmt.Sprintf("/api/e/api_key/%d", num(k["id"])), obj{"ips": "10.0.0.0/8"})
	until(t, "the address is refused", func() bool { return call("/api/e/device", sec) == 403 })
}
