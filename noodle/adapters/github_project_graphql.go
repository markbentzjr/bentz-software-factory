package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// listGitHubProjectItemsAll reads every item on the Project board via the
// GitHub GraphQL API. `gh project item-list` has no pagination flag and the
// API caps each page at 100 items, so we page manually through `gh api
// graphql` until the items connection reports hasNextPage false. The owner is
// resolved through repositoryOwner with inline fragments because querying both
// user and organization makes gh exit nonzero for the type that does not exist.
func listGitHubProjectItemsAll(ctx context.Context, cli githubCLI, cfg githubProjectConfig) ([]githubProjectItem, error) {
	const query = `query($owner: String!, $number: Int!, $cursor: String) {
  repositoryOwner(login: $owner) {
    ... on User { ...projectItems }
    ... on Organization { ...projectItems }
  }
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
			if len(items) >= githubProjectInventoryLimit {
				return nil, githubProjectInventoryTruncatedError{limit: githubProjectInventoryLimit}
			}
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
			RepositoryOwner *githubProjectItemsOwner `json:"repositoryOwner"`
		} `json:"data"`
	}
	if err := json.Unmarshal(output, &page); err != nil {
		return githubProjectItemsPage{}, err
	}
	owner := page.Data.RepositoryOwner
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
