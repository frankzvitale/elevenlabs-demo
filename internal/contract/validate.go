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

type testConfig struct {
	Name string `json:"name"`
	Type string `json:"type"`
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

// ValidateWorkspace checks the local ElevenLabs Agents-as-Code directory offline against
// HIPAA guardrails, schema completeness, and Go tool webhook route parity.
func ValidateWorkspace(agentsDir string) (ValidationReport, error) {
	var report ValidationReport

	var agentsReg agentsRegistry
	if err := readJSONFile(filepath.Join(agentsDir, "agents.json"), &agentsReg); err != nil {
		return report, fmt.Errorf("read agents.json: %w", err)
	}
	var toolsReg toolsRegistry
	if err := readJSONFile(filepath.Join(agentsDir, "tools.json"), &toolsReg); err != nil {
		return report, fmt.Errorf("read tools.json: %w", err)
	}
	var testsReg testsRegistry
	if err := readJSONFile(filepath.Join(agentsDir, "tests.json"), &testsReg); err != nil {
		return report, fmt.Errorf("read tests.json: %w", err)
	}

	toolIDs := validateTools(agentsDir, toolsReg.Tools, tools.RegisteredToolPaths(), &report)
	testIDs := validateTests(agentsDir, testsReg.Tests, &report)
	validateAgents(agentsDir, agentsReg.Agents, toolIDs, testIDs, &report)

	return report, nil
}

func validateTools(
	agentsDir string,
	entries []registryEntry,
	registeredPaths []string,
	report *ValidationReport,
) map[string]registryEntry {
	toolIDs := make(map[string]registryEntry, len(entries))
	for _, entry := range entries {
		report.ToolsChecked++
		if entry.ID == "" || entry.Config == "" {
			report.Errors = append(report.Errors, fmt.Sprintf("tool %q missing id or config path", entry.Name))
			continue
		}
		toolIDs[entry.ID] = entry
		validateToolConfig(agentsDir, entry, registeredPaths, report)
	}
	return toolIDs
}

func validateToolConfig(
	agentsDir string,
	entry registryEntry,
	registeredPaths []string,
	report *ValidationReport,
) {
	var tc toolConfig
	if err := readJSONFile(filepath.Join(agentsDir, entry.Config), &tc); err != nil {
		report.Errors = append(report.Errors, fmt.Sprintf("tool %q config %s: %v", entry.Name, entry.Config, err))
		return
	}
	if tc.Type != "webhook" {
		return
	}
	parsed, err := url.Parse(tc.APISchema.URL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		report.Errors = append(report.Errors, fmt.Sprintf("tool %q has invalid HTTPS url %q", entry.Name, tc.APISchema.URL))
		return
	}
	if !slices.Contains(registeredPaths, parsed.Path) {
		report.Errors = append(report.Errors, fmt.Sprintf(
			"tool %q targets route %q which is not registered in backend (%v)",
			entry.Name, parsed.Path, registeredPaths,
		))
	}
}

func validateTests(
	agentsDir string,
	entries []registryEntry,
	report *ValidationReport,
) map[string]registryEntry {
	testIDs := make(map[string]registryEntry, len(entries))
	for _, entry := range entries {
		report.TestsChecked++
		if entry.ID == "" || entry.Config == "" {
			report.Errors = append(report.Errors, fmt.Sprintf("test %q missing id or config path", entry.Name))
			continue
		}
		testIDs[entry.ID] = entry
		var tc testConfig
		if err := readJSONFile(filepath.Join(agentsDir, entry.Config), &tc); err != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("test %q config %s: %v", entry.Name, entry.Config, err))
			continue
		}
		if tc.Type != "simulation" && tc.Type != "llm" && tc.Type != "tool" {
			report.Errors = append(report.Errors, fmt.Sprintf("test %q has unsupported type %q", entry.Name, tc.Type))
		}
	}
	return testIDs
}

func validateAgents(
	agentsDir string,
	entries []registryEntry,
	toolIDs map[string]registryEntry,
	testIDs map[string]registryEntry,
	report *ValidationReport,
) {
	if len(entries) == 0 {
		report.Errors = append(report.Errors, "agents.json defines zero agents")
		return
	}
	for _, entry := range entries {
		report.AgentsChecked++
		validateAgentEntry(agentsDir, entry, toolIDs, testIDs, report)
	}
}

func validateAgentEntry(
	agentsDir string,
	entry registryEntry,
	toolIDs map[string]registryEntry,
	testIDs map[string]registryEntry,
	report *ValidationReport,
) {
	cfgPath := filepath.Join(agentsDir, entry.Config)
	rawBytes, err := os.ReadFile(cfgPath) // #nosec G304 -- path comes from checked-in agents.json inside agentsDir
	if err != nil {
		report.Errors = append(report.Errors, fmt.Sprintf("agent %q config %s: %v", entry.Name, entry.Config, err))
		return
	}
	if ssnPattern.Match(rawBytes) {
		report.Errors = append(report.Errors, fmt.Sprintf("agent %q config contains SSN-like pattern", entry.Name))
	}

	var ac agentConfig
	if err := json.Unmarshal(rawBytes, &ac); err != nil {
		report.Errors = append(report.Errors, fmt.Sprintf("parse agent %q: %v", entry.Name, err))
		return
	}

	validateAgentCompliance(entry.Name, ac, report)
	validateAgentReferences(entry.Name, ac, toolIDs, testIDs, report)
}

func validateAgentCompliance(name string, ac agentConfig, report *ValidationReport) {
	if !ac.PlatformSettings.Privacy.ZeroRetentionMode {
		report.Errors = append(report.Errors, fmt.Sprintf("agent %q must enable platform_settings.privacy.zero_retention_mode for HIPAA", name))
	}
	validateVoicemailConfig(name, ac, report)
	if len(ac.ConversationConfig.ASR.Keywords) == 0 {
		report.Errors = append(report.Errors, fmt.Sprintf("agent %q must define ASR keywords for clinical transcription accuracy", name))
	}
	if len(ac.PlatformSettings.Evaluation.Criteria) == 0 {
		report.Errors = append(report.Errors, fmt.Sprintf("agent %q must define at least one evaluation criterion", name))
	}
	if len(ac.PlatformSettings.Testing.AttachedTests) == 0 {
		report.Errors = append(report.Errors, fmt.Sprintf("agent %q must attach at least one test", name))
	}
}

func validateVoicemailConfig(name string, ac agentConfig, report *ValidationReport) {
	vm := ac.ConversationConfig.Agent.Prompt.BuiltInTools.VoicemailDetection
	if vm == nil || vm.Params.SystemToolType != "voicemail_detection" {
		report.Errors = append(report.Errors, fmt.Sprintf("agent %q missing built_in_tools.voicemail_detection", name))
		return
	}
	lowerMsg := strings.ToLower(vm.Params.VoicemailMessage)
	for _, term := range bannedVoicemailPHITerms {
		if strings.Contains(lowerMsg, term) {
			report.Errors = append(report.Errors, fmt.Sprintf(
				"agent %q voicemail_message leaks clinical/PHI term %q",
				name, term,
			))
		}
	}
}

func validateAgentReferences(
	name string,
	ac agentConfig,
	toolIDs map[string]registryEntry,
	testIDs map[string]registryEntry,
	report *ValidationReport,
) {
	for _, tid := range ac.ConversationConfig.Agent.Prompt.ToolIDs {
		if _, ok := toolIDs[tid]; !ok {
			report.Errors = append(report.Errors, fmt.Sprintf("agent %q references unknown tool_id %q", name, tid))
		}
	}
	for _, attached := range ac.PlatformSettings.Testing.AttachedTests {
		if _, ok := testIDs[attached.TestID]; !ok {
			report.Errors = append(report.Errors, fmt.Sprintf("agent %q attaches unknown test_id %q", name, attached.TestID))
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
