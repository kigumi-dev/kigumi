package sem_test

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"testing"

	"kigumi/internal/compiler/sem"
	"kigumi/internal/devkit/semfixture"
)

const stdAllocFreeList = "testdata/std_alloc_free_fns.txt"

func stdFnKey(r *sem.Result, id sem.EntityID) string {
	e := r.Entities[id]
	f := r.Tree(e.File).File
	return fmt.Sprintf("%s:%d:%s", f.Name, f.Line(r.Tree(e.File).Span(e.Node).Start), e.Name)
}

// Every std fn listed has a body that allocates nothing; the inferred summary must say so.
func TestStdAllocFreeFnsStayAllocFreeBySummary(t *testing.T) {
	res := sem.CheckWith(&sem.Module{Packages: semfixture.LoadStd(t, "../../../std")}, nil)
	if res.HasErrors() {
		t.Fatalf("std does not check:\n%s", res.Render())
	}
	byKey := map[string][]sem.EntityID{}
	for id := range res.Entities {
		e := res.Entities[id]
		if e.Kind == sem.EntFn && res.Fn(sem.EntityID(id)).Body != 0 {
			k := stdFnKey(res, sem.EntityID(id))
			byKey[k] = append(byKey[k], sem.EntityID(id))
		}
	}
	f, err := os.Open(stdAllocFreeList)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	n := 0
	for sc.Scan() {
		key := strings.TrimSpace(sc.Text())
		if key == "" {
			continue
		}
		n++
		ids := byKey[key]
		if len(ids) == 0 {
			t.Errorf("%s: no such fn (the list is stale or the file is platform-specific)", key)
			continue
		}
		for _, id := range ids {
			if !res.Summary(id).Noalloc {
				t.Errorf("%s: summary says it may allocate", key)
			}
		}
	}
	if n < 100 {
		t.Fatalf("only %d fns listed", n)
	}
}
