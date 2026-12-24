package sem_test

import (
	"testing"
)

func TestOpSummaryFutureBodyIsChargedAtTheBuildingCall(t *testing.T) {
	t.Parallel()
	r := checkOp(t, `
pub async fn body() -> Int {
    print "io in body"
    1
}

pub fn makeOnly() -> Future[Int] {
    body()
}

pub fn makeAndDrop() {
    let f = body()
}

let n = 1
`)
	for _, name := range []string{"makeOnly", "makeAndDrop"} {
		if f, _ := opFacts(r, name); !has(f, "perform I/O") {
			t.Errorf("%s builds the Future, and the body is charged there: %v", name, f)
		}
	}
}
