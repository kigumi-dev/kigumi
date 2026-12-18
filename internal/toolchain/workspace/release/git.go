package release

import (
	"fmt"
	"os/exec"
	"strings"
)

func (c *candidate) git(dir string, args ...string) (string, error) {
	g := c.opts.Git
	if g.Look == nil || g.Env == nil {
		return "", fmt.Errorf("release validation needs an explicit Git executable and environment")
	}
	tool, err := g.Look("git")
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(c.opts.Context, tool, args...)
	cmd.Dir = dir
	cmd.Env = append(append([]string{}, g.Env...), "GIT_OPTIONAL_LOCKS=0")
	cmd.Stderr = c.opts.Log
	data, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(data)), nil
}

func (c *candidate) remoteURL(logical string) string {
	if actual, ok := c.opts.Git.Transport[logical]; ok {
		return actual
	}
	return logical
}

func (c *candidate) publicRefs(url string) (map[string]string, error) {
	out, err := c.git("", "ls-remote", "--heads", "--tags", "--", c.remoteURL(url))
	if err != nil {
		return nil, &IncompleteError{Reason: "cannot inspect public refs: " + err.Error()}
	}
	refs := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		hash, ref, ok := strings.Cut(line, "\t")
		if ok {
			refs[ref] = hash
		}
	}
	return refs, nil
}

func isolatedGitEnv(env []string) []string {
	if env == nil {
		return nil
	}
	out := make([]string, 0, len(env))
	for _, setting := range env {
		name, _, _ := strings.Cut(setting, "=")
		switch strings.ToUpper(name) {
		case "GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE", "GIT_SHALLOW_FILE", "GIT_GRAFT_FILE":
			continue
		}
		out = append(out, setting)
	}
	return out
}
