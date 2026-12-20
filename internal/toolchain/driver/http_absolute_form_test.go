package driver_test

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"os"
	"testing"
	"time"

	"kigumi/internal/toolchain/driver"
)

// TestRequestAbsoluteFormKeepsQuery: an absolute-form target with a query but
// no path has origin-form "/" plus that query.
func TestRequestAbsoluteFormKeepsQuery(t *testing.T) {
	t.Parallel()
	src := `import http from std/net/http
import task from std/task

async fn check() -> Void! {
    let a = http.Request.new("GET", "http://example.com?x=1")
    let b = http.Request.new("GET", "http://example.com")
    let c = http.Request.new("GET", "http://example.com/p?q=2")
    let d = http.Request.new("GET", "http://example.com?next=/foo")
    let e = http.Request.new("GET", "https://example.com?next=/foo")
    print "[${a.path}][${a.query}] [${b.path}][${b.query}] [${c.path}][${c.query}] [${d.path}][${d.query}] [${e.path}][${e.query}]"
}

task.currentThreadExecutor().runToCompletion(check())?
`
	if got, want := runKigumiProgram(t, src), "[/][x=1] [/][] [/p][q=2] [/][next=/foo] [/][next=/foo]\n"; got != want {
		t.Fatalf("stdout %q, want %q", got, want)
	}
}

const absoluteFormServerSrc = `import http from std/net/http
import net from std/net
import task from std/task

fn echo(req: http.Request) -> http.Response! {
    http.Response.ofText(200, "${req.path}|${req.query}|${req.header("Host") || ""}")
}

async fn watch(control: net.Listener, stop: http.Shutdown) -> Void! {
    let mut acceptor = control
    for true {
        if acceptor.pollAccept()? is Some(_) {
            stop.request()
            return
        }
        await task.yieldNow()
    }
}

async fn root(listener: net.Listener, control: net.Listener) -> Void! {
    let mut server = http.Server.new(echo, (line) => print "log: ${line}")
    let stop = http.Shutdown.new()
    let watcher = task.spawn(watch(control, stop.clone()))
    (await server.serve(listener, stop))?
    (await watcher)?
}

let n = host.net()
let listener = n.listen("127.0.0.1", 0)?
let control = n.listen("127.0.0.1", 0)?
print "ports ${listener.port()} ${control.port()}"
task.currentThreadExecutor().runToCompletion(root(listener, control))?
print "stopped"
`

// TestHttpServerAbsoluteFormAuthority: RFC 9112 3.2.2 says an origin server
// must take the host from an absolute-form target and ignore Host. The request
// also carries a query with no path, which stays part of the target.
func TestHttpServerAbsoluteFormAuthority(t *testing.T) {
	dir := t.TempDir()
	writeTestModule(t, dir, absoluteFormServerSrc)
	m, err := driver.LoadModule(dir, driver.LoadOptions{Compiler: testCompiler(), StdRoot: "../../../std", Entry: "main/main.kg"})
	if err != nil {
		t.Fatal(err)
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer pr.Close()
	var errOut bytes.Buffer
	done := make(chan struct{})
	go func() {
		driver.RunWith(m, driver.RunOptions{Cwd: t.TempDir()}, pw, &errOut, []string{"main/main.kg"})
		pw.Close()
		close(done)
	}()
	sc := bufio.NewScanner(pr)
	port, control := 0, 0
	for sc.Scan() {
		if _, err := fmt.Sscanf(sc.Text(), "ports %d %d", &port, &control); err == nil {
			break
		}
	}
	if port == 0 {
		t.Fatal("server did not report a port")
	}
	t.Cleanup(func() {
		if c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", control)); err == nil {
			c.Close()
		}
	})

	conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	fmt.Fprint(conn, "GET http://target.example:8080/a?b=1 HTTP/1.1\r\nHost: other.example\r\nConnection: close\r\n\r\n")
	reply, _ := io.ReadAll(conn)
	conn.Close()
	want := "/a|b=1|target.example:8080"
	if !bytes.Contains(reply, []byte(want)) {
		t.Errorf("response %q does not carry %q", reply, want)
	}
	conn, err = net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	fmt.Fprint(conn, "GET http://target.example:8080?next=/foo HTTP/1.1\r\nHost: other.example\r\nConnection: close\r\n\r\n")
	reply, _ = io.ReadAll(conn)
	conn.Close()
	want = "/|next=/foo|target.example:8080"
	if !bytes.Contains(reply, []byte(want)) {
		t.Errorf("response %q does not carry %q", reply, want)
	}

	stop, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", control))
	if err != nil {
		t.Fatal(err)
	}
	stop.Close()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("server did not stop")
	}
	if s := errOut.String(); bytes.Contains([]byte(s), []byte("error[")) {
		t.Errorf("server stderr: %s", s)
	}
}
