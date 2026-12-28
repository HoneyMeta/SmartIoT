package sys

import (
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"

	"smartiot/internal/web"
)

var started = time.Now()

func (s *Service) server(c *web.Ctx) (any, error) {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	out := map[string]any{"version": Version, "go": runtime.Version(), "os": runtime.GOOS + "/" + runtime.GOARCH, "node": s.App.Conf.Node,
		"leader": s.Jobs.Leader(), "started": started, "goroutines": runtime.NumGoroutine(), "heapMB": ms.HeapAlloc >> 20, "cpus": runtime.NumCPU(),
		"database": s.App.Conf.DB.Driver, "data": s.App.Conf.Data}
	if p, err := cpu.Percent(200*time.Millisecond, false); err == nil && len(p) > 0 {
		out["cpuPct"] = p[0]
	}
	if m, err := mem.VirtualMemory(); err == nil {
		out["memTotalMB"], out["memUsedMB"], out["memPct"] = m.Total>>20, m.Used>>20, m.UsedPercent
	}
	if d, err := disk.Usage(s.App.Conf.Data); err == nil {
		out["diskTotalGB"], out["diskFreeGB"], out["diskPct"] = d.Total>>30, d.Free>>30, d.UsedPercent
	}
	if h, err := host.Info(); err == nil {
		out["host"], out["platform"], out["bootTime"] = h.Hostname, h.Platform+" "+h.PlatformVersion, h.BootTime
	}
	if sq, err := s.App.DB.DB(); err == nil {
		st := sq.Stats()
		out["dbLimit"], out["dbWaitMs"] = st.MaxOpenConnections, st.WaitDuration.Milliseconds()
		out["dbConns"], out["dbInUse"], out["dbWaits"] = st.OpenConnections, st.InUse, st.WaitCount
	}
	if s.App.Conf.DB.Driver == "sqlite" {
		if fi, err := os.Stat(filepath.Join(s.App.Conf.Data, "smartiot.db")); err == nil {
			out["dbMB"] = fi.Size() >> 20
		}
	}
	out["activity"] = s.App.Activity(time.Now())
	for k, f := range s.Extra {
		out[k] = f()
	}
	return out, nil
}

// BaseURL is the address users and devices reach this server at.
func (s *Service) BaseURL(r *http.Request) string {
	if u := s.App.Conf.URL; u != "" {
		return strings.TrimRight(u, "/")
	}
	if r == nil {
		return ""
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}
