// Package codec turns device payloads into thing-model messages and back: the platform's own JSON format, and user scripts
// (JavaScript) for everything else.
package codec

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dop251/goja"
)

// Message is one decoded message. A payload can hold several, for several devices.
type Message struct {
	Device string         `json:"device,omitempty"` // code or sub-device address; empty = the sender
	Kind   string         `json:"kind"`             // props event reply info beat
	Props  map[string]any `json:"props,omitempty"`
	Event  string         `json:"event,omitempty"`
	Data   map[string]any `json:"data,omitempty"`
	No     string         `json:"no,omitempty"`
	OK     bool           `json:"ok,omitempty"`
	Msg    string         `json:"msg,omitempty"`
	TS     int64          `json:"ts,omitempty"`
}

// Result is what decoding a payload gives.
type Result struct {
	Messages []Message `json:"messages"`
	Reply    []byte    `json:"reply,omitempty"`    // sent back to the device right away
	Register string    `json:"register,omitempty"` // device code found in a registration packet
	Key      string    `json:"key,omitempty"`      // secret found next to it
	Logs     []string  `json:"logs,omitempty"`
}

// Command is what the encoder gets.
type Command struct {
	No     string         `json:"no"`
	Kind   string         `json:"kind"`
	Ident  string         `json:"ident"`
	Params map[string]any `json:"params"`
	Device string         `json:"device"`
	Addr   string         `json:"addr"` // sub-device address
}

// Context tells a script about the sender.
type Context struct {
	Device string         `json:"device"`
	Addr   string         `json:"addr"`
	Topic  string         `json:"topic"`
	Remote string         `json:"remote"`
	Props  map[string]any `json:"props"` // current values
}

// Script is a compiled user script with a pool of engines. One engine serves one call at a time.
type Script struct {
	prog *goja.Program
	pool sync.Pool
	has  map[string]bool
	late atomic.Int64 // when it last ran out of time, unix seconds
}

type engine struct {
	vm   *goja.Runtime
	fns  map[string]goja.Callable
	logs []string
}

const (
	// A good script may stand still for a while on a busy machine, and its message must not get lost: the first limit is generous.
	// A script that has just run out of time gets the short one, so that an endless loop does not hold up the others.
	callLimit    = time.Second
	shortLimit   = 200 * time.Millisecond
	compileLimit = time.Second
	outOfTime    = "脚本运行超时"
)

var hooks = []string{"decode", "encode", "transform"}

// Compile checks a script and prepares it. A script defines decode(bytes, ctx) and, if commands are needed, encode(cmd, ctx).
func Compile(src string) (*Script, error) {
	if len(src) > 256<<10 {
		return nil, errors.New("script is too long")
	}
	prog, err := goja.Compile("script", src, true)
	if err != nil {
		return nil, errors.New(clean(err))
	}
	s := &Script{prog: prog, has: map[string]bool{}}
	e, err := s.engine()
	if err != nil {
		return nil, err
	}
	for k := range e.fns {
		s.has[k] = true
	}
	if len(s.has) == 0 {
		return nil, errors.New("脚本里要有 decode、encode 或 transform 函数")
	}
	s.pool.Put(e)
	return s, nil
}

func (s *Script) Has(fn string) bool { return s != nil && s.has[fn] }

func clean(err error) string {
	var x *goja.Exception
	if errors.As(err, &x) {
		return x.String()
	}
	var i *goja.InterruptedError
	if errors.As(err, &i) {
		return fmt.Sprint(i.Value())
	}
	return err.Error()
}

// guard runs f with a time limit and turns panics of the engine into errors.
func guard(vm *goja.Runtime, limit time.Duration, f func() error) (err error) {
	t := time.AfterFunc(limit, func() { vm.Interrupt(outOfTime) })
	defer func() {
		t.Stop()
		vm.ClearInterrupt()
		if x := recover(); x != nil {
			err = fmt.Errorf("script failed: %v", x)
		}
	}()
	if err = f(); err != nil {
		err = errors.New(clean(err))
	}
	return
}

func (s *Script) engine() (*engine, error) {
	if e, _ := s.pool.Get().(*engine); e != nil {
		return e, nil
	}
	vm := goja.New()
	vm.SetMaxCallStackSize(256)
	vm.SetFieldNameMapper(goja.TagFieldNameMapper("json", true))
	e := &engine{vm: vm, fns: map[string]goja.Callable{}}
	helpers(e)
	if err := guard(vm, compileLimit, func() error { _, err := vm.RunProgram(s.prog); return err }); err != nil {
		return nil, err
	}
	for _, n := range hooks {
		if f, ok := goja.AssertFunction(vm.Get(n)); ok {
			e.fns[n] = f
		}
	}
	return e, nil
}

func (s *Script) call(fn string, args ...any) (any, *engine, error) {
	if s == nil || !s.has[fn] {
		return nil, nil, fmt.Errorf("脚本里没有 %s 函数", fn)
	}
	e, err := s.engine()
	if err != nil {
		return nil, nil, err
	}
	e.logs = nil
	v := make([]goja.Value, len(args))
	for i, a := range args {
		v[i] = e.vm.ToValue(a)
	}
	var out any
	limit := callLimit
	if time.Now().Unix()-s.late.Load() < 60 {
		limit = shortLimit
	}
	err = guard(e.vm, limit, func() error {
		x, err := e.fns[fn](goja.Undefined(), v...)
		if err == nil {
			out, err = export(x)
		}
		return err
	})
	if err != nil {
		if err.Error() == outOfTime {
			s.late.Store(time.Now().Unix())
		}
		// After an interrupt the globals can be in any state, so this engine is not used again.
		return nil, e, err
	}
	return out, e, nil
}

// export turns what a script returned into plain data. It belongs inside the time limit, because reading a property can run code of the script.
func export(v goja.Value) (any, error) {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil, nil
	}
	n := 0
	return flat(v.Export(), 0, &n)
}

// flat keeps objects, lists, numbers, text and bytes. An object that contains itself would otherwise send everybody who walks through it
// round in circles.
func flat(v any, depth int, n *int) (any, error) {
	if *n++; depth > 40 || *n > 200000 {
		return nil, errors.New("脚本返回的内容太多，或者对象里包含了自己")
	}
	var err error
	switch x := v.(type) {
	case nil, string, bool, int64, []byte, goja.ArrayBuffer:
		return v, nil
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return nil, nil // as in JSON
		}
		return x, nil
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, y := range x {
			if out[k], err = flat(y, depth+1, n); err != nil {
				return nil, err
			}
		}
		return out, nil
	case []any:
		if len(x) > 200000 {
			return flat(nil, 99, n)
		}
		out := make([]any, len(x))
		for i, y := range x {
			if out[i], err = flat(y, depth+1, n); err != nil {
				return nil, err
			}
		}
		return out, nil
	case time.Time:
		return x.UTC().Format("2006-01-02T15:04:05.000Z"), nil // what JSON.stringify makes of a date
	}
	// What is left are the values our own helpers give, lists of numbers for example, and things that are no data, such as functions.
	b, err := json.Marshal(v)
	if err != nil {
		return nil, nil
	}
	var y any
	return y, json.Unmarshal(b, &y)
}

func plain(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// Decode runs decode(bytes, ctx). The script returns an object
//
//	{props:{…}} | {event:"id", data:{…}} | {reply:{no, ok, msg, data}} | {info:{…}} | {register:"code"} | {beat:true}
//
// optionally with device (sub-device), ts (milliseconds) and answer (bytes sent back), or an array of such objects.
func (s *Script) Decode(payload []byte, c Context) (*Result, error) {
	b := make([]any, len(payload))
	for i, x := range payload {
		b[i] = int64(x)
	}
	c.Props = plain(c.Props)
	v, e, err := s.call("decode", b, c)
	r := &Result{}
	if e != nil {
		r.Logs = e.logs
	}
	if err != nil {
		return r, err
	}
	defer s.pool.Put(e)
	if v == nil {
		return r, nil
	}
	list, ok := v.([]any)
	if !ok {
		list = []any{v}
	}
	for _, x := range list {
		m, ok := x.(map[string]any)
		if !ok {
			return r, errors.New("decode 要返回对象或对象数组")
		}
		if err := r.add(m); err != nil {
			return r, err
		}
	}
	return r, nil
}

func (r *Result) add(m map[string]any) error {
	base := Message{}
	if v, ok := m["device"]; ok && v != nil {
		base.Device = fmt.Sprint(v)
	}
	if f, ok := number(m["ts"]); ok {
		base.TS = int64(f)
	}
	if v, ok := m["answer"]; ok && v != nil {
		b, err := Bytes(v)
		if err != nil {
			return fmt.Errorf("answer: %w", err)
		}
		r.Reply = append(r.Reply, b...)
	}
	if v, ok := m["register"]; ok && v != nil {
		r.Register = fmt.Sprint(v)
	}
	if v, ok := m["key"]; ok && v != nil {
		r.Key = fmt.Sprint(v)
	}
	obj := func(k string) (map[string]any, bool) { x, ok := m[k].(map[string]any); return x, ok }
	if p, ok := obj("props"); ok {
		x := base
		x.Kind, x.Props = "props", p
		r.Messages = append(r.Messages, x)
	}
	if v, ok := m["event"].(string); ok && v != "" {
		x := base
		x.Kind, x.Event = "event", v
		x.Data, _ = obj("data")
		r.Messages = append(r.Messages, x)
	}
	if p, ok := obj("info"); ok {
		x := base
		x.Kind, x.Data = "info", p
		r.Messages = append(r.Messages, x)
	}
	if p, ok := obj("reply"); ok {
		x := base
		x.Kind, x.OK = "reply", true
		if b, ok := p["ok"].(bool); ok {
			x.OK = b
		}
		if v, ok := p["no"]; ok && v != nil {
			x.No = fmt.Sprint(v)
		}
		if v, ok := p["msg"]; ok && v != nil {
			x.Msg = fmt.Sprint(v)
		}
		x.Data, _ = p["data"].(map[string]any)
		r.Messages = append(r.Messages, x)
	}
	if b, _ := m["beat"].(bool); b {
		x := base
		x.Kind = "beat"
		r.Messages = append(r.Messages, x)
	}
	return nil
}

func number(v any) (float64, bool) {
	switch x := v.(type) {
	case int64:
		return float64(x), true
	case float64:
		return x, true
	}
	return 0, false
}

// Encode runs encode(cmd, ctx) and returns the bytes to send. The script may return bytes, a hex string made by hex(), or text.
func (s *Script) Encode(cmd Command, c Context) ([]byte, []string, error) {
	cmd.Params, c.Props = plain(cmd.Params), plain(c.Props)
	v, e, err := s.call("encode", cmd, c)
	var logs []string
	if e != nil {
		logs = e.logs
	}
	if err != nil {
		return nil, logs, err
	}
	defer s.pool.Put(e)
	if v == nil {
		return nil, logs, errors.New("encode 没有返回内容")
	}
	b, err := Bytes(v)
	return b, logs, err
}

// Transform runs transform(message) for data bridges. nil means that the script dropped the message.
func (s *Script) Transform(m any) (any, error) {
	b, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	var x any
	if err := json.Unmarshal(b, &x); err != nil {
		return nil, err
	}
	v, e, err := s.call("transform", x)
	if err != nil {
		return nil, err
	}
	s.pool.Put(e)
	return v, nil
}

// Bytes converts what a script returned: an array of numbers, a buffer, or text.
func Bytes(v any) ([]byte, error) {
	switch x := v.(type) {
	case nil:
		return nil, nil
	case []byte:
		return x, nil
	case goja.ArrayBuffer:
		return x.Bytes(), nil
	case string:
		return []byte(x), nil
	case []any:
		b := make([]byte, len(x))
		for i, e := range x {
			f, ok := number(e)
			if !ok || f != math.Trunc(f) || f < -128 || f > 255 {
				return nil, fmt.Errorf("第 %d 个字节不对：%v", i+1, e)
			}
			b[i] = byte(int(f))
		}
		return b, nil
	case map[string]any:
		return json.Marshal(x)
	}
	return nil, fmt.Errorf("不能转成报文：%T", v)
}

// helpers are the functions scripts can use besides plain JavaScript.
func helpers(e *engine) {
	vm := e.vm
	set := func(n string, f any) { _ = vm.Set(n, f) }
	arr := func(b []byte) []any {
		out := make([]any, len(b))
		for i, x := range b {
			out[i] = int64(x)
		}
		return out
	}
	must := func(v any) []byte {
		b, err := Bytes(v)
		if err != nil {
			panic(vm.NewTypeError(err.Error()))
		}
		return b
	}
	at := func(b []byte, off, n int) []byte {
		if off < 0 || off+n > len(b) {
			panic(vm.NewTypeError(fmt.Sprintf("报文只有 %d 字节，读不到第 %d 到 %d 字节", len(b), off, off+n-1)))
		}
		return b[off : off+n]
	}
	set("log", func(c goja.FunctionCall) goja.Value {
		if len(e.logs) < 100 {
			var s []string
			for _, a := range c.Arguments {
				if o, ok := a.Export().(string); ok {
					s = append(s, o)
				} else if j, err := json.Marshal(a.Export()); err == nil {
					s = append(s, string(j))
				} else {
					s = append(s, a.String())
				}
			}
			l := strings.Join(s, " ")
			e.logs = append(e.logs, l[:min(len(l), 1000)])
		}
		return goja.Undefined()
	})
	set("hex", func(s string) []any { // "01 03 00 0A" → bytes
		b, err := hex.DecodeString(strings.NewReplacer(" ", "", "\n", "", "\t", "", "0x", "", ",", "").Replace(s))
		if err != nil {
			panic(vm.NewTypeError("不是十六进制：" + s))
		}
		return arr(b)
	})
	set("toHex", func(v any) string { return strings.ToUpper(hex.EncodeToString(must(v))) })
	set("text", func(v any) string { return string(must(v)) })
	set("bytes", func(s string) []any { return arr([]byte(s)) })
	set("base64", func(v any) string { return base64.StdEncoding.EncodeToString(must(v)) })
	set("unbase64", func(s string) []any {
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			panic(vm.NewTypeError(err.Error()))
		}
		return arr(b)
	})
	set("u8", func(v any, i int) int64 { return int64(at(must(v), i, 1)[0]) })
	set("i8", func(v any, i int) int64 { return int64(int8(at(must(v), i, 1)[0])) })
	set("u16", func(v any, i int) int64 { return int64(binary.BigEndian.Uint16(at(must(v), i, 2))) })
	set("i16", func(v any, i int) int64 { return int64(int16(binary.BigEndian.Uint16(at(must(v), i, 2)))) })
	set("u32", func(v any, i int) int64 { return int64(binary.BigEndian.Uint32(at(must(v), i, 4))) })
	set("i32", func(v any, i int) int64 { return int64(int32(binary.BigEndian.Uint32(at(must(v), i, 4)))) })
	set("f32", func(v any, i int) float64 {
		return float64(math.Float32frombits(binary.BigEndian.Uint32(at(must(v), i, 4))))
	})
	set("f64", func(v any, i int) float64 { return math.Float64frombits(binary.BigEndian.Uint64(at(must(v), i, 8))) })
	set("u16le", func(v any, i int) int64 { return int64(binary.LittleEndian.Uint16(at(must(v), i, 2))) })
	set("i16le", func(v any, i int) int64 { return int64(int16(binary.LittleEndian.Uint16(at(must(v), i, 2)))) })
	set("u32le", func(v any, i int) int64 { return int64(binary.LittleEndian.Uint32(at(must(v), i, 4))) })
	set("i32le", func(v any, i int) int64 { return int64(int32(binary.LittleEndian.Uint32(at(must(v), i, 4)))) })
	set("f32le", func(v any, i int) float64 {
		return float64(math.Float32frombits(binary.LittleEndian.Uint32(at(must(v), i, 4))))
	})
	set("bcd", func(v any, i, n int) string { return hex.EncodeToString(at(must(v), i, n)) })
	set("bit", func(n int64, i uint) bool { return n>>i&1 == 1 })
	set("p16", func(n int64) []any { return arr(binary.BigEndian.AppendUint16(nil, uint16(n))) })
	set("p32", func(n int64) []any { return arr(binary.BigEndian.AppendUint32(nil, uint32(n))) })
	set("pf32", func(f float64) []any { return arr(binary.BigEndian.AppendUint32(nil, math.Float32bits(float32(f)))) })
	set("p16le", func(n int64) []any { return arr(binary.LittleEndian.AppendUint16(nil, uint16(n))) })
	set("p32le", func(n int64) []any { return arr(binary.LittleEndian.AppendUint32(nil, uint32(n))) })
	set("crc16", func(v any) []any { return arr(binary.LittleEndian.AppendUint16(nil, CRC16(must(v)))) }) // Modbus order: low byte first
	set("crc16ccitt", func(v any) int64 { return int64(CRC16CCITT(must(v))) })
	set("sum8", func(v any) int64 { return int64(Sum8(must(v))) })
	set("xor8", func(v any) int64 { return int64(Xor8(must(v))) })
	cryptoHelpers(set, must, arr)
	set("xml", XML)
	set("concat", func(c goja.FunctionCall) goja.Value {
		var b []byte
		for _, a := range c.Arguments {
			switch x := a.Export().(type) {
			case int64, float64:
				b = append(b, must([]any{x})...)
			default:
				b = append(b, must(x)...)
			}
		}
		return vm.ToValue(arr(b))
	})
}

// CRC16 is the Modbus checksum.
func CRC16(b []byte) uint16 {
	c := uint16(0xFFFF)
	for _, x := range b {
		c ^= uint16(x)
		for range 8 {
			if c&1 == 1 {
				c = c>>1 ^ 0xA001
			} else {
				c >>= 1
			}
		}
	}
	return c
}

// CRC16CCITT uses polynomial 0x1021 and start value 0xFFFF.
func CRC16CCITT(b []byte) uint16 {
	c := uint16(0xFFFF)
	for _, x := range b {
		c ^= uint16(x) << 8
		for range 8 {
			if c&0x8000 != 0 {
				c = c<<1 ^ 0x1021
			} else {
				c <<= 1
			}
		}
	}
	return c
}

func Sum8(b []byte) (s byte) {
	for _, x := range b {
		s += x
	}
	return
}

func Xor8(b []byte) (s byte) {
	for _, x := range b {
		s ^= x
	}
	return
}
