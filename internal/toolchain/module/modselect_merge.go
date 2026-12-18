package module

import "fmt"

func mergeRequire(max map[string]Require, by map[string]string, r Require, from string, localReplaced bool) error {
	key := r.Key()
	cur, ok := max[key]
	switch {
	case !ok:
		max[key], by[key] = r, from
	case r.Name != cur.Name:
		return fmt.Errorf("dependency key %s names both %s and %s; aliases must be unique across the graph", key, cur.Name, r.Name)
	case localReplaced && (r.Version == localVersion || cur.Version == localVersion):
		if cur.Version == localVersion {
			if cur.URL == "" && r.URL != "" {
				cur.URL = r.URL
				max[key] = cur
			}
			return nil
		}
		if r.URL == "" {
			r.URL = cur.URL
		}
		max[key], by[key] = r, from
	case localReplaced && (IsCommitHash(r.Version) || IsCommitHash(cur.Version)):
		return nil
	case r.Version == cur.Version:
		if r.Revision != nil && cur.Revision != nil && r.Revision.Commit != cur.Revision.Commit {
			return fmt.Errorf("dependency %s version %s resolves to both %s and %s", DescribeRequire(r), r.Version, cur.Revision.Commit, r.Revision.Commit)
		}
		if r.Revision != nil && cur.Revision != nil && resolvedRevisionID(r.Revision) < resolvedRevisionID(cur.Revision) {
			max[key], by[key] = r, from
			return nil
		}
		if cur.URL == "" {
			cur.URL = r.URL
			max[key] = cur
		}
	case CompareVersions(r.Version, cur.Version) == 0:
		// CacheDir keys off the literal tag, so build-metadata variants are not necessarily the same content.
		return fmt.Errorf("dependency %s is required at %s by %s and at %s by %s: same precedence but different tags", DescribeRequire(r), cur.Version, by[key], r.Version, from)
	default:
		newer, err := versionNewer(r, cur)
		if err != nil {
			return fmt.Errorf("dependency %s is required at %s by %s and at %s by %s: %w", DescribeRequire(r), cur.Version, by[key], r.Version, from, err)
		}
		if newer {
			if r.URL == "" {
				r.URL = cur.URL
			}
			max[key], by[key] = r, from
		}
	}
	return nil
}

// DescribeRequire names a dependency in a diagnostic, showing the alias when
// it differs from the real module name.
func DescribeRequire(r Require) string {
	if r.Alias != "" {
		return r.Name + " (alias " + r.Alias + ")"
	}
	return r.Name
}

func resolvedRevisionID(r *ResolvedRevision) string {
	return LockResolutionID(LockSourceID(r.Request.Source), r.Request.Version)
}
