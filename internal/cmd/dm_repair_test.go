package cmd

import (
	"testing"

	"github.com/yjwong/lark-cli/internal/config"
)

func TestRepairDMCache(t *testing.T) {
	t.Setenv("LARK_CONFIG_DIR", t.TempDir())
	if err := config.Init(); err != nil {
		t.Fatal(err)
	}
	if err := config.RememberVerifiedDMChat("ou_a", "Priya Nair", "oc_1"); err != nil {
		t.Fatal(err)
	}

	repairDMCache("ou_a", "oc_1", func(string, string) bool { return true })
	if got := config.LoadDMCache().GetByOpenID("ou_a"); got != "oc_1" {
		t.Fatalf("a chat Lark confirms was dropped, got %q", got)
	}
	repairDMCache("ou_a", "oc_other", func(string, string) bool { return false })
	if got := config.LoadDMCache().GetByOpenID("ou_a"); got != "oc_1" {
		t.Fatalf("a failure on another chat dropped the entry, got %q", got)
	}
	repairDMCache("ou_a", "oc_1", func(string, string) bool { return false })
	if got := config.LoadDMCache().GetByOpenID("ou_a"); got != "" {
		t.Fatalf("a stale entry was kept: %q", got)
	}
}
