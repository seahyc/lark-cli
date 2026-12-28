package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/yjwong/lark-cli/internal/config"
	"github.com/yjwong/lark-cli/internal/output"
	"github.com/yjwong/lark-cli/internal/selfupdate"
)

// Version information - set via ldflags at build time
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

// SetVersionInfo allows setting version info from main package
func SetVersionInfo(v, c, d string) {
	version = v
	commit = c
	date = d
}

var rootCmd = &cobra.Command{
	Use:   "lark",
	Short: "Lark CLI for Claude Code",
	Long: `A CLI tool to interact with Lark APIs.
Designed for use by Claude Code with JSON output.

All commands output JSON by default.`,
	SilenceUsage:  true,
	SilenceErrors: true,
	PersistentPreRun: func(cmd *cobra.Command, args []string) {
		// Validate --format once per invocation.
		if outputFormat != "" {
			switch outputFormat {
			case "pretty", "json", "ndjson", "table", "csv", "text":
				output.Format = outputFormat
			default:
				output.Fatalf("VALIDATION_ERROR", "invalid --format %q; want one of: pretty, json, ndjson, table, csv, text", outputFormat)
			}
		}
	},
}

// outputFormat is the value of the global --format flag.
var outputFormat string

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print version information",
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Printf("lark %s\n", version)
		fmt.Printf("  commit: %s\n", commit)
		fmt.Printf("  built:  %s\n", date)
	},
}

// Execute runs the root command
func Execute() {
	// Initialize config, but don't fail for version or update
	if err := config.Init(); err != nil {
		// version and update run without config
		if len(os.Args) >= 2 && (os.Args[1] == "version" || os.Args[1] == "update") {
			// Skip config error
		} else {
			output.Fatal("CONFIG_ERROR", err)
		}
	}

	// Daily background update check: never blocks, never fails the command.
	selfupdate.Auto(version, config.Get().AutoUpdate, os.Args[1:], os.Stderr)

	if err := rootCmd.Execute(); err != nil {
		output.Fatal("COMMAND_ERROR", err)
	}
}

func init() {
	// Subcommand groups (msg, chat, mail, …) each define their own
	// PersistentPreRun for scope validation. By default cobra runs only the
	// closest hook in the chain, which would shadow the root hook that resolves
	// the global --format flag — leaving output.Format at its "pretty" default
	// for every grouped subcommand (so --format json/ndjson/text were silently
	// ignored on e.g. `msg history`). Run the whole hook chain (root → child) so
	// the global flag is honored everywhere while scope validation still runs.
	cobra.EnableTraverseRunHooks = true

	rootCmd.PersistentFlags().StringVar(&outputFormat, "format", "pretty",
		"Output format: pretty (default), json, ndjson, table, csv, text (transcript for message reads)")

	rootCmd.AddCommand(apiCmd)
	rootCmd.AddCommand(anycrossCmd)
	rootCmd.AddCommand(approvalCmd)
	rootCmd.AddCommand(attendanceCmd)
	rootCmd.AddCommand(authCmd)
	rootCmd.AddCommand(bitableCmd)
	rootCmd.AddCommand(calCmd)
	rootCmd.AddCommand(chatCmd)
	rootCmd.AddCommand(contactCmd)
	rootCmd.AddCommand(dmCmd)
	rootCmd.AddCommand(docCmd)
	rootCmd.AddCommand(draftCmd)
	rootCmd.AddCommand(eventsCmd)
	rootCmd.AddCommand(findCmd)
	rootCmd.AddCommand(mailCmd)
	rootCmd.AddCommand(meetingsCmd)
	rootCmd.AddCommand(minutesCmd)
	rootCmd.AddCommand(msgCmd)
	rootCmd.AddCommand(schemaCmd)
	rootCmd.AddCommand(sheetCmd)
	rootCmd.AddCommand(slidesCmd)
	rootCmd.AddCommand(taskCmd)
	rootCmd.AddCommand(versionCmd)
	rootCmd.AddCommand(selfUpdateCmd)
	rootCmd.AddCommand(wikiCmd)
}
