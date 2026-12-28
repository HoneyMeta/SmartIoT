package codec

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// run evaluates an expression with the functions that scripts have.
func run(t *testing.T, expr string) (any, error) {
	t.Helper()
	s, err := Compile("function transform(m){ return {v: " + expr + "} }")
	if err != nil {
		t.Fatalf("%s: %v", expr, err)
	}
	v, err := s.Transform(nil)
	if err != nil {
		return nil, err
	}
	return v.(map[string]any)["v"], nil
}

// The expected values come from the documents that define the algorithms or from other implementations of them.
func TestHelpers(t *testing.T) {
	for expr, want := range map[string]string{
		`hex("01 03,0x0A\nff")`:             `[1,3,10,255]`,
		`toHex([1, 171, 255])`:              `"01ABFF"`,
		`toHex("AZ")`:                       `"415A"`,
		`text([228,184,173])`:               `"中"`,
		`bytes("中")`:                        `[228,184,173]`,
		`base64("Man")`:                     `"TWFu"`,
		`unbase64("TWFu")`:                  `[77,97,110]`,
		`u8([1,200],1)`:                     `200`,
		`i8([1,200],1)`:                     `-56`,
		`u16([0x12,0x34],0)`:                `4660`,
		`i16([0xff,0xfe],0)`:                `-2`,
		`u32([0xff,0,0,1],0)`:               `4278190081`,
		`i32([0xff,0xff,0xff,0xff],0)`:      `-1`,
		`u16le([0x34,0x12],0)`:              `4660`,
		`i16le([0xfe,0xff],0)`:              `-2`,
		`u32le([1,0,0,0xff],0)`:             `4278190081`,
		`i32le([0xff,0xff,0xff,0xff],0)`:    `-1`,
		`f32([0x41,0xac,0,0],0)`:            `21.5`,
		`f32le([0,0,0xac,0x41],0)`:          `21.5`,
		`f64([0x40,0x35,0x80,0,0,0,0,0],0)`: `21.5`,
		`bcd([0x20,0x26,0x12],0,3)`:         `"202612"`,
		`bit(5,0) && !bit(5,1) && bit(5,2)`: `true`,
		`p16(4660)`:                         `[18,52]`,
		`p16(-2)`:                           `[255,254]`,
		`p32(1)`:                            `[0,0,0,1]`,
		`pf32(21.5)`:                        `[65,172,0,0]`,
		`p16le(4660)`:                       `[52,18]`,
		`p32le(1)`:                          `[1,0,0,0]`,
		`crc16([1,3,0,0,0,10])`:             `[197,205]`, // the usual example of a Modbus request
		`crc16("123456789")`:                `[55,75]`,   // CRC-16/MODBUS: 0x4B37
		`crc16ccitt("123456789")`:           `10673`,     // CRC-16/CCITT-FALSE: 0x29B1
		`sum8([250,10])`:                    `4`,
		`xor8([1,2,4])`:                     `7`,
		`md5("abc")`:                        `"900150983cd24fb0d6963f7d28e17f72"`,
		`sha1("abc")`:                       `"a9993e364706816aba3e25717850c26c9cd0d89d"`,
		`sha256("abc")`:                     `"ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"`,
		`hmacMd5("Jefe","what do ya want for nothing?")`:    `"750c783e6ab0b503eaa86e310a5db738"`, // RFC 2202
		`hmacSha1("Jefe","what do ya want for nothing?")`:   `"effcdf6ae5eb2fa2d27416d5f184df9c259a7c79"`,
		`hmacSha256("Jefe","what do ya want for nothing?")`: `"5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843"`, // RFC 4231
		// FIPS 197, appendix C.1; the second block is the padding.
		`toHex(encrypt("aes-ecb", hex("000102030405060708090a0b0c0d0e0f"), hex("00112233445566778899aabbccddeeff"))).slice(0,32)`: `"69C4E0D86A7B0430D8CDB78070B4C55A"`,
		// SP 800-38A, F.2.1 and F.5.1
		`toHex(encrypt("aes-cbc", hex("2b7e151628aed2a6abf7158809cf4f3c"), hex("6bc1bee22e409f96e93d7e117393172a"), hex("000102030405060708090a0b0c0d0e0f"))).slice(0,32)`: `"7649ABAC8119B246CEE98E9B12E9197D"`,
		`toHex(encrypt("aes-ctr", hex("2b7e151628aed2a6abf7158809cf4f3c"), hex("6bc1bee22e409f96e93d7e117393172a"), hex("f0f1f2f3f4f5f6f7f8f9fafbfcfdfeff")))`:             `"874D6191B620E3261BEF6864990DB6CE"`,
		`toHex(encrypt("des-ecb", hex("133457799BBCDFF1"), hex("0123456789ABCDEF"))).slice(0,16)`:                                                                          `"85E813540F0AB405"`,
		`text(decrypt("des3-cbc", "0123456789abcdef", encrypt("des3-cbc", "0123456789abcdef", "报文", "12345678"), "12345678"))`:                                             `"报文"`,
		`concat([1], 2, "a", hex("ff"))`:                 `[1,2,97,255]`,
		`xml('<a x="1"><b>2</b><b>3</b><c>t</c></a>').a`: `{"@x":"1","b":["2","3"],"c":"t"}`,
		`new Date(0)`:                         `"1970-01-01T00:00:00.000Z"`,
		`[1/0, 0/0, undefined, function(){}]`: `[null,null,null,null]`,
		`text(new Uint8Array([65,66]))`:       `"AB"`,
	} {
		v, err := run(t, expr)
		b, _ := json.Marshal(v)
		if got := string(b); err != nil || got != want {
			t.Errorf("%s = %s (%v), should be %s", expr, got, err, want)
		}
	}
	for expr, want := range map[string]string{
		`u16([1],0)`:                     `1 字节`,
		`u8([1],-1)`:                     `字节`,
		`u8([1],1e15)`:                   `字节`,
		`hex("0g")`:                      `十六进制`,
		`toHex([256])`:                   `256`,
		`toHex([1.5])`:                   `1.5`,
		`unbase64("*")`:                  `base64`,
		`encrypt("aes-ecb","short","x")`: `key size`,
		`encrypt("rot-13","short","x")`:  `rot-13`,
		`encrypt("aes-xyz","0123456789abcdef","x")`:     `aes-xyz`,
		`encrypt("aes-cbc","0123456789abcdef","x","1")`: `16`,
		`decrypt("aes-ecb","0123456789abcdef","x")`:     `16`,
		`nobody()`: `nobody`,
	} {
		if v, err := run(t, expr); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s = %v, %v", expr, v, err)
		}
	}
}

func TestDecode(t *testing.T) {
	s, err := Compile(`
		function decode(b, ctx) {
			switch (b[0]) {
			case 1: return {props: {t: i16(b, 1) / 10, old: ctx.props.t}, answer: [6]};
			case 2: return [{device: 7, props: {a: 1}, ts: 5}, {event: "e", data: {x: 1}}, {reply: {no: 12, ok: false, msg: "no"}}, {info: {fw: "1"}}, {beat: true}];
			case 3: return {register: "D-1", key: 9};
			case 4: return 5;
			case 5: throw new Error("broken");
			case 6: log("seen", {a: 1}, 2); return null;
			}
		}
		function encode(cmd) { return cmd.kind == "raw" ? "txt" : cmd.params.none ? undefined : [1, cmd.params.v ? 1 : 0] }`)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Has("decode") || s.Has("transform") {
		t.Error("functions of the script")
	}
	r, err := s.Decode([]byte{1, 0xff, 0x38}, Context{Props: map[string]any{"t": 1.5}})
	if err != nil || len(r.Messages) != 1 || r.Messages[0].Props["t"] != int64(-20) || r.Messages[0].Props["old"] != 1.5 || string(r.Reply) != "\x06" {
		t.Errorf("%+v %v", r, err)
	}
	r, err = s.Decode([]byte{2}, Context{})
	var kinds []string
	for _, m := range r.Messages {
		kinds = append(kinds, m.Kind)
	}
	if err != nil || strings.Join(kinds, " ") != "props event reply info beat" || r.Messages[0].Device != "7" || r.Messages[0].TS != 5 || r.Messages[2].No != "12" || r.Messages[2].OK || r.Messages[2].Msg != "no" {
		t.Errorf("%+v %v", r, err)
	}
	if r, err = s.Decode([]byte{3}, Context{}); err != nil || r.Register != "D-1" || r.Key != "9" {
		t.Errorf("%+v %v", r, err)
	}
	if _, err = s.Decode([]byte{4}, Context{}); err == nil {
		t.Error("a number is no message")
	}
	if _, err = s.Decode([]byte{5}, Context{}); err == nil || !strings.Contains(err.Error(), "broken") {
		t.Error(err)
	}
	if r, err = s.Decode([]byte{6}, Context{}); err != nil || len(r.Messages) != 0 || len(r.Logs) != 1 || r.Logs[0] != `seen {"a":1} 2` {
		t.Errorf("%+v %v", r, err)
	}
	if b, _, err := s.Encode(Command{Kind: "property", Params: map[string]any{"v": true}}, Context{}); err != nil || string(b) != "\x01\x01" {
		t.Errorf("%x %v", b, err)
	}
	if b, _, err := s.Encode(Command{Kind: "raw"}, Context{}); err != nil || string(b) != "txt" {
		t.Errorf("%x %v", b, err)
	}
	if _, _, err := s.Encode(Command{Params: map[string]any{"none": 1}}, Context{}); err == nil {
		t.Error("nothing returned, nothing to send")
	}
}

// TestHostile runs scripts that try to stop the server, by mistake or on purpose.
func TestHostile(t *testing.T) {
	for _, src := range []string{"", "var a = 1", "function decode( {", "function decode(){}; while(true){}", "function decode(){}; throw 1", strings.Repeat("(", 200000), "function decode(){}" + strings.Repeat(" ", 300<<10),
		"function decode(){ return " + strings.Repeat("[", 100000)} {
		if _, err := Compile(src); err == nil {
			t.Errorf("%.30q was accepted", src)
		}
	}
	for name, body := range map[string]string{
		"endless":           `while(true){}`,
		"endless recursion": `function f(){ return f() } return f()`,
		"recursion in go":   `var a = [1]; function f(){ return a.map(f) } return f()`,
		"itself":            `var a = {}; a.a = a; a.b = a; return {props: a}`,
		"list of itself":    `var a = []; a.push(a, a); return a`,
		"slow getter":       `return {get props(){ while(true){} }}`,
		"failing getter":    `return {get props(){ throw new Error("x") }}`,
		"deep":              `var a = {}, b = a; for (var i = 0; i < 1000; i++) { b.b = {}; b = b.b } return {props: a}`,
		"many":              `var a = []; for (var i = 0; i < 300000; i++) a.push(1); return {props: {a: a}}`,
	} {
		s, err := Compile("function decode(b){ " + body + " }")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		start := time.Now()
		if r, err := s.Decode([]byte{1}, Context{}); err == nil {
			t.Errorf("%s: %d messages", name, len(r.Messages))
		}
		if d := time.Since(start); d > 2*time.Second {
			t.Errorf("%s took %v", name, d)
		}
	}
	// One call that ran away does not spoil the next one.
	s, _ := Compile(`var n = 0; function decode(b){ if (b[0]) while(true){} return {props: {n: ++n}} }`)
	_, _ = s.Decode([]byte{1}, Context{})
	if r, err := s.Decode([]byte{0}, Context{}); err != nil || r.Messages[0].Props["n"] != int64(1) {
		t.Errorf("after an interrupt: %+v %v", r, err)
	}
	// A script that has run out of time is given less for a while; one that is only slow is not cut off.
	start := time.Now()
	if _, err := s.Decode([]byte{1}, Context{}); err == nil || time.Since(start) > 600*time.Millisecond {
		t.Errorf("second endless call: %v after %v", err, time.Since(start))
	}
	s, _ = Compile(`function decode(b){ var t = Date.now(); while (Date.now() - t < 350) {} return {props: {n: 1}} }`)
	if _, err := s.Decode(nil, Context{}); err != nil {
		t.Errorf("a slow script: %v", err)
	}
}
