package githubrepo

import (
	"context"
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
	"time"

	"github.com/poteto/noodle/internal/filex"
	"github.com/poteto/noodle/internal/lockfile"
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

func MarkIssueCompleted(ctx context.Context, path, id string) error {
	repository, number, ok := ParseIssueID(id)
	if !ok {
		return fmt.Errorf("invalid linked repository issue ID %q", id)
	}
	canonicalID, err := IssueID(repository, number)
	if err != nil {
		return err
	}
	_, err = updateIssueState(ctx, path, func(state *IssueState) (int, error) {
		for _, completedID := range state.CompletedIssueIDs {
			if completedID == canonicalID {
				return 0, nil
			}
		}
		state.CompletedIssueIDs = append(state.CompletedIssueIDs, canonicalID)
		return 1, nil
	})
	return err
}

func ResetCompletedIssuesForRepository(ctx context.Context, path, repository string) (int, error) {
	name, err := NormalizeRepositoryName(repository)
	if err != nil {
		return 0, err
	}
	return updateIssueState(ctx, path, func(state *IssueState) (int, error) {
		remaining := make([]string, 0, len(state.CompletedIssueIDs))
		cleared := 0
		for _, id := range state.CompletedIssueIDs {
			repo, _, ok := ParseIssueID(id)
			if ok && repo == name {
				cleared++
				continue
			}
			remaining = append(remaining, id)
		}
		state.CompletedIssueIDs = remaining
		return cleared, nil
	})
}

func updateIssueState(ctx context.Context, path string, update func(*IssueState) (int, error)) (int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return 0, fmt.Errorf("create GitHub repository issue state directory: %w", err)
	}
	lock, err := acquireIssueStateLock(ctx, path+".lock")
	if err != nil {
		return 0, err
	}
	defer lock.Close()

	state, err := ReadIssueState(path)
	if err != nil {
		return 0, err
	}
	changed, err := update(&state)
	if err != nil {
		return 0, err
	}
	if changed == 0 {
		return 0, nil
	}
	if err := writeIssueState(path, state); err != nil {
		return 0, err
	}
	return changed, nil
}

func acquireIssueStateLock(ctx context.Context, path string) (*lockfile.Lock, error) {
	for {
		lock, err := lockfile.TryLock(path)
		if err == nil {
			return lock, nil
		}
		var alreadyLocked *lockfile.AlreadyLockedError
		if !errors.As(err, &alreadyLocked) {
			return nil, fmt.Errorf("lock GitHub repository issue state: %w", err)
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("GitHub repository issue state remained busy: %w", ctx.Err())
		case <-time.After(15 * time.Millisecond):
		}
	}
}

func writeIssueState(path string, state IssueState) error {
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

func IsProjectRepositoryExcluded(settings Settings, repository string) bool {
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
