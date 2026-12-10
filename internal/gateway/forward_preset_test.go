// Contract: mergePreset sets every fixed preset value over the downstream
// arguments, accepts missing or null arguments as an empty object, and
// rejects arguments that are no object.
// Defect: a merge that lets the downstream value win lets a client change a
// fixed parameter; a merge that fails on omitted arguments breaks presets
// that fix every parameter.
// No stronger existing test covers this: the API end-to-end preset test
// checks one override on a live call, not the argument shapes.
package gateway

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestMergePreset(t *testing.T) {
	// cases holds each downstream argument text with the expected merged object.
	cases := []struct {
		name    string
		in      string
		want    map[string]any
		wantErr bool
	}{
		{"omitted", "", map[string]any{"repo": "x"}, false},
		{"null", "null", map[string]any{"repo": "x"}, false},
		{"empty object", "{}", map[string]any{"repo": "x"}, false},
		{"other key stays", `{"q":"a"}`, map[string]any{"q": "a", "repo": "x"}, false},
		{"preset wins", `{"repo":"mine","q":"a"}`, map[string]any{"q": "a", "repo": "x"}, false},
		{"array", `[1]`, nil, true},
		{"string", `"s"`, nil, true},
	}
	// c holds one case.
	for _, c := range cases {
		out, err := mergePreset(json.RawMessage(c.in), map[string]any{"repo": "x"})
		if (err != nil) != c.wantErr {
			t.Errorf("%s: error = %v, want error %v", c.name, err, c.wantErr)
			continue
		}
		if c.wantErr {
			continue
		}
		// got holds the merged arguments.
		var got map[string]any
		if err := json.Unmarshal(out, &got); err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: merged = %s, want %v", c.name, out, c.want)
		}
	}
}
