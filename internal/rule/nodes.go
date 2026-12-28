package rule

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"smartiot/internal/core"
	"smartiot/internal/model"
	"smartiot/internal/notify"
	"smartiot/internal/web"
)

func init() {
	Register("cond", condNode)
	Register("switch", switchNode)
	Register("script", scriptNode)
	Register("set", setNode)
	Register("read", readNode)
	Register("stat", statNode)
	Register("delay", delayNode)
	Register("throttle", throttleNode)
	Register("count", countNode)
	Register("device", deviceNode)
	Register("notify", notifyNode)
	Register("alert", alertNode)
	Register("http", httpNode)
	Register("mqtt", mqttNode)
	Register("scene", sceneNode)
	Register("log", logNode)
}

func condNode(_ *Service, data json.RawMessage) (Exec, error) {
	var g Group
	if err := parse(data, &g); err != nil {
		return nil, err
	}
	if len(g.Items) == 0 {
		return nil, web.Bad("还没填条件")
	}
	if err := g.compile(); err != nil {
		return nil, err
	}
	return func(r *Run, m Msg) (string, string, error) {
		hit, known, text := g.eval(r.env(m))
		if !known {
			return "no", "条件用到的值还没有上报过", nil
		}
		if hit {
			return "yes", text, nil
		}
		return "no", "", nil
	}, nil
}

func switchNode(_ *Service, data json.RawMessage) (Exec, error) {
	var in struct {
		Value any `json:"value"`
		Cases []struct {
			Op     string `json:"op"`
			Value  any    `json:"value"`
			Value2 any    `json:"value2"`
			Port   string `json:"port"`
		} `json:"cases"`
	}
	if err := parse(data, &in); err != nil {
		return nil, err
	}
	if len(in.Cases) == 0 {
		return nil, web.Bad("还没填分支")
	}
	for i, c := range in.Cases {
		if opNames[c.Op] == "" || c.Op == "changed" || c.Port == "" {
			return nil, web.Bad("第 %d 个分支没有填完整", i+1)
		}
	}
	return func(r *Run, m Msg) (string, string, error) {
		v, err := r.value(in.Value, m)
		if err != nil {
			return "", "", err
		}
		for _, c := range in.Cases {
			if ok, err := compare(c.Op, v, c.Value, c.Value2); err == nil && ok {
				return c.Port, notify.Text(v), nil
			}
		}
		return "else", notify.Text(v), nil
	}, nil
}

func scriptNode(_ *Service, data json.RawMessage) (Exec, error) {
	var in struct {
		Code string `json:"code"`
	}
	if err := parse(data, &in); err != nil {
		return nil, err
	}
	sc, err := script(in.Code)
	if err != nil {
		return nil, err
	}
	return func(r *Run, m Msg) (string, string, error) {
		v, err := sc.Transform(map[string]any(m))
		if err != nil {
			return "", "", err
		}
		switch x := v.(type) {
		case nil:
			return "stop", "脚本没有返回内容，到这里结束", nil
		case bool:
			if !x {
				return "stop", "脚本返回 false，到这里结束", nil
			}
			return "", "", nil
		case map[string]any:
			// The script answers with the new message; parts it leaves out stay as they were.
			for k, a := range x {
				m[k] = a
			}
			if m["vars"] == nil {
				m["vars"] = map[string]any{}
			}
			port, _ := x["port"].(string)
			delete(m, "port")
			return port, web.Cut(notify.Text(v), 300), nil
		}
		return "", "", errors.New("脚本要返回消息对象、true/false 或 null")
	}, nil
}

func setNode(_ *Service, data json.RawMessage) (Exec, error) {
	var in struct {
		Vars map[string]any `json:"vars"`
	}
	if err := parse(data, &in); err != nil {
		return nil, err
	}
	if len(in.Vars) == 0 {
		return nil, web.Bad("还没填变量")
	}
	return func(r *Run, m Msg) (string, string, error) {
		v, err := r.value(in.Vars, m)
		if err != nil {
			return "", "", err
		}
		for k, x := range v.(map[string]any) {
			m.sub("vars")[k] = x
		}
		return "", notify.Text(v), nil
	}, nil
}

// readNode loads current values of another device into variables: {"device": 5, "props": {"temp": "roomTemp"}}.
func readNode(_ *Service, data json.RawMessage) (Exec, error) {
	var in struct {
		Device int64             `json:"device"`
		Props  map[string]string `json:"props"`
	}
	if err := parse(data, &in); err != nil {
		return nil, err
	}
	if len(in.Props) == 0 {
		return nil, web.Bad("还没选属性")
	}
	return func(r *Run, m Msg) (string, string, error) {
		d, err := r.target(in.Device)
		if err != nil {
			return "", "", err
		}
		got := map[string]any{}
		for p, name := range in.Props {
			if name == "" {
				name = p
			}
			if v, ok := d.Get(p); ok {
				m.sub("vars")[name], got[name] = v, v
			}
		}
		return "", d.Name() + " " + notify.Text(got), nil
	}, nil
}

// statNode computes average, minimum, maximum, sum, count or difference of a property over the last seconds.
func statNode(_ *Service, data json.RawMessage) (Exec, error) {
	var in struct {
		Device  int64  `json:"device"`
		Prop    string `json:"prop"`
		Fn      string `json:"fn"`
		Seconds int64  `json:"seconds"`
		As      string `json:"as"`
	}
	if err := parse(data, &in); err != nil {
		return nil, err
	}
	if in.Prop == "" || in.Seconds < 1 || in.Seconds > 366*86400 {
		return nil, web.Bad("请选择属性，并填写统计时长")
	}
	if !strings.Contains(" avg min max sum count diff first last ", " "+in.Fn+" ") {
		return nil, web.Bad("统计方式不对：%s", in.Fn)
	}
	if in.As == "" {
		in.As = in.Prop + "_" + in.Fn
	}
	return func(r *Run, m Msg) (string, string, error) {
		d, err := r.target(in.Device)
		if err != nil {
			return "", "", err
		}
		to := time.Now().UnixMilli()
		l, err := r.s.Core.Buckets(d, in.Prop, to-in.Seconds*1000, to+1000, in.Seconds*1000+2000)
		if err != nil {
			return "", "", err
		}
		if len(l) == 0 {
			return "fail", "这段时间没有数据", nil
		}
		// The window can touch two buckets of the store.
		b := l[0]
		sum := b.Avg * float64(b.Count)
		for _, x := range l[1:] {
			b.Min, b.Max, b.Count, b.Last = min(b.Min, x.Min), max(b.Max, x.Max), b.Count+x.Count, x.Last
			sum += x.Avg * float64(x.Count)
		}
		v := map[string]float64{"avg": sum / float64(b.Count), "min": b.Min, "max": b.Max, "sum": sum, "count": float64(b.Count), "diff": b.Last - b.First, "first": b.First, "last": b.Last}[in.Fn]
		m.sub("vars")[in.As] = v
		return "", fmt.Sprintf("%s = %v", in.As, v), nil
	}, nil
}

func delayNode(_ *Service, data json.RawMessage) (Exec, error) {
	var in struct {
		Seconds float64 `json:"seconds"`
	}
	if err := parse(data, &in); err != nil {
		return nil, err
	}
	if in.Seconds <= 0 || in.Seconds > maxRunTime.Seconds()/2 {
		return nil, web.Bad("延时要大于 0，最多 15 分钟；更长的请用定时触发")
	}
	return func(r *Run, m Msg) (string, string, error) {
		if r.dry {
			return "", fmt.Sprintf("试运行不等待（%v 秒）", in.Seconds), nil
		}
		select {
		case <-time.After(time.Duration(in.Seconds * float64(time.Second))):
			return "", "", nil
		case <-r.ctx.Done():
			return "stop", "服务正在停止", nil
		}
	}, nil
}

func (r *Run) scope(per string) string {
	if per == "all" || r.Dev == nil {
		return "0"
	}
	return fmt.Sprint(r.Dev.ID)
}

type window struct {
	at []time.Time
}

func throttleNode(_ *Service, data json.RawMessage) (Exec, error) {
	var in struct {
		Seconds int    `json:"seconds"`
		Per     string `json:"per"` // device (default) | all
	}
	if err := parse(data, &in); err != nil {
		return nil, err
	}
	if in.Seconds < 1 {
		return nil, web.Bad("请填写间隔秒数")
	}
	return func(r *Run, m Msg) (string, string, error) {
		k := fmt.Sprintf("throttle/%p/%s", &in, r.scope(in.Per))
		r.p.memMu.Lock()
		defer r.p.memMu.Unlock()
		now := time.Now()
		if v, ok := r.p.mem.Load(k); ok && now.Sub(v.(time.Time)) < time.Duration(in.Seconds)*time.Second {
			return "stop", "间隔时间没到，到这里结束", nil
		}
		if !r.dry {
			r.p.mem.Store(k, now)
		}
		return "", "", nil
	}, nil
}

// countNode lets a message pass when it is the n-th within the time.
func countNode(_ *Service, data json.RawMessage) (Exec, error) {
	var in struct {
		Times   int    `json:"times"`
		Seconds int    `json:"seconds"`
		Per     string `json:"per"`
	}
	if err := parse(data, &in); err != nil {
		return nil, err
	}
	if in.Times < 2 || in.Times > 10000 || in.Seconds < 1 {
		return nil, web.Bad("请填写次数（至少 2 次）和时间")
	}
	return func(r *Run, m Msg) (string, string, error) {
		k := fmt.Sprintf("count/%p/%s", &in, r.scope(in.Per))
		r.p.memMu.Lock()
		defer r.p.memMu.Unlock()
		v, _ := r.p.mem.LoadOrStore(k, &window{})
		w := v.(*window)
		now := time.Now()
		keep := w.at[:0]
		for _, t := range w.at {
			if now.Sub(t) < time.Duration(in.Seconds)*time.Second {
				keep = append(keep, t)
			}
		}
		w.at = append(keep, now)
		if len(w.at) < in.Times {
			return "stop", fmt.Sprintf("第 %d 次，满 %d 次才继续", len(w.at), in.Times), nil
		}
		w.at = nil
		return "", fmt.Sprintf("%d 秒内满 %d 次", in.Seconds, in.Times), nil
	}, nil
}

func deviceNode(_ *Service, data json.RawMessage) (Exec, error) {
	var in struct {
		Device int64          `json:"device"`
		Kind   string         `json:"kind"`
		Ident  string         `json:"ident"`
		Params map[string]any `json:"params"`
		Wait   bool           `json:"wait"`
		Queue  bool           `json:"queue"`
	}
	if err := parse(data, &in); err != nil {
		return nil, err
	}
	if in.Kind != "property" && in.Kind != "service" {
		return nil, web.Bad("还没选控制方式")
	}
	if in.Kind == "property" && len(in.Params) == 0 {
		return nil, web.Bad("还没填要设置的属性")
	}
	if in.Kind == "service" && in.Ident == "" {
		return nil, web.Bad("还没选要调用的功能")
	}
	return func(r *Run, m Msg) (string, string, error) {
		d, err := r.target(in.Device)
		if err != nil {
			return "", "", err
		}
		p, err := r.value(in.Params, m)
		if err != nil {
			return "", "", err
		}
		params, _ := p.(map[string]any)
		text := d.Name() + " " + in.Ident + " " + notify.Text(params)
		q := core.Request{Device: d.ID, Kind: in.Kind, Ident: in.Ident, Params: params, Source: "rule", Username: web.Cut(r.p.scene.Name, 60), Queue: in.Queue}
		if r.dry {
			return "", "试运行不下发：" + text, r.s.Core.Check(d, &q)
		}
		if !in.Wait {
			_, err = r.s.Core.Command(r.ctx, q)
			return "", text, err
		}
		x, err := r.s.Core.CommandWait(r.ctx, q)
		if err != nil {
			return "", text, err
		}
		if x.Status != "ok" {
			return "", text, errors.New(label("cmd_status", x.Status) + " " + x.Error)
		}
		var res any
		if x.Result.To(&res) == nil && res != nil {
			m.sub("vars")["result"] = res
		}
		return "ok", text, nil
	}, nil
}

func notifyNode(_ *Service, data json.RawMessage) (Exec, error) {
	var in struct {
		Templates []int64 `json:"templates"`
		Users     []int64 `json:"users"`
		Title     string  `json:"title"`
		Content   string  `json:"content"`
	}
	if err := parse(data, &in); err != nil {
		return nil, err
	}
	if len(in.Templates) == 0 && len(in.Users) == 0 {
		return nil, web.Bad("还没选通知模板或通知人")
	}
	return func(r *Run, m Msg) (string, string, error) {
		vars := map[string]any{}
		for k, v := range r.vars(m) {
			vars[k] = v
		}
		title, content := r.text(in.Title, m), r.text(in.Content, m)
		if title == "" {
			title = r.p.scene.Name
		}
		vars["title"], vars["detail"], vars["alert"], vars["time"] = title, content, title, vars["now"]
		if a, ok := m["alert"].(map[string]any); ok {
			vars["alert"], vars["level"] = a["name"], label("alert_level", notify.Text(a["level"]))
			if content == "" {
				vars["detail"] = a["detail"]
			}
		}
		if r.dry {
			return "", "试运行不发送：" + title + " " + content, nil
		}
		link := ""
		if r.Dev != nil {
			link = fmt.Sprintf("/devices/%d", r.Dev.ID)
		}
		r.s.Notify.Direct(r.p.scene.TenantID, in.Templates, in.Users, "scene", title, content, link)
		r.s.Notify.Send(r.p.scene.TenantID, in.Templates, in.Users, vars, link)
		return "", title + " " + content, nil
	}, nil
}

func alertNode(_ *Service, data json.RawMessage) (Exec, error) {
	var in struct {
		Device int64  `json:"device"`
		Name   string `json:"name"`
		Level  string `json:"level"`
		Detail string `json:"detail"`
	}
	if err := parse(data, &in); err != nil {
		return nil, err
	}
	if in.Level == "" {
		in.Level = "warn"
	}
	if in.Name == "" || !model.EnumHas("alert_level", in.Level) {
		return nil, web.Bad("请填写告警名称和级别")
	}
	return func(r *Run, m Msg) (string, string, error) {
		d, err := r.target(in.Device)
		if err != nil {
			return "", "", err
		}
		x := model.Alert{TenantID: r.p.scene.TenantID, DeptID: d.DeptID, DeviceID: d.ID, Name: web.Cut(r.text(in.Name, m), 120), Level: in.Level, Detail: web.Cut(r.text(in.Detail, m), 480),
			Data: snapshot(m), Status: "open", Count: 1, CreatedAt: time.Now(), UpdatedAt: time.Now()}
		if r.dry {
			return "", "试运行不建告警：" + x.Name, nil
		}
		if err := r.s.App.DB.Create(&x).Error; err != nil {
			return "", "", err
		}
		m["alert"] = alertVars(&x)
		r.s.Core.AlertChanged(x)
		return "", x.Name, nil
	}, nil
}

func httpNode(_ *Service, data json.RawMessage) (Exec, error) {
	var in struct {
		Method  string            `json:"method"`
		URL     string            `json:"url"`
		Headers map[string]string `json:"headers"`
		Body    any               `json:"body"`
		Timeout int               `json:"timeout"`
	}
	if err := parse(data, &in); err != nil {
		return nil, err
	}
	if in.Method == "" {
		in.Method = "POST"
	}
	u, err := url.Parse(in.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || strings.Contains(u.Host, "${") {
		return nil, web.Bad("地址要以 http:// 或 https:// 开头，主机名里不能用变量")
	}
	return func(r *Run, m Msg) (string, string, error) {
		var body []byte
		if in.Method != "GET" && in.Method != "HEAD" {
			b, err := r.value(in.Body, m)
			if err != nil {
				return "", "", err
			}
			switch x := b.(type) {
			case nil:
				body, _ = json.Marshal(m)
			case string:
				body = []byte(x)
			default:
				if body, err = json.Marshal(x); err != nil {
					return "", "", err
				}
			}
		}
		// Values go into the address escaped, so that data from a device cannot change path or query.
		addr := varURL(in.URL, func(s string) string { return url.QueryEscape(r.text(s, m)) })
		if r.dry {
			return "", "试运行不请求：" + in.Method + " " + addr, nil
		}
		ctx, cancel := context.WithTimeout(r.ctx, time.Duration(min(max(in.Timeout, 1), 60)+9)*time.Second)
		defer cancel()
		q, err := http.NewRequestWithContext(ctx, in.Method, addr, bytes.NewReader(body))
		if err != nil {
			return "", "", err
		}
		if len(body) > 0 {
			q.Header.Set("Content-Type", "application/json")
		}
		for k, v := range in.Headers {
			q.Header.Set(k, strings.NewReplacer("\r", "", "\n", "").Replace(r.text(v, m)))
		}
		p, err := web.Outbound(r.p.scene.TenantID).Do(q)
		if err != nil {
			return "", "", err
		}
		defer p.Body.Close()
		b, err := io.ReadAll(io.LimitReader(p.Body, 1<<20))
		if err != nil {
			return "", "", err
		}
		var v any = string(b)
		_ = json.Unmarshal(b, &v)
		m.sub("vars")["http"] = map[string]any{"status": p.StatusCode, "body": v}
		text := fmt.Sprintf("HTTP %d %s", p.StatusCode, web.Cut(string(b), 200))
		if p.StatusCode >= 400 {
			return "", "", errors.New(text)
		}
		return "ok", text, nil
	}, nil
}

func varURL(s string, f func(string) string) string {
	var out strings.Builder
	for {
		i := strings.Index(s, "${")
		if i < 0 {
			break
		}
		j := strings.IndexByte(s[i:], '}')
		if j < 0 {
			break
		}
		out.WriteString(s[:i])
		out.WriteString(f(s[i : i+j+1]))
		s = s[i+j+1:]
	}
	out.WriteString(s)
	return out.String()
}

func mqttNode(_ *Service, data json.RawMessage) (Exec, error) {
	var in struct {
		Topic string `json:"topic"`
		Body  any    `json:"body"`
	}
	if err := parse(data, &in); err != nil {
		return nil, err
	}
	if in.Topic == "" {
		return nil, web.Bad("请填写主题")
	}
	return func(r *Run, m Msg) (string, string, error) {
		v, err := r.value(in.Body, m)
		if err != nil {
			return "", "", err
		}
		if v == nil {
			v = map[string]any(m)
		}
		b, ok := v.(string)
		if !ok {
			x, _ := json.Marshal(v)
			b = string(x)
		}
		topic := r.text(in.Topic, m)
		if r.dry {
			return "", "试运行不发布：" + topic, nil
		}
		return "", topic, r.s.Gate.PublishTopic(r.p.scene.TenantID, topic, []byte(b))
	}, nil
}

func sceneNode(_ *Service, data json.RawMessage) (Exec, error) {
	var in struct {
		Scene int64 `json:"scene"`
	}
	if err := parse(data, &in); err != nil {
		return nil, err
	}
	if in.Scene == 0 {
		return nil, web.Bad("还没选场景")
	}
	return func(r *Run, m Msg) (string, string, error) {
		set := r.s.programs.Load()
		p := set.byID[in.Scene]
		if p == nil || p.scene.TenantID != r.p.scene.TenantID {
			return "", "", errors.New("所选场景不存在或没有启用")
		}
		if r.depth >= maxDepth {
			return "", "", fmt.Errorf("场景互相调用超过 %d 层", maxDepth)
		}
		if r.dry {
			return "", "试运行不调用：" + p.scene.Name, nil
		}
		if !r.s.launch(p, p.triggers[0].id, r.Dev, m.clone(), "场景："+r.p.scene.Name, r.depth+1) {
			return "", p.scene.Name + " 在静默时间内，没有执行", nil
		}
		return "", p.scene.Name, nil
	}, nil
}

func logNode(_ *Service, data json.RawMessage) (Exec, error) {
	var in struct {
		Text string `json:"text"`
	}
	if err := parse(data, &in); err != nil {
		return nil, err
	}
	return func(r *Run, m Msg) (string, string, error) {
		if in.Text == "" {
			return "", web.Cut(notify.Text(map[string]any(m)), 500), nil
		}
		return "", r.text(in.Text, m), nil
	}, nil
}
