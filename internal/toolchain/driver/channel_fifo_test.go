package driver_test

import (
	"testing"
	"time"
)

func TestChannelMultipleWakeFIFO(t *testing.T) {
	const src = `import sync from std/sync
import task from std/task

async fn sendOne(tx: sync.Sender[Int], v: Int) -> Int {
    match await tx.send(v) { Ok(_) -> v, Err(_) -> 0 }
}
async fn pause() { for i in 0..4 { await task.yieldNow() } }
async fn root() {
    let (tx, made) = sync.channel[Int](2)
    let mut rx = made
    _ = tx.trySend(1)
    _ = tx.trySend(2)
    let a = task.spawn(sendOne(tx, 10))
    let b = task.spawn(sendOne(tx, 11))
    await pause()
    _ = rx.tryRecv()
    _ = rx.tryRecv()
    _ = tx.trySend(98)
    _ = tx.trySend(99)
    await pause()
    print "${rx.tryRecv() || 0} ${rx.tryRecv() || 0}"
    await pause()
    print "${rx.tryRecv() || 0} ${rx.tryRecv() || 0}"
    print "${await a + await b}"
}
task.currentThreadExecutor().runToCompletion(root())
`
	const want = "98 99\n10 11\n21\n"
	for _, native := range []bool{false, true} {
		name := "VM"
		if native {
			name = "native"
		}
		t.Run(name, func(t *testing.T) {
			var got string
			if native {
				got = runGeneratedAOT(t, src, time.Minute)
			} else {
				got = runGeneratedVM(t, src, time.Minute)
			}
			if got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}
}
