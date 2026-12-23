package cmd

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

// closableDevtools is a fake browser that also answers /json/close/<id>, recording the ids closed.
func closableDevtools(t *testing.T, tabs ...*fakeTab) (*fakeDevtools, *[]string) {
	f := newFakeDevtools(t, tabs...)
	var closed []string
	f.srv.Config.Handler.(*http.ServeMux).HandleFunc("/json/close/", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/json/close/")
		f.mu.Lock()
		defer f.mu.Unlock()
		closed = append(closed, id)
		for i, tab := range f.tabs {
			if tab.id == id {
				f.tabs = append(f.tabs[:i], f.tabs[i+1:]...)
				break
			}
		}
		_, _ = w.Write([]byte("Target is closing"))
	})
	return f, &closed
}

func keepTab(f *fakeDevtools, id string, usedAt time.Time) {
	port := 0
	for _, c := range f.srv.URL[strings.LastIndex(f.srv.URL, ":")+1:] {
		port = port*10 + int(c-'0')
	}
	updateLinkState(func(s *linkState) {
		s.Browsers["chrome"] = linkBrowserEntry{Port: port, TargetID: id, UsedAt: usedAt}
	})
}

func messengerTab(id string) *fakeTab {
	return &fakeTab{id: id, url: "https://team.larksuite.com/next/messenger/", transport: true, onEval: resolverAnswer}
}

func TestCloseTabLeavesARecentlyUsedTab(t *testing.T) {
	f, closed := closableDevtools(t, messengerTab("KEPT"), &fakeTab{id: "OTHER", url: "https://example.com/"})
	keepTab(f, "KEPT", time.Now().Add(-2*time.Minute))
	done, reason, err := closeIdleResolverTab(context.Background(), "chrome", 10*time.Minute)
	if err != nil || done || len(*closed) != 0 {
		t.Fatalf("closed a tab used 2 minutes ago: done=%v reason=%q err=%v closed=%v", done, reason, err, *closed)
	}
	if loadLinkState().Browsers["chrome"].TargetID != "KEPT" {
		t.Fatal("forgot a tab that is still open")
	}
}

func TestCloseTabClosesAnIdleTabAndForgetsIt(t *testing.T) {
	f, closed := closableDevtools(t, messengerTab("KEPT"), &fakeTab{id: "OTHER", url: "https://example.com/"})
	keepTab(f, "KEPT", time.Now().Add(-30*time.Minute))
	done, reason, err := closeIdleResolverTab(context.Background(), "chrome", 10*time.Minute)
	if err != nil || !done {
		t.Fatalf("did not close an idle tab: reason=%q err=%v", reason, err)
	}
	if len(*closed) != 1 || (*closed)[0] != "KEPT" {
		t.Fatalf("closed %v, want only KEPT", *closed)
	}
	e := loadLinkState().Browsers["chrome"]
	if e.TargetID != "" || e.Port == 0 {
		t.Fatalf("state after close: %+v (want the port kept and the tab forgotten)", e)
	}
}

func TestCloseTabNeverClosesTheLastTabOrATabThatLeftMessenger(t *testing.T) {
	f, closed := closableDevtools(t, messengerTab("KEPT"))
	keepTab(f, "KEPT", time.Now().Add(-30*time.Minute))
	if done, reason, _ := closeIdleResolverTab(context.Background(), "chrome", 10*time.Minute); done || !strings.Contains(reason, "last tab") {
		t.Fatalf("last tab: done=%v reason=%q", done, reason)
	}

	f2, closed2 := closableDevtools(t, &fakeTab{id: "KEPT", url: "https://team.larksuite.com/docx/abc"}, &fakeTab{id: "OTHER", url: "https://example.com/"})
	keepTab(f2, "KEPT", time.Now().Add(-30*time.Minute))
	if done, reason, _ := closeIdleResolverTab(context.Background(), "chrome", 10*time.Minute); done || !strings.Contains(reason, "no longer on Messenger") {
		t.Fatalf("tab taken elsewhere: done=%v reason=%q", done, reason)
	}
	if len(*closed)+len(*closed2) != 0 {
		t.Fatalf("closed %v %v", *closed, *closed2)
	}
}

func TestLookupMarksTheKeptTabUsed(t *testing.T) {
	isolateConfig(t)
	noBrowserctrl(t)
	f := newFakeDevtools(t, messengerTab("KEPT"), &fakeTab{id: "OTHER", url: "https://example.com/"})
	keepTab(f, "KEPT", time.Now().Add(-30*time.Minute))
	if _, err := resolveMessageURL(context.Background(), testMsgLink); err != nil {
		t.Fatal(err)
	}
	if e := loadLinkState().Browsers["chrome"]; e.TargetID != "KEPT" || time.Since(e.UsedAt) > time.Minute {
		t.Fatalf("lookup did not record its use: %+v", e)
	}
}
