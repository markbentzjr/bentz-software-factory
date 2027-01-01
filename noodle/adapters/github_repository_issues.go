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
	Number      int                          `json:"number"`
	Title       string                       `json:"title"`
	Body        string                       `json:"body"`
	URL         string                       `json:"html_url"`
	APIURL      string                       `json:"url"`
	Labels      []githubRepositoryIssueLabel `json:"labels"`
	PullRequest json.RawMessage              `json:"pull_request"`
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
	var verificationWarnings []error
	for _, source := range settings.IssueSources {
		verified, err := (githubrepo.GHVerifier{Runner: cli}).VerifyWriteAccess(ctx, source.Name)
		if err != nil {
			verificationWarnings = append(
				verificationWarnings,
				fmt.Errorf("skip linked repository %s after access verification failed: %w", source.Name, err),
			)
			continue
		}
		if verified.Name != source.Name {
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
	cacheAllowed := len(verificationWarnings) == 0
	if cacheAllowed {
		if cached, ok := readGitHubProjectSyncCache(cache); ok &&
			time.Since(cached.FetchedAt) < cache.TTL &&
			cached.ProjectRepositories != nil {
			writeGitHubProjectRepositoryCatalog(cache, cached.ProjectRepositories)
			_, err := io.WriteString(out, cached.Output)
			return err
		}
	}

	items, err := listGitHubProjectItems(ctx, cli, cfg)
	if err != nil {
		if cacheAllowed {
			if cached, ok := readGitHubProjectSyncCache(cache); ok {
				if cached.ProjectRepositories != nil {
					writeGitHubProjectRepositoryCatalog(cache, cached.ProjectRepositories)
				}
				_, writeErr := io.WriteString(out, cached.Output)
				return writeErr
			}
		}
		return err
	}

	projectRepositories := projectRepositoriesFromItems(items)
	writeGitHubProjectRepositoryCatalog(cache, projectRepositories)

	backlogItems, issueWarnings := githubRepositoryBacklogItems(ctx, cli, items, verifiedSettings, state)
	reportGitHubSyncWarnings(issueWarnings)

	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	for _, item := range backlogItems {
		if err := encoder.Encode(item); err != nil {
			return err
		}
	}
	if cacheAllowed && len(issueWarnings) == 0 {
		writeGitHubProjectSyncCache(cache, encoded.String(), projectRepositories)
	}
	_, err = out.Write(encoded.Bytes())
	return err
}

func writeGitHubProjectRepositoryCatalog(cache githubProjectSyncCache, repositories []string) {
	if strings.TrimSpace(cache.ProjectRepositoriesPath) == "" {
		return
	}
	if err := githubrepo.WriteProjectRepositoryCatalog(cache.ProjectRepositoriesPath, repositories); err != nil {
		reportGitHubSyncWarnings([]error{err})
	}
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
		isIssue := strings.EqualFold(strings.TrimSpace(item.Content.Type), "Issue")
		issueState := strings.ToUpper(strings.TrimSpace(item.Content.State))
		// A closed GitHub issue is done regardless of Project fields. Never
		// emit it as backlog; its repository still feeds the catalog above.
		if isIssue && issueState == "CLOSED" {
			continue
		}
		if issueID, err := projectItemRepositoryIssueID(item); err == nil {
			if _, done := completed[issueID]; done {
				continue
			}
			seenIDs[issueID] = struct{}{}
		}
		backlogItem := githubProjectBacklogItem(item)
		if issueState != "" {
			backlogItem["issue_state"] = issueState
		}
		// A Project item marked Done whose GitHub issue is still open is a
		// legacy orphan: the earlier runtime state that proved delivery is
		// gone. Surface it as actionable so the scheduler reconciles the
		// existing PR instead of skipping the item forever.
		if isIssue && issueState == "OPEN" && backlogItem["status"] == "done" {
			backlogItem["status"] = "open"
			backlogItem["project_status"] = strings.TrimSpace(item.Status)
			backlogItem["needs_reconciliation"] = true
		}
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

// listGitHubRepositoryIssues reads every open issue for a linked repository.
// It goes through `gh api --paginate` so results are not truncated at 100
// entries. Pull requests are dropped because the REST issues endpoint returns
// them alongside real issues.
func listGitHubRepositoryIssues(ctx context.Context, cli githubCLI, repository string) ([]githubRepositoryIssue, error) {
	output, err := cli.Run(ctx,
		"api", "--paginate",
		"repos/"+repository+"/issues?state=open&per_page=100",
	)
	if err != nil {
		return nil, err
	}
	// --paginate emits one JSON array per page (or a single merged array on
	// newer gh); decode every array in order.
	decoder := json.NewDecoder(bytes.NewReader(output))
	var issues []githubRepositoryIssue
	for decoder.More() {
		var page []githubRepositoryIssue
		if err := decoder.Decode(&page); err != nil {
			return nil, fmt.Errorf("parse open issues for %s: %w", repository, err)
		}
		for _, issue := range page {
			if len(issue.PullRequest) > 0 {
				continue
			}
			issues = append(issues, issue)
		}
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

// listGitHubProjectItemsAll reads every item on the Project board via the
// GitHub GraphQL API. `gh project item-list` has no pagination flag and the
// API caps each page at 100 items, so we page manually through `gh api
// graphql` until the items connection reports hasNextPage false. The owner is
// resolved as either a user or an organization; whichever is non-null wins.
func listGitHubProjectItemsAll(ctx context.Context, cli githubCLI, cfg githubProjectConfig) ([]githubProjectItem, error) {
	const query = `query($owner: String!, $number: Int!, $cursor: String) {
  user(login: $owner) { ...projectItems }
  organization(login: $owner) { ...projectItems }
}
fragment projectItems on ProjectV2Owner {
  projectV2(number: $number) {
    items(first: 100, after: $cursor) {
      pageInfo { hasNextPage endCursor }
      nodes {
        id
        content {
          __typename
          ... on Issue {
            id body number title url state
            repository { nameWithOwner }
            labels(first: 50) { nodes { name } }
          }
          ... on PullRequest {
            id body number title url
            repository { nameWithOwner }
            labels(first: 50) { nodes { name } }
          }
          ... on DraftIssue {
            id body title
          }
        }
        status: fieldValueByName(name: "Status") {
          ... on ProjectV2ItemFieldSingleSelectValue { name }
          ... on ProjectV2ItemFieldTextValue { text }
        }
        factoryStage: fieldValueByName(name: "Factory Stage") {
          ... on ProjectV2ItemFieldSingleSelectValue { name }
          ... on ProjectV2ItemFieldTextValue { text }
        }
        priority: fieldValueByName(name: "Priority") {
          ... on ProjectV2ItemFieldSingleSelectValue { name }
          ... on ProjectV2ItemFieldTextValue { text }
        }
      }
    }
  }
}`

	var items []githubProjectItem
	cursor := ""
	for {
		args := []string{
			"api", "graphql",
			"-f", "query=" + query,
			"-f", "owner=" + cfg.Owner,
			"-F", "number=" + cfg.Number,
		}
		if cursor != "" {
			args = append(args, "-f", "cursor="+cursor)
		}
		output, err := cli.Run(ctx, args...)
		if err != nil {
			return nil, err
		}
		page, err := parseGitHubProjectItemsPage(output)
		if err != nil {
			return nil, fmt.Errorf("parse github project items: %w", err)
		}
		for _, node := range page.Nodes {
			items = append(items, node.toProjectItem())
		}
		if !page.PageInfo.HasNextPage {
			return items, nil
		}
		cursor = strings.TrimSpace(page.PageInfo.EndCursor)
		if cursor == "" {
			return nil, fmt.Errorf("github project items page reported more pages without an end cursor")
		}
	}
}

type githubProjectItemsPage struct {
	PageInfo struct {
		HasNextPage bool   `json:"hasNextPage"`
		EndCursor   string `json:"endCursor"`
	} `json:"pageInfo"`
	Nodes []githubProjectItemNode `json:"nodes"`
}

type githubProjectItemNode struct {
	ID      string `json:"id"`
	Content struct {
		Type       string `json:"__typename"`
		ID         string `json:"id"`
		Body       string `json:"body"`
		Number     int    `json:"number"`
		Title      string `json:"title"`
		URL        string `json:"url"`
		State      string `json:"state"`
		Repository struct {
			NameWithOwner string `json:"nameWithOwner"`
		} `json:"repository"`
		Labels struct {
			Nodes []githubRepositoryIssueLabel `json:"nodes"`
		} `json:"labels"`
	} `json:"content"`
	Status       githubProjectItemFieldValue `json:"status"`
	FactoryStage githubProjectItemFieldValue `json:"factoryStage"`
	Priority     githubProjectItemFieldValue `json:"priority"`
}

type githubProjectItemFieldValue struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

func (v githubProjectItemFieldValue) value() string {
	if strings.TrimSpace(v.Name) != "" {
		return strings.TrimSpace(v.Name)
	}
	return strings.TrimSpace(v.Text)
}

func (n githubProjectItemNode) toProjectItem() githubProjectItem {
	item := githubProjectItem{
		ID:           n.ID,
		Title:        n.Content.Title,
		Status:       n.Status.value(),
		FactoryStage: n.FactoryStage.value(),
		Priority:     n.Priority.value(),
		Repository:   n.Content.Repository.NameWithOwner,
		Content: githubProjectContent{
			ID:         n.Content.ID,
			Body:       n.Content.Body,
			Number:     n.Content.Number,
			Repository: n.Content.Repository.NameWithOwner,
			Title:      n.Content.Title,
			Type:       n.Content.Type,
			URL:        n.Content.URL,
			State:      n.Content.State,
		},
	}
	for _, label := range n.Content.Labels.Nodes {
		if name := strings.TrimSpace(label.Name); name != "" {
			item.Labels = append(item.Labels, name)
		}
	}
	return item
}

func parseGitHubProjectItemsPage(output []byte) (githubProjectItemsPage, error) {
	var page struct {
		Data struct {
			User         *githubProjectItemsOwner `json:"user"`
			Organization *githubProjectItemsOwner `json:"organization"`
		} `json:"data"`
	}
	if err := json.Unmarshal(output, &page); err != nil {
		return githubProjectItemsPage{}, err
	}
	owner := page.Data.User
	if owner == nil || owner.ProjectV2 == nil {
		owner = page.Data.Organization
	}
	if owner == nil || owner.ProjectV2 == nil {
		return githubProjectItemsPage{}, errors.New("github project not found for owner")
	}
	return owner.ProjectV2.Items, nil
}

type githubProjectItemsOwner struct {
	ProjectV2 *struct {
		Items githubProjectItemsPage `json:"items"`
	} `json:"projectV2"`
}
