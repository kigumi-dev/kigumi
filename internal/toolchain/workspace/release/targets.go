package release

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"kigumi/internal/toolchain/module"
)

func (c *candidate) targets() error {
	if len(c.opts.Tags) == 0 {
		return fmt.Errorf("at least one --tag Member.path=version is required")
	}
	seen := map[string]bool{}
	seenRefs := map[string]bool{}
	for _, spec := range c.opts.Tags {
		path, version, ok := strings.Cut(spec, "=")
		if !ok || seen[path] {
			return fmt.Errorf("invalid or duplicate --tag %q; use Member.path=v0.1.0", spec)
		}
		seen[path] = true
		found := false
		for _, member := range c.members {
			if member.Path != path {
				continue
			}
			found = true
			if _, err := module.ParseVersionTag(version); err != nil {
				return err
			}
			if err := module.CheckVersionForName(member.Name, version); err != nil {
				return err
			}
			url, subdir, ok := module.RepoOf(module.Require{Name: member.Name, Version: version})
			if !ok {
				return fmt.Errorf("cannot derive a public repository for %s", member.Name)
			}
			actual, err := filepath.Rel(c.source, member.Directory)
			if err != nil {
				return err
			}
			if actual == "." {
				actual = ""
			}
			if filepath.ToSlash(actual) != subdir {
				return fmt.Errorf("module %s resolves to repository subdirectory %q, but its candidate directory is %q", member.Name, subdir, actual)
			}
			ref := "refs/tags/" + module.TagOf(subdir, version)
			if seenRefs[ref] {
				return fmt.Errorf("duplicate planned ref %s", ref)
			}
			seenRefs[ref] = true
			data, err := os.ReadFile(filepath.Join(member.Directory, module.ManifestName))
			if err != nil {
				return err
			}
			c.plan.Targets = append(c.plan.Targets, Target{Member: path, Name: member.Name, URL: url, Subdir: subdir, Version: version, Ref: ref, Manifest: module.LockBytesDigest(data)})
		}
		if !found {
			return fmt.Errorf("--tag member %q is not declared in the candidate workspace", path)
		}
	}
	sort.Slice(c.plan.Targets, func(i, j int) bool { return c.plan.Targets[i].Member < c.plan.Targets[j].Member })
	first := c.plan.Targets[0].URL
	for _, t := range c.plan.Targets {
		if t.URL != first {
			return fmt.Errorf("one candidate can validate only one logical repository; %s differs from %s", t.URL, first)
		}
	}
	return nil
}

func (c *candidate) installTags() error {
	url := c.plan.Targets[0].URL
	refs, err := c.publicRefs(url)
	if err != nil {
		return err
	}
	for i := range c.plan.Targets {
		t := &c.plan.Targets[i]
		prior := refs[t.Ref+"^{}"]
		if prior == "" {
			prior = refs[t.Ref]
		}
		t.Previous = prior
		if prior != "" && prior != c.opts.Candidate {
			return fmt.Errorf("planned tag %s already points to %s; moving an existing tag is forbidden", t.Ref, prior)
		}
	}
	if len(refs) > 0 {
		_, err = c.git(c.repo, "fetch", "--quiet", "--no-tags", "--", c.remoteURL(url), "refs/heads/*:refs/remotes/public/*", "refs/tags/*:refs/tags/*")
		if err != nil {
			return &IncompleteError{Reason: "cannot snapshot public refs: " + err.Error()}
		}
		if err := c.checkPublicSnapshot(refs); err != nil {
			return err
		}

	}
	for _, t := range c.plan.Targets {
		if t.Previous == "" {
			if _, err = c.git(c.repo, "update-ref", t.Ref, c.opts.Candidate); err != nil {
				return err
			}
		}
	}
	c.plan.Checks = append(c.plan.Checks, Check{Name: "public refs", Status: "passed", Command: []string{"git", "ls-remote", "--heads", "--tags", url}})
	return nil
}

func (c *candidate) checkPublicSnapshot(refs map[string]string) error {
	output, err := c.git(c.repo, "for-each-ref", "--format=%(objectname) %(refname)", "refs/tags/", "refs/remotes/public/")
	if err != nil {
		return err
	}
	actual := map[string]string{}
	for _, line := range strings.Split(output, "\n") {
		id, ref, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		if strings.HasPrefix(ref, "refs/remotes/public/") {
			ref = "refs/heads/" + strings.TrimPrefix(ref, "refs/remotes/public/")
		}
		actual[ref] = id
	}
	expected := 0
	for ref, want := range refs {
		if strings.HasSuffix(ref, "^{}") {
			continue
		}
		expected++
		if actual[ref] != want {
			return &IncompleteError{Reason: "public refs changed during validation; try again"}
		}
	}
	if len(actual) != expected {
		return &IncompleteError{Reason: "public refs changed during validation; try again"}
	}
	return nil
}
