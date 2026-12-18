package driver_test

import (
	"bytes"
	"runtime"
	"testing"

	"kigumi/internal/toolchain/driver"
)

const shellArrayInterpolationSource = `import shell from std/shell

fn show(plan: &shell.Plan) {
    let stages = shell.stages(plan)
    print "stages=${stages.len()}"
    for stage in &stages {
        print "argc=${stage.argv.len()}"
        for arg in &stage.argv {
            print "[${arg}]"
        }
    }
}

fn next(counter: &mut Int) -> Array[String] {
    *counter += 1
    Array.of("call-${*counter}")
}

fn append(args: &mut Array[String]) -> String {
    args.push("later")
    "done"
}

let mut args = Array.of("a b", "", "*", ";", "$HOME", "日本語")
let plan = $"tool pre ${args} post"
args.push("changed")
show(&plan)
print "source=${args.len()}"
show(&$"tool ${Array.empty[String]()} tail")
show(&$"${Array.empty[String]()}")
let mut count = 0
show(&$"tool ${next(&mut count)} ${next(&mut count)}")
print "calls=${count}"
let scalar = "two words"
show(&$"tool \"${scalar}\" ${7} tail${scalar}")
let mut snapshot = Array.of("before")
show(&$"tool ${snapshot} ${append(&mut snapshot)}")
print "after=${snapshot.len()}"
let command = Array.of("printf", "%s|", "one two", "", "*")
let captured = ($"${command}" |> shell.capture(host.shell()))?
print String.fromBytes(captured.stdout)?
`

const shellArrayInterpolationWant = "stages=1\nargc=9\n[tool]\n[pre]\n[a b]\n[]\n[*]\n[;]\n[$HOME]\n[日本語]\n[post]\nsource=7\nstages=1\nargc=2\n[tool]\n[tail]\nstages=0\nstages=1\nargc=3\n[tool]\n[call-1]\n[call-2]\ncalls=2\nstages=1\nargc=4\n[tool]\n[two words]\n[7]\n[tailtwo words]\nstages=1\nargc=3\n[tool]\n[before]\n[done]\nafter=2\none two||*|\n"

func TestShellArrayInterpolation(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("uses POSIX printf and native shell")
	}
	m := loadShellParityModule(t, shellArrayInterpolationSource)
	t.Run("vm", func(t *testing.T) {
		var out, errOut bytes.Buffer
		code, err := driver.RunWith(m, driver.RunOptions{Cwd: t.TempDir()}, &out, &errOut, []string{"main/main.kg"})
		if err != nil || code != 0 {
			t.Fatalf("run: %v, exit %d\n%s", err, code, errOut.String())
		}
		if got := out.String(); got != shellArrayInterpolationWant {
			t.Errorf("stdout = %q, want %q", got, shellArrayInterpolationWant)
		}
	})
	t.Run("native", func(t *testing.T) {
		if got := runShellParityNative(t, m); got != shellArrayInterpolationWant {
			t.Errorf("stdout = %q, want %q", got, shellArrayInterpolationWant)
		}
	})
}
