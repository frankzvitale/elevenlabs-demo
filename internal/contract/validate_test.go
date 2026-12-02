package contract

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateWorkspaceRepositoryAgents(t *testing.T) {
	agentsDir := filepath.Join("..", "..", "agents")
	report, err := ValidateWorkspace(agentsDir)
	if err != nil {
		t.Fatalf("ValidateWorkspace: %v", err)
	}
	if !report.OK() {
		t.Fatalf("expected repository agents/ to pass validation, errors:\n- %s", strings.Join(report.Errors, "\n- "))
	}
	if report.AgentsChecked != 1 || report.ToolsChecked != 4 || report.TestsChecked != 6 {
		t.Fatalf("unexpected counts: %+v", report)
	}
}

func TestValidateWorkspaceCatchesPHIVoicemailAndBrokenRoute(t *testing.T) {
	tmp := t.TempDir()
	for _, sub := range []string{"agent_configs", "tool_configs", "test_configs"} {
		if err := os.MkdirAll(filepath.Join(tmp, sub), 0o750); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
	}

	write := func(rel, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(tmp, rel), []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	write("agents.json", `{"agents":[{"name":"bad","id":"a1","config":"agent_configs/bad.json"}]}`)
	write("tools.json", `{"tools":[{"name":"broken","id":"t1","type":"webhook","config":"tool_configs/broken.json"}]}`)
	write("tests.json", `{"tests":[{"name":"bad_sim","id":"sim1","config":"test_configs/bad_sim.json"}]}`)
	write("tool_configs/broken.json", `{"type":"webhook","name":"broken","api_schema":{"url":"https://example.com/webhooks/tools/does-not-exist","method":"GET"}}`)
	write("test_configs/bad_sim.json", `{"name":"bad_sim","type":"simulation","chat_history":[{"role":"user","message":"hi"}],"tool_mock_overrides":{"unknown_tool":[{"mock_result":""}]}}`)
	write("agent_configs/bad.json", `{
		"name": "bad",
		"conversation_config": {
			"agent": {
				"prompt": {
					"tool_ids": ["t1"],
					"built_in_tools": {
						"voicemail_detection": {
							"params": {
								"system_tool_type": "voicemail_detection",
								"voicemail_message": "Hi, please send your blood pressure reading."
							}
						}
					}
				}
			},
			"asr": {"keywords": []}
		},
		"platform_settings": {
			"privacy": {"zero_retention_mode": false},
			"evaluation": {"criteria": []},
			"testing": {"attached_tests": []}
		}
	}`)

	report, err := ValidateWorkspace(tmp)
	if err != nil {
		t.Fatalf("ValidateWorkspace: %v", err)
	}
	if report.OK() {
		t.Fatal("expected validation errors for broken route, disabled ZRM, and PHI voicemail")
	}
	joined := strings.Join(report.Errors, "\n")
	for _, want := range []string{
		"must use HTTP POST",
		"not registered in backend",
		"zero_retention_mode",
		"leaks clinical/PHI term",
		"ASR keywords",
		"must set success_conditions",
		"mocks unknown tool_id",
		"missing mock_result",
		"missing required time_in_call_secs",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("expected error containing %q, got:\n%s", want, joined)
		}
	}
}
