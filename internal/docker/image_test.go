// Contract: parsePullLine decodes the daemon NDJSON pull stream into
// progress updates and surfaces pull errors as Go errors.
// Defect: a missed error line would report a failed pull as success and
// start a missing image; a wrong byte count would corrupt UI progress. No
// stronger test covers this: integration tests pull rarely and never assert
// the parsed stream shape.
package docker

import (
	"errors"
	"testing"
)

// TestParsePullLine checks progress, error, and empty lines with literals.
func TestParsePullLine(t *testing.T) {
	// update holds the parsed progress update.
	update, report, err := parsePullLine([]byte(`{"id":"abc","status":"Downloading","progressDetail":{"current":10,"total":100}}`))
	if err != nil || !report {
		t.Fatalf("parsePullLine() = (%v, %v, %v), want update", update, report, err)
	}
	if update.ID != "abc" || update.Status != "Downloading" || update.Current != 10 || update.Total != 100 {
		t.Fatalf("parsePullLine() = %+v, want id/status/current/total", update)
	}
	// _, _, err holds the pull failure outcome.
	_, _, err = parsePullLine([]byte(`{"errorDetail":{"message":"x"},"error":"pull access denied"}`))
	if err == nil {
		t.Fatalf("parsePullLine() error = nil, want pull failure")
	}
	// _, report holds the empty-line outcome.
	_, report, err = parsePullLine([]byte(`{}`))
	if err != nil || report {
		t.Fatalf("parsePullLine({}) = (report=%v, err=%v), want skip", report, err)
	}
	// _, _, err holds the malformed JSON outcome.
	_, _, err = parsePullLine([]byte(`not json`))
	if err == nil || errors.Is(err, nil) {
		t.Fatalf("parsePullLine() error = %v, want JSON failure", err)
	}
}
