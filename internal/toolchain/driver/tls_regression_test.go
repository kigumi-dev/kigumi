package driver_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"
)

const tlsTicketStoreRegressionSrc = `import sec from std/secret
import task from std/task
import tls from std/net/tls

fn psk() -> sec.SecretNat[4] {
    sec.SecretNat[4].fromLimbs([1, 2, 3, 4])
}

fn describe(r: Result[tls.StoredTicket?, tls.Error]) -> String {
    match r {
        Ok(value) -> match value {
            Some(_) -> "found"
            None -> "missing"
        }
        Err(_) -> "error"
    }
}

async fn check() -> Void! {
    let store = tls.TicketStore.new()
    let now: Int = 1000000
    let mut i: usize = 0
    for i < 1100 {
        store.insert(tls.StoredTicket {
            ticket: "ticket-${i}".toBytes()
            psk: psk()
            issuedAtMillis: now
            lifetimeMillis: 60000
            ageAdd: 0
            alpn: ""
            maxEarlyData: 0
            used: false
        })
        i = i + 1
    }
    let oldest = store.consume("ticket-0".toBytes(), now, false, 60000)
    let newest = store.consume("ticket-1099".toBytes(), now, false, 60000)
    let later = now + 120000
    store.insert(tls.StoredTicket {
        ticket: "fresh".toBytes()
        psk: psk()
        issuedAtMillis: later
        lifetimeMillis: 60000
        ageAdd: 0
        alpn: ""
        maxEarlyData: 0
        used: false
    })
    let stale = store.consume("ticket-1099".toBytes(), later, false, 60000)
    let fresh = store.consume("fresh".toBytes(), later, false, 60000)
    print "${describe(oldest)} ${describe(newest)} ${describe(stale)} ${describe(fresh)}"
    store.insert(tls.StoredTicket {
        ticket: "future".toBytes()
        psk: psk()
        issuedAtMillis: later + 1000
        lifetimeMillis: 60000
        ageAdd: 0
        alpn: ""
        maxEarlyData: 0
        used: false
    })
    store.insert(tls.StoredTicket {
        ticket: "older".toBytes()
        psk: psk()
        issuedAtMillis: later
        lifetimeMillis: 60000
        ageAdd: 0
        alpn: ""
        maxEarlyData: 0
        used: false
    })
    let future = store.consume("future".toBytes(), later + 1000, false, 60000)
    print "future=${describe(future)}"
}

task.currentThreadExecutor().runToCompletion(check())?
`

func TestTLSTicketStoreBoundedAndPruned(t *testing.T) {
	t.Parallel()
	if got, want := runKigumiProgram(t, tlsTicketStoreRegressionSrc), "missing found missing found\nfuture=found\n"; got != want {
		t.Fatalf("stdout %q, want %q", got, want)
	}
}

const tlsResumptionDisabledSrc = `import hex from std/encoding/hex
import net from std/net
import sec from std/secret
import task from std/task
import time from std/time
import tls from std/net/tls
import x509 from std/crypto/x509

const ROOT = "ROOTHEX"
const SERVER = "SERVERHEX"
const SERVER_KEY = "SERVERKEYHEX"
const NOW: Int = NOWMILLIS

fn secretOf(b: Bytes) -> sec.SecretBuffer {
    sec.SecretBuffer.fromBytes(b)
}

fn revealOwned(b: sec.SecretBuffer) -> Bytes {
    unsafe { b.declassify() }
}

fn dec(text: String) -> Bytes {
    hex.decode(text).expect("hex")
}

fn deterministicRandom(n: usize) -> Bytes! {
    Bytes.fill(0x7b, n)
}

fn serverConfig(store: tls.TicketStore, tickets: usize) -> tls.ServerConfig {
    let mut config = tls.ServerConfig.new(Array.of(dec(SERVER)), tls.ServerKey.EcP256(secretOf(dec(SERVER_KEY))), (k) => deterministicRandom(k))
    config.alpn = Array.of("http/1.1")
    config.now = time.fromUnixMillis(NOW)
    config.tickets = tickets
    config.ticketLifetime = time.Duration.millis(60000)
    config.store = Some(store.clone())
    config
}

fn clientConfig(ticket: tls.SessionTicket?) -> tls.Config {
    let anchor = (x509.parse(dec(ROOT))).expect("root parses")
    let mut config = tls.Config.new("localhost", Array.of(anchor), (k) => deterministicRandom(k))
    config.now = time.fromUnixMillis(NOW)
    config.session = ticket
    config
}

async fn serveOnce(mut listener: net.Listener, config: tls.ServerConfig) -> String {
    let pool = task.BlockingPool.new(1)
    let pending = match pool.run(() => listener.accept().unwrap()) {
        Ok(value) -> value
        Err(e) -> return "accept:${e.message()}"
    }
    let conn = await pending
    let mut session = match await tls.Server.handshake(conn, config) {
        Ok(value) -> value
        Err(e) -> return "handshake:${e.message()}"
    }
    let got = match await session.read(64) {
        Ok(value) -> value
        Err(e) -> {
            await session.close()
            return "read:${e.message()}"
        }
    }
    if (String.fromBytes(revealOwned(got)) || "") != "hello" {
        await session.close()
        return "request"
    }
    match await session.write(&secretOf("pong".toBytes())) {
        Ok(_) -> {}
        Err(e) -> {
            await session.close()
            return "write:${e.message()}"
        }
    }
    await session.close()
    "ok"
}

async fn connect(n: net.Net, port: Int, ticket: tls.SessionTicket?) -> tls.Session! {
    let pool = task.BlockingPool.new(1)
    let conn = await pool.run(() => n.connect("127.0.0.1", port).unwrap()).unwrap()
    let session = (await tls.Client.connect(conn, clientConfig(ticket)))?
    session
}

async fn run() -> Void! {
    let n = host.net()
    let store = tls.TicketStore.new()
    let pool = task.BlockingPool.new(1)
    let listener = await pool.run(() => n.listen("127.0.0.1", 0).unwrap()).unwrap()
    let port = listener.port()
    let running = task.spawn(serveOnce(listener, serverConfig(store.clone(), 1)))
    let mut first = (await connect(n, port, None))?
    (await first.write(&secretOf("hello".toBytes())))?
    let firstGot = (await first.read(64))?
    let firstReply = String.fromBytes(revealOwned(firstGot)) || ""
    let ticket = first.resumptionTicket()
    let hadTicket = match &ticket {
        Some(_) -> true
        None -> false
    }
    await first.close()
    let firstServer = await running

    let pool2 = task.BlockingPool.new(1)
    let listener2 = await pool2.run(() => n.listen("127.0.0.1", 0).unwrap()).unwrap()
    let port2 = listener2.port()
    let running2 = task.spawn(serveOnce(listener2, serverConfig(store.clone(), 0)))
    let mut second = (await connect(n, port2, ticket))?
    (await second.write(&secretOf("hello".toBytes())))?
    let secondGot = (await second.read(64))?
    let secondReply = String.fromBytes(revealOwned(secondGot)) || ""
    let resumed = second.resumed()
    let issued = match &second.resumptionTicket() {
        Some(_) -> true
        None -> false
    }
    await second.close()
    let secondServer = await running2
    print "first ${firstServer} ${firstReply} ticket ${hadTicket}; second ${secondServer} ${secondReply} resumed ${resumed} ticket-issued ${issued}"
}

task.currentThreadExecutor().runToCompletion(run())?
`

type tlsRegressionPKI struct {
	rootDER   []byte
	leafDER   []byte
	leafKey   []byte
	clientDER []byte
	clientKey []byte
	serverTLS tls.Certificate
}

func makeTLSRegressionPKI(t *testing.T) tlsRegressionPKI {
	t.Helper()
	now := time.Now()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTemplate := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "kigumi tls regression root"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leafTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTemplate, caTemplate, &leafKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(leafKey)
	if err != nil {
		t.Fatal(err)
	}
	serverTLS, err := tls.X509KeyPair(
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}),
	)
	if err != nil {
		t.Fatal(err)
	}
	scalar, err := scalarBytes(leafKey)
	if err != nil {
		t.Fatal(err)
	}

	clientKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	clientTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(3),
		Subject:      pkix.Name{CommonName: "client"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		DNSNames:     []string{"client"},
		ExtraExtensions: []pkix.Extension{{
			Id:    asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 55555, 1},
			Value: make([]byte, 20000),
		}},
	}
	clientDER, err := x509.CreateCertificate(rand.Reader, clientTemplate, caTemplate, &clientKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	clientScalar, err := scalarBytes(clientKey)
	if err != nil {
		t.Fatal(err)
	}
	return tlsRegressionPKI{
		rootDER:   caDER,
		leafDER:   leafDER,
		leafKey:   scalar,
		clientDER: clientDER,
		clientKey: clientScalar,
		serverTLS: serverTLS,
	}
}

func scalarBytes(key *ecdsa.PrivateKey) ([]byte, error) {
	out := make([]byte, 32)
	d := key.D.Bytes()
	if len(d) > len(out) {
		return nil, fmt.Errorf("private scalar is %d bytes", len(d))
	}
	copy(out[len(out)-len(d):], d)
	return out, nil
}

// TestTLSServerTicketsZeroDisablesResumptionWithStore: a configured store
// must not resume or issue tickets when ServerConfig.tickets is zero.
func TestTLSServerTicketsZeroDisablesResumptionWithStore(t *testing.T) {
	t.Parallel()
	pki := makeTLSRegressionPKI(t)
	src := strings.NewReplacer(
		"ROOTHEX", hex.EncodeToString(pki.rootDER),
		"SERVERHEX", hex.EncodeToString(pki.leafDER),
		"SERVERKEYHEX", hex.EncodeToString(pki.leafKey),
		"NOWMILLIS", fmt.Sprintf("%d", time.Now().UnixMilli()),
	).Replace(tlsResumptionDisabledSrc)
	got := runKigumiProgram(t, src)
	want := "first ok pong ticket true; second ok pong resumed false ticket-issued false\n"
	if got != want {
		t.Fatalf("stdout %q, want %q", got, want)
	}
}

const tlsClientHelloBoundarySrc = `import hex from std/encoding/hex
import net from std/net
import sec from std/secret
import task from std/task
import time from std/time
import tls from std/net/tls
import x509 from std/crypto/x509

const ROOT = "ROOTHEX"
const SERVER = "SERVERHEX"
const SERVER_KEY = "SERVERKEYHEX"
const NOW: Int = NOWMILLIS

fn secretOf(b: Bytes) -> sec.SecretBuffer {
    sec.SecretBuffer.fromBytes(b)
}

fn dec(text: String) -> Bytes {
    hex.decode(text).expect("hex")
}

fn deterministicRandom(n: usize) -> Bytes! {
    Bytes.fill(0x7b, n)
}

fn bigAlpn() -> Array[String] {
    let mut alpn = Array.empty[String]()
    alpn.push("http/1.1")
    let mut i: usize = 0
    for i < 68 {
        alpn.push("b".repeat(230))
        i = i + 1
    }
    alpn.push("c".repeat(240))
    alpn.push("d".repeat(255))
    alpn
}

async fn serveOnce(mut listener: net.Listener, config: tls.ServerConfig) -> String {
    let pool = task.BlockingPool.new(1)
    let pending = match pool.run(() => listener.accept().unwrap()) {
        Ok(value) -> value
        Err(e) -> return "accept:${e.message()}"
    }
    let conn = await pending
    let mut session = match await tls.Server.handshake(conn, config) {
        Ok(value) -> value
        Err(e) -> return "handshake:${e.message()}"
    }
    await session.close()
    "ok"
}

async fn run() -> Void! {
    let alpn = bigAlpn()
    let predicted = match tls.clientHello(Bytes.zeros(32), Bytes.zeros(32), Bytes.zeros(32), "localhost", alpn.clone()) {
        Ok(value) -> value
        Err(e) -> {
            print "predicted-error ${e.message()}"
            return
        }
    }
    let n = host.net()
    let mut serverConfig = tls.ServerConfig.new(Array.of(dec(SERVER)), tls.ServerKey.EcP256(secretOf(dec(SERVER_KEY))), (k) => deterministicRandom(k))
    serverConfig.alpn = Array.of("http/1.1")
    serverConfig.now = time.fromUnixMillis(NOW)
    serverConfig.maxHandshakeBytes = predicted.len() - 4
    let pool = task.BlockingPool.new(1)
    let listener = await pool.run(() => n.listen("127.0.0.1", 0).unwrap()).unwrap()
    let port = listener.port()
    let running = task.spawn(serveOnce(listener, serverConfig))
    let anchor = (x509.parse(dec(ROOT))).expect("root parses")
    let mut clientConfig = tls.Config.new("localhost", Array.of(anchor), (k) => deterministicRandom(k))
    clientConfig.alpn = alpn
    clientConfig.now = time.fromUnixMillis(NOW)
    let conn = await pool.run(() => n.connect("127.0.0.1", port).unwrap()).unwrap()
    let client = match await tls.Client.connect(conn, clientConfig) {
        Ok(value) -> {
            let mut session = value
            let text = "ready ${session.ready()} alpn ${session.alpn()}"
            await session.close()
            text
        }
        Err(e) -> "error:${e.message()}"
    }
    let server = await running
    print "predicted ${predicted.len()} client ${client} server ${server}"
}

task.currentThreadExecutor().runToCompletion(run())?
`

// TestTLSClientHelloFragmentsAtRecordBoundary: a maximum-size ClientHello
// split across plaintext records must not trip the handshake limit just
// because the first record includes the four-byte handshake header.
func TestTLSClientHelloFragmentsAtRecordBoundary(t *testing.T) {
	t.Parallel()
	pki := makeTLSRegressionPKI(t)
	src := strings.NewReplacer(
		"ROOTHEX", hex.EncodeToString(pki.rootDER),
		"SERVERHEX", hex.EncodeToString(pki.leafDER),
		"SERVERKEYHEX", hex.EncodeToString(pki.leafKey),
		"NOWMILLIS", fmt.Sprintf("%d", time.Now().UnixMilli()),
	).Replace(tlsClientHelloBoundarySrc)
	got := runKigumiProgram(t, src)
	want := "predicted 16386 client ready true alpn http/1.1 server ok\n"
	if got != want {
		t.Fatalf("stdout %q, want %q", got, want)
	}
}

const tlsLargeClientCertSrc = `import hex from std/encoding/hex
import task from std/task
import time from std/time
import tls from std/net/tls
import sec from std/secret
import x509 from std/crypto/x509

const ROOT = "ROOTHEX"
const CLIENT = "CLIENTHEX"
const CLIENT_KEY = "CLIENTKEYHEX"
const NOW: Int = NOWMILLIS
const PORT: Int = PORTNUM

fn secretOf(b: Bytes) -> sec.SecretBuffer {
    sec.SecretBuffer.fromBytes(b)
}

fn revealOwned(b: sec.SecretBuffer) -> Bytes {
    unsafe { b.declassify() }
}

fn dec(text: String) -> Bytes {
    hex.decode(text).expect("hex")
}

fn deterministicRandom(n: usize) -> Bytes! {
    Bytes.fill(0x7b, n)
}

async fn run() -> Void! {
    let anchor = (x509.parse(dec(ROOT))).expect("root parses")
    let mut config = tls.Config.new("localhost", Array.of(anchor), (k) => deterministicRandom(k))
    config.now = time.fromUnixMillis(NOW)
    config.clientCertificates = Array.of(dec(CLIENT))
    config.clientKey = Some(tls.ClientKey.EcP256(secretOf(dec(CLIENT_KEY))))
    let pool = task.BlockingPool.new(1)
    let conn = await pool.run(() => host.net().connect("127.0.0.1", PORT).unwrap()).unwrap()
    let mut session = match await tls.Client.connect(conn, config) {
        Ok(value) -> value
        Err(e) -> {
            print "connect-error ${e.message()}"
            return
        }
    }
    (await session.write(&secretOf("hello".toBytes())))?
    let got = (await session.read(64))?
    print "ok ${String.fromBytes(revealOwned(got)) || "?"} ready ${session.ready()}"
    await session.close()
}

task.currentThreadExecutor().runToCompletion(run())?
`

// TestTLSClientCertificateFragmentsLargeChain sends a client certificate
// larger than one record's plaintext cap to a standard-library TLS server;
// the encoded Certificate handshake message must span multiple records.
func TestTLSClientCertificateFragmentsLargeChain(t *testing.T) {
	t.Parallel()
	pki := makeTLSRegressionPKI(t)
	rootCert, err := x509.ParseCertificate(pki.rootDER)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(rootCert)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{pki.serverTLS},
		MinVersion:   tls.VersionTLS13,
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    pool,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				buf := make([]byte, 5)
				if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "hello" {
					return
				}
				_, _ = c.Write([]byte("pong"))
			}(conn)
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	src := strings.NewReplacer(
		"ROOTHEX", hex.EncodeToString(pki.rootDER),
		"CLIENTHEX", hex.EncodeToString(pki.clientDER),
		"CLIENTKEYHEX", hex.EncodeToString(pki.clientKey),
		"NOWMILLIS", fmt.Sprintf("%d", time.Now().UnixMilli()),
		"PORTNUM", fmt.Sprintf("%d", port),
	).Replace(tlsLargeClientCertSrc)
	got := runKigumiProgram(t, src)
	if want := "ok pong ready true\n"; got != want {
		t.Fatalf("stdout %q, want %q", got, want)
	}
}
