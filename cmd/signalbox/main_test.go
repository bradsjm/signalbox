// Contract: the openapi subcommand writes a parseable OpenAPI 3.1 document
// that lists the admin API paths, from a process that opens neither the store
// nor Docker. The web build generates its client from this output.
// Defect: a registration that needs a live dependency panics with nil
// dependencies, and a wrong base path or a missing operation breaks the
// generated client without a Go compile error.
// No stronger existing test covers this: the api tests serve the document
// over HTTP with real dependencies and never run registration with none.
package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestWriteOpenAPI_Document(t *testing.T) {
	// buf holds the subcommand output.
	var buf bytes.Buffer
	if err := writeOpenAPI(&buf); err != nil {
		t.Fatalf("writeOpenAPI() = %v", err)
	}
	// doc holds the parsed document.
	var doc struct {
		OpenAPI string                     `json:"openapi"`
		Paths   map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatalf("output is not JSON: %v", err)
	}
	if !strings.HasPrefix(doc.OpenAPI, "3.1.") {
		t.Fatalf("openapi = %q, want 3.1.x", doc.OpenAPI)
	}
	// p holds one required path.
	for _, p := range []string{"/servers", "/auth/login"} {
		if _, ok := doc.Paths[p]; !ok {
			t.Fatalf("paths lack %s", p)
		}
	}
}
