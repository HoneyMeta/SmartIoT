package server

import (
	"context"

	"smartiot/internal/notify"
	"smartiot/internal/rule"
)

// parts are the services that build on the device runtime.
type parts struct {
	Notify *notify.Service
	Rule   *rule.Service
}

// extend registers the parts that build on the device runtime.
func (s *Server) extend() {
	s.Notify = notify.New(s.Core, s.CRUD, s.Sys, s.Gate)
	s.Rule = rule.New(s.Core, s.CRUD, s.Sys, s.Notify, s.Gate)
}

// start runs what those parts need before devices connect.
func (s *Server) start(ctx context.Context) error {
	s.Notify.Run(ctx)
	return s.Rule.Start(ctx)
}
