//go:build linux

package driver_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const fsCloseErrSrc = `import fs from std/fs
import {Path} from std/path

extern(C) {
    fn kg_test_fclose_calls() -> i32
}

fn main() -> Void! {
    let files = host.files()
    let p = Path.fromString("close.txt")?

    let mut first = files.create(p)?
    _ = first.write("abc".toBytes())?
    match first.close() {
        Ok(_) -> print "first=ok"
        Err(e) -> print "first=err ${e.message()}"
    }

    let mut second = files.create(p)?
    _ = second.write("xy".toBytes())?
    match second.close() {
        Ok(_) -> print "second=ok"
        Err(e) -> print "second=err ${e.message()}"
    }

    print "calls=${unsafe { kg_test_fclose_calls() }}"
}
`

// fcloseStubC overrides fclose(3): the first close reports EIO without
// touching the real stream, and later closes delegate. The call counter
// proves File.drop does not close a handle that File.close already consumed,
// both when close fails and when it succeeds.
const fcloseStubC = `#define _GNU_SOURCE
#include <stdio.h>
#include <errno.h>
#include <dlfcn.h>

static int kg_test_fclose_calls_count = 0;

int fclose(FILE *f) {
    static int (*real_fclose)(FILE *) = 0;
    if (!real_fclose) real_fclose = dlsym(RTLD_NEXT, "fclose");
    kg_test_fclose_calls_count++;
    if (kg_test_fclose_calls_count == 1) {
        errno = EIO;
        return EOF;
    }
    return real_fclose(f);
}

int kg_test_fclose_calls(void) {
    return kg_test_fclose_calls_count;
}
`

// TestFileCloseReportsFcloseAndClosesOnce checks that File.close propagates
// an fclose failure (not just an fflush failure) and that the implicit drop
// after an explicit close never calls fclose again, on success or failure.
func TestFileCloseReportsFcloseAndClosesOnce(t *testing.T) {
	helper := filepath.Join(t.TempDir(), "fclose_stub.c")
	if err := os.WriteFile(helper, []byte(fcloseStubC), 0o644); err != nil {
		t.Fatal(err)
	}
	exe := buildProgram(t, fsCloseErrSrc, helper, "-ldl")
	cmd := exec.Command(exe)
	cmd.Dir = t.TempDir()
	var out, errOut strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		t.Fatalf("run: %v\nstderr: %s", err, errOut.String())
	}
	want := "first=err Input/output error\nsecond=ok\ncalls=2\n"
	if got := out.String(); got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
}
