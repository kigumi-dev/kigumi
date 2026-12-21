package manager

import "testing"

func TestInvocationEmitterAndApplicationBoundaries(t *testing.T) {
	base := "/tmp"
	for _, name := range []string{"emit-schema", "emit-c-header"} {
		inv, err := parseInvocation([]string{"kigumi", name, "."}, base)
		if err != nil || inv.command != name || inv.unknown {
			t.Fatalf("emitter %s parsed as %+v, err=%v", name, inv, err)
		}
	}
	script := "/tmp/main.kg"
	for _, args := range [][]string{{"kigumi", script, "--help"}, {"kigumi", script, "--version"}, {"kigumi", script, "--offline"}} {
		inv, err := parseInvocation(args, base)
		if err != nil || inv.command != script || inv.help || inv.offline || inv.unknown {
			t.Errorf("script args %v parsed as %+v, err=%v", args, inv, err)
		}
	}
	inv, err := parseInvocation([]string{"kigumi", "run", "main.kg", "--", "--offline"}, base)
	if err != nil || inv.command != "run" || inv.offline {
		t.Errorf("run application --offline parsed as %+v, err=%v", inv, err)
	}
	inv, err = parseInvocation([]string{"kigumi", "check", "--offline", "."}, base)
	if err != nil || inv.command != "check" || !inv.offline {
		t.Errorf("check --offline parsed as %+v, err=%v", inv, err)
	}
}
