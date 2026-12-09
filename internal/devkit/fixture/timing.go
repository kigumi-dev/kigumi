package fixture

import "path/filepath"

var timingBound = map[string]bool{"blocking_pool_overlap.txtar": true}

// TimingBound reports a run fixture that asserts a wall-clock bound, which engine runners skip unless timing tests are on.
func TimingBound(path string) bool { return timingBound[filepath.Base(path)] }
