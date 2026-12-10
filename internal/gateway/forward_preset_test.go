// Contract: mergePreset sets every fixed preset value over the downstream
// arguments, accepts missing or null arguments as an empty object, rejects
// arguments that are no object, and keeps every digit of large integers in
// both the downstream and the preset values.
// Defect: a merge that lets the downstream value win lets a client change a
// fixed parameter; a merge that fails on omitted arguments breaks presets
// that fix every parameter; a float64 round trip changes integers above 2^53,
// so the upstream acts on the wrong object.
// No stronger existing test covers this: the API end-to-end preset test
// checks one override on a live call, not the argument shapes.
package gateway

import (
	"encoding/json"
	"testing"
)

func TestMergePreset(t *testing.T) {
	// preset holds the fixed values: a string and an integer above 2^53.
	preset := map[string]json.RawMessage{"repo": json.RawMessage(`"x"`), "owner": json.RawMessage(`9007199254740993`)}
	// cases holds each downstream argument text with the exact merged JSON.
	cases := []struct {
		name    string
		in      string
		want    string
		wantErr bool
	}{
		{"omitted", "", `{"owner":9007199254740993,"repo":"x"}`, false},
		{"null", "null", `{"owner":9007199254740993,"repo":"x"}`, false},
		{"empty object", "{}", `{"owner":9007199254740993,"repo":"x"}`, false},
		{"other key stays exact", `{"id":12345678901234567890}`, `{"id":12345678901234567890,"owner":9007199254740993,"repo":"x"}`, false},
		{"preset wins", `{"repo":"mine","owner":1}`, `{"owner":9007199254740993,"repo":"x"}`, false},
		{"array", `[1]`, "", true},
		{"string", `"s"`, "", true},
	}
	// c holds one case.
	for _, c := range cases {
		out, err := mergePreset(json.RawMessage(c.in), preset)
		if (err != nil) != c.wantErr {
			t.Errorf("%s: error = %v, want error %v", c.name, err, c.wantErr)
			continue
		}
		if !c.wantErr && string(out) != c.want {
			t.Errorf("%s: merged = %s, want %s", c.name, out, c.want)
		}
	}
}
