package githubrepo

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/poteto/noodle/internal/filex"
)

const projectRepositoryCatalogFilename = "github-project-repositories.json"

type ProjectRepositoryCatalog struct {
	Repositories []string `json:"repositories"`
}

func ProjectRepositoryCatalogPath(runtimeDir string) string {
	return filepath.Join(runtimeDir, "cache", projectRepositoryCatalogFilename)
}

func ReadProjectRepositoryCatalog(path string) ([]string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, fmt.Errorf("project repository catalog path required")
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var catalog ProjectRepositoryCatalog
	if err := json.Unmarshal(content, &catalog); err != nil {
		return nil, fmt.Errorf("parse project repository catalog: %w", err)
	}
	return normalizeProjectRepositoryNames(catalog.Repositories)
}

func WriteProjectRepositoryCatalog(path string, repositories []string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("project repository catalog path required")
	}
	normalized, err := normalizeProjectRepositoryNames(repositories)
	if err != nil {
		return err
	}
	content, err := json.Marshal(ProjectRepositoryCatalog{Repositories: normalized})
	if err != nil {
		return fmt.Errorf("encode project repository catalog: %w", err)
	}
	if err := filex.WriteFileAtomic(path, content); err != nil {
		return fmt.Errorf("write project repository catalog: %w", err)
	}
	return nil
}

func normalizeProjectRepositoryNames(repositories []string) ([]string, error) {
	seen := make(map[string]struct{}, len(repositories))
	normalized := make([]string, 0, len(repositories))
	for _, repository := range repositories {
		name, err := NormalizeRepositoryName(repository)
		if err != nil {
			return nil, fmt.Errorf("invalid project repository %q: %w", repository, err)
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		normalized = append(normalized, name)
	}
	sort.Strings(normalized)
	return normalized, nil
}
