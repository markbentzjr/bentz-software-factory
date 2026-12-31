package githubrepo

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
)

type AccessVerifier interface {
	VerifyWriteAccess(ctx context.Context, repository string) (Repository, error)
}

type CommandRunner interface {
	Run(ctx context.Context, args ...string) ([]byte, error)
}

type GHVerifier struct {
	Runner CommandRunner
}

type ghCommandRunner struct{}

func (ghCommandRunner) Run(ctx context.Context, args ...string) ([]byte, error) {
	output, err := exec.CommandContext(ctx, "gh", args...).CombinedOutput()
	if err != nil {
		message := strings.TrimSpace(string(output))
		if message == "" {
			message = "no output"
		}
		return nil, fmt.Errorf("gh %s: %s: %w", strings.Join(args, " "), message, err)
	}
	return output, nil
}

func (v GHVerifier) VerifyWriteAccess(ctx context.Context, repository string) (Repository, error) {
	name, err := NormalizeRepositoryName(repository)
	if err != nil {
		return Repository{}, err
	}
	runner := v.Runner
	if runner == nil {
		runner = ghCommandRunner{}
	}
	output, err := runner.Run(
		ctx,
		"repo", "view", name,
		"--json", "nameWithOwner,viewerPermission",
	)
	if err != nil {
		return Repository{}, fmt.Errorf("verify GitHub access to %s: %w", name, err)
	}
	var response struct {
		NameWithOwner    string `json:"nameWithOwner"`
		ViewerPermission string `json:"viewerPermission"`
	}
	if err := json.Unmarshal(output, &response); err != nil {
		return Repository{}, fmt.Errorf("parse GitHub access for %s: %w", name, err)
	}
	canonicalName, err := NormalizeRepositoryName(response.NameWithOwner)
	if err != nil {
		return Repository{}, fmt.Errorf("GitHub did not return a valid repository name for %s", name)
	}
	permission := strings.ToUpper(strings.TrimSpace(response.ViewerPermission))
	if !HasWritePermission(permission) {
		return Repository{}, fmt.Errorf("%s requires WRITE, MAINTAIN, or ADMIN access; GitHub reported %s", canonicalName, permission)
	}
	return Repository{Name: canonicalName, Permission: permission}, nil
}
