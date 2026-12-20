package plan_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	mirplan "kigumi/internal/compiler/mir/plan"
	"kigumi/internal/devkit/mirfixture"
)

func scaleSrc(groups int) string {
	var b strings.Builder
	b.WriteString(`type R = { mut a Int, b Int }
fn rd(x: R, k: Int) -> Int { x.a * 10 + k }
fn rda(x: [Int; 4], k: Int) -> Int { x[0] + k }
fn bump(c: &mut Int) -> Int { *c = *c + 1; *c }
fn body() -> Int {
    let mut r = R { a: 1, b: 0 }
    let mut z = [1; 4]
    let mut c = 0
    let mut t = 0
`)
	for i := range groups {
		fmt.Fprintf(&b, "    t = t + rd(r, bump(&mut c))\n    r.a = r.a + %d\n    t = t + rda(z, 1)\n    z[%d] = 7\n", i%3, i%4)
	}
	b.WriteString("    t\n}\nfn main() -> Void! {}\n")
	return b.String()
}

func planTime(t *testing.T, groups int) time.Duration {
	best := time.Duration(1<<62 - 1)
	for range 4 {
		prog := mirfixture.Built(t, scaleSrc(groups))
		start := time.Now()
		if err := mirplan.RC(prog); err != nil {
			t.Fatalf("plan-rc: %v", err)
		}
		best = min(best, time.Since(start))
	}
	return best
}

// Only the RC pass is timed: PlanDirect has its own growth, and a per-pair liveness rescan here turned cubic.
func TestPlanTimeGrowsGentlyWithBodySize(t *testing.T) {
	small, large := planTime(t, 400), planTime(t, 800)
	if ratio := float64(large) / float64(small); ratio > 3.5 {
		t.Errorf("planning 800 groups took %v, %.1fx the %v of 400 groups", large, ratio, small)
	}
}
