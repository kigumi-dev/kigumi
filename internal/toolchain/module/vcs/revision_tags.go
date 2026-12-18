package vcs

import (
	"sort"
	"strings"

	"kigumi/internal/toolchain/module"
)

type revisionTag struct {
	text    string
	version module.VersionTag
	commit  module.CommitID
}

func (t revisionTag) base() *module.RevisionBase {
	return &module.RevisionBase{Version: t.version.Version, Tag: t.text, Commit: t.commit}
}

func (g Git) revisionTags(dir, name, subdir, commit string) ([]revisionTag, error) {
	refs, err := g.run(dir, "for-each-ref", "--merged="+commit, "--format=%(refname)", "refs/tags/")
	if err != nil {
		return nil, err
	}
	prefix := "refs/tags/" + module.TagOf(subdir, "")
	var tags []revisionTag
	for _, ref := range strings.Split(refs, "\n") {
		text, ok := strings.CutPrefix(ref, prefix)
		if !ok || strings.Contains(text, "/") || module.CheckVersionForName(name, text) != nil {
			continue
		}
		request, err := module.ParseRequestVersion(text)
		if err != nil || request.Kind != module.RequestVersionTag {
			continue
		}
		hex, err := g.run(dir, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
		if err != nil {
			return nil, err
		}
		id, err := module.ParseFullCommitHex(hex)
		if err != nil {
			return nil, err
		}
		tags = append(tags, revisionTag{text, request.Tag, id})
	}
	sort.Slice(tags, func(i, j int) bool {
		if c := tags[i].version.Version.Compare(tags[j].version.Version); c != 0 {
			return c > 0
		}
		if (tags[i].version.Build == "") != (tags[j].version.Build == "") {
			return tags[i].version.Build == ""
		}
		return tags[i].text < tags[j].text
	})
	return tags, nil
}

func canonicalRevision(revision *module.ResolvedRevision, parsed module.ParsedRequestVersion, tags []revisionTag) error {
	switch parsed.Kind {
	case module.RequestVersionTag:
		if parsed.Tag.Build == "" {
			revision.Version = parsed.Tag.Version
			return nil
		}
		for _, tag := range tags {
			if tag.commit == revision.Commit && tag.version.Version.Equal(parsed.Tag.Version) && tag.version.Build == "" {
				revision.Version = tag.version.Version
				return nil
			}
		}
		revision.Base = &module.RevisionBase{Version: parsed.Tag.Version, Tag: parsed.Raw, Commit: revision.Commit}
	case module.RequestVersionCommit:
		for _, tag := range tags {
			if tag.commit == revision.Commit && tag.version.Build == "" {
				revision.Version = tag.version.Version
				return nil
			}
		}
		if len(tags) > 0 {
			revision.Base = tags[0].base()
		}
	case module.RequestVersionPseudo:
		revision.Version = parsed.Pseudo.Version
		revision.Origin = module.RevisionPseudo
		if parsed.Pseudo.Base != nil {
			for _, tag := range tags {
				if tag.version.Version.Equal(*parsed.Pseudo.Base) && (tag.commit != revision.Commit || tag.version.Build != "") {
					revision.Base = tag.base()
					break
				}
			}
		}
		return nil
	}
	var base *module.CanonicalVersion
	if revision.Base != nil {
		base = &revision.Base.Version
	}
	var err error
	revision.Version, err = module.NewPseudoVersion(revision.Request.Source.Name, base, revision.Time, revision.Commit)
	revision.Origin = module.RevisionPseudo
	return err
}
