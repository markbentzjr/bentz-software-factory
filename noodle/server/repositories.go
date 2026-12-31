package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/poteto/noodle/adapter"
	"github.com/poteto/noodle/internal/githubrepo"
	"github.com/poteto/noodle/mise"
)

type repositorySource string

const (
	repositorySourceProject repositorySource = "project"
	repositorySourceIssues  repositorySource = "issues"
)

type repositoryUpdateRequest struct {
	Repository string           `json:"repository"`
	Source     repositorySource `json:"source"`
	Enabled    *bool            `json:"enabled"`
}

type repositoryRescanRequest struct {
	Repository string `json:"repository"`
}

func (s *Server) handleGetRepositories(w http.ResponseWriter, _ *http.Request) {
	settings, err := githubrepo.ReadSettings(githubrepo.SettingsPath(s.runtimeDir))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"issue_sources":                 settings.IssueSources,
		"excluded_project_repositories": settings.ExcludedProjectRepositories,
		"project_repositories":          s.projectRepositoriesFromMise(),
	})
}

func (s *Server) handleUpdateRepository(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4*1024)
	var req repositoryUpdateRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		http.Error(w, "invalid repository settings request", http.StatusBadRequest)
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		http.Error(w, "repository settings request has trailing data", http.StatusBadRequest)
		return
	}

	name, err := githubrepo.NormalizeRepositoryName(req.Repository)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if req.Enabled == nil {
		http.Error(w, "enabled is required", http.StatusBadRequest)
		return
	}
	if req.Source != repositorySourceProject && req.Source != repositorySourceIssues {
		http.Error(w, "source must be project or issues", http.StatusBadRequest)
		return
	}

	var verified githubrepo.Repository
	if req.Source == repositorySourceIssues && *req.Enabled {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		verified, err = s.repositoryVerifier.VerifyWriteAccess(ctx, name)
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		verifiedName, normalizeErr := githubrepo.NormalizeRepositoryName(verified.Name)
		if normalizeErr != nil || !githubrepo.HasWritePermission(verified.Permission) {
			http.Error(w, "GitHub did not confirm write access to this repository", http.StatusUnprocessableEntity)
			return
		}
		verified.Name = verifiedName
		verified.Permission = strings.ToUpper(strings.TrimSpace(verified.Permission))
	}

	s.repositoryMu.Lock()
	defer s.repositoryMu.Unlock()

	settings, err := githubrepo.ReadSettings(githubrepo.SettingsPath(s.runtimeDir))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	var removedSource *githubrepo.Repository
	if req.Source == repositorySourceIssues && !*req.Enabled {
		for _, source := range settings.IssueSources {
			if source.Name == name {
				removed := source
				removedSource = &removed
				break
			}
		}
	}
	switch req.Source {
	case repositorySourceProject:
		settings = setProjectRepositoryIncluded(settings, name, *req.Enabled)
	case repositorySourceIssues:
		if *req.Enabled {
			settings = setIssueSource(settings, verified, true)
		} else {
			settings = setIssueSource(settings, githubrepo.Repository{Name: name}, false)
		}
	}
	if err := githubrepo.WriteSettings(githubrepo.SettingsPath(s.runtimeDir), settings); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if removedSource != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		if _, err := githubrepo.ResetCompletedIssuesForRepository(
			ctx,
			githubrepo.IssueStatePath(s.runtimeDir),
			name,
		); err != nil {
			rollback := setIssueSource(settings, *removedSource, true)
			if rollbackErr := githubrepo.WriteSettings(githubrepo.SettingsPath(s.runtimeDir), rollback); rollbackErr != nil {
				http.Error(
					w,
					fmt.Sprintf("clear completion markers: %v; restore linked repository: %v", err, rollbackErr),
					http.StatusInternalServerError,
				)
				return
			}
			http.Error(
				w,
				fmt.Sprintf("linked repository was restored because completion markers could not be cleared: %v", err),
				http.StatusServiceUnavailable,
			)
			return
		}
	}

	updated, err := githubrepo.ReadSettings(githubrepo.SettingsPath(s.runtimeDir))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"issue_sources":                 updated.IssueSources,
		"excluded_project_repositories": updated.ExcludedProjectRepositories,
		"project_repositories":          s.projectRepositoriesFromMise(),
	})
}

func (s *Server) handleRescanRepositoryIssues(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4*1024)
	var req repositoryRescanRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		http.Error(w, "invalid repository rescan request", http.StatusBadRequest)
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		http.Error(w, "repository rescan request has trailing data", http.StatusBadRequest)
		return
	}
	name, err := githubrepo.NormalizeRepositoryName(req.Repository)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	s.repositoryMu.Lock()
	defer s.repositoryMu.Unlock()

	settings, err := githubrepo.ReadSettings(githubrepo.SettingsPath(s.runtimeDir))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	linked := false
	for _, source := range settings.IssueSources {
		if source.Name == name {
			linked = true
			break
		}
	}
	if !linked {
		http.Error(w, "repository is not a linked issue source", http.StatusConflict)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	cleared, err := githubrepo.ResetCompletedIssuesForRepository(
		ctx,
		githubrepo.IssueStatePath(s.runtimeDir),
		name,
	)
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"repository":                name,
		"completed_markers_cleared": cleared,
	})
}

func setProjectRepositoryIncluded(settings githubrepo.Settings, repository string, included bool) githubrepo.Settings {
	name, err := githubrepo.NormalizeRepositoryName(repository)
	if err != nil {
		return settings
	}
	excluded := make([]string, 0, len(settings.ExcludedProjectRepositories)+1)
	for _, current := range settings.ExcludedProjectRepositories {
		currentName, normalizeErr := githubrepo.NormalizeRepositoryName(current)
		if normalizeErr == nil && currentName == name {
			continue
		}
		excluded = append(excluded, current)
	}
	if !included {
		excluded = append(excluded, name)
	}
	settings.ExcludedProjectRepositories = excluded
	return settings
}

func setIssueSource(settings githubrepo.Settings, repository githubrepo.Repository, enabled bool) githubrepo.Settings {
	name, err := githubrepo.NormalizeRepositoryName(repository.Name)
	if err != nil {
		return settings
	}
	sources := make([]githubrepo.Repository, 0, len(settings.IssueSources)+1)
	for _, source := range settings.IssueSources {
		sourceName, normalizeErr := githubrepo.NormalizeRepositoryName(source.Name)
		if normalizeErr == nil && sourceName == name {
			continue
		}
		sources = append(sources, source)
	}
	if enabled {
		sources = append(sources, githubrepo.Repository{
			Name:       name,
			Permission: repository.Permission,
		})
	}
	settings.IssueSources = sources
	return settings
}

func (s *Server) projectRepositoriesFromMise() []string {
	data, err := os.ReadFile(filepath.Join(s.runtimeDir, "mise.json"))
	if err != nil {
		return []string{}
	}
	var brief mise.Brief
	if err := json.Unmarshal(data, &brief); err != nil {
		return []string{}
	}
	found := make(map[string]struct{})
	for _, item := range brief.Backlog {
		if source, ok := item.Extra["source"].(string); ok && source == "github-repository" {
			continue
		}
		if repository := projectRepositoryName(item); repository != "" {
			found[repository] = struct{}{}
		}
	}
	repositories := make([]string, 0, len(found))
	for repository := range found {
		repositories = append(repositories, repository)
	}
	sort.Strings(repositories)
	return repositories
}

func projectRepositoryName(item adapter.BacklogItem) string {
	for _, key := range []string{"repository", "repository_url"} {
		value, ok := item.Extra[key].(string)
		if !ok {
			continue
		}
		if name, err := githubrepo.NormalizeRepositoryName(value); err == nil {
			return name
		}
		parsed, err := url.Parse(strings.TrimSpace(value))
		if err != nil || !strings.EqualFold(parsed.Hostname(), "github.com") {
			continue
		}
		parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
		if len(parts) < 2 {
			continue
		}
		name, err := githubrepo.NormalizeRepositoryName(parts[0] + "/" + strings.TrimSuffix(parts[1], ".git"))
		if err == nil {
			return name
		}
	}
	return ""
}
