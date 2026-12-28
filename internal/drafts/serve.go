package drafts

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"
)

const (
	noticeQuiet = 30 * time.Second // let a thread finish writing several drafts
	noticeEvery = 30 * time.Minute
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
	for _, server := range []*http.Server{web, agent} {
		go func() { failed <- server.ListenAndServe() }()
	}
	log.Printf("serving %s on %s, drafts on %s", s.cfg.Origin, s.cfg.Web, s.cfg.Agent)
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			if err := errors.Join(s.Sweep(), s.Remind()); err != nil {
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

// Remind keeps at most one message in the owner's chat with the bot, only while
// something waits for him.
func (s *Store) Remind() error {
	s.mu.Lock()
	waiting := s.in(Waiting)
	have := s.data.Notice
	var newest time.Time
	for _, d := range waiting {
		if d.Updated.After(newest) {
			newest = d.Updated
		}
	}
	now := s.now()
	post := len(waiting) > 0 && now.Sub(newest) >= noticeQuiet && (have == nil || newest.After(have.At) && now.Sub(have.At) >= noticeEvery)
	drop := have != nil && (post || len(waiting) == 0)
	s.mu.Unlock()

	if drop {
		if err := s.lark.Recall(have.ID); err != nil {
			log.Printf("the old notice stays: %v", err) // it may be recalled already
		}
		have = nil
	}
	var failed error
	if post {
		msgType, content, err := s.lark.Build("Messages are waiting for your approval: [open the page]("+s.cfg.Origin+")", nil)
		if err != nil {
			return err
		}
		sent, err := s.lark.Send(Payload{AppID: s.lark.AppID(), ChatID: s.cfg.OwnerChat, MsgType: msgType, Content: content}, "notice-"+now.Format("20060102T150405"))
		if err != nil {
			failed = err
		} else {
			have = &notice{sent.MessageID, now}
		}
	}
	if !drop && !post {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Notice = have
	return errors.Join(failed, s.save())
}
