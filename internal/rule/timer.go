package rule

import (
	"strings"
	"time"

	"smartiot/internal/sys"
	"smartiot/internal/web"
)

// Preview uses the same parser, wall clock and time zone as scheduled scenes.
// It never runs the scene or evaluates its actions.
func (s *Service) timerPreview(c *web.Ctx) (any, error) {
	var in struct{ Cron string }
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	spec := strings.Join(strings.Fields(in.Cron), " ")
	fail := func() (any, error) { return nil, web.Bad("执行时间的写法不对：%s", web.Cut(spec, 128)) }
	if spec == "" || len(spec) > 128 || (strings.HasPrefix(spec, "TZ=") || strings.HasPrefix(spec, "CRON_TZ=")) && !strings.Contains(spec, " ") {
		return fail()
	}
	sched, err := sys.CronParser.Parse(spec)
	if err != nil {
		return fail()
	}
	now := time.Now()
	runs := []string{}
	for range 3 {
		next := sched.Next(now)
		if next.IsZero() || !next.After(now) {
			return fail()
		}
		runs = append(runs, next.Format("2006-01-02 15:04:05 -07:00"))
		now = next
	}
	return map[string]any{"cron": spec, "times": runs}, nil
}
