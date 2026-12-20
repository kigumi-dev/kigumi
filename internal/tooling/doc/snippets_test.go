package doc

import (
	"strings"
	"testing"
)

func TestSnippetFenceBoundaries(t *testing.T) {
	pages := map[string]string{"example": "```kigumi\nfn signature()\n```\n\n````kigumi run\nprint \"```\"\n````\n```text stdout\n```\n```\n"}
	got, err := snippets(pages)
	if err != nil || len(got) != 1 || got[0].source != "print \"```\"\n" || got[0].output != "" {
		t.Fatalf("snippets: %#v, %v", got, err)
	}
	pages["example"] = "~~~kigumi run\nprint \"ok\"\n~~~\n~~~text stdout\nok\n~~~\n"
	got, err = snippets(pages)
	if err != nil || len(got) != 1 || got[0].output != "ok\n" {
		t.Fatalf("tilde snippets: %#v, %v", got, err)
	}
}

func TestSnippetRejectsMalformedAnnotations(t *testing.T) {
	for _, tc := range []struct{ name, text, want string }{
		{"unknown", "```kigumi rn\nprint \"ok\"\n```\n", "unknown snippet mode"},
		{"empty", "```kigumi compile\n```\n", "source is empty"},
		{"unclosed", "```kigumi compile\nfn f() {}\n", "not closed"},
		{"unclosed-tab", "```kigumi\tcompile\nfn f() {}\n", "not closed"},
		{"unclosed-output", "```kigumi run\nprint \"\"\n```\n```text stdout\n", "stdout fence is not closed"},
		{"code-missing", "```kigumi compile-fail\nfn f() {}\n```\n", "needs expected error codes"},
		{"code-invalid", "```kigumi compile-fail error\nfn f() {}\n```\n", "invalid error code"},
		{"output-missing", "```kigumi run\nprint \"ok\"\n```\n", "following `text stdout`"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := snippets(map[string]string{"example": tc.text})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("snippets error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestSnippetRequiresExactErrorSet(t *testing.T) {
	for _, tc := range []struct {
		found map[string]bool
		want  bool
	}{
		{map[string]bool{"E400": true}, true},
		{map[string]bool{}, false},
		{map[string]bool{"E100": true}, false},
		{map[string]bool{"E400": true, "E100": true}, false},
	} {
		if got := sameErrorCodes(tc.found, []string{"E400"}); got != tc.want {
			t.Fatalf("found %v: got %v, want %v", tc.found, got, tc.want)
		}
	}
}

func TestHTMLSnippetFenceRendering(t *testing.T) {
	text := "````kigumi run\nprint \"```\"\n// ```\n````\n~~~text stdout\n```\n~~~\n"
	page, _ := markdownPage(text, linkContext{}, nil, "")
	if strings.Count(page, "<pre><code") != 2 || !strings.Contains(page, `<span class="tok-lit">`) || !strings.Contains(page, "// ```") {
		t.Fatalf("snippet fences rendered incorrectly:\n%s", page)
	}
}

func TestSnippetFenceWhitespace(t *testing.T) {
	for _, ending := range []string{"\n", "\r\n", "\r"} {
		for indent := 0; indent <= 3; indent++ {
			pad := strings.Repeat(" ", indent)
			text := pad + "```kigumi run\n" + pad + "print \"ok\"\n" + pad + "```\n" +
				pad + "```text stdout\n" + pad + "ok\n" + pad + "```\n"
			text = strings.ReplaceAll(text, "\n", ending)
			got, err := snippets(map[string]string{"example": text})
			if err != nil || len(got) != 1 || got[0].source != "print \"ok\"\n" || got[0].output != "ok\n" {
				t.Fatalf("ending %q, indent %d: %#v, %v", ending, indent, got, err)
			}
			page, _ := markdownPage(text, linkContext{}, nil, "")
			if !strings.Contains(page, `class="language-kigumi"`) || strings.Contains(page, "\r") ||
				!strings.Contains(page, "<code class=\"language-text\">ok\n</code>") {
				t.Fatalf("ending %q, indent %d: %s", ending, indent, page)
			}
		}
	}
	blocks, err := codeFences("  ```text\n one\n    two\n\n  ```\n")
	if err != nil || len(blocks) != 1 || blocks[0].body != "one\n  two\n\n" {
		t.Fatalf("partially indented body: %#v, %v", blocks, err)
	}
}

func TestSnippetRejectsUnsupportedPlacement(t *testing.T) {
	for _, prefix := range []string{"    ", "\t", "> ", "- ", "1. ", "> - "} {
		_, err := snippets(map[string]string{"example": prefix + "```kigumi compile\nlet x = 1\n```\n"})
		if err == nil || !strings.Contains(err.Error(), "top-level fences") {
			t.Fatalf("prefix %q: %v", prefix, err)
		}
	}
	got, err := snippets(map[string]string{"example": "````text\n> ```kigumi compile\n````\n"})
	if err != nil || len(got) != 0 {
		t.Fatalf("display-only fence: %#v, %v", got, err)
	}
}
