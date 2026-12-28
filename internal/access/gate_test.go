package access

import (
	"encoding/json"
	"testing"

	"smartiot/internal/codec"
)

func TestJSON(t *testing.T) {
	for _, c := range []struct{ kind, in, want string }{
		{"property", `{"temp":1,"props2":2}`, `[{"Kind":"props","OK":true,"Props":{"props2":2,"temp":1}}]`},
		{"property", `{"props":{"temp":1},"ts":1700000000000}`, `[{"Kind":"props","OK":true,"Props":{"temp":1},"TS":1700000000000}]`},
		// Names count exactly: these are ordinary properties, although they look like the reserved ones.
		{"property", `{"OK":1,"Event":"x","Data":5,"TS":"a","Devices":[1]}`, `[{"Kind":"props","OK":true,"Props":{"Data":5,"Devices":[1],"Event":"x","OK":1,"TS":"a"}}]`},
		{"", `{"Event":"x"}`, `[{"Kind":"props","OK":true,"Props":{"Event":"x"}}]`},
		{"", `{"event":"hot","data":{"t":90}}`, `[{"Data":{"t":90},"Event":"hot","Kind":"event","OK":true}]`},
		{"", `{"reply":"12","ok":false,"msg":"no"}`, `[{"Kind":"reply","Msg":"no","No":"12"}]`},
		{"reply", `{"no":12,"state":3}`, `[{"Data":{"state":3},"Kind":"reply","No":"12","OK":true}]`},
		{"", `{"info":{"fw":"1.2"},"props":{"a":1}}`, `[{"Kind":"props","OK":true,"Props":{"a":1}},{"Data":{"fw":"1.2"},"Kind":"info","OK":true}]`},
		{"", `{"beat":true}`, `[{"Kind":"beat","OK":true}]`},
		{"", `{}`, `[{"Kind":"beat","OK":true}]`},
		{"", ``, `null`},
		{"beat", `ping`, `[{"Kind":"beat"}]`},
		{"sub", `{"ts":5,"devices":[{"device":"a","props":{"x":1}},{"device":2,"event":"e","ts":6}]}`,
			`[{"Device":"a","Kind":"props","OK":true,"Props":{"x":1},"TS":5},{"Device":"2","Event":"e","Kind":"event","OK":true,"TS":6}]`},
		{"property", `[{"a":1},{"props":{"a":2}}]`, `[{"Kind":"props","OK":true,"Props":{"a":1}},{"Kind":"props","OK":true,"Props":{"a":2}}]`},
		{"property", `{"props":null,"a":1}`, `[{"Kind":"props","OK":true,"Props":{"a":1}}]`},
		{"property", `{"props":5}`, `error`},
		{"property", `{"ts":1e300,"a":1}`, `error`},
		{"", `{"ok":"yes"}`, `error`},
		{"", `{"devices":[5]}`, `error`},
		{"", `{"devices":{"a":1}}`, `error`},
		{"", `{"devices":[{"props":"x"}]}`, `error`},
		{"event", `{"data":{}}`, `error`},
		{"property", `[[{"a":1}]]`, `error`},
		{"property", `{"a":`, `error`},
		{"property", `5`, `error`},
	} {
		l, err := parseJSON(c.kind, []byte(c.in))
		if got := short(l, err); got != c.want {
			t.Errorf("%s %s\n got %s (%v)\nwant %s", c.kind, c.in, got, err, c.want)
		}
	}
}

// short writes the messages without their empty fields.
func short(l []codec.Message, err error) string {
	if err != nil {
		return "error"
	}
	if l == nil {
		return "null"
	}
	var out []map[string]any
	for _, m := range l {
		x := map[string]any{"Kind": m.Kind}
		for k, v := range map[string]string{"Event": m.Event, "Msg": m.Msg, "No": m.No, "Device": m.Device} {
			if v != "" {
				x[k] = v
			}
		}
		if m.OK {
			x["OK"] = true
		}
		if m.TS != 0 {
			x["TS"] = m.TS
		}
		if len(m.Props) > 0 {
			x["Props"] = m.Props
		}
		if len(m.Data) > 0 {
			x["Data"] = m.Data
		}
		out = append(out, x)
	}
	b, _ := json.Marshal(out)
	return string(b)
}
