package config

import (
	"fmt"
	"os"
	"strings"

	"github.com/markbentzjr/noodle/internal/filex"
	"github.com/markbentzjr/noodle/internal/stringx"
)

var statPath = os.Stat

// Validate classifies repairable and fatal runtime diagnostics.
func Validate(config Config) ValidationResult {
	result := ValidationResult{
		Diagnostics: make([]ConfigDiagnostic, 0),
	}

	if config.Routing.Defaults.Provider == "" || config.Routing.Defaults.Model == "" {
		result.Diagnostics = append(result.Diagnostics, ConfigDiagnostic{
			FieldPath: "routing.defaults",
			Message:   "provider and model must both be configured",
			Severity:  DiagnosticSeverityFatal,
			Fix:       "Set routing.defaults.provider and routing.defaults.model in .noodle.toml.",
			Code:      DiagnosticCodeRoutingDefaultsMissing,
		})
	} else if !isKnownProvider(config.Routing.Defaults.Provider) {
		result.Diagnostics = append(result.Diagnostics, ConfigDiagnostic{
			FieldPath: "routing.defaults.provider",
			Message:   fmt.Sprintf("unknown provider %q (valid: claude, codex, devin)", config.Routing.Defaults.Provider),
			Severity:  DiagnosticSeverityFatal,
			Fix:       "Set routing.defaults.provider to \"claude\", \"codex\", or \"devin\" in .noodle.toml.",
			Code:      DiagnosticCodeProviderUnknown,
		})
	}

	if rd := stringx.Normalize(config.Runtime.Default); rd != "" {
		switch rd {
		case "process", "sprites", "cursor", "devin":
			// Known runtimes are valid.
		default:
			result.Diagnostics = append(result.Diagnostics, ConfigDiagnostic{
				FieldPath: "runtime.default",
				Message:   fmt.Sprintf("unknown runtime %q (valid: process, sprites, cursor, devin)", config.Runtime.Default),
				Severity:  DiagnosticSeverityWarning,
				Fix:       "Set runtime.default to \"process\", \"sprites\", \"cursor\", or \"devin\" in .noodle.toml.",
				Code:      DiagnosticCodeRuntimeDefaultUnknown,
			})
		}
	}

	if config.Runtime.devinDefined || stringx.Normalize(config.Runtime.Default) == "devin" {
		devin := config.Runtime.Devin
		if strings.TrimSpace(devin.OrgID) == "" {
			result.Diagnostics = append(result.Diagnostics, ConfigDiagnostic{
				FieldPath: "runtime.devin.org_id",
				Message:   "devin org_id is not configured",
				Severity:  DiagnosticSeverityFatal,
				Fix:       "Set runtime.devin.org_id in .noodle.toml.",
				Code:      DiagnosticCodeRuntimeDevinOrgIDMissing,
			})
		}
		if strings.TrimSpace(devin.Repository) == "" {
			result.Diagnostics = append(result.Diagnostics, ConfigDiagnostic{
				FieldPath: "runtime.devin.repository",
				Message:   "devin repository is not configured",
				Severity:  DiagnosticSeverityFatal,
				Fix:       "Set runtime.devin.repository in .noodle.toml.",
				Code:      DiagnosticCodeRuntimeDevinRepositoryMissing,
			})
		}
		if devin.Token() == "" {
			tokenEnv := strings.TrimSpace(devin.TokenEnv)
			if tokenEnv == "" {
				tokenEnv = "DEVIN_API_TOKEN"
			}
			result.Diagnostics = append(result.Diagnostics, ConfigDiagnostic{
				FieldPath: "runtime.devin.token_env",
				Message:   fmt.Sprintf("devin api token environment variable %s is not set", tokenEnv),
				Severity:  DiagnosticSeverityFatal,
				Fix:       fmt.Sprintf("Set %s or configure runtime.devin.token_env to an environment variable containing a Devin API token.", tokenEnv),
				Code:      DiagnosticCodeRuntimeDevinTokenMissing,
				Meta: map[string]string{
					"env": tokenEnv,
				},
			})
		}
	}

	if platform := stringx.Normalize(config.Runtime.Devin.Platform); platform != "" {
		switch platform {
		case "linux", "macos", "windows":
			// Supported Devin Cloud platforms.
		default:
			result.Diagnostics = append(result.Diagnostics, ConfigDiagnostic{
				FieldPath: "runtime.devin.platform",
				Message:   fmt.Sprintf("devin platform %q unsupported (valid: linux, macos, windows)", config.Runtime.Devin.Platform),
				Severity:  DiagnosticSeverityWarning,
				Fix:       "Set runtime.devin.platform to \"linux\", \"macos\", or \"windows\", or remove it in .noodle.toml.",
				Code:      DiagnosticCodeRuntimePlatformUnsupported,
			})
		}
	}

	// No PATH check needed for process runtime — it uses direct child processes.

	appendAgentDirDiagnostic := func(fieldPath, value string) {
		if value == "" {
			return
		}
		resolvedPath := filex.ExpandHome(value)
		info, err := statPath(resolvedPath)
		if err == nil && info.IsDir() {
			return
		}
		result.Diagnostics = append(result.Diagnostics, ConfigDiagnostic{
			FieldPath: fieldPath,
			Message:   fmt.Sprintf("directory %q not found", value),
			Severity:  DiagnosticSeverityFatal,
			Fix:       fmt.Sprintf("Create %s or update %s to the correct directory.", value, fieldPath),
			Code:      DiagnosticCodeAgentDirMissing,
			Meta: map[string]string{
				"path": value,
			},
		})
	}
	appendAgentDirDiagnostic("agents.claude.path", config.Agents.Claude.Path)
	appendAgentDirDiagnostic("agents.codex.path", config.Agents.Codex.Path)
	appendAgentDirDiagnostic("agents.devin.path", config.Agents.Devin.Path)

	if _, hasBacklog := config.Adapters["backlog"]; !hasBacklog {
		result.Diagnostics = append(result.Diagnostics, ConfigDiagnostic{
			FieldPath: "adapters.backlog",
			Message:   "no backlog adapter configured",
			Severity:  DiagnosticSeverityRepairable,
			Fix:       "Add [adapters.backlog] to .noodle.toml with adapter scripts.",
			Code:      DiagnosticCodeNoBacklogAdapter,
		})
	}

	for adapterName, adapter := range config.Adapters {
		if adapter.Skill == "" {
			result.Diagnostics = append(result.Diagnostics, ConfigDiagnostic{
				FieldPath: fmt.Sprintf("adapters.%s.skill", adapterName),
				Message:   "skill is not configured",
				Severity:  DiagnosticSeverityRepairable,
				Fix:       fmt.Sprintf("Set adapters.%s.skill in .noodle.toml.", adapterName),
				Code:      DiagnosticCodeAdapterSkillMissing,
				Meta: map[string]string{
					"adapter": adapterName,
				},
			})
		}
		for action, command := range adapter.Scripts {
			if strings.TrimSpace(command) == "" {
				result.Diagnostics = append(result.Diagnostics, ConfigDiagnostic{
					FieldPath: fmt.Sprintf("adapters.%s.scripts.%s", adapterName, action),
					Message:   "script command is empty",
					Severity:  DiagnosticSeverityRepairable,
					Fix:       fmt.Sprintf("Set adapters.%s.scripts.%s to an executable command.", adapterName, action),
					Code:      DiagnosticCodeAdapterScriptEmpty,
					Meta: map[string]string{
						"adapter": adapterName,
						"action":  action,
					},
				})
				continue
			}
			token := firstToken(command)
			if !commandLooksPath(token) {
				continue
			}
			if _, err := statPath(token); err == nil {
				continue
			}
			result.Diagnostics = append(result.Diagnostics, ConfigDiagnostic{
				FieldPath: fmt.Sprintf("adapters.%s.scripts.%s", adapterName, action),
				Message:   fmt.Sprintf("script path %q not found", token),
				Severity:  DiagnosticSeverityRepairable,
				Fix:       fmt.Sprintf("Create %s or update adapters.%s.scripts.%s.", token, adapterName, action),
				Code:      DiagnosticCodeAdapterScriptMissing,
				Meta: map[string]string{
					"adapter": adapterName,
					"action":  action,
					"path":    token,
				},
			})
		}
	}

	return result
}

func firstToken(command string) string {
	parts := strings.Fields(command)
	if len(parts) == 0 {
		return ""
	}
	return parts[0]
}

func commandLooksPath(token string) bool {
	if token == "" {
		return false
	}
	return strings.HasPrefix(token, ".") ||
		strings.HasPrefix(token, "/") ||
		strings.Contains(token, "/") ||
		strings.Contains(token, `\`)
}

func isKnownProvider(provider string) bool {
	switch stringx.Normalize(provider) {
	case "claude", "codex", "devin":
		return true
	}
	return false
}
