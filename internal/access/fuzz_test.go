package access

import (
	"bytes"
	"testing"
)

func FuzzFramer(f *testing.F) {
	f.Add([]byte("abc\r\ndef\r\n"), byte(0), byte(3))
	f.Add([]byte{0xaa, 0x55, 0, 6, 1, 2, 0xaa, 0x55, 0, 5, 9}, byte(1), byte(1))
	f.Add([]byte{1, 2, 3, 4, 5, 6, 7, 8, 9}, byte(4), byte(2))
	confs := []FrameConf{{Mode: "delimiter", Delimiter: "0d0a"}, {Mode: "length", Header: "aa55", Offset: 2, Bytes: 2, Max: 512}, {Mode: "length", Offset: 1, Bytes: 1, Adjust: 2, Max: 100},
		{Mode: "length", Offset: 0, Bytes: 4, Little: true, Adjust: 4}, {Mode: "fixed", Size: 4}, {Mode: "fixed", Size: 7, Header: "01"}, {Mode: "delimiter", Delimiter: "16", Header: "68", Keep: true},
		{Mode: "delimiter", Delimiter: "7e", Header: "7e"}, {}}
	f.Fuzz(func(t *testing.T, b []byte, kind, cut byte) {
		c := confs[int(kind)%len(confs)]
		all := func(size int) (out [][]byte) {
			x, err := newFramer(c)
			if err != nil {
				t.Fatal(err)
			}
			for r := b; len(r) > 0; {
				n := min(size, len(r))
				l, err := x.feed(r[:n])
				if out = append(out, l...); err != nil {
					return
				}
				r = r[n:]
			}
			return
		}
		one := all(len(b) + 1)
		if len(bytes.Join(one, nil)) > len(b) {
			t.Fatal("more bytes than came in")
		}
		if c.Mode == "" {
			return
		}
		// However the network cuts the stream, the messages are the same.
		if two := all(int(cut)%9 + 1); !bytes.Equal(bytes.Join(one, []byte("|")), bytes.Join(two, []byte("|"))) {
			t.Fatalf("%x in pieces of %d: %x, at once: %x", b, int(cut)%9+1, two, one)
		}
	})
}

func FuzzJSON(f *testing.F) {
	for _, s := range []string{`{"t":1}`, `[{"props":{"a":1},"ts":1}]`, `{"devices":[{"device":"x","props":{"a":null}}]}`, `{"event":"e","data":{"a":[1]}}`, `{"no":5,"ok":false,"msg":"x"}`, `{"beat":true}`, `{"info":{"a":{}}}`, `null`, `[[]]`} {
		f.Add("props", []byte(s))
		f.Add("event", []byte(s))
		f.Add("", []byte(s))
	}
	f.Fuzz(func(t *testing.T, kind string, b []byte) {
		_, _ = parseJSON(kind, b)
		for _, m := range []string{"text", "hex", "json"} {
			r, _ := newRegistrar(RegisterConf{Mode: m}, BeatConf{Text: "ping|hex:00"})
			r.isBeat(b)
			r.read(b)
		}
	})
}
