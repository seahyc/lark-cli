package cmd

import (
	"testing"

	"github.com/yjwong/lark-cli/internal/api"
)

func TestDefaultHistoryWindow(t *testing.T) {
	for _, c := range []struct {
		kind     string
		limitSet bool
		start    string
		want     int
	}{
		{"chat", false, "", 20},
		{"chat", true, "", 0},   // explicit --limit, including --limit 0
		{"chat", false, "1", 0}, // bounded by --start
		{"thread", false, "", 0},
	} {
		if got := defaultHistoryWindow(c.kind, c.limitSet, c.start); got != c.want {
			t.Errorf("defaultHistoryWindow(%q, %v, %q) = %d, want %d", c.kind, c.limitSet, c.start, got, c.want)
		}
	}
}

func TestConvertMessageKeepsReplyIDs(t *testing.T) {
	out := convertMessage(api.Message{MessageID: "om_c", RootID: "om_a", ParentID: "om_b"})
	if out.RootID != "om_a" || out.ParentID != "om_b" || !out.IsReply {
		t.Fatalf("reply ids lost: %+v", out)
	}
}
