// Package server puts the parts together.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"smartiot/internal/access"
	"smartiot/internal/conf"
	"smartiot/internal/core"
	"smartiot/internal/crud"
	"smartiot/internal/db"
	"smartiot/internal/iot"
	"smartiot/internal/model"
	"smartiot/internal/secret"
	"smartiot/internal/sys"
	"smartiot/internal/tsdb"
	"smartiot/internal/web"
	webui "smartiot/web"
)

type Server struct {
	Conf *conf.Config
	DB   *gorm.DB
	App  *web.App
	CRUD *crud.Registry
	Sys  *sys.Service
	Core *core.Core
	Gate *access.Gate
	IoT  *iot.Service
	parts

	http, https *http.Server
	cancel      context.CancelFunc
	ts          tsdb.Store
	// Addr is the address the web server listens on.
	Addr, AddrTLS string
	once          sync.Once
	// FirstPassword is set when this start created the administrator.
	FirstPassword string
}

// New connects the database and builds all services; nothing listens yet.

func New(c *conf.Config) (*Server, error) {
	if err := secret.Init(c.Secret); err != nil {
		return nil, err
	}
	g, err := db.Open(c)
	if err != nil {
		return nil, err
	}
	if err := CheckSecret(g); err != nil {
		if d, e := g.DB(); e == nil {
			d.Close()
		}
		return nil, err
	}
	ts, err := tsdb.Open(c, g)
	if err != nil {
		return nil, fmt.Errorf("history store: %w", err)
	}
	bus := core.NewLocalBus()
	s := &Server{Conf: c, DB: g, ts: ts}
	s.App = web.New(c, g)
	s.CRUD = crud.New(s.App)
	s.Sys = sys.New(s.App, s.CRUD)
	s.Core = core.New(s.App, ts, bus)
	s.Gate = access.New(s.Core)
	s.IoT = iot.New(s.Core, s.CRUD, s.Sys, s.Gate)
	s.extend()
	if err := s.CRUD.Check(); err != nil {
		return nil, err
	}

	// Accounts and settings are cached.
	s.App.OnUserChange = func() { bus.Publish("users", nil) }
	s.Sys.OnChange = func(string, int64) { bus.Publish("settings", nil) }
	bus.Subscribe("users", func(string, []byte) { s.App.ForgetUsers() })
	bus.Subscribe("settings", func(string, []byte) { s.Sys.ForgetSettings() })
	s.Sys.Jobs.Every("history clean-up", time.Hour, func(context.Context) error {
		days := 0
		_, _ = fmt.Sscan(s.Sys.Setting(web.PlatformTenant, "keep_ts", fmt.Sprint(c.TSDB.KeepDays)), &days)
		if days <= 0 {
			return nil
		}
		n, err := ts.Clean(time.Now().AddDate(0, 0, -days).UnixMilli())
		if n > 0 {
			slog.Info("old history removed", "rows", n)
		}
		return err
	})

	pw := os.Getenv("SMARTIOT_ADMIN_PASSWORD")
	if pw == "" {
		pw = web.NewToken(6)
	}
	created, err := s.Sys.Seed(pw)
	if err != nil {
		return nil, fmt.Errorf("first start: %w", err)
	}
	if created {
		s.FirstPassword = pw
		if os.Getenv("SMARTIOT_ADMIN_PASSWORD") == "" {
			// A service has no console, so the password also goes into a file that only the operator can read.
			p := filepath.Join(c.Data, "admin-password.txt")
			if err := os.WriteFile(p, []byte("admin / "+pw+"\n"), 0o600); err != nil {
				return nil, err
			}
			slog.Info("administrator created", "user", "admin", "password file", p)
		}
	} else {
		s.dropPasswordFile()
	}
	s.App.Mux.Handle("/", webui.Handler(filepath.Join(s.Conf.Data, "public")))
	return s, nil
}

// dropPasswordFile removes the file with the first password once that password is no longer valid.
func (s *Server) dropPasswordFile() {
	p := filepath.Join(s.Conf.Data, "admin-password.txt")
	b, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var u model.User
	_, pw, _ := strings.Cut(strings.TrimSpace(string(b)), " / ")
	if s.DB.Where("username = ?", "admin").Limit(1).Find(&u).Error == nil && !web.CheckPassword(u.Password, pw) {
		_ = os.Remove(p)
	}
}

// Start opens every listener and starts the background work.
func (s *Server) Start() error {
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	err := s.launch(ctx)
	if err != nil { // the program ends now
		cancel()
	}
	return err
}

func (s *Server) launch(ctx context.Context) error {
	if err := s.checkPorts(); err != nil {
		return err
	}
	if err := s.Core.Start(); err != nil {
		return err
	}
	if err := s.start(ctx); err != nil {
		return err
	}
	if err := s.Gate.Start(ctx); err != nil {
		return err
	}
	l, err := net.Listen("tcp", s.Conf.Listen)
	if err != nil {
		return err
	}
	s.Addr = l.Addr().String()
	s.http = s.webServer()
	s.Sys.Jobs.Start(ctx)
	go func() {
		if err := s.http.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("web server stopped", "err", err)
		}
	}()
	if s.Conf.HTTPS != "" {
		if err := s.serveTLS(); err != nil {
			return err
		}
	}
	slog.Info("SmartIoT is running", "version", sys.Version, "address", s.Addr)
	return nil
}

func (s *Server) webServer() *http.Server {
	return &http.Server{Handler: s.App.Root, ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 64 << 10,
		ErrorLog: slog.NewLogLogger(slog.Default().Handler(), slog.LevelDebug)}
}

// serveTLS uses a server of its own: Serve and ServeTLS of one http.Server both set up HTTP/2 and get into each other's way.
func (s *Server) serveTLS() error {
	t, err := web.ServerTLS(s.Conf.CertFile, s.Conf.KeyFile, "")
	if err != nil {
		return err
	}
	l, err := net.Listen("tcp", s.Conf.HTTPS)
	if err != nil {
		return err
	}
	s.AddrTLS = l.Addr().String()
	s.https = s.webServer()
	s.https.TLSConfig = t
	go func() {
		if err := s.https.ServeTLS(l, "", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("web server with TLS stopped", "err", err)
		}
	}()
	return nil
}

// Stop ends the connections and writes everything that is still in memory.
func (s *Server) Stop() { s.once.Do(s.stop) }

func (s *Server) stop() {
	ctx, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	for _, h := range []*http.Server{s.http, s.https} {
		if h != nil {
			_ = h.Shutdown(ctx)
		}
	}
	if s.cancel != nil {
		s.cancel()
	}
	s.Gate.Stop()
	s.Core.Stop()
	s.Rule.Wait()
	s.Sys.Jobs.Wait(10 * time.Second)
	s.Core.Bus.Close()
	_ = s.ts.Close()
	if sq, err := s.DB.DB(); err == nil {
		_ = sq.Close()
	}
	slog.Info("SmartIoT stopped")
}
