package githubrepo

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/poteto/noodle/internal/filex"
)

const (
	settingsFilename   = "github-repositories.json"
	issueStateFilename = "github-repository-issues.json"
)

var repositoryNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

type Repository struct {
	Name       string `json:"name"`
	Permission string `json:"permission"`
}

type Settings struct {
	IssueSources                []Repository `json:"issue_sources"`
	ExcludedProjectRepositories []string     `json:"excluded_project_repositories"`
}

type IssueState struct {
	CompletedIssueIDs []string `json:"completed_issue_ids"`
}

func EmptySettings() Settings {
	return Settings{
		IssueSources:                []Repository{},
		ExcludedProjectRepositories: []string{},
	}
}

func SettingsPath(runtimeDir string) string {
	return filepath.Join(runtimePath(runtimeDir), settingsFilename)
}

func IssueStatePath(runtimeDir string) string {
	return filepath.Join(runtimePath(runtimeDir), issueStateFilename)
}

func runtimePath(runtimeDir string) string {
	if strings.TrimSpace(runtimeDir) == "" {
		return ".noodle"
	}
	return runtimeDir
}

func NormalizeRepositoryName(value string) (string, error) {
	name := strings.ToLower(strings.TrimSpace(value))
	if !repositoryNamePattern.MatchString(name) {
		return "", fmt.Errorf("repository must use owner/repo format")
	}
	return name, nil
}

func HasWritePermission(permission string) bool {
	switch strings.ToUpper(strings.TrimSpace(permission)) {
	case "WRITE", "MAINTAIN", "ADMIN":
		return true
	default:
		return false
	}
}

func NormalizeSettings(settings Settings) (Settings, error) {
	sourcesByName := make(map[string]Repository, len(settings.IssueSources))
	for _, source := range settings.IssueSources {
		name, err := NormalizeRepositoryName(source.Name)
		if err != nil {
			return Settings{}, err
		}
		permission := strings.ToUpper(strings.TrimSpace(source.Permission))
		if !HasWritePermission(permission) {
			return Settings{}, fmt.Errorf("%s does not have GitHub write access", name)
		}
		existing, exists := sourcesByName[name]
		if !exists || permissionRank(permission) > permissionRank(existing.Permission) {
			sourcesByName[name] = Repository{Name: name, Permission: permission}
		}
	}

	excludedByName := make(map[string]struct{}, len(settings.ExcludedProjectRepositories))
	for _, excluded := range settings.ExcludedProjectRepositories {
		name, err := NormalizeRepositoryName(excluded)
		if err != nil {
			return Settings{}, err
		}
		excludedByName[name] = struct{}{}
	}

	result := EmptySettings()
	for _, source := range sourcesByName {
		result.IssueSources = append(result.IssueSources, source)
	}
	sort.Slice(result.IssueSources, func(i, j int) bool {
		return result.IssueSources[i].Name < result.IssueSources[j].Name
	})
	for name := range excludedByName {
		result.ExcludedProjectRepositories = append(result.ExcludedProjectRepositories, name)
	}
	sort.Strings(result.ExcludedProjectRepositories)
	return result, nil
}

func permissionRank(permission string) int {
	switch permission {
	case "ADMIN":
		return 3
	case "MAINTAIN":
		return 2
	case "WRITE":
		return 1
	default:
		return 0
	}
}

func ReadSettings(path string) (Settings, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return EmptySettings(), nil
		}
		return Settings{}, fmt.Errorf("read GitHub repository settings: %w", err)
	}
	var settings Settings
	if err := json.Unmarshal(data, &settings); err != nil {
		return Settings{}, fmt.Errorf("parse GitHub repository settings: %w", err)
	}
	normalized, err := NormalizeSettings(settings)
	if err != nil {
		return Settings{}, fmt.Errorf("validate GitHub repository settings: %w", err)
	}
	return normalized, nil
}

func WriteSettings(path string, settings Settings) error {
	normalized, err := NormalizeSettings(settings)
	if err != nil {
		return fmt.Errorf("validate GitHub repository settings: %w", err)
	}
	if err := writeJSONAtomic(path, normalized); err != nil {
		return fmt.Errorf("write GitHub repository settings: %w", err)
	}
	return nil
}

func ReadIssueState(path string) (IssueState, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return IssueState{CompletedIssueIDs: []string{}}, nil
		}
		return IssueState{}, fmt.Errorf("read GitHub repository issue state: %w", err)
	}
	var state IssueState
	if err := json.Unmarshal(data, &state); err != nil {
		return IssueState{}, fmt.Errorf("parse GitHub repository issue state: %w", err)
	}
	normalized, err := normalizeIssueState(state)
	if err != nil {
		return IssueState{}, fmt.Errorf("validate GitHub repository issue state: %w", err)
	}
	return normalized, nil
}

func MarkIssueCompleted(path, id string) error {
	if _, _, ok := ParseIssueID(id); !ok {
		return fmt.Errorf("invalid linked repository issue ID %q", id)
	}
	state, err := ReadIssueState(path)
	if err != nil {
		return err
	}
	for _, completedID := range state.CompletedIssueIDs {
		if completedID == id {
			return nil
		}
	}
	state.CompletedIssueIDs = append(state.CompletedIssueIDs, id)
	return WriteIssueState(path, state)
}

func ResetCompletedIssuesForRepository(path, repository string) error {
	name, err := NormalizeRepositoryName(repository)
	if err != nil {
		return err
	}
	state, err := ReadIssueState(path)
	if err != nil {
		return err
	}
	remaining := make([]string, 0, len(state.CompletedIssueIDs))
	for _, id := range state.CompletedIssueIDs {
		repo, _, ok := ParseIssueID(id)
		if !ok || repo != name {
			remaining = append(remaining, id)
		}
	}
	state.CompletedIssueIDs = remaining
	return WriteIssueState(path, state)
}

func WriteIssueState(path string, state IssueState) error {
	normalized, err := normalizeIssueState(state)
	if err != nil {
		return fmt.Errorf("validate GitHub repository issue state: %w", err)
	}
	if err := writeJSONAtomic(path, normalized); err != nil {
		return fmt.Errorf("write GitHub repository issue state: %w", err)
	}
	return nil
}

func normalizeIssueState(state IssueState) (IssueState, error) {
	ids := make(map[string]struct{}, len(state.CompletedIssueIDs))
	result := IssueState{CompletedIssueIDs: []string{}}
	for _, id := range state.CompletedIssueIDs {
		id = strings.TrimSpace(id)
		if _, _, ok := ParseIssueID(id); !ok {
			return IssueState{}, fmt.Errorf("invalid linked repository issue ID %q", id)
		}
		ids[id] = struct{}{}
	}
	for id := range ids {
		result.CompletedIssueIDs = append(result.CompletedIssueIDs, id)
	}
	sort.Strings(result.CompletedIssueIDs)
	return result, nil
}

func IssueID(repository string, number int) (string, error) {
	name, err := NormalizeRepositoryName(repository)
	if err != nil {
		return "", err
	}
	if number <= 0 {
		return "", fmt.Errorf("issue number must be positive")
	}
	encoded := base64.RawURLEncoding.EncodeToString([]byte(name))
	return "gh-issue-" + encoded + "-" + strconv.Itoa(number), nil
}

func ParseIssueID(id string) (string, int, bool) {
	if !strings.HasPrefix(id, "gh-issue-") {
		return "", 0, false
	}
	encodedAndNumber := strings.TrimPrefix(id, "gh-issue-")
	separator := strings.LastIndexByte(encodedAndNumber, '-')
	if separator <= 0 || separator == len(encodedAndNumber)-1 {
		return "", 0, false
	}
	number, err := strconv.Atoi(encodedAndNumber[separator+1:])
	if err != nil || number <= 0 {
		return "", 0, false
	}
	repositoryBytes, err := base64.RawURLEncoding.DecodeString(encodedAndNumber[:separator])
	if err != nil {
		return "", 0, false
	}
	repository, err := NormalizeRepositoryName(string(repositoryBytes))
	if err != nil {
		return "", 0, false
	}
	return repository, number, true
}

func IsExcluded(settings Settings, repository string) bool {
	name, err := NormalizeRepositoryName(repository)
	if err != nil {
		return false
	}
	for _, excluded := range settings.ExcludedProjectRepositories {
		if strings.EqualFold(excluded, name) {
			return true
		}
	}
	return false
}

func writeJSONAtomic(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return filex.WriteFileAtomic(path, append(data, '\n'))
}
