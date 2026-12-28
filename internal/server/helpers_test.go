package server

import (
	"bufio"
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/xuri/excelize/v2"
)

// postbox is a small SMTP server that keeps what it gets. It knows the ways of signing in given to it; the account is u with the password p.
func postbox(t *testing.T, auth ...string) (addr string, got chan string) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	got = make(chan string, 10)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				r := bufio.NewReader(c)
				say := func(s string) { _, _ = io.WriteString(c, s+"\r\n") }
				b64 := base64.StdEncoding.EncodeToString
				line := func() string { s, _ := r.ReadString('\n'); return strings.TrimSpace(s) }
				say("220 test")
				for {
					s, err := r.ReadString('\n')
					if err != nil {
						return
					}
					switch cmd := strings.ToUpper(strings.Fields(s + " x")[0]); cmd {
					case "EHLO", "HELO":
						if len(auth) > 0 {
							say("250-test")
							say("250 AUTH " + strings.Join(auth, " "))
							continue
						}
						say("250 test")
					case "AUTH":
						ok := strings.TrimSpace(s) == "AUTH PLAIN "+b64([]byte("\x00u\x00p")) && slices.Contains(auth, "PLAIN")
						if strings.TrimSpace(s) == "AUTH LOGIN" {
							say("334 " + b64([]byte("Username:")))
							user := line()
							say("334 " + b64([]byte("Password:")))
							ok = user == b64([]byte("u")) && line() == b64([]byte("p"))
						}
						if ok {
							say("235 welcome")
						} else {
							say("535 who are you")
						}
					case "DATA":
						say("354 go")
						var b strings.Builder
						for {
							s, err := r.ReadString('\n')
							if err != nil {
								return
							}
							if s == ".\r\n" {
								break
							}
							b.WriteString(strings.TrimPrefix(s, "."))
						}
						got <- b.String()
						say("250 ok")
					case "QUIT":
						say("221 bye")
						return
					default:
						say("250 ok")
					}
				}
			}()
		}
	}()
	return l.Addr().String(), got
}

func sheet(t *testing.T, b []byte) [][]string {
	t.Helper()
	x, err := excelize.OpenReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	l, err := x.GetRows("Sheet1")
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// at follows a path into decoded JSON.
func at(v any, path ...any) any {
	for _, p := range path {
		switch k := p.(type) {
		case string:
			m, _ := v.(obj)
			v = m[k]
		case int:
			l, _ := v.([]any)
			if k >= len(l) {
				return nil
			}
			v = l[k]
		}
	}
	return v
}

func mac(key []byte, s string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(s))
	return m.Sum(nil)
}

func viewer(r *rig, name string, role int64) (*client, int64) {
	pw := rand.Text() + "x5"
	id := r.add("user", obj{"username": name, "name": name, "roles": []int64{role}, "password": pw, "enabled": true})
	return r.as(name, pw), id
}

// regs is a Modbus slave with holding registers.
type regs struct {
	mu sync.Mutex
	v  map[uint16]uint16
}

func (r *regs) Read(_ byte, addr, n uint16) ([]uint16, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]uint16, n)
	for i := range out {
		out[i] = r.v[addr+uint16(i)]
	}
	return out, true
}

func (r *regs) Write(_ byte, addr uint16, v []uint16) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, x := range v {
		r.v[addr+uint16(i)] = x
	}
	return true
}

func (r *regs) set(addr, v uint16) { r.Write('h', addr, []uint16{v}) }
func (r *regs) get(addr uint16) uint16 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.v[addr]
}
