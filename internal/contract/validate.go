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
	registeredPaths := tools.RegisteredToolPaths()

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

	toolIDs := make(map[string]registryEntry, len(toolsReg.Tools))
	for _, entry := range toolsReg.Tools {
		report.ToolsChecked++
		if entry.ID == "" || entry.Config == "" {
			report.Errors = append(report.Errors, fmt.Sprintf("tool %q missing id or config path", entry.Name))
			continue
		}
		toolIDs[entry.ID] = entry
		cfgPath := filepath.Join(agentsDir, entry.Config)
		var tc toolConfig
		if err := readJSONFile(cfgPath, &tc); err != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("tool %q config %s: %v", entry.Name, entry.Config, err))
			continue
		}
		if tc.Type != "webhook" {
			continue
		}
		parsed, err := url.Parse(tc.APISchema.URL)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
			report.Errors = append(report.Errors, fmt.Sprintf("tool %q has invalid HTTPS url %q", entry.Name, tc.APISchema.URL))
			continue
		}
		if !slices.Contains(registeredPaths, parsed.Path) {
			report.Errors = append(report.Errors, fmt.Sprintf(
				"tool %q targets route %q which is not registered in backend (%v)",
				entry.Name, parsed.Path, registeredPaths,
			))
		}
	}

	testIDs := make(map[string]registryEntry, len(testsReg.Tests))
	for _, entry := range testsReg.Tests {
		report.TestsChecked++
		if entry.ID == "" || entry.Config == "" {
			report.Errors = append(report.Errors, fmt.Sprintf("test %q missing id or config path", entry.Name))
			continue
		}
		testIDs[entry.ID] = entry
		cfgPath := filepath.Join(agentsDir, entry.Config)
		var tc testConfig
		if err := readJSONFile(cfgPath, &tc); err != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("test %q config %s: %v", entry.Name, entry.Config, err))
			continue
		}
		if tc.Type != "simulation" && tc.Type != "llm" && tc.Type != "tool" {
			report.Errors = append(report.Errors, fmt.Sprintf("test %q has unsupported type %q", entry.Name, tc.Type))
		}
	}

	if len(agentsReg.Agents) == 0 {
		report.Errors = append(report.Errors, "agents.json defines zero agents")
	}

	for _, entry := range agentsReg.Agents {
		report.AgentsChecked++
		cfgPath := filepath.Join(agentsDir, entry.Config)
		rawBytes, err := os.ReadFile(cfgPath) // #nosec G304 -- path comes from checked-in agents.json inside agentsDir
		if err != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("agent %q config %s: %v", entry.Name, entry.Config, err))
			continue
		}
		if ssnPattern.Match(rawBytes) {
			report.Errors = append(report.Errors, fmt.Sprintf("agent %q config contains SSN-like pattern", entry.Name))
		}

		var ac agentConfig
		if err := json.Unmarshal(rawBytes, &ac); err != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("parse agent %q: %v", entry.Name, err))
			continue
		}

		if !ac.PlatformSettings.Privacy.ZeroRetentionMode {
			report.Errors = append(report.Errors, fmt.Sprintf("agent %q must enable platform_settings.privacy.zero_retention_mode for HIPAA", entry.Name))
		}

		vm := ac.ConversationConfig.Agent.Prompt.BuiltInTools.VoicemailDetection
		if vm == nil || vm.Params.SystemToolType != "voicemail_detection" {
			report.Errors = append(report.Errors, fmt.Sprintf("agent %q missing built_in_tools.voicemail_detection", entry.Name))
		} else {
			lowerMsg := strings.ToLower(vm.Params.VoicemailMessage)
			for _, term := range bannedVoicemailPHITerms {
				if strings.Contains(lowerMsg, term) {
					report.Errors = append(report.Errors, fmt.Sprintf(
						"agent %q voicemail_message leaks clinical/PHI term %q",
						entry.Name, term,
					))
				}
			}
		}

		if len(ac.ConversationConfig.ASR.Keywords) == 0 {
			report.Errors = append(report.Errors, fmt.Sprintf("agent %q must define ASR keywords for clinical transcription accuracy", entry.Name))
		}
		if len(ac.PlatformSettings.Evaluation.Criteria) == 0 {
			report.Errors = append(report.Errors, fmt.Sprintf("agent %q must define at least one evaluation criterion", entry.Name))
		}
		if len(ac.PlatformSettings.Testing.AttachedTests) == 0 {
			report.Errors = append(report.Errors, fmt.Sprintf("agent %q must attach at least one test", entry.Name))
		}

		for _, tid := range ac.ConversationConfig.Agent.Prompt.ToolIDs {
			if _, ok := toolIDs[tid]; !ok {
				report.Errors = append(report.Errors, fmt.Sprintf("agent %q references unknown tool_id %q", entry.Name, tid))
			}
		}
		for _, attached := range ac.PlatformSettings.Testing.AttachedTests {
			if _, ok := testIDs[attached.TestID]; !ok {
				report.Errors = append(report.Errors, fmt.Sprintf("agent %q attaches unknown test_id %q", entry.Name, attached.TestID))
			}
		}
	}

	return report, nil
}

func readJSONFile(path string, dst any) error {
	raw, err := os.ReadFile(path) // #nosec G304 -- workspace config files are explicitly validated by caller
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}
