package poll

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
)

// Size is the number of bytes a value of the type takes; strings take n registers.
func Size(typ string, n int) int {
	switch typ {
	case "bool", "int16", "uint16", "bcd16", "":
		return 2
	case "int32", "uint32", "float32", "bcd32":
		return 4
	case "int64", "uint64", "float64":
		return 8
	case "string":
		return max(n, 1) * 2
	}
	return 2
}

// arrange converts between the byte order of the device and big endian. The operation is its own inverse.
func arrange(b []byte, order string) []byte {
	out := append([]byte(nil), b...)
	switch order {
	case "BADC", "DCBA":
		for i := 0; i+1 < len(out); i += 2 {
			out[i], out[i+1] = out[i+1], out[i]
		}
	}
	switch order {
	case "CDAB", "DCBA":
		for i, j := 0, len(out)-2; i < j; i, j = i+2, j-2 {
			out[i], out[i+1], out[j], out[j+1] = out[j], out[j+1], out[i], out[i+1]
		}
	}
	return out
}

// Decode reads a value from register bytes.
func Decode(typ, order string, b []byte) (any, error) {
	if typ == "string" {
		x := b
		if order == "BADC" || order == "DCBA" {
			x = arrange(b, "BADC")
		}
		return strings.TrimRight(string(x), "\x00 "), nil
	}
	n := Size(typ, 0)
	if len(b) < n {
		return nil, fmt.Errorf("数据太短：%d 字节", len(b))
	}
	x := arrange(b[:n], order)
	switch typ {
	case "bool":
		return binary.BigEndian.Uint16(x) != 0, nil
	case "", "uint16":
		return float64(binary.BigEndian.Uint16(x)), nil
	case "int16":
		return float64(int16(binary.BigEndian.Uint16(x))), nil
	case "uint32":
		return float64(binary.BigEndian.Uint32(x)), nil
	case "int32":
		return float64(int32(binary.BigEndian.Uint32(x))), nil
	case "uint64":
		return float64(binary.BigEndian.Uint64(x)), nil
	case "int64":
		return float64(int64(binary.BigEndian.Uint64(x))), nil
	case "float32":
		f := float64(math.Float32frombits(binary.BigEndian.Uint32(x)))
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, errors.New("不是有效的浮点数")
		}
		// Shortest decimal that gives the same float32, so 23.5999984 is reported as 23.6.
		var g float64
		_, _ = fmt.Sscan(fmt.Sprint(float32(f)), &g)
		return g, nil
	case "float64":
		f := math.Float64frombits(binary.BigEndian.Uint64(x))
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, errors.New("不是有效的浮点数")
		}
		return f, nil
	case "bcd16", "bcd32":
		f := 0.0
		for _, c := range x {
			if c>>4 > 9 || c&15 > 9 {
				return nil, errors.New("不是有效的 BCD 码")
			}
			f = f*100 + float64(c>>4)*10 + float64(c&15)
		}
		return f, nil
	}
	return nil, fmt.Errorf("不支持的数据类型 %s", typ)
}

// Encode writes a value as register bytes.
func Encode(typ, order string, n int, v any) ([]byte, error) {
	if typ == "string" {
		s, _ := v.(string)
		b := make([]byte, Size(typ, n))
		if len(s) > len(b) {
			return nil, errors.New("字符串太长")
		}
		copy(b, s)
		if order == "BADC" || order == "DCBA" {
			b = arrange(b, "BADC")
		}
		return b, nil
	}
	f, ok := num(v)
	if !ok {
		return nil, fmt.Errorf("值不对：%v", v)
	}
	lim := func(lo, hi float64) error {
		if f < lo || f > hi {
			return fmt.Errorf("%v 超出 %s 的范围", f, typ)
		}
		return nil
	}
	b := make([]byte, Size(typ, 0))
	var err error
	switch typ {
	case "bool":
		if f != 0 {
			b[1] = 1
		}
	case "", "uint16":
		err = lim(0, math.MaxUint16)
		binary.BigEndian.PutUint16(b, uint16(f))
	case "int16":
		err = lim(math.MinInt16, math.MaxInt16)
		binary.BigEndian.PutUint16(b, uint16(int16(f)))
	case "uint32":
		err = lim(0, math.MaxUint32)
		binary.BigEndian.PutUint32(b, uint32(f))
	case "int32":
		err = lim(math.MinInt32, math.MaxInt32)
		binary.BigEndian.PutUint32(b, uint32(int32(f)))
	case "uint64":
		err = lim(0, 1<<63)
		binary.BigEndian.PutUint64(b, uint64(f))
	case "int64":
		err = lim(-1<<63, 1<<62)
		binary.BigEndian.PutUint64(b, uint64(int64(f)))
	case "float32":
		binary.BigEndian.PutUint32(b, math.Float32bits(float32(f)))
	case "float64":
		binary.BigEndian.PutUint64(b, math.Float64bits(f))
	case "bcd16", "bcd32":
		err = lim(0, math.Pow10(len(b)*2)-1)
		u := uint64(max(f, 0))
		for i := len(b) - 1; i >= 0; i-- {
			b[i] = byte(u%10) | byte(u/10%10)<<4
			u /= 100
		}
	default:
		err = fmt.Errorf("不支持的数据类型 %s", typ)
	}
	if err != nil {
		return nil, err
	}
	return arrange(b, order), nil
}
