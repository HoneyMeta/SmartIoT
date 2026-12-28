package access

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"smartiot/internal/core"
)

// FrameConf says how a byte stream is cut into messages.
type FrameConf struct {
	Mode      string `json:"mode"`      // none (every read is a message) | delimiter | length | fixed
	Delimiter string `json:"delimiter"` // hexadecimal, e.g. 0d0a
	Keep      bool   `json:"keep"`      // the message keeps its delimiter
	Header    string `json:"header"`    // hexadecimal start mark; bytes in front of it are skipped
	Offset    int    `json:"offset"`    // position of the length field
	Bytes     int    `json:"bytes"`     // its size: 1, 2 or 4
	Little    bool   `json:"little"`    // little endian
	Adjust    int    `json:"adjust"`    // total length = field value + adjust
	Size      int    `json:"size"`      // fixed length
	Gap       int    `json:"gap"`       // mode none: milliseconds of silence that end a message
	Max       int    `json:"max"`
}

type framer struct {
	c      FrameConf
	delim  []byte
	header []byte
	buf    []byte
}

func newFramer(c FrameConf) (*framer, error) {
	f := &framer{c: c}
	var err error
	if c.Max <= 0 {
		f.c.Max = 64 << 10
	}
	switch c.Mode {
	case "", "none":
	case "delimiter":
		if f.delim, err = HexBytes(c.Delimiter); err != nil {
			return nil, err
		}
		if len(f.delim) == 0 {
			return nil, errors.New("分包：没有填分隔符")
		}
	case "length":
		if c.Bytes != 1 && c.Bytes != 2 && c.Bytes != 4 {
			return nil, errors.New("分包：长度字段要是 1、2 或 4 个字节")
		}
		if c.Offset < 0 || c.Offset > 1024 {
			return nil, errors.New("分包：长度字段的位置不对")
		}
	case "fixed":
		if c.Size <= 0 || c.Size > f.c.Max {
			return nil, errors.New("分包：固定长度不对")
		}
	default:
		return nil, fmt.Errorf("分包方式不对：%s", c.Mode)
	}
	f.header, err = HexBytes(c.Header)
	return f, err
}

// feed adds received bytes and returns the complete messages.
func (f *framer) feed(b []byte) (out [][]byte, err error) {
	if f.c.Mode == "" || f.c.Mode == "none" {
		return [][]byte{append([]byte(nil), b...)}, nil
	}
	f.buf = append(f.buf, b...)
	take := func(n int) { out = append(out, append([]byte(nil), f.buf[:n]...)); f.buf = f.buf[n:] }
	for len(f.buf) > 0 {
		if len(f.header) > 0 {
			i := bytes.Index(f.buf, f.header)
			if i < 0 {
				// The start mark itself may be cut in half.
				if n := len(f.buf) - len(f.header) + 1; n > 0 {
					f.buf = f.buf[n:]
				}
				break
			}
			f.buf = f.buf[i:]
		}
		n := 0
		switch f.c.Mode {
		case "delimiter":
			i := bytes.Index(f.buf[len(f.header):], f.delim)
			if i < 0 {
				if len(f.buf) > f.c.Max {
					return out, errors.New("一直没有收到分隔符")
				}
				return out, nil
			}
			i += len(f.header)
			if f.c.Keep {
				take(i + len(f.delim))
			} else {
				if i > 0 {
					take(i)
				}
				f.buf = f.buf[len(f.delim):]
			}
			continue
		case "fixed":
			n = f.c.Size
		case "length":
			if len(f.buf) < f.c.Offset+f.c.Bytes {
				return out, nil
			}
			var x [4]byte
			v := f.buf[f.c.Offset : f.c.Offset+f.c.Bytes]
			if f.c.Little {
				copy(x[:], v)
				n = int(binary.LittleEndian.Uint32(x[:]))
			} else {
				copy(x[4-len(v):], v)
				n = int(binary.BigEndian.Uint32(x[:]))
			}
			n += f.c.Adjust
			if n < f.c.Offset+f.c.Bytes || n > f.c.Max {
				if len(f.header) > 0 {
					f.buf = f.buf[1:] // a start mark inside other data: look for the next one
					continue
				}
				return out, fmt.Errorf("报文长度不对：%d", n)
			}
		}
		if len(f.buf) < n {
			return out, nil
		}
		take(n)
	}
	return out, nil
}

// RegisterConf says how a device tells who it is.
type RegisterConf struct {
	Mode    string `json:"mode"`    // text | hex | regex | hexregex | json | script | none
	Pattern string `json:"pattern"` // named groups code, key and product
	Answer  string `json:"answer"`  // sent after a successful sign-in; "hex:…" for bytes, otherwise text
}

// BeatConf describes heartbeat packets.
type BeatConf struct {
	Text   string `json:"text"` // "hex:…" for bytes, otherwise text; several separated by |
	Answer string `json:"answer"`
}

// literal reads "hex:0d0a" or plain text with \r \n \t.
func literal(s string) ([]byte, error) {
	if h, ok := strings.CutPrefix(s, "hex:"); ok {
		return HexBytes(h)
	}
	return []byte(strings.NewReplacer(`\r`, "\r", `\n`, "\n", `\t`, "\t").Replace(s)), nil
}

type registrar struct {
	mode    string
	re      *regexp.Regexp
	answer  []byte
	beats   [][]byte
	beatAns []byte
}

func newRegistrar(r RegisterConf, b BeatConf) (*registrar, error) {
	x := &registrar{mode: r.Mode}
	var err error
	switch r.Mode {
	case "", "text", "hex", "json", "script", "none":
	case "regex", "hexregex":
		if x.re, err = regexp.Compile(r.Pattern); err != nil {
			return nil, fmt.Errorf("注册包的正则表达式不对：%w", err)
		}
		if x.re.SubexpIndex("code") < 0 {
			return nil, errors.New("注册包的正则表达式里要有 (?P<code>…)")
		}
	default:
		return nil, fmt.Errorf("注册方式不对：%s", r.Mode)
	}
	if x.answer, err = literal(r.Answer); err != nil {
		return nil, err
	}
	if x.beatAns, err = literal(b.Answer); err != nil {
		return nil, err
	}
	if b.Text != "" {
		for _, s := range strings.Split(b.Text, "|") {
			v, err := literal(s)
			if err != nil {
				return nil, err
			}
			if len(v) > 0 {
				x.beats = append(x.beats, v)
			}
		}
	}
	return x, nil
}

func (r *registrar) isBeat(b []byte) bool {
	t := bytes.TrimSpace(b)
	for _, x := range r.beats {
		if bytes.Equal(b, x) || bytes.Equal(t, x) {
			return true
		}
	}
	return false
}

// read extracts the credentials from a registration packet. The script mode is handled by the caller.
func (r *registrar) read(b []byte) (cr core.Credentials, ok bool) {
	groups := func(s string) bool {
		m := r.re.FindStringSubmatch(s)
		if m == nil {
			return false
		}
		get := func(n string) string {
			if i := r.re.SubexpIndex(n); i >= 0 {
				return m[i]
			}
			return ""
		}
		cr = core.Credentials{Code: get("code"), Password: get("key"), ProductKey: get("product")}
		return true
	}
	switch r.mode {
	case "", "text":
		s := strings.TrimSpace(strings.Trim(string(b), "\x00"))
		cr.Code, cr.Password, _ = strings.Cut(s, ",")
	case "hex":
		cr.Code = hex.EncodeToString(b)
	case "regex":
		ok = groups(string(b))
	case "hexregex":
		ok = groups(hex.EncodeToString(b))
	case "json":
		var m map[string]any
		if json.Unmarshal(b, &m) != nil {
			return cr, false
		}
		for _, k := range []string{"device", "code", "id", "imei"} {
			if v := str(m[k]); v != "" && cr.Code == "" {
				cr.Code = v
			}
		}
		for _, k := range []string{"key", "secret", "password", "sign"} {
			if v := str(m[k]); v != "" && cr.Password == "" {
				cr.Password = v
			}
		}
		cr.ProductKey = str(m["product"])
	}
	return cr, core.ValidCode(cr.Code)
}
