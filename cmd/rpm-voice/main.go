package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/frankzvitale/elevenlabs-demo/internal/config"
	"github.com/frankzvitale/elevenlabs-demo/internal/contract"
	"github.com/frankzvitale/elevenlabs-demo/internal/dialer"
	"github.com/frankzvitale/elevenlabs-demo/internal/elevenlabs"
	"github.com/frankzvitale/elevenlabs-demo/internal/report"
	"github.com/frankzvitale/elevenlabs-demo/internal/server"
	"github.com/frankzvitale/elevenlabs-demo/internal/simulator"
	"github.com/frankzvitale/elevenlabs-demo/internal/store"
	"github.com/frankzvitale/elevenlabs-demo/internal/triage"
)

var version = "0.1.0-dev"

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout, os.Stderr); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		printUsage(stderr)
		return errors.New("subcommand required")
	}

	switch args[0] {
	case "--version", "-v", "version":
		_, _ = fmt.Fprintf(stdout, "rpm-voice %s\n", version)
		return nil
	case "--help", "-h", "help":
		printUsage(stdout)
		return nil
	case "validate-agents":
		return runValidateAgents(args[1:], stdout)
	case "serve":
		return runServe(ctx, args[1:], stderr)
	case "seed":
		return runSeed(ctx, args[1:], stdout)
	case "dial":
		return runDial(ctx, args[1:], stdout)
	case "simulate":
		return runSimulate(ctx, args[1:], stdout)
	case "triage":
		return runTriage(ctx, args[1:], stdout)
	case "report":
		return runReport(ctx, args[1:], stdout)
	default:
		printUsage(stderr)
		return fmt.Errorf("unknown subcommand %q", args[0])
	}
}

func printUsage(w io.Writer) {
	_, _ = fmt.Fprint(w, `rpm-voice - Healthcare RPM outbound voice AI webhook service, dialer, and triage CLI

Usage:
  rpm-voice <command> [flags]

Commands:
  serve            Start the HTTP server (mid-call tool webhooks + HMAC post-call webhook receiver)
  seed             Seed synthetic non-PHI demo patients into SQLite
  dial             Run the paced HIPAA-safe Twilio outbound call dispatcher
  simulate         Run the offline end-to-end demo suite (tools, signed webhooks, mock dialer)
  triage           Inspect a conversation_id or list recent/anomalous calls for Slack triage
  report           Generate operational KPI reports (markdown, json, or csv)
  validate-agents  Validate agents/ configs offline (HIPAA ZRM, no-PHI voicemail, route parity)
  version          Print version information
`)
}

func runValidateAgents(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("validate-agents", flag.ContinueOnError)
	dir := fs.String("dir", "./agents", "path to ElevenLabs Agents-as-Code workspace")
	if err := fs.Parse(args); err != nil {
		return err
	}

	rep, err := contract.ValidateWorkspace(*dir)
	if err != nil {
		return err
	}
	if !rep.OK() {
		return fmt.Errorf("agent contract validation failed:\n- %s", strings.Join(rep.Errors, "\n- "))
	}
	_, _ = fmt.Fprintf(stdout, "OK: validated %d agent(s), %d tool(s), %d test(s) in %s\n",
		rep.AgentsChecked, rep.ToolsChecked, rep.TestsChecked, *dir)
	return nil
}

func runServe(ctx context.Context, args []string, stderr io.Writer) error {
	cfg, err := config.LoadFromEnv()
	if err != nil {
		return err
	}
	if err := cfg.ValidateForServe(); err != nil {
		return err
	}
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := fs.String("addr", cfg.ListenAddr, "HTTP listen address")
	dbPath := fs.String("db", cfg.DBPath, "SQLite database path")
	seed := fs.Bool("seed", false, "seed synthetic demo patients on startup")
	if err := fs.Parse(args); err != nil {
		return err
	}

	st, err := store.Open(ctx, *dbPath)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	if *seed {
		if err := st.SeedDemoPatients(ctx); err != nil {
			return err
		}
	}

	logger := slog.New(slog.NewJSONHandler(stderr, nil))
	mux := server.NewMux(st, cfg, logger)
	srv := server.NewHTTPServer(*addr, mux)

	sigCtx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("starting rpm-voice server", "addr", *addr, "db", *dbPath)
		if serveErr := srv.ListenAndServe(); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
		}
		close(errCh)
	}()

	select {
	case <-sigCtx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		logger.Info("draining rpm-voice server")
		return srv.Shutdown(shutdownCtx)
	case serveErr := <-errCh:
		return serveErr
	}
}

func runSeed(ctx context.Context, args []string, stdout io.Writer) error {
	cfg, err := config.LoadFromEnv()
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("seed", flag.ContinueOnError)
	dbPath := fs.String("db", cfg.DBPath, "SQLite database path")
	if err := fs.Parse(args); err != nil {
		return err
	}

	st, err := store.Open(ctx, *dbPath)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	if err := st.SeedDemoPatients(ctx); err != nil {
		return err
	}
	patients, err := st.ListPatients(ctx)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "Seeded %d synthetic demo patients into %s\n", len(patients), *dbPath)
	return nil
}

func runDial(ctx context.Context, args []string, stdout io.Writer) error {
	cfg, err := config.LoadFromEnv()
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("dial", flag.ContinueOnError)
	dbPath := fs.String("db", cfg.DBPath, "SQLite database path")
	dryRun := fs.Bool("dry-run", false, "use local stub caller instead of live ElevenLabs Twilio API")
	atFlag := fs.String("at", "", "override reference UTC timestamp (RFC3339) for calling-window checks")
	if err := fs.Parse(args); err != nil {
		return err
	}

	nowFn := func() time.Time { return time.Now().UTC() }
	if *atFlag != "" {
		parsed, parseErr := time.Parse(time.RFC3339, *atFlag)
		if parseErr != nil {
			return fmt.Errorf("parse --at %q: %w", *atFlag, parseErr)
		}
		nowFn = func() time.Time { return parsed.UTC() }
	}

	st, err := store.Open(ctx, *dbPath)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	patients, err := st.ListPatients(ctx)
	if err != nil {
		return err
	}

	var caller elevenlabs.OutboundCaller
	if *dryRun {
		cfg = cfg.WithOfflineDemoDefaults()
		caller = dryRunCaller{}
	} else {
		if err := cfg.ValidateForLiveDial(); err != nil {
			return err
		}
		caller = elevenlabs.NewSDKClient(cfg.ElevenLabsAPIKey, cfg.ElevenLabsBaseURL, &http.Client{Timeout: cfg.OutboundRequestTimeout})
	}

	d := dialer.New(st, caller, dialer.Options{
		AgentID:          cfg.ElevenLabsAgentID,
		PhoneNumberID:    cfg.ElevenLabsPhoneID,
		Concurrency:      cfg.DialerConcurrency,
		RatePerSec:       cfg.DialerRatePerSec,
		WindowStartHour:  cfg.CallWindowStartHour,
		WindowEndHour:    cfg.CallWindowEndHour,
		MaxRetries:       2,
		RetryBaseBackoff: 200 * time.Millisecond,
		PerCallTimeout:   cfg.OutboundRequestTimeout,
		Now:              nowFn,
	})

	sum, err := d.DispatchPatients(ctx, patients)
	if err != nil {
		return err
	}
	raw, _ := json.MarshalIndent(sum, "", "  ")
	_, _ = fmt.Fprintln(stdout, string(raw))
	return nil
}

type dryRunCaller struct{}

func (dryRunCaller) PlaceTwilioOutboundCall(_ context.Context, req elevenlabs.OutboundCallRequest) (elevenlabs.OutboundCallResult, error) {
	return elevenlabs.OutboundCallResult{
		Success:        true,
		Message:        "dry-run simulated dispatch",
		ConversationID: "conv_dryrun_" + req.UserID,
		CallSID:        "CA_DRYRUN_" + req.UserID,
	}, nil
}

func runSimulate(ctx context.Context, args []string, stdout io.Writer) error {
	cfg, err := config.LoadFromEnv()
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("simulate", flag.ContinueOnError)
	dbPath := fs.String("db", cfg.DBPath, "SQLite database path")
	if err := fs.Parse(args); err != nil {
		return err
	}

	st, err := store.Open(ctx, *dbPath)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	res, err := simulator.RunOfflineDemo(ctx, st, cfg)
	if err != nil {
		return err
	}

	_, _ = fmt.Fprintf(stdout, "Offline demo complete (db=%s): %d tool calls, %d signed webhooks, %d/%d dialer dispatched (%d DNC skipped, %d quiet-hours skipped)\n\n",
		*dbPath, res.ToolChecksRun, res.WebhooksPosted,
		res.DialerSummary.Dispatched, res.DialerSummary.Total,
		res.DialerSummary.SkippedDNC, res.DialerSummary.SkippedQuietHours)
	_, _ = fmt.Fprint(stdout, report.FormatMarkdown(res.ReportSummary))
	return nil
}

func runTriage(ctx context.Context, args []string, stdout io.Writer) error {
	cfg, err := config.LoadFromEnv()
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("triage", flag.ContinueOnError)
	dbPath := fs.String("db", cfg.DBPath, "SQLite database path")
	anomalies := fs.Bool("anomalies", false, "list only anomalous calls requiring attention")
	format := fs.String("format", "markdown", "output format: markdown or json")
	limit := fs.Int("limit", 25, "maximum calls to list when no conversation_id is provided")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *format != "markdown" && *format != "json" {
		return fmt.Errorf("unsupported format %q (use markdown or json)", *format)
	}

	st, err := store.Open(ctx, *dbPath)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	if fs.NArg() == 0 {
		return writeTriageList(ctx, st, *limit, *anomalies, *format, stdout)
	}

	convID := fs.Arg(0)
	rec, err := st.GetCallRecord(ctx, convID)
	if err != nil {
		return err
	}
	if *format == "json" {
		raw, _ := json.MarshalIndent(rec, "", "  ")
		_, _ = fmt.Fprintln(stdout, string(raw))
		return nil
	}
	_, _ = fmt.Fprint(stdout, triage.FormatCallMarkdown(rec))
	return nil
}

func writeTriageList(
	ctx context.Context,
	st *store.Store,
	limit int,
	anomaliesOnly bool,
	format string,
	stdout io.Writer,
) error {
	queryLimit := limit
	if anomaliesOnly {
		// Fetch full window before filtering so older anomalies aren't hidden behind recent normal calls.
		queryLimit = 100000
	}
	records, err := st.ListCallRecords(ctx, queryLimit)
	if err != nil {
		return err
	}
	if anomaliesOnly {
		records = triage.FilterAnomalies(records)
		if limit > 0 && len(records) > limit {
			records = records[:limit]
		}
	}
	if format == "json" {
		raw, _ := json.MarshalIndent(records, "", "  ")
		_, _ = fmt.Fprintln(stdout, string(raw))
		return nil
	}
	_, _ = fmt.Fprint(stdout, triage.FormatCallListMarkdown(records, anomaliesOnly))
	return nil
}

func runReport(ctx context.Context, args []string, stdout io.Writer) error {
	cfg, err := config.LoadFromEnv()
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("report", flag.ContinueOnError)
	dbPath := fs.String("db", cfg.DBPath, "SQLite database path")
	format := fs.String("format", "markdown", "output format: markdown, json, or csv")
	if err := fs.Parse(args); err != nil {
		return err
	}

	st, err := store.Open(ctx, *dbPath)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	switch *format {
	case "markdown":
		sum, sumErr := st.QueryReportSummary(ctx)
		if sumErr != nil {
			return sumErr
		}
		_, _ = fmt.Fprint(stdout, report.FormatMarkdown(sum))
		return nil
	case "json":
		sum, sumErr := st.QueryReportSummary(ctx)
		if sumErr != nil {
			return sumErr
		}
		out, fmtErr := report.FormatJSON(sum)
		if fmtErr != nil {
			return fmtErr
		}
		_, _ = fmt.Fprint(stdout, out)
		return nil
	case "csv":
		recs, listErr := st.ListCallRecords(ctx, 100000)
		if listErr != nil {
			return listErr
		}
		out, fmtErr := report.FormatCSV(recs)
		if fmtErr != nil {
			return fmtErr
		}
		_, _ = fmt.Fprint(stdout, out)
		return nil
	default:
		return fmt.Errorf("unsupported format %q (use markdown, json, or csv)", *format)
	}
}
