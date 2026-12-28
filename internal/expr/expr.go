// Package expr evaluates small expressions such as (voltage*current)/1000 or temp > 60 && running.
// It is used for computed properties, alert conditions and rule filters. There are no loops and no side effects.
package expr

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Expr struct {
	root node
	vars []string
}

// Lookup resolves a variable.
type Lookup func(name string) (any, bool)

type node func(l Lookup) (any, error)

// ErrMissing is returned when a variable has no value yet.
var ErrMissing = errors.New("variable has no value")

func (e *Expr) Vars() []string { return e.vars }

func (e *Expr) Eval(l Lookup) (any, error) { return e.root(l) }

// True evaluates to a condition.
func (e *Expr) True(l Lookup) (bool, error) {
	v, err := e.root(l)
	if err != nil {
		return false, err
	}
	return truth(v), nil
}

func truth(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return x != "" && x != "0" && !strings.EqualFold(x, "false")
	case nil:
		return false
	}
	f, ok := num(v)
	return ok && f != 0
}

func num(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	}
	return 0, false
}

// Compare applies one of > >= < <= == != in the loose way conditions need: numbers as numbers, everything else as text.
func Compare(op string, a, b any) (bool, error) {
	x, ok1 := num(a)
	y, ok2 := num(b)
	if ok1 && ok2 {
		switch op {
		case ">":
			return x > y, nil
		case ">=":
			return x >= y, nil
		case "<":
			return x < y, nil
		case "<=":
			return x <= y, nil
		case "==":
			return x == y, nil
		case "!=":
			return x != y, nil
		}
		return false, fmt.Errorf("unknown operator %s", op)
	}
	s, t := fmt.Sprint(a), fmt.Sprint(b)
	switch op {
	case "==":
		return s == t, nil
	case "!=":
		return s != t, nil
	case ">", ">=", "<", "<=":
		return false, fmt.Errorf("cannot compare %q with %q", s, t)
	}
	return false, fmt.Errorf("unknown operator %s", op)
}

type parser struct {
	s     string
	i     int
	tok   string
	kind  byte // n number, s string, v name, o operator, 0 end
	vars  map[string]bool
	depth int
}

func Parse(s string) (*Expr, error) {
	if len(s) > 2000 {
		return nil, errors.New("expression is too long")
	}
	p := &parser{s: s, vars: map[string]bool{}}
	if err := p.next(); err != nil {
		return nil, err
	}
	n, err := p.ternary()
	if err != nil {
		return nil, err
	}
	if p.kind != 0 {
		return nil, fmt.Errorf("unexpected %q", p.tok)
	}
	e := &Expr{root: n}
	for v := range p.vars {
		e.vars = append(e.vars, v)
	}
	return e, nil
}

func (p *parser) next() error {
	for p.i < len(p.s) && strings.ContainsRune(" \t\r\n", rune(p.s[p.i])) {
		p.i++
	}
	if p.i >= len(p.s) {
		p.tok, p.kind = "", 0
		return nil
	}
	start := p.i
	r, w := utf8.DecodeRuneInString(p.s[p.i:])
	switch {
	case r >= '0' && r <= '9' || r == '.':
		for p.i < len(p.s) {
			ch := p.s[p.i]
			exp := (ch == '+' || ch == '-') && p.i > start && (p.s[p.i-1] == 'e' || p.s[p.i-1] == 'E') && !strings.HasPrefix(p.s[start:], "0x")
			if !(ch >= '0' && ch <= '9' || ch == '.' || ch == 'x' || ch >= 'a' && ch <= 'f' || ch >= 'A' && ch <= 'F' || exp) {
				break
			}
			p.i++
		}
		p.tok, p.kind = p.s[start:p.i], 'n'
	case r == '\'' || r == '"':
		p.i++
		for p.i < len(p.s) && p.s[p.i] != byte(r) {
			p.i++
		}
		if p.i >= len(p.s) {
			return errors.New("text is not closed")
		}
		p.tok, p.kind = p.s[start+1:p.i], 's'
		p.i++
	case r == '_' || r == '$' || unicode.IsLetter(r):
		for p.i < len(p.s) {
			r, w = utf8.DecodeRuneInString(p.s[p.i:])
			if !(r == '_' || r == '$' || r == '.' || unicode.IsLetter(r) || unicode.IsDigit(r)) {
				break
			}
			p.i += w
		}
		p.tok, p.kind = p.s[start:p.i], 'v'
	default:
		for _, op := range []string{"&&", "||", ">=", "<=", "==", "!=", "<<", ">>"} {
			if strings.HasPrefix(p.s[p.i:], op) {
				p.i += 2
				p.tok, p.kind = op, 'o'
				return nil
			}
		}
		if !strings.ContainsRune("+-*/%()<>!?:,&|^~", r) {
			return fmt.Errorf("unexpected %q", r)
		}
		p.i += w
		p.tok, p.kind = string(r), 'o'
	}
	return nil
}

func (p *parser) is(op string) bool { return p.kind == 'o' && p.tok == op }

func (p *parser) ternary() (node, error) {
	if p.depth++; p.depth > 100 {
		return nil, errors.New("expression is nested too deeply")
	}
	defer func() { p.depth-- }()
	c, err := p.binary(0)
	if err != nil || !p.is("?") {
		return c, err
	}
	if err := p.next(); err != nil {
		return nil, err
	}
	a, err := p.ternary()
	if err != nil {
		return nil, err
	}
	if !p.is(":") {
		return nil, errors.New("missing : after ?")
	}
	if err := p.next(); err != nil {
		return nil, err
	}
	b, err := p.ternary()
	if err != nil {
		return nil, err
	}
	return func(l Lookup) (any, error) {
		v, err := c(l)
		if err != nil {
			return nil, err
		}
		if truth(v) {
			return a(l)
		}
		return b(l)
	}, nil
}

var levels = [][]string{{"||"}, {"&&"}, {"|"}, {"^"}, {"&"}, {"==", "!="}, {">", ">=", "<", "<="}, {"<<", ">>"}, {"+", "-"}, {"*", "/", "%"}}

func (p *parser) binary(lv int) (node, error) {
	if lv == len(levels) {
		return p.unary()
	}
	a, err := p.binary(lv + 1)
	if err != nil {
		return nil, err
	}
	for {
		op := ""
		for _, o := range levels[lv] {
			if p.is(o) {
				op = o
			}
		}
		if op == "" {
			return a, nil
		}
		if err := p.next(); err != nil {
			return nil, err
		}
		b, err := p.binary(lv + 1)
		if err != nil {
			return nil, err
		}
		a = apply(op, a, b)
	}
}

func apply(op string, a, b node) node {
	return func(l Lookup) (any, error) {
		x, err := a(l)
		if err != nil {
			return nil, err
		}
		if op == "&&" && !truth(x) {
			return false, nil
		}
		if op == "||" && truth(x) {
			return true, nil
		}
		y, err := b(l)
		if err != nil {
			return nil, err
		}
		switch op {
		case "&&", "||":
			return truth(y), nil
		case "==", "!=", ">", ">=", "<", "<=":
			return Compare(op, x, y)
		}
		f, ok1 := num(x)
		g, ok2 := num(y)
		if op == "+" {
			_, s1 := x.(string)
			_, s2 := y.(string)
			if s1 || s2 {
				return fmt.Sprint(x) + fmt.Sprint(y), nil
			}
		}
		if !ok1 || !ok2 {
			return nil, fmt.Errorf("%v %s %v: not numbers", x, op, y)
		}
		var r float64
		switch op {
		case "+":
			r = f + g
		case "-":
			r = f - g
		case "*":
			r = f * g
		case "/":
			r = f / g
		case "%":
			r = math.Mod(f, g)
		case "&":
			r = float64(int64(f) & int64(g))
		case "|":
			r = float64(int64(f) | int64(g))
		case "^":
			r = float64(int64(f) ^ int64(g))
		case "<<", ">>":
			if g < 0 || g > 63 {
				return nil, errors.New("shift out of range")
			}
			if op == "<<" {
				r = float64(int64(f) << uint(g))
			} else {
				r = float64(int64(f) >> uint(g))
			}
		}
		if math.IsNaN(r) || math.IsInf(r, 0) {
			return nil, errors.New("result is not a number (division by zero?)")
		}
		return r, nil
	}
}

func (p *parser) unary() (node, error) {
	for _, op := range []string{"-", "!", "~", "+"} {
		if !p.is(op) {
			continue
		}
		if p.depth++; p.depth > 100 {
			return nil, errors.New("expression is nested too deeply")
		}
		defer func() { p.depth-- }()
		if err := p.next(); err != nil {
			return nil, err
		}
		a, err := p.unary()
		if err != nil {
			return nil, err
		}
		return func(l Lookup) (any, error) {
			v, err := a(l)
			if err != nil {
				return nil, err
			}
			if op == "!" {
				return !truth(v), nil
			}
			f, ok := num(v)
			if !ok {
				return nil, fmt.Errorf("%v is not a number", v)
			}
			switch op {
			case "-":
				f = -f
			case "~":
				f = float64(^int64(f))
			}
			return f, nil
		}, nil
	}
	return p.atom()
}

var funcs = map[string]struct {
	min, max int
	f        func(a []float64) float64
}{
	"abs":   {1, 1, func(a []float64) float64 { return math.Abs(a[0]) }},
	"sqrt":  {1, 1, func(a []float64) float64 { return math.Sqrt(a[0]) }},
	"floor": {1, 1, func(a []float64) float64 { return math.Floor(a[0]) }},
	"ceil":  {1, 1, func(a []float64) float64 { return math.Ceil(a[0]) }},
	"exp":   {1, 1, func(a []float64) float64 { return math.Exp(a[0]) }},
	"ln":    {1, 1, func(a []float64) float64 { return math.Log(a[0]) }},
	"log10": {1, 1, func(a []float64) float64 { return math.Log10(a[0]) }},
	"sin":   {1, 1, func(a []float64) float64 { return math.Sin(a[0]) }},
	"cos":   {1, 1, func(a []float64) float64 { return math.Cos(a[0]) }},
	"pow":   {2, 2, func(a []float64) float64 { return math.Pow(a[0], a[1]) }},
	"round": {1, 2, func(a []float64) float64 {
		p := 1.0
		if len(a) == 2 {
			p = math.Pow10(int(a[1]))
		}
		return math.Round(a[0]*p) / p
	}},
	"min": {1, 20, func(a []float64) float64 {
		r := a[0]
		for _, x := range a {
			r = math.Min(r, x)
		}
		return r
	}},
	"max": {1, 20, func(a []float64) float64 {
		r := a[0]
		for _, x := range a {
			r = math.Max(r, x)
		}
		return r
	}},
	"avg": {1, 20, func(a []float64) float64 {
		r := 0.0
		for _, x := range a {
			r += x
		}
		return r / float64(len(a))
	}},
}

func (p *parser) atom() (node, error) {
	tok, kind := p.tok, p.kind
	if kind == 0 {
		return nil, errors.New("expression ends too early")
	}
	if err := p.next(); err != nil {
		return nil, err
	}
	switch kind {
	case 'n':
		f, err := strconv.ParseFloat(tok, 64)
		if err != nil {
			n, e := strconv.ParseInt(tok, 0, 64)
			if e != nil {
				return nil, fmt.Errorf("%q is not a number", tok)
			}
			f = float64(n)
		}
		return func(Lookup) (any, error) { return f, nil }, nil
	case 's':
		return func(Lookup) (any, error) { return tok, nil }, nil
	case 'v':
		switch tok {
		case "true", "false":
			return func(Lookup) (any, error) { return tok == "true", nil }, nil
		}
		if p.is("(") {
			return p.call(tok)
		}
		p.vars[tok] = true
		return func(l Lookup) (any, error) {
			v, ok := l(tok)
			if !ok || v == nil {
				return nil, fmt.Errorf("%s: %w", tok, ErrMissing)
			}
			return v, nil
		}, nil
	}
	if tok == "(" {
		n, err := p.ternary()
		if err != nil {
			return nil, err
		}
		if !p.is(")") {
			return nil, errors.New("missing )")
		}
		return n, p.next()
	}
	return nil, fmt.Errorf("unexpected %q", tok)
}

func (p *parser) call(name string) (node, error) {
	f, ok := funcs[name]
	if !ok {
		return nil, fmt.Errorf("unknown function %s", name)
	}
	var args []node
	if err := p.next(); err != nil {
		return nil, err
	}
	for !p.is(")") {
		a, err := p.ternary()
		if err != nil {
			return nil, err
		}
		args = append(args, a)
		if p.is(",") {
			if err := p.next(); err != nil {
				return nil, err
			}
		} else if !p.is(")") {
			return nil, errors.New("missing )")
		}
	}
	if len(args) < f.min || len(args) > f.max {
		return nil, fmt.Errorf("wrong number of arguments for %s", name)
	}
	return func(l Lookup) (any, error) {
		v := make([]float64, len(args))
		for i, a := range args {
			x, err := a(l)
			if err != nil {
				return nil, err
			}
			n, ok := num(x)
			if !ok {
				return nil, fmt.Errorf("%v is not a number", x)
			}
			v[i] = n
		}
		r := f.f(v)
		if math.IsNaN(r) || math.IsInf(r, 0) {
			return nil, fmt.Errorf("%s: result is not a number", name)
		}
		return r, nil
	}, p.next()
}
