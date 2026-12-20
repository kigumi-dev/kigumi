package zig

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"kigumi/internal/toolchain/zig/store"
)

// UnpinnedStoreHint names the store's versions, which an unpinned module never reads,
// and the pin that selects the newest; "" when the store is empty.
func UnpinnedStoreHint(storeRoot string) string {
	if storeRoot == "" {
		return ""
	}
	versions, err := store.List(storeRoot)
	if err != nil || len(versions) == 0 {
		return ""
	}
	slices.SortFunc(versions, compareVersions)
	them, one := "it", "it"
	if len(versions) > 1 {
		them, one = "them", "one"
	}
	return fmt.Sprintf("the managed store has zig %s, but this module has no Toolchain.zig pin so it does not use %s; add `Toolchain { zig: Zig { version: %q } }` to mod.kg to use %s",
		strings.Join(versions, ", "), them, versions[len(versions)-1], one)
}

func compareVersions(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		x, xerr := strconv.Atoi(as[i])
		y, yerr := strconv.Atoi(bs[i])
		c := cmp.Compare(as[i], bs[i])
		if xerr == nil && yerr == nil {
			c = cmp.Compare(x, y)
		}
		if c != 0 {
			return c
		}
	}
	return cmp.Compare(len(as), len(bs))
}
