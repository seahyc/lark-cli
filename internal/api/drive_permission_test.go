package api

import (
	"strings"
	"testing"
)

func TestDownloadDeniedReason(t *testing.T) {
	cases := []struct {
		view, export bool
		owner, code  string
		want         string
	}{
		{true, false, "Andi", "DOWNLOAD_DISABLED", "has turned off download"},
		{true, false, "", "DOWNLOAD_DISABLED", "the file owner has turned off"},
		{false, false, "Andi", "NO_ACCESS", "do not have access"},
		{true, true, "Andi", "API_ERROR", "scope"},
	}
	for _, c := range cases {
		code, msg := DownloadDeniedReason(c.view, c.export, c.owner)
		if code != c.code || !strings.Contains(msg, c.want) {
			t.Errorf("DownloadDeniedReason(%v,%v,%q) = %q, %q", c.view, c.export, c.owner, code, msg)
		}
	}
}
