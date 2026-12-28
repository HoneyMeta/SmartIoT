package iot

import (
	"encoding/json"
	"regexp"
	"testing"
)

func TestTemplatesInEnglish(t *testing.T) {
	if len(templatesEN) != len(templates) || len(templates) < 12 {
		t.Fatalf("%d templates, %d in English", len(templates), len(templatesEN))
	}
	han := regexp.MustCompile(`[\x{4e00}-\x{9fff}]+`)
	for k, x := range templatesEN {
		b, _ := json.Marshal(x)
		if m := han.FindAllString(string(b), 5); m != nil {
			t.Errorf("%s: not translated: %q", k, m)
		}
	}
}
