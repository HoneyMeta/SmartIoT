package i18n

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"
)

// A stored text (a log line, the reason of a failure, an alert) was put together from source texts when it happened.
// Text takes it apart again, so that every reader sees it in their own language.

type pattern struct {
	re    *regexp.Regexp
	out   []string // the translation around the variable parts
	group []int    // which variable part follows out[i]
	size  int
}

type piece struct{ key, val string }

var parts struct {
	once    sync.Once
	formats map[string][]*pattern // by the first two characters; "" when a text starts with a variable part
	heads   map[string][]piece    // "告警：" + anything
	tails   []piece               // anything + " 在线"
	mu      sync.Mutex
	seen    map[string]string
}

var verb = regexp.MustCompile(`%(?:\[(\d+)\])?[-+# 0]*\d*(?:\.\d+)?([a-zA-Z%])`)

func first(s string) string {
	n := 0
	for i := range s {
		if n == 2 {
			return s[:i]
		}
		n++
	}
	return s
}

func compile(key, val string) *pattern {
	p := &pattern{}
	var re strings.Builder
	re.WriteString(`(?s)^`)
	at := 0
	all := verb.FindAllStringSubmatchIndex(key, -1)
	for i, m := range all {
		lit := key[at:m[0]]
		p.size += len(lit)
		re.WriteString(regexp.QuoteMeta(lit))
		at = m[1]
		switch key[m[4]:m[5]] {
		case "%":
			re.WriteString(`(%)`)
		case "d":
			re.WriteString(`(-?\d+)`)
		case "f", "g":
			re.WriteString(`([-+.\de]+)`)
		case "X", "x":
			re.WriteString(`([0-9A-Fa-f ]+)`)
		default:
			if i == len(all)-1 {
				re.WriteString(`(.*)`)
			} else {
				re.WriteString(`(.*?)`)
			}
		}
	}
	p.size += len(key[at:])
	re.WriteString(regexp.QuoteMeta(key[at:]) + `$`)
	p.re = regexp.MustCompile(re.String())
	at = 0
	for i, m := range verb.FindAllStringSubmatchIndex(val, -1) {
		p.out = append(p.out, val[at:m[0]])
		at = m[1]
		g := i + 1
		if m[2] >= 0 {
			g = 0
			for _, c := range val[m[2]:m[3]] {
				g = g*10 + int(c-'0')
			}
		}
		p.group = append(p.group, g)
	}
	p.out = append(p.out, val[at:])
	return p
}

func prepare() {
	parts.formats, parts.heads, parts.seen = map[string][]*pattern{}, map[string][]piece{}, map[string]string{}
	for k, v := range en {
		switch {
		case verb.MatchString(k):
			p := compile(k, v)
			if p.size < 3 {
				continue
			}
			i := ""
			if h := first(k); !strings.Contains(h, "%") && len([]rune(h)) == 2 {
				i = h
			}
			parts.formats[i] = append(parts.formats[i], p)
		case strings.HasSuffix(k, "：") || strings.HasSuffix(k, " "):
			parts.heads[first(k)] = append(parts.heads[first(k)], piece{k, v})
		case strings.HasPrefix(k, " "):
			parts.tails = append(parts.tails, piece{k, v})
		}
	}
	for _, l := range parts.formats {
		sort.Slice(l, func(i, j int) bool {
			return l[i].size > l[j].size || l[i].size == l[j].size && l[i].re.String() < l[j].re.String()
		})
	}
	for _, l := range parts.heads {
		sort.Slice(l, func(i, j int) bool { return len(l[i].key) > len(l[j].key) })
	}
	sort.Slice(parts.tails, func(i, j int) bool { return len(parts.tails[i].key) > len(parts.tails[j].key) })
}

func chinese(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) || r == '：' {
			return true
		}
	}
	return false
}

func look(s string, deep int) string {
	if deep > 4 || !chinese(s) {
		return s
	}
	if v := en[s]; v != "" {
		return v
	}
	for _, i := range []string{first(s), ""} {
		for _, p := range parts.formats[i] {
			m := p.re.FindStringSubmatch(s)
			if m == nil {
				continue
			}
			var b strings.Builder
			for n, lit := range p.out {
				b.WriteString(lit)
				if n < len(p.group) && p.group[n] < len(m) {
					b.WriteString(look(m[p.group[n]], deep+1))
				}
			}
			return b.String()
		}
	}
	for _, x := range parts.heads[first(s)] {
		if strings.HasPrefix(s, x.key) {
			return x.val + look(s[len(x.key):], deep+1)
		}
	}
	for _, x := range parts.tails {
		if strings.HasSuffix(s, x.key) {
			return look(s[:len(s)-len(x.key)], deep+1) + x.val
		}
	}
	return s
}

// Text translates a text that was put together from source texts. What it does not know stays as it is.
func Text(lang, s string) string {
	if !strings.HasPrefix(lang, "en") || len(s) > 4000 || !chinese(s) {
		return s
	}
	parts.once.Do(prepare)
	parts.mu.Lock()
	v, ok := parts.seen[s]
	parts.mu.Unlock()
	if ok {
		return v
	}
	v = look(s, 0)
	parts.mu.Lock()
	if len(parts.seen) >= 5000 {
		clear(parts.seen)
	}
	parts.seen[s] = v
	parts.mu.Unlock()
	return v
}

// JSON translates the values (not the names) of a document whose texts come from the platform.
func JSON(lang string, doc []byte) []byte {
	if !strings.HasPrefix(lang, "en") || len(doc) == 0 {
		return doc
	}
	d := json.NewDecoder(strings.NewReader(string(doc)))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil {
		return doc
	}
	b, err := json.Marshal(Any(lang, v))
	if err != nil {
		return doc
	}
	return b
}

// Any translates every text inside a decoded JSON value.
func Any(lang string, v any) any {
	if !strings.HasPrefix(lang, "en") {
		return v
	}
	switch x := v.(type) {
	case string:
		return Text(lang, x)
	case []any:
		for i := range x {
			x[i] = Any(lang, x[i])
		}
	case map[string]any:
		for k := range x {
			x[k] = Any(lang, x[k])
		}
	}
	return v
}
