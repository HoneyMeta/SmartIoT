// Command smartiot is the platform server.
//
//	smartiot                     run (configuration: -c file, or smartiot.yaml next to the program)
//	smartiot install|uninstall|start|stop|status    system service
//	smartiot password <user>     set a new password for an account
//	smartiot health [seconds]    waits up to so many seconds for the platform to answer; prints its web port, or with exit code 1 why it did not start
//	smartiot version
package main

import (
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"time"
	"unicode/utf16"

	"github.com/kardianos/service"

	"smartiot/internal/conf"
	"smartiot/internal/db"
	"smartiot/internal/model"
	"smartiot/internal/server"
	"smartiot/internal/sys"
	"smartiot/internal/web"
)

type program struct {
	path  string
	s     *server.Server
	ready chan struct{} // closed when the start is over
}

func (p *program) Start(service.Service) error {
	p.ready = make(chan struct{})
	if runtime.GOOS != "windows" || service.Interactive() {
		defer close(p.ready)
		return p.start()
	}
	// Windows waits half a minute for a service to start, and restarts it only when it ends by itself. After switching on the computer the
	// database may need longer than the platform.
	go func() {
		if p.start() != nil {
			os.Exit(1)
		}
		close(p.ready)
	}()
	return nil
}

func (p *program) start() error {
	c, err := conf.Load(p.path)
	if err != nil {
		return err
	}
	logs(c, !service.Interactive())
	s, err := server.New(c)
	if err != nil {
		slog.Error("start failed", "err", err)
		return err
	}
	if err := s.Start(); err != nil {
		slog.Error("start failed", "err", err)
		return err
	}
	p.s = s
	if s.FirstPassword != "" && service.Interactive() {
		fmt.Printf("\n  首次启动，管理员账号 admin，密码 %s\n  请登录后尽快修改。\n\n", s.FirstPassword)
	}
	return nil
}

func (p *program) Stop(service.Service) error {
	<-p.ready
	if p.s != nil {
		p.s.Stop()
	}
	return nil
}

// logs writes to the console and to <data>/logs, one file per day, 14 files kept.
func logs(c *conf.Config, fileOnly bool) {
	lv := slog.LevelInfo
	if c.Debug {
		lv = slog.LevelDebug
	}
	var w io.Writer = &dayFile{dir: filepath.Join(c.Data, "logs")}
	if !fileOnly {
		w = io.MultiWriter(os.Stderr, w)
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: lv})))
}

type dayFile struct {
	dir string
	day string
	f   *os.File
}

func (d *dayFile) Write(b []byte) (int, error) {
	if day := time.Now().Format("2006-01-02"); day != d.day {
		if err := os.MkdirAll(d.dir, 0o755); err != nil {
			return len(b), nil // a full or read-only disk must not stop the server
		}
		f, err := os.OpenFile(filepath.Join(d.dir, "smartiot-"+day+".log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return len(b), nil
		}
		if d.f != nil {
			_ = d.f.Close()
		}
		d.f, d.day = f, day
		if old, err := filepath.Glob(filepath.Join(d.dir, "smartiot-*.log")); err == nil && len(old) > 14 {
			for _, p := range old[:len(old)-14] {
				_ = os.Remove(p)
			}
		}
	}
	_, _ = d.f.Write(b)
	return len(b), nil
}

func main() {
	path := flag.String("c", "", "configuration file")
	flag.Parse()
	if *path == "" {
		exe, _ := os.Executable()
		for _, p := range []string{"smartiot.yaml", filepath.Join(filepath.Dir(exe), "smartiot.yaml")} {
			if _, err := os.Stat(p); err == nil {
				*path = p
				break
			}
		}
	}
	if *path != "" { // relative names in the file count from where it lies, for the service and for every command
		abs, err := filepath.Abs(*path)
		if err == nil {
			err = os.Chdir(filepath.Dir(abs))
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		*path = abs
	}
	if err := run(*path, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(path string, args []string) error {
	cmd := ""
	if len(args) > 0 {
		cmd = args[0]
	}
	switch cmd {
	case "version":
		fmt.Println(sys.Version)
		return nil
	case "health":
		s, err := health(path, args[1:])
		if len(args) > 2 {
			if err != nil {
				s = err.Error()
			}
			b := []byte{0xff, 0xfe}
			for _, x := range utf16.Encode([]rune(s)) {
				b = binary.LittleEndian.AppendUint16(b, x)
			}
			return errors.Join(err, os.WriteFile(args[2], b, 0o644))
		}
		fmt.Print(s)
		return err
	case "password":
		if len(args) != 2 {
			return fmt.Errorf("usage: smartiot password <user>")
		}
		return password(path, args[1])
	}
	wd := filepath.Dir(path)
	if path == "" {
		if exe, err := os.Executable(); err == nil {
			wd = filepath.Dir(exe)
		}
	}
	sc := &service.Config{Name: "smartiot", DisplayName: "SmartIoT", Description: "SmartIoT 蜂元智能物联网平台", WorkingDirectory: wd,
		Option: service.KeyValue{"LimitNOFILE": 200000, "Restart": "always", "OnFailure": "restart", "OnFailureDelayDuration": "5s"}}
	if path != "" {
		sc.Arguments = []string{"-c", path}
	}
	if !service.Interactive() {
		_ = os.Chdir(wd)
	}
	svc, err := service.New(&program{path: path}, sc)
	if err != nil {
		return err
	}
	switch cmd {
	case "":
		return svc.Run()
	case "status":
		st, err := svc.Status()
		if err != nil {
			return err
		}
		fmt.Println(map[service.Status]string{service.StatusRunning: "running", service.StatusStopped: "stopped"}[st])
		return nil
	}
	return service.Control(svc, cmd)
}

func health(path string, args []string) (string, error) {
	c, err := conf.Load(path)
	if err != nil {
		return "", err
	}
	host, port, err := net.SplitHostPort(c.Listen)
	if err != nil {
		return "", err
	}
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	start := time.Now()
	end := start
	if len(args) > 0 {
		n, err := strconv.Atoi(args[0])
		if err != nil {
			return "", err
		}
		end = end.Add(time.Duration(n) * time.Second)
	}
	h := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{}} // without the proxy of the system
	for {
		r, err := h.Get("http://" + net.JoinHostPort(host, port) + "/api/public")
		if err == nil {
			_ = r.Body.Close()
			if r.StatusCode == http.StatusOK {
				return port, nil
			}
			err = errors.New(r.Status)
		}
		if time.Now().After(end) {
			if s := failure(c, start.Add(-time.Minute)); s != "" {
				return "", errors.New(s)
			}
			return "", err
		}
		time.Sleep(500 * time.Millisecond)
	}
}

var (
	failed = regexp.MustCompile(`(?m)^time=(\S+) level=ERROR msg="start failed" err=("(?:[^"\\]|\\.)*"|\S+)`)
	taken  = regexp.MustCompile(`listen (?:tcp|udp)\d? \S*:(\d+): bind: `)
)

// failure is the reason of the last start that failed, from the log of the service.
func failure(c *conf.Config, after time.Time) string {
	b, err := os.ReadFile(filepath.Join(c.Data, "logs", "smartiot-"+time.Now().Format("2006-01-02")+".log"))
	if err != nil {
		return ""
	}
	l := failed.FindAllStringSubmatch(string(b), -1)
	if len(l) == 0 {
		return ""
	}
	m := l[len(l)-1]
	if at, err := time.Parse(time.RFC3339, m[1]); err != nil || at.Before(after) {
		return ""
	}
	s := m[2]
	if x, err := strconv.Unquote(s); err == nil {
		s = x
	}
	if p := taken.FindStringSubmatch(s); p != nil {
		return "端口 " + p[1] + " 已经被别的程序占用（" + s + "）"
	}
	return s
}

func password(path, user string) error {
	c, err := conf.Load(path)
	if err != nil {
		return err
	}
	g, err := db.Open(c)
	if err != nil {
		return err
	}
	if q, err := g.DB(); err == nil {
		defer q.Close()
	}
	p := web.NewToken(6)
	h, err := web.HashPassword(p)
	if err != nil {
		return err
	}
	r := g.Model(&model.User{}).Where("username = ?", user).Updates(map[string]any{"password": h, "enabled": true})
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected == 0 {
		return fmt.Errorf("没有账号 %s", user)
	}
	if err := g.Where("username = ?", user).Delete(&model.Session{}).Error; err != nil {
		return err
	}
	fmt.Printf("账号 %s 的新密码：%s\n", user, p)
	return nil
}
