package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIEndToEndOfflineCommands(t *testing.T) {
	ctx := context.Background()
	dbFile := filepath.Join(t.TempDir(), "cli-test.db")

	var out, errBuf bytes.Buffer
	if err := run(ctx, []string{"validate-agents", "--dir", filepath.Join("..", "..", "agents")}, &out, &errBuf); err != nil {
		t.Fatalf("validate-agents: %v", err)
	}
	if !strings.Contains(out.String(), "OK: validated 1 agent(s), 4 tool(s), 6 test(s)") {
		t.Fatalf("unexpected validate-agents output: %s", out.String())
	}

	out.Reset()
	if err := run(ctx, []string{"simulate", "--db", dbFile}, &out, &errBuf); err != nil {
		t.Fatalf("simulate: %v", err)
	}
	if !strings.Contains(out.String(), "RPM Voice AI Operational Report") {
		t.Fatalf("unexpected simulate output: %s", out.String())
	}

	out.Reset()
	if err := run(ctx, []string{"triage", "--db", dbFile, "--anomalies"}, &out, &errBuf); err != nil {
		t.Fatalf("triage --anomalies: %v", err)
	}
	if !strings.Contains(out.String(), "conv_demo_amd_false_positive") {
		t.Fatalf("expected AMD false positive in anomalies output:\n%s", out.String())
	}

	out.Reset()
	if err := run(ctx, []string{"triage", "--db", dbFile, "conv_demo_amd_false_positive"}, &out, &errBuf); err != nil {
		t.Fatalf("triage single call: %v", err)
	}
	if !strings.Contains(out.String(), "SUSPECTED FALSE POSITIVE") {
		t.Fatalf("expected false positive banner:\n%s", out.String())
	}

	out.Reset()
	if err := run(ctx, []string{"report", "--db", dbFile, "--format", "csv"}, &out, &errBuf); err != nil {
		t.Fatalf("report --format csv: %v", err)
	}
	if !strings.Contains(out.String(), "conv_demo_bp_happy") {
		t.Fatalf("expected conv_demo_bp_happy in CSV:\n%s", out.String())
	}

	out.Reset()
	if err := run(ctx, []string{"triage", "--db", dbFile, "--anomalies", "--format", "json"}, &out, &errBuf); err != nil {
		t.Fatalf("triage --anomalies --format json: %v", err)
	}
	if strings.Contains(out.String(), "conv_demo_bp_happy") || !strings.Contains(out.String(), "conv_demo_amd_false_positive") {
		t.Fatalf("expected JSON anomalies filter to exclude normal calls:\n%s", out.String())
	}

	if err := run(ctx, []string{"triage", "--db", dbFile, "--format", "yaml"}, &out, &errBuf); err == nil {
		t.Fatal("expected error for unsupported triage --format")
	}

	// Serve and live dial must fail closed when required secrets/IDs are unset.
	t.Setenv("ELEVENLABS_WEBHOOK_SECRET", "")
	t.Setenv("TOOL_WEBHOOK_AUTH_TOKEN", "")
	if err := run(ctx, []string{"serve", "--db", dbFile}, &out, &errBuf); err == nil {
		t.Fatal("expected serve to fail when webhook/tool secrets are unset")
	}

	t.Setenv("ELEVENLABS_API_KEY", "sk_test_only")
	t.Setenv("ELEVENLABS_AGENT_ID", "")
	t.Setenv("ELEVENLABS_PHONE_NUMBER_ID", "")
	if err := run(ctx, []string{"dial", "--db", dbFile}, &out, &errBuf); err == nil {
		t.Fatal("expected live dial to fail when agent/phone IDs are unset")
	}

	out.Reset()
	if err := run(ctx, []string{"dial", "--db", dbFile, "--dry-run", "--at", "2026-12-02T15:00:00Z"}, &out, &errBuf); err != nil {
		t.Fatalf("dial --dry-run: %v", err)
	}
	if !strings.Contains(out.String(), `"dispatched": 2`) {
		t.Fatalf("unexpected dry-run dial output:\n%s", out.String())
	}
}
