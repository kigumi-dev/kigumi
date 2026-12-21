package cheader

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
)

// formatVersion is folded into the cache key; bump it whenever Generate's
// or the manifest's shape changes, so an old entry never masks a new one.
const formatVersion = 15

// cacheKey hashes each closure member's stable relative path together with
// its content and entry state, so moving a checkout still hits while moving
// contents between files misses.
func cacheKey(closure []SourceFile, zigDigest string, argv []string, abi ABI) string {
	type member struct {
		id, sha string
		entry   bool
	}
	members := make([]member, len(closure))
	for i, f := range closure {
		id := f.Rel
		if id == "" {
			id = f.Path
		}
		members[i] = member{id: id, sha: f.Sha256, entry: f.Entry}
	}
	sort.Slice(members, func(i, j int) bool {
		if members[i].id != members[j].id {
			return members[i].id < members[j].id
		}
		if members[i].sha != members[j].sha {
			return members[i].sha < members[j].sha
		}
		return !members[i].entry && members[j].entry
	})
	h := sha256.New()
	fmt.Fprintf(h, "kigumi-cheader-v%d\x00%s\x00%v\x00%v\x00", formatVersion, zigDigest, argv, abi)
	for _, m := range members {
		fmt.Fprintf(h, "%s\x00%s\x00%t\x00", m.id, m.sha, m.entry)
	}
	return hex.EncodeToString(h.Sum(nil))
}
