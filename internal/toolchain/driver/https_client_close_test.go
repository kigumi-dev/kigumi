package driver_test

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"kigumi/internal/toolchain/driver"
)

// httpsClientProgram is a Kigumi program that gets url once and prints the
// status and body, or the client error, so a test can assert the outcome.
func httpsClientProgram(rootHex string, port int, timeoutMillis int, handshakeTimeoutMillis int) string {
	return fmt.Sprintf(`import hex from std/encoding/hex
import http from std/net/http
import task from std/task
import time from std/time
import x509 from std/crypto/x509

const ROOT = "%s"

fn random(n: usize) -> Bytes! {
    host.entropy().bytes(n)
}

async fn check() -> Void! {
    let root = (x509.parse(hex.decode(ROOT).expect("hex"))).expect("root")
    let mut c = http.TlsClient.new(host.net(), task.BlockingPool.new(1), Array.of(root), random)
    c.timeout = time.Duration.millis(%d)
    c.handshakeTimeout = time.Duration.millis(%d)
    let r = await c.get("https://localhost:%d/")
    match r {
        Ok(x) -> print "${x.status} [${String.fromBytes(x.body) || "?"}]"
        Err(e) -> print "err ${e.message()}"
    }
}

task.currentThreadExecutor().runToCompletion(check())?
`, rootHex, timeoutMillis, handshakeTimeoutMillis, port)
}

func runKigumiProgram(t *testing.T, src string) string {
	t.Helper()
	dir := t.TempDir()
	writeTestModule(t, dir, src)
	m, err := driver.LoadModule(dir, driver.LoadOptions{Compiler: testCompiler(), StdRoot: "../../../std", Entry: "main/main.kg"})
	if err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code, err := driver.RunWith(m, driver.RunOptions{Cwd: t.TempDir()}, &out, &errOut, []string{"main/main.kg"})
	if err != nil {
		t.Fatalf("vm run: %v\n%s", err, errOut.String())
	}
	if code != 0 {
		t.Fatalf("vm exit %d, stderr:\n%s", code, errOut.String())
	}
	return out.String()
}

// TestHTTPSClientCloseDelimitedResponse covers a close-delimited response whose
// peer drops the TCP transport without sending close_notify. The one-shot send
// must ask for the close, and the transport end must end the body rather than
// surface as a malformed response.
func TestHTTPSClientCloseDelimitedResponse(t *testing.T) {
	t.Parallel()
	root, leaf := testTLSChain(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		raw, err := ln.Accept()
		if err != nil {
			return
		}
		conn := tls.Server(raw, &tls.Config{Certificates: []tls.Certificate{leaf}, MinVersion: tls.VersionTLS13})
		br := bufio.NewReader(conn)
		askedClose := false
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				raw.Close()
				return
			}
			if line == "\r\n" {
				break
			}
			if strings.EqualFold(strings.TrimSpace(line), "Connection: close") {
				askedClose = true
			}
		}
		reply := "HTTP/1.1 200 OK\r\nContent-Length: 9\r\n\r\nno-close\n"
		if askedClose {
			reply = "HTTP/1.1 200 OK\r\nConnection: close\r\n\r\nclose-body"
		}
		conn.Write([]byte(reply))
		// Drop the transport without a close_notify alert.
		raw.Close()
	}()

	port := ln.Addr().(*net.TCPAddr).Port
	got := runKigumiProgram(t, httpsClientProgram(hex.EncodeToString(root), port, 30000, 30000))
	if want := "200 [close-body]\n"; got != want {
		t.Fatalf("stdout %q, want %q", got, want)
	}
}

// TestHTTPSClientHandshakeTimeout proves handshakeTimeoutMillis bounds the handshake: a
// peer that accepts TCP and never sends a ServerHello must not hang the client.
func TestHTTPSClientHandshakeTimeout(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var held = make(chan net.Conn, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		held <- c
	}()
	t.Cleanup(func() {
		select {
		case c := <-held:
			c.Close()
		default:
		}
	})

	root, _ := testTLSChain(t)
	port := ln.Addr().(*net.TCPAddr).Port
	src := httpsClientProgram(hex.EncodeToString(root), port, 30000, 300)
	dir := t.TempDir()
	writeTestModule(t, dir, src)
	m, err := driver.LoadModule(dir, driver.LoadOptions{Compiler: testCompiler(), StdRoot: "../../../std", Entry: "main/main.kg"})
	if err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	done := make(chan struct{})
	go func() {
		driver.RunWith(m, driver.RunOptions{Cwd: t.TempDir()}, &out, &errOut, []string{"main/main.kg"})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		t.Fatal("the client did not return after the handshake peer went silent")
	}
	if want := "err request timed out\n"; out.String() != want {
		t.Fatalf("stdout %q, want %q (stderr %q)", out.String(), want, errOut.String())
	}
}
