package rule

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"smartiot/internal/codec"
	"smartiot/internal/core"
	"smartiot/internal/expr"
	"smartiot/internal/model"
	"smartiot/internal/notify"
	"smartiot/internal/sys"
	"smartiot/internal/web"
)

// A scene is a small graph: triggers start it, a message walks along the edges, and every node looks at the message, changes it or acts.
// The form editor writes triggers, conditions and actions as lists; they are turned into the same graph.

type Node struct {
	ID   string          `json:"id"`
	Type string          `json:"type"`
	Name string          `json:"name"`
	Data json.RawMessage `json:"data"`
}

type Edge struct {
	From string `json:"from"`
	To   string `json:"to"`
	Port string `json:"port"` // "" for the only exit; yes/no, ok/fail, case names
}

type Graph struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
}

// Step is one entry of the run log.
type Step struct {
	Node string  `json:"node"`
	Type string  `json:"type"`
	Name string  `json:"name,omitempty"`
	Port string  `json:"port,omitempty"`
	Text string  `json:"text,omitempty"`
	Err  string  `json:"err,omitempty"`
	Ms   float64 `json:"ms"`
}

// Exec runs a node. port selects the exit; "stop" ends this branch.
type Exec func(r *Run, m Msg) (port, text string, err error)

// NodeType compiles the settings of a node.
type NodeType func(s *Service, data json.RawMessage) (Exec, error)

type program struct {
	scene    model.Scene
	nodes    map[string]Node
	exec     map[string]Exec
	next     map[string][]Edge
	triggers []*start
	running  atomic.Int32
	runs     atomic.Int64 // not yet written to the database
	minute   atomic.Int64 // runs in the current minute
	logged   atomic.Int64
	window   atomic.Int64
	memMu    sync.Mutex
	mem      sync.Map // state of throttle and count nodes, and of edge triggers
	silent   sync.Map // device id → time of the last run
}

// start is a compiled trigger node.
type start struct {
	id   string
	Type string `json:"type"`
	// device
	On      string  `json:"on"` // props | event | online | offline | any
	Product int64   `json:"product"`
	Group   int64   `json:"group"`
	Devices []int64 `json:"devices"`
	Event   string  `json:"event"`
	Every   bool    `json:"every"` // run on every report that meets the condition, not only when it becomes true
	Conds   Group   `json:"conds"`
	// timer
	Cron string `json:"cron"`
	// alert
	Rules  []int64  `json:"rules"`
	Levels []string `json:"levels"`
	When   string   `json:"when"` // raise (default) | recover | both

	watched []string
}

// Run is one execution.
type Run struct {
	s     *Service
	p     *program
	Dev   *core.Device
	ctx   context.Context
	depth int
	dry   bool // try-out: nothing leaves the platform
	mu    sync.Mutex
	steps []Step
	n     int
	fail  bool
}

const (
	maxSteps   = 300
	maxRunTime = 30 * time.Minute
	maxPar     = 50
	maxMinute  = 1200
	maxDepth   = 5
)

var types = map[string]NodeType{}

// Register adds a node type. Other packages use it for their own actions; call it before the scenes are loaded.
func Register(name string, t NodeType) { types[name] = t }

func compileScene(s *Service, m model.Scene) (*program, error) {
	g := Graph{}
	if m.Mode == "flow" {
		if err := parse(m.Graph, &g); err != nil {
			return nil, err
		}
	} else {
		var err error
		if g, err = formGraph(&m); err != nil {
			return nil, err
		}
	}
	if len(g.Nodes) > 200 {
		return nil, web.Bad("流程最多 200 个节点")
	}
	p := &program{scene: m, nodes: map[string]Node{}, exec: map[string]Exec{}, next: map[string][]Edge{}}
	for _, n := range g.Nodes {
		if n.ID == "" || p.nodes[n.ID].ID != "" {
			return nil, web.Bad("流程里有节点编号重复")
		}
		p.nodes[n.ID] = n
		title := n.Name
		if title == "" {
			title = n.ID
		}
		if t, ok := strings.CutPrefix(n.Type, "trigger."); ok {
			x := &start{id: n.ID}
			if err := parse(n.Data, x); err != nil {
				return nil, web.Bad("节点“%s”：%s", title, err.Error())
			}
			x.Type = t
			if err := x.compile(); err != nil {
				return nil, web.Bad("节点“%s”：%s", title, err.Error())
			}
			p.triggers = append(p.triggers, x)
			continue
		}
		f := types[n.Type]
		if f == nil {
			return nil, web.Bad("节点“%s”的类型不对：%s", title, n.Type)
		}
		e, err := f(s, n.Data)
		if err != nil {
			return nil, web.Bad("节点“%s”：%s", title, err.Error())
		}
		p.exec[n.ID] = e
	}
	for _, e := range g.Edges {
		if p.nodes[e.From].ID == "" || p.exec[e.To] == nil {
			return nil, web.Bad("流程里有连线没有接好")
		}
		p.next[e.From] = append(p.next[e.From], e)
	}
	if len(p.triggers) == 0 {
		return nil, web.Bad("还没有触发条件")
	}
	if p.loops() {
		return nil, web.Bad("流程里有连线绕成了圈")
	}
	return p, nil
}

func (p *program) loops() bool {
	state := map[string]int{}
	var walk func(id string) bool
	walk = func(id string) bool {
		switch state[id] {
		case 1:
			return true
		case 2:
			return false
		}
		state[id] = 1
		for _, e := range p.next[id] {
			if walk(e.To) {
				return true
			}
		}
		state[id] = 2
		return false
	}
	for id := range p.nodes {
		if walk(id) {
			return true
		}
	}
	return false
}

// formGraph turns the lists of the form editor into a graph: triggers → conditions → actions one after the other.
func formGraph(m *model.Scene) (g Graph, err error) {
	var trig, acts []json.RawMessage
	var conds Group
	if err = parse(m.Triggers, &trig); err != nil {
		return
	}
	if err = parse(m.Actions, &acts); err != nil {
		return
	}
	if err = parse(m.Conds, &conds); err != nil {
		return
	}
	if len(acts) == 0 {
		return g, web.Bad("还没有执行动作")
	}
	var last []string
	kind := func(b json.RawMessage) string {
		var x struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal(b, &x)
		return x.Type
	}
	for i, t := range trig {
		id := fmt.Sprintf("t%d", i+1)
		g.Nodes = append(g.Nodes, Node{ID: id, Type: "trigger." + kind(t), Data: t, Name: fmt.Sprintf("触发条件 %d", i+1)})
		last = append(last, id)
	}
	port := ""
	add := func(n Node) {
		g.Nodes = append(g.Nodes, n)
		for _, l := range last {
			g.Edges = append(g.Edges, Edge{l, n.ID, port})
		}
		last, port = []string{n.ID}, ""
	}
	if len(conds.Items) > 0 {
		add(Node{ID: "c", Type: "cond", Data: json.RawMessage(m.Conds), Name: "执行条件"})
		port = "yes"
	}
	for i, a := range acts {
		// A form has no branches, so the next action runs even when this one fails.
		add(Node{ID: fmt.Sprintf("a%d", i+1), Type: kind(a), Data: a, Name: fmt.Sprintf("动作 %d", i+1)})
		port = "*"
	}
	return
}

func (t *start) compile() error {
	switch t.Type {
	case "device":
		if !slices.Contains([]string{"props", "event", "online", "offline", "any"}, t.On) {
			return web.Bad("还没选触发方式")
		}
		if t.Product == 0 && len(t.Devices) == 0 && t.Group == 0 {
			return web.Bad("还没选产品或设备")
		}
		if t.On == "event" && t.Event == "" {
			return web.Bad("还没选事件")
		}
		if err := t.Conds.compile(); err != nil {
			return err
		}
		t.watched = t.Conds.props()
	case "timer":
		if _, err := sys.CronParser.Parse(t.Cron); err != nil {
			return web.Bad("执行时间的写法不对：%s", t.Cron)
		}
	case "alert":
		if t.When == "" {
			t.When = "raise"
		}
	case "manual":
	default:
		return web.Bad("触发方式不对：%s", t.Type)
	}
	return nil
}

// scenes starts the scenes a device message triggers. Pipeline goroutine: memory only.
func (s *Service) scenes(up *core.Uplink, changed map[string]any) {
	set := s.programs.Load()
	if set == nil {
		return
	}
	d := up.Dev
	for _, p := range set.byTenant[d.TenantID] {
		for _, t := range p.triggers {
			if t.Type != "device" || !t.device(s, d) {
				continue
			}
			switch t.On {
			case "props":
				if up.Kind != core.UpProps {
					continue
				}
			case "event":
				if up.Kind != core.UpEvent || up.Event != t.Event {
					continue
				}
			case "online":
				if up.Kind != core.UpOnline {
					continue
				}
			case "offline":
				if up.Kind != core.UpGone {
					continue
				}
			case "any":
				if up.Kind != core.UpProps && up.Kind != core.UpEvent {
					continue
				}
			}
			m := Msg(up.Vars())
			event := up.Event
			if e := d.P().TSL.Event(event); e != nil {
				event = e.Name
			}
			reason := map[string]string{"props": "属性上报", "event": "事件 " + event, "online": "设备上线", "offline": "设备离线", "any": "设备上报"}[t.On]
			if len(t.Conds.Items) > 0 {
				if t.On == "props" && len(t.watched) > 0 && !slices.ContainsFunc(t.watched, func(k string) bool { _, ok := up.Props[k]; return ok }) {
					continue
				}
				e := &env{c: s.Core, tenant: d.TenantID, dev: d, msg: m, changed: changed, now: time.Now()}
				hit, known, text := t.Conds.eval(e)
				if t.On == "props" && !t.Every {
					k := fmt.Sprintf("%s/%d", t.id, d.ID)
					was, _ := p.mem.Load(k)
					if known {
						p.mem.Store(k, hit)
					}
					if was == true {
						continue
					}
				}
				if !hit {
					continue
				}
				reason += "：" + text
			}
			s.launch(p, t.id, d, m, reason, 0)
			break // one message starts a scene once, even when several triggers fit
		}
	}
}

func (t *start) device(s *Service, d *core.Device) bool {
	if len(t.Devices) > 0 {
		return slices.Contains(t.Devices, d.ID)
	}
	if t.Product > 0 && t.Product != d.P().ID {
		return false
	}
	return t.Group == 0 || s.Core.InGroup(d.ID, t.Group)
}

// alertScenes starts the scenes that wait for alerts.
func (s *Service) alertScenes(r *alertRule, d *core.Device, m Msg, what string) {
	set := s.programs.Load()
	if set == nil {
		return
	}
	for _, p := range set.byTenant[d.TenantID] {
		for _, t := range p.triggers {
			if t.Type == "alert" && (t.When == "both" || t.When == what) && (len(t.Rules) == 0 || slices.Contains(t.Rules, r.ID)) &&
				(len(t.Levels) == 0 || slices.Contains(t.Levels, r.Level)) {
				s.launch(p, t.id, d, m.clone(), "告警："+r.Name, 0)
				break
			}
		}
	}
}

// RunScene starts a scene by its id: from an alert rule, a scheduled job, another scene or a person.
func (s *Service) RunScene(tenant, id int64, d *core.Device, m Msg, reason string) bool {
	set := s.programs.Load()
	if set == nil {
		return false
	}
	p := set.byID[id]
	if p == nil || p.scene.TenantID != tenant {
		return false
	}
	return s.launch(p, p.triggers[0].id, d, m, reason, 0)
}

// launch runs a scene in the background, within limits that keep a wrong scene from taking the server down.
func (s *Service) launch(p *program, from string, d *core.Device, m Msg, reason string, depth int) bool {
	now := time.Now()
	if q := p.scene.SilentS; q > 0 {
		var id int64
		if d != nil {
			id = d.ID
		}
		if t, ok := p.silent.Load(id); ok && now.Sub(t.(time.Time)) < time.Duration(q)*time.Second {
			return false
		}
		p.silent.Store(id, now)
	}
	if w := now.Unix() / 60; p.window.Swap(w) != w {
		p.minute.Store(0)
		p.logged.Store(0)
	}
	if n := p.minute.Add(1); n > maxMinute {
		if n == maxMinute+1 {
			s.saveRun(p, d, reason, []Step{{Err: fmt.Sprintf("一分钟内触发超过 %d 次，这一分钟不再执行。请检查场景是不是在自己触发自己。", maxMinute)}}, false)
		}
		return false
	}
	if p.running.Load() >= maxPar {
		return false
	}
	p.running.Add(1)
	p.runs.Add(1)
	go func() {
		defer p.running.Add(-1)
		steps, ok := s.execute(p, from, d, m, depth, false)
		if p.logged.Add(1) <= 60 || !ok {
			s.saveRun(p, d, reason, steps, ok)
		}
	}()
	return true
}

func (s *Service) execute(p *program, from string, d *core.Device, m Msg, depth int, dry bool) ([]Step, bool) {
	ctx, cancel := context.WithTimeout(s.ctx, maxRunTime)
	defer cancel()
	r := &Run{s: s, p: p, Dev: d, ctx: ctx, depth: depth, dry: dry}
	if m["vars"] == nil {
		m["vars"] = map[string]any{}
	}
	r.follow(from, "", m)
	return r.steps, !r.fail
}

// follow sends the message along all edges of an exit; several edges run side by side.
func (r *Run) follow(id, port string, m Msg) {
	var l []Edge
	for _, e := range r.p.next[id] {
		if e.Port == port || e.Port == "*" || e.Port == "" && port != "fail" && port != "no" {
			l = append(l, e)
		}
	}
	if len(l) == 1 {
		r.step(l[0].To, m)
		return
	}
	var wg sync.WaitGroup
	for _, e := range l {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.step(e.To, m.clone())
		}()
	}
	wg.Wait()
}

func (r *Run) step(id string, m Msg) {
	r.mu.Lock()
	r.n++
	n := r.n
	r.mu.Unlock()
	if n > maxSteps || r.ctx.Err() != nil {
		return
	}
	node := r.p.nodes[id]
	t0 := time.Now()
	port, text, err := safe(r.p.exec[id], r, m)
	st := Step{Node: id, Type: node.Type, Name: node.Name, Port: port, Text: web.Cut(text, 500), Ms: float64(time.Since(t0).Microseconds()) / 1000}
	if err != nil {
		st.Err = web.Cut(err.Error(), 500)
	}
	r.mu.Lock()
	r.steps = append(r.steps, st)
	r.fail = r.fail || err != nil
	r.mu.Unlock()
	if port == "stop" {
		return
	}
	if err != nil {
		port = "fail"
	}
	r.follow(id, port, m)
}

func safe(f Exec, r *Run, m Msg) (port, text string, err error) {
	defer func() {
		if x := recover(); x != nil {
			slog.Error("scene node failed", "scene", r.p.scene.Name, "panic", x)
			err = errors.New("节点执行出错")
		}
	}()
	return f(r, m)
}

func (s *Service) saveRun(p *program, d *core.Device, reason string, steps []Step, ok bool) {
	l := model.SceneLog{TenantID: p.scene.TenantID, SceneID: p.scene.ID, Reason: web.Cut(reason, 480), OK: ok, Steps: model.ToJSON(steps), CreatedAt: time.Now()}
	if d != nil {
		l.DeviceID = d.ID
	}
	if err := s.App.DB.Create(&l).Error; err != nil {
		slog.Error("scene log not saved", "err", err)
	}
}

// ───────────── values in node settings ─────────────

var single = regexp.MustCompile(`^\$\{\s*([\w.$]+)\s*\}$`)

func (r *Run) vars(m Msg) map[string]any {
	v := map[string]any{}
	for k, x := range m {
		v[k] = x
	}
	if d, ok := m["device"].(map[string]any); ok {
		v["code"], v["name"] = d["code"], d["name"]
	}
	v["now"] = time.Now().Format("2006-01-02 15:04:05")
	return v
}

// text fills ${…} in a string.
func (r *Run) text(s string, m Msg) string {
	if !strings.Contains(s, "${") {
		return s
	}
	return notify.Render(s, r.vars(m))
}

// value resolves one setting: "${props.temp}" keeps the type, "= temp * 2" is computed, other text is filled in, everything else is taken as it is.
func (r *Run) value(v any, m Msg) (any, error) {
	switch x := v.(type) {
	case string:
		if e, ok := strings.CutPrefix(strings.TrimSpace(x), "="); ok {
			ex, err := expr.Parse(e)
			if err != nil {
				return nil, err
			}
			en := &env{c: r.s.Core, tenant: r.p.scene.TenantID, dev: r.Dev, msg: m, now: time.Now()}
			return ex.Eval(en.lookup)
		}
		if g := single.FindStringSubmatch(strings.TrimSpace(x)); g != nil {
			return notify.Lookup(r.vars(m), g[1]), nil
		}
		return r.text(x, m), nil
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, a := range x {
			b, err := r.value(a, m)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", k, err)
			}
			out[k] = b
		}
		return out, nil
	case []any:
		out := make([]any, len(x))
		for i, a := range x {
			b, err := r.value(a, m)
			if err != nil {
				return nil, err
			}
			out[i] = b
		}
		return out, nil
	}
	return v, nil
}

func (r *Run) env(m Msg) *env {
	return &env{c: r.s.Core, tenant: r.p.scene.TenantID, dev: r.Dev, msg: m, now: time.Now()}
}

// target finds the device a node acts on; 0 is the device of the message.
func (r *Run) target(id int64) (*core.Device, error) {
	if id == 0 {
		if r.Dev == nil {
			return nil, errors.New("这次触发没有设备，请在节点里指定设备")
		}
		return r.Dev, nil
	}
	d, err := r.s.Core.ByID(id)
	if err != nil || d.TenantID != r.p.scene.TenantID {
		return nil, fmt.Errorf("设备 %d 不存在", id)
	}
	return d, nil
}

// script compiles user code for a node.
func script(code string) (*codec.Script, error) {
	sc, err := codec.Compile(code)
	if err != nil {
		return nil, web.Bad("脚本有错误：%s", err.Error())
	}
	if !sc.Has("transform") {
		return nil, web.Bad("脚本里要有 transform(msg) 函数")
	}
	return sc, nil
}
