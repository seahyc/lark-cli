package cmd

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/spf13/cobra"
	"github.com/yjwong/lark-cli/internal/output"
)

// closeIdleResolverTab closes the Messenger tab lark keeps for link lookups once no lookup has used it for
// idle. An open Messenger tab keeps syncing in the background, which on a small shared machine costs a CPU
// core or more and steady disk writes; the next lookup opens a fresh tab. It closes only the tab lark opened,
// only while that tab still shows Messenger (or is blank), and never a browser's last tab.
func closeIdleResolverTab(ctx context.Context, browser string, idle time.Duration) (closed bool, reason string, err error) {
	entry := loadLinkState().Browsers[browser]
	if entry.TargetID == "" || entry.Port == 0 {
		return false, "no kept tab", nil
	}
	used := entry.UsedAt
	if used.IsZero() { // written by an older lark: the cache file changes on every lookup
		if fi, err := os.Stat(linkStatePath()); err == nil {
			used = fi.ModTime()
		}
	}
	if since := time.Since(used); since < idle {
		return false, fmt.Sprintf("used %s ago", since.Round(time.Second)), nil
	}
	forget := func() {
		updateLinkState(func(s *linkState) {
			if e := s.Browsers[browser]; e.TargetID == entry.TargetID {
				e.TargetID = ""
				s.Browsers[browser] = e
			}
		})
	}
	targets, err := devtoolsTargets(ctx, entry.Port)
	if err != nil {
		return false, "browser not reachable", nil
	}
	pages := 0
	var tab *devtoolsTarget
	for i := range targets {
		if targets[i].Type != "page" {
			continue
		}
		pages++
		if targets[i].ID == entry.TargetID {
			tab = &targets[i]
		}
	}
	if tab == nil {
		forget()
		return false, "kept tab is already gone", nil
	}
	if _, messenger, _ := workspaceOriginFromTabURL(tab.URL); !messenger && tab.URL != "about:blank" {
		return false, "kept tab is no longer on Messenger", nil
	}
	if pages <= 1 {
		return false, "it is the browser's last tab", nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(entry.Port)+"/json/close/"+tab.ID, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, "", fmt.Errorf("DevTools answered %s", resp.Status)
	}
	forget()
	return true, fmt.Sprintf("idle %s", time.Since(used).Round(time.Second)), nil
}

var msgCloseTabIdle time.Duration

var msgCloseTabCmd = &cobra.Command{
	Use:   "close-tab",
	Short: "Close the background Messenger tab kept for link lookups, once it has been idle",
	Long: `Close the background Messenger tab that "lark msg get <link>" and "lark msg link"
keep open for reuse, when no lookup has used it for --idle.

A kept tab makes the next lookup fast, but an open Messenger tab keeps syncing in
the background. On a small shared machine that can cost a CPU core or more and
steady disk writes. Run this from a timer there; the next lookup opens a fresh
tab (a full Messenger load, so expect it to take longer).

It only closes the tab lark itself opened, only while that tab still shows
Messenger, and never a browser's last tab.

Examples:
  lark msg close-tab                 # close it if idle for 10 minutes
  lark msg close-tab --idle 0s       # close it now`,
	Args: cobra.NoArgs,
	Run: func(cmd *cobra.Command, args []string) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		browser, err := linkBrowser(ctx)
		if err != nil {
			output.Fatalf("BROWSER_ERROR", "%v", err)
		}
		closed, reason, err := closeIdleResolverTab(ctx, browser, msgCloseTabIdle)
		if err != nil {
			output.Fatalf("BROWSER_ERROR", "%v", err)
		}
		output.JSON(map[string]any{"closed": closed, "browser": browser, "reason": reason})
	},
}

func init() {
	msgCloseTabCmd.Flags().DurationVar(&msgCloseTabIdle, "idle", 10*time.Minute, "Close the tab only when no lookup has used it for this long")
	msgCmd.AddCommand(msgCloseTabCmd)
}
