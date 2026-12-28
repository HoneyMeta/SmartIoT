package core

import (
	"strings"
	"unicode/utf8"
)

// tidy makes text from a device fit to be stored: some databases refuse a message, and everything written together with it, because of
// a zero byte or broken UTF-8.
func tidy(s string) string {
	if strings.IndexByte(s, 0) < 0 && utf8.ValidString(s) {
		return s
	}
	return strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\x00", "")
}

func tidyValue(v any) any {
	switch x := v.(type) {
	case string:
		return tidy(x)
	case map[string]any:
		tidyMap(x)
	case []any:
		for i := range x {
			x[i] = tidyValue(x[i])
		}
	}
	return v
}

func tidyMap(m map[string]any) {
	for k, v := range m {
		if t := tidy(k); t != k {
			delete(m, k)
			if _, has := m[t]; !has {
				m[t] = tidyValue(v)
			}
			continue
		}
		switch v.(type) {
		case string, map[string]any, []any:
			m[k] = tidyValue(v)
		}
	}
}

func (up *Uplink) tidy() {
	tidyMap(up.Props)
	tidyMap(up.Data)
	up.Event, up.No, up.Err = tidy(up.Event), tidy(up.No), tidy(up.Err)
}
