package driver_test

import (
	"strings"
	"testing"
)

// A receiver the callee writes in place travels by address when its owner is direct, and no call takes the content back or stores it afterwards.
func TestLentReceiverBuildsNoWriteBack(t *testing.T) {
	t.Parallel()
	ir := fixtureIR(t, fixturePath(t, "run/mut_self_lent_receiver"))
	for _, name := range []string{"main.viaArgs", "main.bumpTwice"} {
		body := functionBody(t, ir, name)
		if strings.Contains(body, "@rt_cell_init") && name == "main.viaArgs" {
			t.Errorf("%s hands its callee a cell although the receiver is a direct local:\n%s", name, body)
		}
		for _, banned := range []string{"@rt_cell_take", "@rt_setfield_swap", "@rt_setindex_swap"} {
			if strings.Contains(body, banned) {
				t.Errorf("%s still calls %s around a call that cannot replace its receiver", name, banned)
			}
		}
	}
	reset := functionBody(t, ir, "main.main")
	if !strings.Contains(reset, "@rt_cell_take") {
		t.Error("a call that replaces its receiver no longer takes the content back")
	}
}
