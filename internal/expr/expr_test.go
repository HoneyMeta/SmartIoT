package expr

import (
	"errors"
	"math"
	"strings"
	"testing"
)

func look(m map[string]any) Lookup {
	return func(k string) (any, bool) { v, ok := m[k]; return v, ok }
}

func TestValues(t *testing.T) {
	v := look(map[string]any{"t": 21.5, "u": 230.0, "i": 2, "on": true, "off": false, "s": "auto", "n": "12.5", "温度": 30.0, "nil": nil})
	for s, want := range map[string]any{
		"1 + 2 * 3":                     7.0,
		"(1 + 2) * 3":                   9.0,
		"10 - 4 - 3":                    3.0,
		"2 * 3 % 4":                     2.0,
		"-t + 1":                        -20.5,
		"- -3":                          3.0,
		"u * i / 1000":                  0.46,
		"t > 20 && on":                  true,
		"t > 30 || off":                 false,
		"!off":                          true,
		"t > 20 ? 'warm' : 'cold'":      "warm",
		"t > 30 ? 1 : t > 20 ? 2 : 3":   2.0,
		"s == 'auto'":                   true,
		`s != "manual"`:                 true,
		"n > 12":                        true,
		"温度 >= 30":                      true,
		"round(3.14159, 2)":             3.14,
		"round(2.5)":                    3.0,
		"max(1, t, 3) - min(4, 2)":      19.5,
		"avg(1, 2, 3)":                  2.0,
		"abs(-3) + sqrt(16) + pow(2,3)": 15.0,
		"0x10 + 1":                      17.0,
		"1e3":                           1000.0,
		"6 & 3":                         2.0,
		"6 | 1":                         7.0,
		"6 ^ 3":                         5.0,
		"1 << 4":                        16.0,
		"256 >> 4":                      16.0,
		"~0":                            -1.0,
		"floor(2.7) + ceil(2.1)":        5.0,
		"true && 1":                     true,
	} {
		e, err := Parse(s)
		if err != nil {
			t.Errorf("%s: %v", s, err)
			continue
		}
		got, err := e.Eval(v)
		if f, ok := got.(float64); ok {
			if w, is := want.(float64); is && math.Abs(f-w) < 1e-9 {
				continue
			}
		}
		if err != nil || got != want {
			t.Errorf("%s = %v (%v), should be %v", s, got, err, want)
		}
	}
	for _, s := range []string{"missing + 1", "nil > 3"} {
		e, err := Parse(s)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = e.Eval(v); !errors.Is(err, ErrMissing) {
			t.Errorf("%s: %v", s, err)
		}
	}
	// The second half does not run when the first decides, so a value that is not there yet does no harm.
	for _, s := range []string{"off && missing > 1", "on || missing > 1", "on ? 1 : missing"} {
		e, _ := Parse(s)
		if _, err := e.Eval(v); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
	for _, s := range []string{"1 / 0", "5 % 0", "sqrt(-1)", "ln(0)", "s * 2", "s > 3", "pow(10, 400)", "1e308 * 10"} {
		e, err := Parse(s)
		if err != nil {
			t.Fatalf("%s: %v", s, err)
		}
		if x, err := e.Eval(v); err == nil {
			t.Errorf("%s = %v", s, x)
		}
	}
}

func TestErrors(t *testing.T) {
	for _, s := range []string{"", " ", "1 +", "(1", "1)", "1 2", "a b", "foo(1)", "max()", "round(1,2,3)", "'open", "1 ? 2", "@", "a = 1", "min(1 2)",
		strings.Repeat("(", 500) + "1" + strings.Repeat(")", 500), strings.Repeat("-", 500) + "1", strings.Repeat("1+", 1100) + "1"} {
		if _, err := Parse(s); err == nil {
			t.Errorf("%.40q was accepted", s)
		}
	}
	e, err := Parse("a + max(b, c) > 3 ? d : 'e'")
	if err != nil || len(e.Vars()) != 4 {
		t.Errorf("variables: %v", err)
	}
}

func TestCompare(t *testing.T) {
	for _, c := range []struct {
		op   string
		a, b any
		want bool
		bad  bool
	}{
		{">", 2.0, "1", true, false}, {"==", "1.0", 1, true, false}, {"==", true, 1.0, true, false}, {"!=", "a", "b", true, false}, {"==", "on", "on", true, false},
		{"<", "a", "b", false, true}, {"??", 1, 2, false, true}, {"<=", 2, 2.0, true, false}, {">=", int64(3), 4, false, false},
	} {
		got, err := Compare(c.op, c.a, c.b)
		if got != c.want || (err != nil) != c.bad {
			t.Errorf("%v %s %v = %v, %v", c.a, c.op, c.b, got, err)
		}
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{"a > 1 && b < 2 || !c", "round(a*1.5, 2) + max(b, 3)", "a ? 'x' : \"y\"", "1<<70 | ~a ^ 0x1F % b", "((a))", "温度 != nil", "1e999"} {
		f.Add(s)
	}
	v := look(map[string]any{"a": 1.5, "b": -7.0, "c": "text", "d": true})
	f.Fuzz(func(t *testing.T, s string) {
		e, err := Parse(s)
		if err != nil {
			return
		}
		x, err := e.Eval(v)
		if n, ok := x.(float64); err == nil && ok && (math.IsNaN(n) || math.IsInf(n, 0)) {
			t.Fatalf("%q = %v", s, n) // could neither be stored nor sent as JSON
		}
	})
}
