package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/poteto/noodle/internal/githubrepo"
)

type githubRepositoryIssue struct {
	Number int                          `json:"number"`
	Title  string                       `json:"title"`
	Body   string                       `json:"body"`
	URL    string                       `json:"url"`
	Labels []githubRepositoryIssueLabel `json:"labels"`
}

type githubRepositoryIssueLabel struct {
	Name string `json:"name"`
}

func syncGitHubProjectBacklogWithSettings(
	ctx context.Context,
	out io.Writer,
	cli githubCLI,
	cfg githubProjectConfig,
	cache githubProjectSyncCache,
	settings githubrepo.Settings,
	state githubrepo.IssueState,
) error {
	cache.Fingerprint = githubRepositorySyncFingerprint(cfg, settings, state)
	verifiedSettings := settings
	verifiedSettings.IssueSources = make([]githubrepo.Repository, 0, len(settings.IssueSources))
	unverifiedSources := make(map[string]struct{}, len(settings.IssueSources))
	var verificationWarnings []error
	for _, source := range settings.IssueSources {
		verified, err := (githubrepo.GHVerifier{Runner: cli}).VerifyWriteAccess(ctx, source.Name)
		if err != nil {
			unverifiedSources[githubRepositoryCacheKey(source.Name)] = struct{}{}
			verificationWarnings = append(
				verificationWarnings,
				fmt.Errorf("skip linked repository %s after access verification failed: %w", source.Name, err),
			)
			continue
		}
		if verified.Name != source.Name {
			unverifiedSources[githubRepositoryCacheKey(source.Name)] = struct{}{}
			verificationWarnings = append(
				verificationWarnings,
				fmt.Errorf(
					"skip linked repository %s because it is now named %s; update the repository scope",
					source.Name,
					verified.Name,
				),
			)
			continue
		}
		verifiedSettings.IssueSources = append(verifiedSettings.IssueSources, source)
	}
	reportGitHubSyncWarnings(verificationWarnings)
	cached, hasCache := readGitHubProjectSyncCache(cache)
	if hasCache && time.Since(cached.FetchedAt) < cache.TTL {
		_, err := io.WriteString(out, filterUnverifiedRepositoryIssues(cached.Output, unverifiedSources))
		return err
	}

	items, err := listGitHubProjectItems(ctx, cli, cfg)
	if err != nil {
		if hasCache {
			reportGitHubSyncWarnings([]error{
				fmt.Errorf("GitHub Project item-list failed; using cached backlog: %w", err),
			})
			_, writeErr := io.WriteString(out, filterUnverifiedRepositoryIssues(cached.Output, unverifiedSources))
			return writeErr
		}
		return err
	}

	backlogItems, issueWarnings := githubRepositoryBacklogItems(ctx, cli, items, verifiedSettings, state)
	reportGitHubSyncWarnings(issueWarnings)

	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	for _, item := range backlogItems {
		if err := encoder.Encode(item); err != nil {
			return err
		}
	}
	if len(verificationWarnings) == 0 && len(issueWarnings) == 0 {
		writeGitHubProjectSyncCache(cache, encoded.String())
	}
	_, err = out.Write(encoded.Bytes())
	return err
}

func filterUnverifiedRepositoryIssues(output string, unverifiedSources map[string]struct{}) string {
	if len(unverifiedSources) == 0 {
		return output
	}

	var filtered strings.Builder
	for _, line := range strings.SplitAfter(output, "\n") {
		var item struct {
			Source     string `json:"source"`
			Repository string `json:"repository"`
		}
		if json.Unmarshal([]byte(line), &item) == nil &&
			item.Source == "github-repository" {
			if _, unverified := unverifiedSources[githubRepositoryCacheKey(item.Repository)]; unverified {
				continue
			}
		}
		filtered.WriteString(line)
	}
	return filtered.String()
}

func githubRepositoryCacheKey(repository string) string {
	return strings.ToLower(strings.TrimSpace(repository))
}

func githubRepositorySyncFingerprint(
	cfg githubProjectConfig,
	settings githubrepo.Settings,
	state githubrepo.IssueState,
) string {
	data, err := json.Marshal(struct {
		Project  githubProjectConfig   `json:"project"`
		Settings githubrepo.Settings   `json:"settings"`
		State    githubrepo.IssueState `json:"state"`
	}{
		Project:  cfg,
		Settings: settings,
		State:    state,
	})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func githubRepositoryBacklogItems(
	ctx context.Context,
	cli githubCLI,
	projectItems []githubProjectItem,
	settings githubrepo.Settings,
	state githubrepo.IssueState,
) ([]map[string]any, []error) {
	completed := make(map[string]struct{}, len(state.CompletedIssueIDs))
	for _, id := range state.CompletedIssueIDs {
		completed[id] = struct{}{}
	}
	seenIDs := make(map[string]struct{})
	seenIssueURLs := make(map[string]struct{})
	backlogItems := make([]map[string]any, 0, len(projectItems))
	var warnings []error
	for _, item := range projectItems {
		repository := repositoryName(item)
		if githubrepo.IsProjectRepositoryExcluded(settings, repository) {
			continue
		}
		if issueID, err := projectItemRepositoryIssueID(item); err == nil {
			if _, done := completed[issueID]; done {
				continue
			}
			seenIDs[issueID] = struct{}{}
		}
		backlogItem := githubProjectBacklogItem(item)
		backlogItems = append(backlogItems, backlogItem)
		if id, ok := backlogItem["id"].(string); ok {
			seenIDs[id] = struct{}{}
		}
		if issueURL, ok := backlogItem["issue_url"].(string); ok {
			seenIssueURLs[normalizeIssueURL(issueURL)] = struct{}{}
		}
	}

	for _, source := range settings.IssueSources {
		issues, err := listGitHubRepositoryIssues(ctx, cli, source.Name)
		if err != nil {
			warnings = append(warnings, fmt.Errorf("skip linked repository %s issue feed: %w", source.Name, err))
			continue
		}
		for _, issue := range issues {
			id, backlogItem, err := githubRepositoryIssueBacklogItem(source.Name, issue)
			if err != nil {
				warnings = append(warnings, fmt.Errorf("skip malformed issue from linked repository %s: %w", source.Name, err))
				continue
			}
			if _, done := completed[id]; done {
				continue
			}
			if _, duplicate := seenIDs[id]; duplicate {
				continue
			}
			if issueURL, ok := backlogItem["issue_url"].(string); ok {
				normalizedURL := normalizeIssueURL(issueURL)
				if _, duplicate := seenIssueURLs[normalizedURL]; duplicate {
					continue
				}
				seenIssueURLs[normalizedURL] = struct{}{}
			}
			seenIDs[id] = struct{}{}
			backlogItems = append(backlogItems, backlogItem)
		}
	}
	return backlogItems, warnings
}

func projectItemRepositoryIssueID(item githubProjectItem) (string, error) {
	if item.Content.Number <= 0 || !strings.EqualFold(strings.TrimSpace(item.Content.Type), "Issue") {
		return "", errors.New("project item is not a numbered issue")
	}
	repository := repositoryName(item)
	if repository == "" {
		return "", errors.New("project issue has no repository")
	}
	return githubrepo.IssueID(repository, item.Content.Number)
}

func listGitHubRepositoryIssues(ctx context.Context, cli githubCLI, repository string) ([]githubRepositoryIssue, error) {
	output, err := cli.Run(ctx,
		"issue", "list",
		"--repo", repository,
		"--state", "open",
		"--limit", "100",
		"--json", "number,title,body,url,labels",
	)
	if err != nil {
		return nil, err
	}
	var issues []githubRepositoryIssue
	if err := json.Unmarshal(output, &issues); err != nil {
		return nil, fmt.Errorf("parse open issues for %s: %w", repository, err)
	}
	return issues, nil
}

func githubRepositoryIssueBacklogItem(repository string, issue githubRepositoryIssue) (string, map[string]any, error) {
	if issue.Number <= 0 || strings.TrimSpace(issue.Title) == "" {
		return "", nil, fmt.Errorf("open issue in %s has no number or title", repository)
	}
	id, err := githubrepo.IssueID(repository, issue.Number)
	if err != nil {
		return "", nil, err
	}
	issueURL := strings.TrimSpace(issue.URL)
	if issueURL == "" {
		issueURL = fmt.Sprintf("%s/issues/%d", repositoryURL(repository), issue.Number)
	}
	item := map[string]any{
		"id":             id,
		"title":          strings.TrimSpace(issue.Title),
		"status":         "open",
		"factory_stage":  "Inbox",
		"section":        "Inbox",
		"repository":     repository,
		"repository_url": repositoryURL(repository),
		"issue_number":   issue.Number,
		"issue_url":      issueURL,
		"url":            issueURL,
		"content_type":   "Issue",
		"source":         "github-repository",
	}
	if strings.TrimSpace(issue.Body) != "" {
		item["body"] = issue.Body
	}
	labels := make([]string, 0, len(issue.Labels))
	for _, label := range issue.Labels {
		if name := strings.TrimSpace(label.Name); name != "" {
			labels = append(labels, name)
		}
	}
	if len(labels) > 0 {
		item["tags"] = labels
	}
	return id, item, nil
}

func normalizeIssueURL(value string) string {
	return strings.ToLower(strings.TrimSpace(strings.TrimSuffix(value, "/")))
}
