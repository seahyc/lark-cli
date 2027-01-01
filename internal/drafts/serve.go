package drafts

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"
)

// Serve runs both doors until ctx ends or one of them fails.
func Serve(ctx context.Context, s *Store) error {
	page := NewPage(s)
	web := &http.Server{Addr: s.cfg.Web, Handler: page.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 3 * time.Minute, MaxHeaderBytes: 16 << 10}
	agent := &http.Server{Addr: s.cfg.Agent, Handler: s.AgentHandler(), ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 3 * time.Minute}
	closing := make(chan struct{})
	web.RegisterOnShutdown(func() { close(closing) })
	page.closing = closing
	failed := make(chan error, 2)
	go func() {
		for ; ctx.Err() == nil; time.Sleep(20 * time.Second) {
			s.Listen()
		}
	}()
	go func() {
		for ; ctx.Err() == nil; time.Sleep(lateLook) {
			if err := s.SendDue(); err != nil {
				log.Printf("error: %v", err)
			}
		}
	}()
	if s.cfg.Wakes != nil {
		go s.PassOn(ctx)
	}
	for _, server := range []*http.Server{web, agent} {
		go func() { failed <- server.ListenAndServe() }()
	}
	log.Printf("serving %s on %s, drafts on %s", s.cfg.Origin, s.cfg.Web, s.cfg.Agent)
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	var soon <-chan time.Time
	for {
		s.mu.Lock()
		moved := s.moved
		s.mu.Unlock()
		if soon != nil {
			moved = nil
		}
		select {
		case <-moved: // the notice follows within a second or two; several changes make one edit
			soon = time.After(time.Second)
			continue
		case <-soon:
			soon = nil
			if err := s.Remind(); err != nil {
				log.Printf("error: %v", err)
			}
		case <-tick.C:
			if err := errors.Join(s.Sweep(), s.Chase(), s.Remind()); err != nil {
				log.Printf("error: %v", err)
			}
		case err := <-failed:
			return err
		case <-ctx.Done():
			stop, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			defer cancel()
			return errors.Join(web.Shutdown(stop), agent.Close())
		}
	}
}
