package schema_test

import (
	"bytes"
	"strings"
	"testing"

	"kigumi/internal/backend/vm"
	"kigumi/internal/compiler/sem"
	"kigumi/internal/toolchain/contract/schema"
	"kigumi/internal/toolchain/driver"
)

const variantMetadataSrc = `import wire from std/json

type Event =
 | Idle { wire.name("idle") }
 | Data(Int) { wire.name("data\n\"\\\${literal}\u{1}") }
 | Named(value: Int) { wire.name("named") }

type Record = { event Event { wire.name("event_key") } }

let data = Event.Data(7)
let text = wire.encode(data)?
let back = wire.decode[Event](text)?
print "${back == Event.Data(7)}"
print wire.encode(Event.Idle)?
let named = wire.decode[Event](wire.encode(Event.Named(4))?)?
print "${named == Event.Named(4)}"
print wire.encode(Record { event: Event.Idle })?
let unknown = wire.decode[Event]("\"unknown\"")
print "${unknown is Err(_)}"
`

func TestBuildVariantMetadata(t *testing.T) {
	m, res := loadModule(t, variantMetadataSrc)
	mod, _ := schema.Build(m, res, schema.Options{})
	var event *schema.Declaration
	for _, decl := range mod.Declarations {
		if decl.Name == "Event" {
			event = decl
		}
	}
	if event == nil || len(event.Variants) != 3 {
		t.Fatalf("missing variants: %+v", event)
	}
	for _, v := range event.Variants {
		if len(v.Metadata) != 1 || v.Metadata[0].SchemaID != "std/json#fn:name" || v.Metadata[0].Name != "wire.name" {
			t.Fatalf("metadata: %+v", v)
		}
		for _, payload := range v.Payload {
			if len(payload.Metadata) != 0 {
				t.Fatalf("variant metadata leaked into payload: %+v", payload)
			}
		}
	}
	output, err := schema.ProjectJSON(mod)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := schema.DecodeModule(output)
	if err != nil {
		t.Fatal(err)
	}
	again, err := schema.ProjectJSON(decoded)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(output, again) {
		t.Fatal("metadata did not survive JSON round trip")
	}
}

func TestVariantMetadataJSONRoundTrip(t *testing.T) {
	m, _ := loadModule(t, variantMetadataSrc)
	analysis, err := driver.Analyze(m)
	if err != nil {
		t.Fatal(err)
	}
	if analysis.Res.HasErrors() {
		t.Fatal(analysis.Res.Render())
	}
	var stdout, stderr bytes.Buffer
	if _, err := vm.Run(analysis.Prog, vm.Options{}, &stdout, &stderr); err != nil {
		t.Fatalf("%v\n%s", err, stderr.String())
	}
	want := "true\n\"idle\"\ntrue\n{\"event_key\":\"idle\"}\ntrue\n"
	if stdout.String() != want {
		t.Fatalf("stdout %q, want %q", stdout.String(), want)
	}
}

func TestVariantMetadataDuplicateJSONTag(t *testing.T) {
	m, res := loadModule(t, `import json from std/json
type Event = A { json.name("same") } | B(Int) { json.name("same") }
`)
	_, byEntity := schema.Build(m, res, schema.Options{})
	for ent, decl := range byEntity {
		if decl.Name != "Event" {
			continue
		}
		for _, iface := range []string{"Encode", "Decode"} {
			if _, err := schema.GenerateDerive(res, sem.DeriveRequest{Decl: ent, Interface: iface}); err == nil || !strings.Contains(err.Error(), "share the JSON tag") {
				t.Fatalf("%s: %v", iface, err)
			}
		}
	}
}
