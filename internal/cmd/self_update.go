package cmd

import (
	"context"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/yjwong/lark-cli/internal/config"
	"github.com/yjwong/lark-cli/internal/output"
	"github.com/yjwong/lark-cli/internal/selfupdate"
)

var (
	selfUpdateCheck    bool
	selfUpdateStatus   bool
	selfUpdateRollback bool
	selfUpdateAuto     bool
	selfUpdateVersion  string
)

var selfUpdateCmd = &cobra.Command{
	Use:   "update",
	Short: "Update lark to the latest release (or check, roll back, show auto-update status)",
	Long: `Update this lark binary to the latest GitHub release for this OS and architecture.

The release archive is checked against the release's checksums.txt, the new
binary is run once to confirm it starts, the current binary is kept as
<binary>.prev, and the new one is renamed into place in one step.

Automatic updates: once a day a command starts a detached background check
that updates when a newer release exists. It never delays or breaks the
command, and is silent unless it fails; the next command then prints one line
on stderr, and that version is not retried until a newer release appears or
you run "lark update". Turn it off with LARK_NO_AUTO_UPDATE=1 (or
LARK_AUTO_UPDATE=false), or "lark config set auto_update false". Development
builds (not a plain release version) are never updated automatically.

A file named <binary>.pinned next to the binary stops every update and
rollback of that copy, automatic or asked for.

Examples:
  lark update                 # install the latest release if newer
  lark update --check         # only report
  lark update --version 0.14.0  # install a specific release (also downgrades)
  lark update --rollback      # swap back to the previous binary
  lark update --status        # auto-update settings and last result`,
	Args: cobra.NoArgs,
	Run: func(cmd *cobra.Command, args []string) {
		if selfUpdateAuto {
			selfupdate.RunAuto(version)
			return
		}
		u, err := selfupdate.New(version)
		if err != nil {
			output.Fatal("UPDATE_ERROR", err)
		}
		statePath, _ := selfupdate.StatePath(u.Exe)
		switch {
		case selfUpdateStatus:
			off, why := selfupdate.Disabled(os.Getenv, config.Get().AutoUpdate)
			st := selfupdate.LoadState(statePath)
			reason := ""
			if !selfupdate.IsReleaseBuild(version) {
				reason = "development build"
			} else if pinned := u.Pinned(); pinned != "" {
				reason = pinned
			} else if off {
				reason = why
			}
			output.JSON(map[string]any{
				"version": version, "binary": u.Exe, "repo": u.Repo,
				"auto_update": reason == "", "auto_update_off_reason": reason,
				"interval": selfupdate.Interval(os.Getenv).String(), "state_file": statePath, "state": st,
			})
			return
		case selfUpdateRollback:
			if err := u.Rollback(); err != nil {
				output.Fatal("UPDATE_ERROR", err)
			}
			output.JSON(map[string]any{"rolled_back": true, "binary": u.Exe, "previous_kept_at": u.PrevPath()})
			return
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), 5*time.Minute)
		defer cancel()
		rel, err := u.Latest(ctx, selfUpdateVersion)
		if err != nil {
			output.Fatal("UPDATE_ERROR", err)
		}
		c := u.Compare(rel)
		if selfUpdateCheck {
			output.JSON(c)
			return
		}
		if !c.Newer && selfUpdateVersion == "" {
			output.JSON(map[string]any{"updated": false, "current": c.Current, "latest": c.Latest, "message": "already on the latest release"})
			return
		}
		to, err := u.Install(ctx, rel)
		if err != nil {
			output.Fatal("UPDATE_ERROR", err)
		}
		st := selfupdate.LoadState(statePath)
		st.LastCheck, st.Latest = time.Now(), c.Latest
		st.UpdatedFrom, st.UpdatedTo, st.UpdatedAt = c.Current, to, time.Now()
		st.FailedVersion, st.LastError, st.Notified = "", "", false
		_ = selfupdate.SaveState(statePath, st)
		output.JSON(map[string]any{"updated": true, "from": c.Current, "to": to, "binary": u.Exe, "previous_kept_at": u.PrevPath()})
	},
}

func init() {
	selfUpdateCmd.Flags().BoolVar(&selfUpdateCheck, "check", false, "Only report whether a newer release exists")
	selfUpdateCmd.Flags().BoolVar(&selfUpdateStatus, "status", false, "Show auto-update settings and the last automatic result")
	selfUpdateCmd.Flags().BoolVar(&selfUpdateRollback, "rollback", false, "Swap back to the binary kept before the last update")
	selfUpdateCmd.Flags().StringVar(&selfUpdateVersion, "version", "", "Install this release (e.g. 0.14.0) instead of the latest")
	selfUpdateCmd.Flags().BoolVar(&selfUpdateAuto, "auto", false, "Run the background check (used internally)")
	_ = selfUpdateCmd.Flags().MarkHidden("auto")
}
