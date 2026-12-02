package contract

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/frankzvitale/elevenlabs-demo/internal/tools"
)

// ValidationReport holds the summary of an offline Agents-as-Code contract check.
type ValidationReport struct {
	AgentsChecked int
	ToolsChecked  int
	TestsChecked  int
	Errors        []string
}

// OK reports whether validation passed with zero errors.
func (r ValidationReport) OK() bool {
	return len(r.Errors) == 0
}

type agentsRegistry struct {
	Agents []registryEntry `json:"agents"`
}

type toolsRegistry struct {
	Tools []registryEntry `json:"tools"`
}

type testsRegistry struct {
	Tests []registryEntry `json:"tests"`
}

type registryEntry struct {
	Name   string `json:"name"`
	ID     string `json:"id"`
	Type   string `json:"type"`
	Config string `json:"config"`
}

type agentConfig struct {
	Name               string `json:"name"`
	ConversationConfig struct {
		Agent struct {
			Prompt struct {
				Prompt       string   `json:"prompt"`
				ToolIDs      []string `json:"tool_ids"`
				BuiltInTools struct {
					VoicemailDetection *struct {
						Params struct {
							SystemToolType   string `json:"system_tool_type"`
							VoicemailMessage string `json:"voicemail_message"`
						} `json:"params"`
					} `json:"voicemail_detection"`
					EndCall *struct {
						Params struct {
							SystemToolType string `json:"system_tool_type"`
						} `json:"params"`
					} `json:"end_call"`
				} `json:"built_in_tools"`
			} `json:"prompt"`
		} `json:"agent"`
		ASR struct {
			Keywords []string `json:"keywords"`
		} `json:"asr"`
	} `json:"conversation_config"`
	PlatformSettings struct {
		Privacy struct {
			ZeroRetentionMode bool `json:"zero_retention_mode"`
		} `json:"privacy"`
		Evaluation struct {
			Criteria []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"criteria"`
		} `json:"evaluation"`
		Testing struct {
			AttachedTests []struct {
				TestID string `json:"test_id"`
			} `json:"attached_tests"`
		} `json:"testing"`
	} `json:"platform_settings"`
}

type toolConfig struct {
	Type      string `json:"type"`
	Name      string `json:"name"`
	APISchema struct {
		URL    string `json:"url"`
		Method string `json:"method"`
	} `json:"api_schema"`
}

type toolMockOverride struct {
	MockResult string `json:"mock_result"`
	IsError    bool   `json:"is_error"`
}

type chatHistoryTurn struct {
	Role           string `json:"role"`
	TimeInCallSecs *int   `json:"time_in_call_secs"`
}

type testConfig struct {
	Name              string                        `json:"name"`
	Type              string                        `json:"type"`
	ChatHistory       []chatHistoryTurn             `json:"chat_history"`
	SuccessCondition  string                        `json:"success_condition"`
	SuccessConditions []string                      `json:"success_conditions"`
	ToolMockOverrides map[string][]toolMockOverride `json:"tool_mock_overrides"`
}

var (
	bannedVoicemailPHITerms = []string{
		"blood pressure",
		"blood sugar",
		"glucose",
		"glucometer",
		"oxygen",
		"spo2",
		"oximeter",
		"cuff",
		"medication",
		"hypertension",
		"diabetes",
		"diagnosis",
		"missed reading",
		"vital",
	}
	ssnPattern = regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`)
)

type workspaceValidator struct {
	agentsDir       string
	registeredPaths []string
	toolIDs         map[string]registryEntry
	testIDs         map[string]registryEntry
	report          ValidationReport
}

// ValidateWorkspace checks the local ElevenLabs Agents-as-Code directory offline against
// HIPAA guardrails, schema completeness, and Go tool webhook route parity.
func ValidateWorkspace(agentsDir string) (ValidationReport, error) {
	v := &workspaceValidator{
		agentsDir:       agentsDir,
		registeredPaths: tools.RegisteredToolPaths(),
	}

	var agentsReg agentsRegistry
	if err := readJSONFile(filepath.Join(agentsDir, "agents.json"), &agentsReg); err != nil {
		return v.report, fmt.Errorf("read agents.json: %w", err)
	}
	var toolsReg toolsRegistry
	if err := readJSONFile(filepath.Join(agentsDir, "tools.json"), &toolsReg); err != nil {
		return v.report, fmt.Errorf("read tools.json: %w", err)
	}
	var testsReg testsRegistry
	if err := readJSONFile(filepath.Join(agentsDir, "tests.json"), &testsReg); err != nil {
		return v.report, fmt.Errorf("read tests.json: %w", err)
	}

	v.validateTools(toolsReg.Tools)
	v.validateTests(testsReg.Tests)
	v.validateAgents(agentsReg.Agents)

	return v.report, nil
}

func (v *workspaceValidator) addError(format string, args ...any) {
	v.report.Errors = append(v.report.Errors, fmt.Sprintf(format, args...))
}

func (v *workspaceValidator) validateTools(entries []registryEntry) {
	v.toolIDs = make(map[string]registryEntry, len(entries))
	for _, entry := range entries {
		v.report.ToolsChecked++
		if entry.ID == "" || entry.Config == "" {
			v.addError("tool %q missing id or config path", entry.Name)
			continue
		}
		v.toolIDs[entry.ID] = entry
		v.validateToolConfig(entry)
	}
}

func (v *workspaceValidator) validateToolConfig(entry registryEntry) {
	var tc toolConfig
	if err := readJSONFile(filepath.Join(v.agentsDir, entry.Config), &tc); err != nil {
		v.addError("tool %q config %s: %v", entry.Name, entry.Config, err)
		return
	}
	if tc.Type != "webhook" {
		return
	}
	if !strings.EqualFold(tc.APISchema.Method, "POST") {
		v.addError("tool %q must use HTTP POST, got %q", entry.Name, tc.APISchema.Method)
	}
	parsed, err := url.Parse(tc.APISchema.URL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		v.addError("tool %q has invalid HTTPS url %q", entry.Name, tc.APISchema.URL)
		return
	}
	if !slices.Contains(v.registeredPaths, parsed.Path) {
		v.addError(
			"tool %q targets route %q which is not registered in backend (%v)",
			entry.Name, parsed.Path, v.registeredPaths,
		)
	}
}

func (v *workspaceValidator) validateTests(entries []registryEntry) {
	v.testIDs = make(map[string]registryEntry, len(entries))
	for _, entry := range entries {
		v.report.TestsChecked++
		if entry.ID == "" || entry.Config == "" {
			v.addError("test %q missing id or config path", entry.Name)
			continue
		}
		v.testIDs[entry.ID] = entry
		v.validateTestConfig(entry)
	}
}

func (v *workspaceValidator) validateTestConfig(entry registryEntry) {
	var tc testConfig
	if err := readJSONFile(filepath.Join(v.agentsDir, entry.Config), &tc); err != nil {
		v.addError("test %q config %s: %v", entry.Name, entry.Config, err)
		return
	}
	switch tc.Type {
	case "simulation":
		if tc.SuccessCondition == "" && len(tc.SuccessConditions) == 0 {
			v.addError("simulation test %q must set success_conditions", entry.Name)
		}
		v.validateToolMockOverrides(entry.Name, tc.ToolMockOverrides)
	case "llm":
		if tc.SuccessCondition == "" {
			v.addError("llm test %q must set success_condition", entry.Name)
		}
	case "tool":
	default:
		v.addError("test %q has unsupported type %q", entry.Name, tc.Type)
	}
	for idx, turn := range tc.ChatHistory {
		if turn.TimeInCallSecs == nil {
			v.addError("test %q chat_history[%d] missing required time_in_call_secs", entry.Name, idx)
		}
	}
}

func (v *workspaceValidator) validateToolMockOverrides(testName string, overrides map[string][]toolMockOverride) {
	for toolID, mocks := range overrides {
		if _, ok := v.toolIDs[toolID]; !ok {
			v.addError("test %q mocks unknown tool_id %q", testName, toolID)
		}
		if len(mocks) == 0 {
			v.addError("test %q tool_mock_overrides[%q] must contain at least one mock", testName, toolID)
		}
		for idx, mock := range mocks {
			if strings.TrimSpace(mock.MockResult) == "" {
				v.addError("test %q tool_mock_overrides[%q][%d] missing mock_result", testName, toolID, idx)
			}
		}
	}
}

func (v *workspaceValidator) validateAgents(entries []registryEntry) {
	if len(entries) == 0 {
		v.addError("agents.json defines zero agents")
		return
	}
	for _, entry := range entries {
		v.report.AgentsChecked++
		v.validateAgentEntry(entry)
	}
}

func (v *workspaceValidator) validateAgentEntry(entry registryEntry) {
	cfgPath := filepath.Join(v.agentsDir, entry.Config)
	rawBytes, err := os.ReadFile(cfgPath) // #nosec G304 -- path comes from checked-in agents.json inside agentsDir
	if err != nil {
		v.addError("agent %q config %s: %v", entry.Name, entry.Config, err)
		return
	}
	if ssnPattern.Match(rawBytes) {
		v.addError("agent %q config contains SSN-like pattern", entry.Name)
	}

	var ac agentConfig
	if err := json.Unmarshal(rawBytes, &ac); err != nil {
		v.addError("parse agent %q: %v", entry.Name, err)
		return
	}

	v.validateAgentCompliance(entry.Name, ac)
	v.validateAgentReferences(entry.Name, ac)
}

func (v *workspaceValidator) validateAgentCompliance(name string, ac agentConfig) {
	if strings.TrimSpace(ac.ConversationConfig.Agent.Prompt.Prompt) == "" {
		v.addError("agent %q must define a non-empty system prompt", name)
	}
	if !ac.PlatformSettings.Privacy.ZeroRetentionMode {
		v.addError("agent %q must enable platform_settings.privacy.zero_retention_mode for HIPAA", name)
	}
	v.validateBuiltInTools(name, ac)
	if len(ac.ConversationConfig.ASR.Keywords) == 0 {
		v.addError("agent %q must define ASR keywords for clinical transcription accuracy", name)
	}
	if len(ac.PlatformSettings.Evaluation.Criteria) == 0 {
		v.addError("agent %q must define at least one evaluation criterion", name)
	}
	if len(ac.PlatformSettings.Testing.AttachedTests) == 0 {
		v.addError("agent %q must attach at least one test", name)
	}
}

func (v *workspaceValidator) validateBuiltInTools(name string, ac agentConfig) {
	endCall := ac.ConversationConfig.Agent.Prompt.BuiltInTools.EndCall
	if endCall == nil || endCall.Params.SystemToolType != "end_call" {
		v.addError("agent %q missing built_in_tools.end_call", name)
	}
	vm := ac.ConversationConfig.Agent.Prompt.BuiltInTools.VoicemailDetection
	if vm == nil || vm.Params.SystemToolType != "voicemail_detection" {
		v.addError("agent %q missing built_in_tools.voicemail_detection", name)
		return
	}
	lowerMsg := strings.ToLower(vm.Params.VoicemailMessage)
	for _, term := range bannedVoicemailPHITerms {
		if strings.Contains(lowerMsg, term) {
			v.addError("agent %q voicemail_message leaks clinical/PHI term %q", name, term)
		}
	}
}

func (v *workspaceValidator) validateAgentReferences(name string, ac agentConfig) {
	for _, tid := range ac.ConversationConfig.Agent.Prompt.ToolIDs {
		if _, ok := v.toolIDs[tid]; !ok {
			v.addError("agent %q references unknown tool_id %q", name, tid)
		}
	}
	for _, attached := range ac.PlatformSettings.Testing.AttachedTests {
		if _, ok := v.testIDs[attached.TestID]; !ok {
			v.addError("agent %q attaches unknown test_id %q", name, attached.TestID)
		}
	}
}

func readJSONFile(path string, dst any) error {
	raw, err := os.ReadFile(path) // #nosec G304 -- workspace config files are explicitly validated by caller
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}
