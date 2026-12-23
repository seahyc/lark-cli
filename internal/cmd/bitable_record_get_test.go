package cmd

import (
	"encoding/json"
	"testing"
)

func TestFlattenField(t *testing.T) {
	for in, want := range map[string]string{
		`[{"type":"text","text":"Fix "},{"type":"url","text":"docs","link":"https://x"}]`: `"Fix docs (https://x)"`,
		`[{"id":"ou_1","name":"A","email":"a@x","avatar_url":"u"}]`:                       `[{"id":"ou_1","name":"A"}]`,
		`["a","b"]`:                    `["a","b"]`,
		`{"link_record_ids":["rec1"]}`: `{"link_record_ids":["rec1"]}`,
		`1700000000000`:                `1700000000000`,
		`[{"file_token":"t"}]`:         `[{"file_token":"t"}]`,
	} {
		var v any
		if err := json.Unmarshal([]byte(in), &v); err != nil {
			t.Fatal(err)
		}
		got, _ := json.Marshal(flattenField(v))
		var a, b any
		json.Unmarshal(got, &a)
		json.Unmarshal([]byte(want), &b)
		g, _ := json.Marshal(a)
		w, _ := json.Marshal(b)
		if string(g) != string(w) {
			t.Errorf("flattenField(%s) = %s, want %s", in, g, w)
		}
	}
}
