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
	"net/url"
	"strconv"
	"strings"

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

type githubIssueReference struct {
	ID         string
	Repository string
	Number     int
}

const githubIssueStateBatchSize = 50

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

	items, err := listGitHubProjectItems(ctx, cli, cfg)
	if err != nil {
		var inventoryTruncated githubProjectInventoryTruncatedError
		if errors.As(err, &inventoryTruncated) {
			return err
		}
		if cacheAllowed {
			if cached, ok := readGitHubProjectSyncCache(cache); ok && withinGitHubProjectCacheFallbackAge(cache, cached) {
				if cached.ProjectRepositories != nil {
					writeGitHubProjectRepositoryCatalog(cache, cached.ProjectRepositories)
				}
				output, warnings, cacheErr := reconcileCachedGitHubProjectOutput(ctx, cli, cached.Output)
				reportGitHubSyncWarnings(warnings)
				if cacheErr != nil {
					return errors.Join(err, cacheErr)
				}
				_, writeErr := io.WriteString(out, output)
				return writeErr
			}
		}
		return err
	}

	projectRepositories := projectRepositoriesFromItems(items)
	writeGitHubProjectRepositoryCatalog(cache, projectRepositories)

	backlogItems, issueWarnings, verificationErr := githubRepositoryBacklogItems(ctx, cli, items, verifiedSettings, state)
	reportGitHubSyncWarnings(issueWarnings)
	if verificationErr != nil {
		return verificationErr
	}

	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	for _, item := range backlogItems {
		if err := encoder.Encode(item); err != nil {
			return err
		}
	}
	if cacheAllowed && githubProjectSyncWarningsAllowCache(issueWarnings) {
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
		ProjectionVersion int                   `json:"projection_version"`
		Project           githubProjectConfig   `json:"project"`
		Settings          githubrepo.Settings   `json:"settings"`
		State             githubrepo.IssueState `json:"state"`
	}{
		ProjectionVersion: 6,
		Project:           cfg,
		Settings:          settings,
		State:             state,
	})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func githubProjectSyncCacheFingerprint(scopeFingerprint, output string) string {
	sum := sha256.Sum256([]byte(scopeFingerprint + "\x00" + output))
	return hex.EncodeToString(sum[:])
}

type gitHubPullRequestOutOfScopeWarning struct {
	itemID string
}

func (warning gitHubPullRequestOutOfScopeWarning) Error() string {
	return fmt.Sprintf("skip project item %s because PullRequest project rows are out of scope", warning.itemID)
}

func githubProjectSyncWarningsAllowCache(warnings []error) bool {
	for _, warning := range warnings {
		var outOfScope gitHubPullRequestOutOfScopeWarning
		if !errors.As(warning, &outOfScope) {
			return false
		}
	}
	return true
}

func githubRepositoryBacklogItems(
	ctx context.Context,
	cli githubCLI,
	projectItems []githubProjectItem,
	settings githubrepo.Settings,
	state githubrepo.IssueState,
) ([]map[string]any, []error, error) {
	preferredIssueRows := preferredGitHubProjectIssueRows(projectItems)
	completed := make(map[string]struct{}, len(state.CompletedIssueIDs))
	for _, id := range state.CompletedIssueIDs {
		completed[id] = struct{}{}
	}
	references := make([]githubIssueReference, 0, len(projectItems))
	referenceSeen := make(map[string]struct{}, len(projectItems))
	invalidProjectItems := make(map[int]error)
	pullRequestProjectItems := make(map[int]struct{})
	preLookupWarnings := make([]error, 0)
	for itemIndex, item := range projectItems {
		if strings.TrimSpace(item.ID) == "" {
			invalidProjectItems[itemIndex] = errors.New("project item id is missing")
			preLookupWarnings = append(preLookupWarnings, fmt.Errorf("skip project item because its project item id is missing"))
			continue
		}
		if projectItemIsPullRequestBacked(item) {
			pullRequestProjectItems[itemIndex] = struct{}{}
			preLookupWarnings = append(preLookupWarnings, gitHubPullRequestOutOfScopeWarning{itemID: item.ID})
			continue
		}
		issueBacked := projectItemIsIssueBacked(item)
		if issueBacked {
			if err := validateProjectItemRepositoryConsistency(item); err != nil {
				invalidProjectItems[itemIndex] = err
				preLookupWarnings = append(preLookupWarnings, fmt.Errorf("skip project item %s because its issue reference is invalid: %w", item.ID, err))
				continue
			}
		}
		if githubrepo.IsProjectRepositoryExcluded(settings, repositoryName(item)) {
			continue
		}
		if !issueBacked {
			continue
		}
		id, err := projectItemRepositoryIssueID(item)
		if err != nil {
			invalidProjectItems[itemIndex] = err
			preLookupWarnings = append(preLookupWarnings, fmt.Errorf("skip project item %s because its issue reference is invalid: %w", item.ID, err))
			continue
		}
		if _, done := completed[id]; done {
			continue
		}
		if _, duplicate := referenceSeen[id]; duplicate {
			continue
		}
		referenceSeen[id] = struct{}{}
		references = append(references, githubIssueReference{
			ID:         id,
			Repository: repositoryName(item),
			Number:     item.Content.Number,
		})
	}
	upstreamStates, stateWarnings := lookupGitHubIssueStates(ctx, cli, references)
	seenIDs := make(map[string]struct{})
	seenIssueURLs := make(map[string]struct{})
	backlogItems := make([]map[string]any, 0, len(projectItems))
	warnings := append([]error{}, preLookupWarnings...)
	warnings = append(warnings, stateWarnings...)
	unconfirmedIssues := make([]string, 0)
	unconfirmedSeen := make(map[string]struct{})
	for itemIndex, item := range projectItems {
		if _, invalid := invalidProjectItems[itemIndex]; invalid {
			continue
		}
		if _, outOfScope := pullRequestProjectItems[itemIndex]; outOfScope {
			continue
		}
		repository := repositoryName(item)
		if githubrepo.IsProjectRepositoryExcluded(settings, repository) {
			continue
		}
		if projectItemIsIssueBacked(item) {
			issueID, err := projectItemRepositoryIssueID(item)
			if err != nil {
				warnings = append(warnings, fmt.Errorf("skip project item %s because its issue reference is invalid: %w", item.ID, err))
				continue
			}
			if _, done := completed[issueID]; done {
				continue
			}
			if winnerIndex, ok := preferredIssueRows[issueID]; !ok || winnerIndex != itemIndex {
				continue
			}
			upstreamState, known := upstreamStates[issueID]
			if !known {
				if _, reported := unconfirmedSeen[issueID]; !reported {
					unconfirmedSeen[issueID] = struct{}{}
					unconfirmedIssues = append(unconfirmedIssues, fmt.Sprintf("%s#%d", repository, item.Content.Number))
				}
				continue
			}
			if upstreamState != "OPEN" {
				continue
			}
			backlogItem := githubProjectBacklogItem(item)
			backlogItem["issue_state"] = upstreamState
			// A Done board row with an open upstream issue is a legacy orphan.
			if backlogItem["status"] == "done" {
				backlogItem["status"] = "open"
				backlogItem["project_status"] = strings.TrimSpace(item.Status)
				backlogItem["needs_reconciliation"] = true
			}
			if _, duplicate := seenIDs[issueID]; duplicate {
				continue
			}
			seenIDs[issueID] = struct{}{}
			backlogItems = append(backlogItems, backlogItem)
			if id, ok := backlogItem["id"].(string); ok {
				seenIDs[id] = struct{}{}
			}
			if issueURL, ok := backlogItem["issue_url"].(string); ok {
				seenIssueURLs[normalizeIssueURL(issueURL)] = struct{}{}
			}
			continue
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
	if len(unconfirmedIssues) > 0 {
		return backlogItems, warnings, fmt.Errorf(
			"upstream issue-state verification incomplete: %d project issue states unconfirmed (%s)",
			len(unconfirmedIssues),
			strings.Join(unconfirmedIssues, ", "),
		)
	}
	return backlogItems, warnings, nil
}

func preferredGitHubProjectIssueRows(projectItems []githubProjectItem) map[string]int {
	preferred := make(map[string]int)
	for itemIndex, item := range projectItems {
		if strings.TrimSpace(item.ID) == "" {
			continue
		}
		if !projectItemIsIssueBacked(item) {
			continue
		}
		issueID, err := projectItemRepositoryIssueID(item)
		if err != nil {
			continue
		}
		currentIndex, exists := preferred[issueID]
		if !exists || githubProjectItemPrecedenceLess(item, projectItems[currentIndex]) {
			preferred[issueID] = itemIndex
		}
	}
	return preferred
}

func githubProjectItemPrecedenceLess(candidate, current githubProjectItem) bool {
	return githubProjectItemPrecedenceKey(candidate) < githubProjectItemPrecedenceKey(current)
}

func githubProjectItemPrecedenceKey(item githubProjectItem) string {
	encoded, err := json.Marshal(item)
	if err != nil {
		encoded = nil
	}
	return item.ID + "\x00" + string(encoded)
}

func lookupGitHubIssueStates(
	ctx context.Context,
	cli githubCLI,
	references []githubIssueReference,
) (map[string]string, []error) {
	byRepository := make(map[string][]githubIssueReference)
	repositories := make([]string, 0)
	for _, reference := range references {
		if _, exists := byRepository[reference.Repository]; !exists {
			repositories = append(repositories, reference.Repository)
		}
		byRepository[reference.Repository] = append(byRepository[reference.Repository], reference)
	}

	states := make(map[string]string, len(references))
	var warnings []error
	for _, repository := range repositories {
		issues := byRepository[repository]
		for start := 0; start < len(issues); start += githubIssueStateBatchSize {
			end := min(start+githubIssueStateBatchSize, len(issues))
			batch := issues[start:end]
			query, aliases, err := githubIssueStateQuery(repository, batch)
			if err != nil {
				warnings = append(warnings, fmt.Errorf("skip project issues in %s after building state query: %w", repository, err))
				continue
			}
			output, runErr := cli.Run(ctx, "api", "graphql", "-f", "query="+query)
			if len(bytes.TrimSpace(output)) == 0 {
				if runErr != nil {
					warnings = append(warnings, fmt.Errorf("skip project issues in %s after upstream state lookup failed: %w", repository, runErr))
				} else {
					warnings = append(warnings, fmt.Errorf("skip project issues in %s because the upstream state response was empty", repository))
				}
				continue
			}

			var response struct {
				Data struct {
					Repository map[string]*struct {
						State string `json:"state"`
					} `json:"repository"`
				} `json:"data"`
				Errors []struct {
					Message string `json:"message"`
				} `json:"errors"`
			}
			if err := json.Unmarshal(output, &response); err != nil {
				if runErr != nil {
					warnings = append(warnings, fmt.Errorf("skip project issues in %s after upstream state lookup failed: %w", repository, runErr))
				} else {
					warnings = append(warnings, fmt.Errorf("skip project issues in %s after parsing upstream state response: %w", repository, err))
				}
				continue
			}
			if len(response.Errors) > 0 {
				warnings = append(warnings, fmt.Errorf("GitHub returned partial issue-state results for %s: %s", repository, response.Errors[0].Message))
			} else if runErr != nil {
				warnings = append(warnings, fmt.Errorf("GitHub issue-state lookup for %s exited after returning valid data: %w", repository, runErr))
			}
			for index, reference := range batch {
				result := response.Data.Repository[aliases[index]]
				if result == nil {
					warnings = append(warnings, fmt.Errorf("skip project issue %s#%d because its upstream state is unavailable", repository, reference.Number))
					continue
				}
				state := strings.ToUpper(strings.TrimSpace(result.State))
				if state != "OPEN" && state != "CLOSED" {
					warnings = append(warnings, fmt.Errorf("skip project issue %s#%d because GitHub returned an unknown state %q", repository, reference.Number, result.State))
					continue
				}
				states[reference.ID] = state
			}
		}
	}
	return states, warnings
}

func githubIssueStateQuery(repository string, references []githubIssueReference) (string, []string, error) {
	parts := strings.Split(repository, "/")
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return "", nil, fmt.Errorf("invalid repository name %q", repository)
	}
	owner, _ := json.Marshal(parts[0])
	name, _ := json.Marshal(parts[1])
	var query strings.Builder
	fmt.Fprintf(&query, "query { repository(owner: %s, name: %s) { ", owner, name)
	aliases := make([]string, len(references))
	for index, reference := range references {
		if reference.Number <= 0 {
			return "", nil, fmt.Errorf("invalid issue number %d", reference.Number)
		}
		aliases[index] = "issue" + strconv.Itoa(index)
		fmt.Fprintf(&query, "%s: issue(number: %d) { state } ", aliases[index], reference.Number)
	}
	query.WriteString("} }")
	return query.String(), aliases, nil
}

func reconcileCachedGitHubProjectOutput(ctx context.Context, cli githubCLI, output string) (string, []error, error) {
	type cachedLine struct {
		raw       string
		reference *githubIssueReference
	}

	lines := make([]cachedLine, 0)
	references := make([]githubIssueReference, 0)
	referenceSeen := make(map[string]struct{})
	var warnings []error
	var validationErrors []error
	for lineNumber, raw := range strings.Split(output, "\n") {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		canonical, reference, err := validateCachedGitHubProjectBacklogLine(raw)
		if err != nil {
			validationErrors = append(validationErrors, fmt.Errorf("malformed cached backlog line %d: %w", lineNumber+1, err))
			continue
		}
		if reference != nil {
			if _, duplicate := referenceSeen[reference.ID]; duplicate {
				validationErrors = append(validationErrors, fmt.Errorf("malformed cached backlog line %d duplicates cached issue %s#%d", lineNumber+1, reference.Repository, reference.Number))
			} else {
				referenceSeen[reference.ID] = struct{}{}
				references = append(references, *reference)
			}
		}
		lines = append(lines, cachedLine{raw: canonical, reference: reference})
	}
	if len(validationErrors) > 0 {
		return "", warnings, fmt.Errorf("cached backlog is invalid: %w", errors.Join(validationErrors...))
	}
	states, stateWarnings := lookupGitHubIssueStates(ctx, cli, references)
	warnings = append(warnings, stateWarnings...)

	var reconciled strings.Builder
	for _, line := range lines {
		if line.reference != nil {
			state, known := states[line.reference.ID]
			if !known || state != "OPEN" {
				continue
			}
		}
		reconciled.WriteString(line.raw)
		reconciled.WriteByte('\n')
	}
	if len(references) > 0 {
		unconfirmed := make([]string, 0)
		for _, reference := range references {
			if _, confirmed := states[reference.ID]; !confirmed {
				unconfirmed = append(unconfirmed, fmt.Sprintf("%s#%d", reference.Repository, reference.Number))
			}
		}
		if len(unconfirmed) > 0 {
			return "", warnings, fmt.Errorf(
				"cache fallback could not confirm %d cached issue upstream states (%s)",
				len(unconfirmed),
				strings.Join(unconfirmed, ", "),
			)
		}
	}
	return reconciled.String(), warnings, nil
}

type cachedGitHubBacklogItem struct {
	ID            string `json:"id"`
	ProjectItemID string `json:"project_item_id"`
	Repository    string `json:"repository"`
	RepositoryURL string `json:"repository_url"`
	IssueNumber   int    `json:"issue_number"`
	ContentType   string `json:"content_type"`
	IssueURL      string `json:"issue_url"`
	URL           string `json:"url"`
	Source        string `json:"source"`
}

func validateCachedGitHubProjectBacklogLine(raw string) (string, *githubIssueReference, error) {
	var object map[string]any
	if err := json.Unmarshal([]byte(raw), &object); err != nil || object == nil {
		if err == nil {
			err = errors.New("line is not a JSON object")
		}
		return "", nil, err
	}
	for _, key := range []string{"id", "project_item_id", "repository", "repository_url", "issue_number", "content_type", "issue_url", "url", "source"} {
		if value, present := object[key]; present && value == nil {
			return "", nil, fmt.Errorf("cached backlog field %s is null", key)
		}
	}
	var item cachedGitHubBacklogItem
	if err := json.Unmarshal([]byte(raw), &item); err != nil {
		return "", nil, err
	}
	if strings.TrimSpace(item.ID) == "" {
		if _, present := object["id"]; !present {
			return "", nil, errors.New("backlog item id is missing")
		}
		return "", nil, errors.New("backlog item id is empty")
	}

	contentType := strings.TrimSpace(item.ContentType)
	if strings.EqualFold(contentType, "PullRequest") {
		return "", nil, errors.New("cached PullRequest rows are outside the canonical backlog projection")
	}
	if strings.EqualFold(contentType, "Issue") {
		return validateCachedGitHubIssueBacklogLine(raw, object, item)
	}
	if _, present := object["issue_number"]; present {
		if contentType == "" {
			return "", nil, errors.New("cached issue is missing content_type")
		}
		return "", nil, fmt.Errorf("cached non-Issue row of type %q has issue_number", contentType)
	}
	if cachedBacklogLineHasIssueURL(item) {
		return "", nil, fmt.Errorf("cached non-Issue row of type %q has an issue URL", contentType)
	}
	if err := validateCachedGitHubNonIssueBacklogLine(object, item); err != nil {
		return "", nil, err
	}
	return raw, nil, nil
}

func validateCachedGitHubIssueBacklogLine(raw string, object map[string]any, item cachedGitHubBacklogItem) (string, *githubIssueReference, error) {
	if item.ContentType != "Issue" {
		return "", nil, fmt.Errorf("cached issue content_type %q is not canonical Issue", item.ContentType)
	}
	repository, err := githubrepo.NormalizeRepositoryName(item.Repository)
	if err != nil {
		return "", nil, fmt.Errorf("cached issue has invalid repository or number: %w", err)
	}
	if repository != item.Repository {
		return "", nil, fmt.Errorf("cached issue repository %q is not canonical %q", item.Repository, repository)
	}
	if item.IssueNumber <= 0 {
		return "", nil, fmt.Errorf("cached issue has invalid repository or number: issue number must be positive")
	}
	issueID, err := githubrepo.IssueID(repository, item.IssueNumber)
	if err != nil {
		return "", nil, fmt.Errorf("cached issue has invalid repository or number: %w", err)
	}
	projectIssueID := "gh-project-issue-" + strings.TrimPrefix(issueID, "gh-issue-")
	if item.ID != issueID && item.ID != projectIssueID {
		return "", nil, fmt.Errorf("cached issue ID %q is not canonical for %s#%d", item.ID, repository, item.IssueNumber)
	}
	if strings.TrimSpace(item.ProjectItemID) != "" && item.ID != projectIssueID {
		return "", nil, fmt.Errorf("cached Project issue row ID %q is not canonical for %s#%d", item.ID, repository, item.IssueNumber)
	}
	if item.ID == projectIssueID && strings.TrimSpace(item.ProjectItemID) == "" {
		return "", nil, errors.New("cached Project issue row is missing project_item_id")
	}
	if item.Source == "github-repository" && item.ID != issueID {
		return "", nil, fmt.Errorf("cached linked repository issue ID %q is not canonical for %s#%d", item.ID, repository, item.IssueNumber)
	}

	canonicalRepositoryURL := repositoryURL(repository)
	canonicalIssueURL := fmt.Sprintf("%s/issues/%d", canonicalRepositoryURL, item.IssueNumber)
	for _, rawURL := range []string{item.IssueURL, item.URL} {
		if strings.TrimSpace(rawURL) == "" {
			continue
		}
		if err := validateProjectItemIssueURL(rawURL, repository, item.IssueNumber); err != nil {
			return "", nil, fmt.Errorf("cached issue URL is inconsistent: %w", err)
		}
	}
	if item.RepositoryURL != "" && item.RepositoryURL != canonicalRepositoryURL {
		return "", nil, fmt.Errorf("cached issue repository_url %q does not match %q", item.RepositoryURL, canonicalRepositoryURL)
	}

	repaired := false
	if item.RepositoryURL != canonicalRepositoryURL {
		object["repository_url"] = canonicalRepositoryURL
		repaired = true
	}
	if item.IssueURL != canonicalIssueURL {
		object["issue_url"] = canonicalIssueURL
		repaired = true
	}
	if item.URL != canonicalIssueURL {
		object["url"] = canonicalIssueURL
		repaired = true
	}
	reference := &githubIssueReference{
		ID:         issueID,
		Repository: repository,
		Number:     item.IssueNumber,
	}
	if !repaired {
		return raw, reference, nil
	}
	canonical, err := json.Marshal(object)
	if err != nil {
		return "", nil, err
	}
	return string(canonical), reference, nil
}

func validateCachedGitHubNonIssueBacklogLine(object map[string]any, item cachedGitHubBacklogItem) error {
	contentType := strings.TrimSpace(item.ContentType)
	if contentType != "" && contentType != "DraftIssue" {
		return fmt.Errorf("cached non-Issue row type %q is outside the canonical backlog projection", item.ContentType)
	}
	if strings.HasPrefix(item.ID, "gh-issue-") || strings.HasPrefix(item.ID, "gh-project-issue-") {
		return fmt.Errorf("cached non-Issue row uses issue ID %q", item.ID)
	}
	projectItemID, ok := parseGitHubProjectItemBacklogID(item.ID)
	if !ok {
		return fmt.Errorf("cached non-Issue row ID %q is not a canonical lossless Project item ID", item.ID)
	}
	if strings.TrimSpace(item.ProjectItemID) == "" {
		return errors.New("cached non-Issue row is missing project_item_id")
	}
	if item.ProjectItemID != projectItemID {
		return fmt.Errorf("cached non-Issue row ID %q does not round-trip to project_item_id %q", item.ID, item.ProjectItemID)
	}
	if _, present := object["issue_url"]; present {
		return errors.New("cached non-Issue row has issue_url")
	}
	if _, present := object["url"]; present {
		return errors.New("cached non-Issue row has url")
	}
	if item.Repository != "" {
		repository, err := githubrepo.NormalizeRepositoryName(item.Repository)
		if err != nil {
			return fmt.Errorf("cached non-Issue row has invalid repository metadata: %w", err)
		}
		if repository != item.Repository {
			return fmt.Errorf("cached non-Issue row repository %q is not canonical %q", item.Repository, repository)
		}
		canonicalRepositoryURL := repositoryURL(repository)
		if item.RepositoryURL != "" && item.RepositoryURL != canonicalRepositoryURL {
			return fmt.Errorf("cached non-Issue row repository_url %q does not match %q", item.RepositoryURL, canonicalRepositoryURL)
		}
	} else if item.RepositoryURL != "" {
		return errors.New("cached non-Issue row has repository_url without repository")
	}
	return nil
}

func cachedBacklogLineHasIssueURL(item cachedGitHubBacklogItem) bool {
	for _, rawURL := range []string{item.IssueURL, item.URL} {
		if strings.Contains(strings.ToLower(strings.TrimSpace(rawURL)), "/issues/") {
			return true
		}
	}
	return false
}

func projectItemIsPullRequestBacked(item githubProjectItem) bool {
	contentType := strings.TrimSpace(item.Content.Type)
	if strings.EqualFold(contentType, "PullRequest") {
		return true
	}
	if strings.EqualFold(contentType, "Issue") {
		return false
	}
	return strings.Contains(strings.ToLower(strings.TrimSpace(item.Content.URL)), "/pull/")
}

func projectItemIsIssueBacked(item githubProjectItem) bool {
	contentType := strings.TrimSpace(item.Content.Type)
	if strings.EqualFold(contentType, "Issue") {
		return true
	}
	if strings.Contains(strings.ToLower(strings.TrimSpace(item.Content.URL)), "/issues/") {
		return true
	}
	if item.Content.Number <= 0 {
		return false
	}
	return contentType == "" && (strings.TrimSpace(item.Repository) != "" || strings.TrimSpace(item.Content.Repository) != "")
}

func projectItemRepositoryIssueID(item githubProjectItem) (string, error) {
	if err := validateProjectItemRepositoryConsistency(item); err != nil {
		return "", err
	}
	contentType := strings.TrimSpace(item.Content.Type)
	if contentType == "" {
		return "", errors.New("project issue content.type is missing")
	}
	if !strings.EqualFold(contentType, "Issue") {
		return "", fmt.Errorf("project issue content.type %q is not Issue", item.Content.Type)
	}
	if item.Content.Number <= 0 {
		return "", fmt.Errorf("project issue has invalid issue number %d", item.Content.Number)
	}
	repository := repositoryName(item)
	if repository == "" {
		return "", errors.New("project issue has no repository")
	}
	if rawURL := strings.TrimSpace(item.Content.URL); rawURL != "" {
		if err := validateProjectItemIssueURL(rawURL, repository, item.Content.Number); err != nil {
			return "", err
		}
	}
	return githubrepo.IssueID(repository, item.Content.Number)
}

func validateProjectItemIssueURL(rawURL, repository string, number int) error {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("project issue content.url is invalid: %w", err)
	}
	if !strings.EqualFold(parsed.Scheme, "https") || !strings.EqualFold(parsed.Host, "github.com") || parsed.User != nil {
		return fmt.Errorf("project issue content.url %q is not a github.com issue URL", rawURL)
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("project issue content.url %q has query or fragment components", rawURL)
	}
	path := strings.TrimSuffix(parsed.Path, "/")
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if len(parts) != 4 || parts[0] == "" || parts[1] == "" || parts[2] != "issues" {
		return fmt.Errorf("project issue content.url %q is not a github.com issue URL", rawURL)
	}
	issueNumber, err := strconv.Atoi(parts[3])
	if err != nil || issueNumber <= 0 {
		return fmt.Errorf("project issue content.url %q has invalid issue number %q", rawURL, parts[3])
	}
	urlRepository, err := githubrepo.NormalizeRepositoryName(parts[0] + "/" + parts[1])
	if err != nil {
		return fmt.Errorf("project issue content.url %q has invalid repository %q", rawURL, parts[0]+"/"+parts[1])
	}
	if urlRepository != repository || issueNumber != number {
		return fmt.Errorf(
			"project issue content.url %q does not match %s#%d",
			rawURL,
			repository,
			number,
		)
	}
	return nil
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
