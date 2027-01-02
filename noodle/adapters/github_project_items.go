package main

import (
	"encoding/base64"
	"fmt"
	"sort"
	"strings"

	"github.com/poteto/noodle/internal/githubrepo"
)

func githubProjectBacklogItem(item githubProjectItem) map[string]any {
	title := firstNonEmpty(item.Title, item.Content.Title)
	stage := strings.TrimSpace(item.FactoryStage)
	repository := repositoryName(item)
	itemID := githubProjectBacklogID(item)

	out := map[string]any{
		"id":              itemID,
		"title":           title,
		"status":          githubProjectBacklogStatus(stage, item.Status),
		"factory_stage":   stage,
		"project_item_id": item.ID,
	}
	if stage != "" {
		out["section"] = stage
	}
	if len(item.Labels) > 0 {
		out["tags"] = item.Labels
	}
	if repository != "" {
		out["repository"] = repository
	}
	if repoURL := repositoryURL(repository); repoURL != "" {
		out["repository_url"] = repoURL
	}
	if item.Content.Number > 0 {
		out["issue_number"] = item.Content.Number
	}
	issueURL := strings.TrimSpace(item.Content.URL)
	if issueURL == "" && strings.EqualFold(strings.TrimSpace(item.Content.Type), "Issue") && item.Content.Number > 0 && repository != "" {
		issueURL = fmt.Sprintf("%s/issues/%d", repositoryURL(repository), item.Content.Number)
	}
	if issueURL != "" {
		out["issue_url"] = issueURL
		out["url"] = issueURL
	}
	if item.Content.Type != "" {
		out["content_type"] = item.Content.Type
	}
	if item.Content.Body != "" {
		out["body"] = item.Content.Body
	}
	if item.Priority != "" {
		out["priority"] = item.Priority
	}
	return out
}

func githubProjectBacklogStatus(stage, projectStatus string) string {
	switch strings.ToLower(strings.TrimSpace(stage)) {
	case "inbox", "ready", "rework":
		return "open"
	case "building", "verifying":
		return "in_progress"
	case "done":
		return "done"
	case "explore", "needs you", "parked":
		return "blocked"
	}

	switch strings.ToLower(strings.TrimSpace(projectStatus)) {
	case "done":
		return "done"
	case "in progress":
		return "in_progress"
	default:
		return "open"
	}
}

func githubProjectBacklogID(item githubProjectItem) string {
	if projectItemIsIssueBacked(item) && item.Content.Number > 0 {
		if repository := repositoryName(item); repository != "" {
			owner, repo := splitRepositoryName(repository)
			if owner != "" && repo != "" {
				if issueID, err := githubrepo.IssueID(repository, item.Content.Number); err == nil {
					return "gh-project-issue-" + strings.TrimPrefix(issueID, "gh-issue-")
				}
			}
		}
	}
	return githubProjectItemBacklogID(item.ID)
}

func githubProjectItemBacklogID(projectItemID string) string {
	return "gh-project-item-" + base64.RawURLEncoding.EncodeToString([]byte(projectItemID))
}

func parseGitHubProjectItemBacklogID(backlogID string) (string, bool) {
	encoded, ok := strings.CutPrefix(backlogID, "gh-project-item-")
	if !ok || encoded == "" {
		return "", false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || len(decoded) == 0 {
		return "", false
	}
	if base64.RawURLEncoding.EncodeToString(decoded) != encoded {
		return "", false
	}
	return string(decoded), true
}

func repositoryName(item githubProjectItem) string {
	if repository := normalizeProjectRepository(item.Content.Repository); repository != "" {
		return repository
	}
	return normalizeProjectRepository(item.Repository)
}

func normalizeProjectRepository(value string) string {
	owner, repo := splitRepositoryName(value)
	if owner == "" || repo == "" {
		return ""
	}
	name, err := githubrepo.NormalizeRepositoryName(owner + "/" + repo)
	if err != nil {
		return ""
	}
	return name
}

func validateProjectItemRepositoryConsistency(item githubProjectItem) error {
	topLevelPresent := strings.TrimSpace(item.Repository) != ""
	contentPresent := strings.TrimSpace(item.Content.Repository) != ""
	if !topLevelPresent || !contentPresent {
		return nil
	}
	topLevelRepository := normalizeProjectRepository(item.Repository)
	contentRepository := normalizeProjectRepository(item.Content.Repository)
	if topLevelRepository != contentRepository {
		return fmt.Errorf(
			"project issue repository mismatch: item.repository %q normalizes to %q but content.repository %q normalizes to %q",
			item.Repository,
			topLevelRepository,
			item.Content.Repository,
			contentRepository,
		)
	}
	return nil
}

func projectRepositoriesFromItems(items []githubProjectItem) []string {
	repositories := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		name := repositoryName(item)
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		repositories = append(repositories, name)
	}
	sort.Strings(repositories)
	return repositories
}

func repositoryURL(repository string) string {
	owner, repo := splitRepositoryName(repository)
	if owner == "" || repo == "" {
		return ""
	}
	return "https://github.com/" + owner + "/" + repo
}

func splitRepositoryName(value string) (string, string) {
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(value, "https://github.com/")
	value = strings.TrimPrefix(value, "http://github.com/")
	value = strings.TrimPrefix(value, "git@github.com:")
	value = strings.TrimSuffix(value, ".git")
	value = strings.Trim(value, "/")
	parts := strings.Split(value, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", ""
	}
	return parts[0], parts[1]
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
