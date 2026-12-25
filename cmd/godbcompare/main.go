// Command godbcompare is a reference CLI demonstrating how to consume the
// pkg/godbcompare library to compare and synchronize two Firebird 2.5
// databases (master and target), or export an isql-compatible migration script.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"

	"godbcompare/pkg/apply"
	"godbcompare/pkg/diff"
	"godbcompare/pkg/godbcompare"
)

func main() {
	os.Exit(run())
}

func run() int {
	var (
		masterDSN, masterUser, masterPassword, masterRole string
		targetDSN, targetUser, targetPassword, targetRole string
		charset, clientLib, logLevel, logFormat           string
		dropPolicyStr, outputSQLPath                      string
		lockTimeout                                       int
		dryRun, skipRowCountCheck, showVersion            bool
	)

	flag.StringVar(&masterDSN, "master", "", `Master database connection string (required), e.g. "C:/data/master.fdb" or "host/3050:C:/data/master.fdb"`)
	flag.StringVar(&masterUser, "master-user", "SYSDBA", "Master database user")
	flag.StringVar(&masterPassword, "master-password", "masterkey", "Master database password")
	flag.StringVar(&masterRole, "master-role", "", "Master database SQL role (optional)")

	flag.StringVar(&targetDSN, "target", "", "Target database connection string (required)")
	flag.StringVar(&targetUser, "target-user", "SYSDBA", "Target database user")
	flag.StringVar(&targetPassword, "target-password", "masterkey", "Target database password")
	flag.StringVar(&targetRole, "target-role", "", "Target database SQL role (optional)")

	flag.StringVar(&charset, "charset", "WIN1252", "Connection charset assumption for both databases")
	flag.StringVar(&clientLib, "fbclient", "", "Optional explicit path to fbclient.dll")
	flag.StringVar(&dropPolicyStr, "drop-policy", "mirror", "Orphan drop policy: mirror|safe|additive")
	flag.StringVar(&outputSQLPath, "output-sql", "", "Optional path to write an isql-compatible .sql script of the computed plan")
	flag.IntVar(&lockTimeout, "lock-timeout", 10, "DDL metadata lock timeout in seconds")
	flag.BoolVar(&dryRun, "dry-run", false, "Only compute and print the plan; do not apply anything to target")
	flag.BoolVar(&skipRowCountCheck, "skip-row-count-check", false, "Skip the before/after row-count safety check on target")
	flag.StringVar(&logLevel, "log-level", "info", "Log level: debug|info|warn|error")
	flag.StringVar(&logFormat, "log-format", "text", "Log format: text|json")
	flag.BoolVar(&showVersion, "version", false, "Print version and exit")

	flag.Parse()

	if showVersion {
		fmt.Println("godbcompare (pure-go build)")
		return 0
	}

	if masterDSN == "" || targetDSN == "" {
		fmt.Fprintln(os.Stderr, "error: -master and -target are required")
		flag.Usage()
		return 2
	}

	dropPolicy, err := parseDropPolicy(dropPolicyStr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 2
	}

	master := godbcompare.ConnectOptions{
		Database: masterDSN, User: masterUser, Password: masterPassword,
		Role: masterRole, Charset: charset, ClientLibraryPath: clientLib,
	}
	target := godbcompare.ConnectOptions{
		Database: targetDSN, User: targetUser, Password: targetPassword,
		Role: targetRole, Charset: charset, ClientLibraryPath: clientLib,
	}
	opts := godbcompare.CompareOptions{
		Logger:             newLogger(logLevel, logFormat),
		SkipRowCountCheck:  skipRowCountCheck,
		DropPolicy:         dropPolicy,
		LockTimeoutSeconds: lockTimeout,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if dryRun || outputSQLPath != "" {
		plan, err := godbcompare.Compare(ctx, master, target, opts)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 1
		}
		if outputSQLPath != "" {
			script, err := godbcompare.FormatSQL(plan)
			if err != nil {
				fmt.Fprintln(os.Stderr, "error formatting SQL:", err)
				return 1
			}
			if err := os.WriteFile(outputSQLPath, []byte(script), 0o644); err != nil {
				fmt.Fprintln(os.Stderr, "error writing SQL file:", err)
				return 1
			}
			fmt.Printf("Wrote SQL script (%d change(s)) to %s\n", len(plan.Changes), outputSQLPath)
		}
		if dryRun {
			printPlan(plan)
			return 0
		}
	}

	result, err := godbcompare.Sync(ctx, master, target, opts)
	if result != nil {
		printSummary(result)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}

	if len(result.Errors) > 0 || len(result.RowCountDrops) > 0 {
		return 1
	}
	return 0
}

func parseDropPolicy(raw string) (godbcompare.DropPolicy, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "mirror":
		return godbcompare.DropPolicyMirrorMaster, nil
	case "safe":
		return godbcompare.DropPolicyMirrorSafe, nil
	case "additive":
		return godbcompare.DropPolicyAdditiveOnly, nil
	default:
		return 0, fmt.Errorf("invalid -drop-policy %q (expected mirror|safe|additive)", raw)
	}
}

func printPlan(plan *diff.Plan) {
	fmt.Printf("\nPlan: %d change(s), %d warning(s) (dry run — nothing applied)\n", len(plan.Changes), len(plan.Warnings))

	if len(plan.Changes) > 0 {
		fmt.Println("\nWould apply:")
		for _, c := range plan.Changes {
			fmt.Printf("  [%s] %s\n", c.Kind, changeLabel(c))
		}
	}
	if len(plan.Warnings) > 0 {
		fmt.Println("\nWarnings (skipped, not applied):")
		for _, w := range plan.Warnings {
			fmt.Printf("  %s: %s\n", warningLabel(w), w.Reason)
			if w.MasterDef != "" || w.TargetDef != "" {
				fmt.Printf("    master: %s\n    target: %s\n", w.MasterDef, w.TargetDef)
			}
		}
	}
}

func newLogger(level, format string) *slog.Logger {
	var lvl slog.Level
	switch strings.ToLower(level) {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}

	handlerOpts := &slog.HandlerOptions{Level: lvl}
	var handler slog.Handler
	if format == "json" {
		handler = slog.NewJSONHandler(os.Stderr, handlerOpts)
	} else {
		handler = slog.NewTextHandler(os.Stderr, handlerOpts)
	}
	return slog.New(handler)
}

func printSummary(result *apply.Result) {
	fmt.Println()
	fmt.Println("Summary:", result.Summary())

	if len(result.Applied) > 0 {
		fmt.Println("\nApplied:")
		for _, c := range result.Applied {
			fmt.Printf("  [%s] %s\n", c.Kind, changeLabel(c))
		}
	}
	if len(result.Skipped) > 0 {
		fmt.Println("\nSkipped (warnings):")
		for _, w := range result.Skipped {
			fmt.Printf("  %s: %s\n", warningLabel(w), w.Reason)
			if w.MasterDef != "" || w.TargetDef != "" {
				fmt.Printf("    master: %s\n    target: %s\n", w.MasterDef, w.TargetDef)
			}
		}
	}
	if len(result.Errors) > 0 {
		fmt.Println("\nErrors:")
		for _, e := range result.Errors {
			fmt.Printf("  [%s] %s: %v\n", e.Change.Kind, changeLabel(e.Change), e.Err)
		}
	}
	if result.BeforeRowCounts != nil {
		if len(result.RowCountDrops) > 0 {
			fmt.Println("\n*** DATA LOSS DETECTED — the following tables have fewer rows after this run than before: ***")
			for _, d := range result.RowCountDrops {
				fmt.Printf("  %s: %d -> %d\n", d.TableName, d.Before, d.After)
			}
		} else {
			fmt.Printf("\nRow count check: OK, no data lost (%d table(s) checked).\n", len(result.BeforeRowCounts))
		}
	}
}

func changeLabel(c diff.Change) string {
	if c.TableName != "" && c.Name != "" && c.TableName != c.Name {
		return c.TableName + "." + c.Name
	}
	return c.Name
}

func warningLabel(w diff.Warning) string {
	if w.TableName != "" && w.ObjectName != "" && w.TableName != w.ObjectName {
		return w.TableName + "." + w.ObjectName
	}
	if w.ObjectName != "" {
		return w.ObjectName
	}
	return w.TableName
}
