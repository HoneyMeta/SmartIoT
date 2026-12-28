// Package i18n translates the Chinese source texts of the server. A missing entry falls back to Chinese.
package i18n

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"strings"
)

//go:embed en.json
var enJSON []byte

var en = func() map[string]string {
	m := map[string]string{}
	if err := json.Unmarshal(enJSON, &m); err != nil {
		panic("i18n/en.json: " + err.Error())
	}
	return m
}()

// T translates a source text into lang.
func T(lang, s string) string {
	if strings.HasPrefix(lang, "en") {
		if v := en[s]; v != "" {
			return v
		}
	}
	return s
}

// Many translates the name of a kind of record where it stands for all of them: English needs the plural, kept under the text with |n.
func Many(lang, s string) string {
	if strings.HasPrefix(lang, "en") {
		if v := en[s+"|n"]; v != "" {
			return v
		}
	}
	return T(lang, s)
}

// Pick reads the language of a request: X-Lang, the address (a WebSocket has no headers), then Accept-Language.
func Pick(r *http.Request) string {
	l := r.Header.Get("X-Lang")
	if l == "" {
		l = r.URL.Query().Get("lang")
	}
	if l == "" {
		l = r.Header.Get("Accept-Language")
	}
	if strings.HasPrefix(strings.ToLower(l), "en") {
		return "en-US"
	}
	return "zh-CN"
}
