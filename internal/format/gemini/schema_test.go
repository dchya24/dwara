package gemini

import (
	"encoding/json"
	"testing"
)

func TestCleanSchema(t *testing.T) {
	got, _ := json.Marshal(CleanSchema(json.RawMessage(`{"$schema":"x","type":"object","additionalProperties":false,
 "$defs":{"c":{"type":"string","minLength":1}},
 "properties":{"a":{"$ref":"#/$defs/c"},"b":{"anyOf":[{"type":"null"},{"type":"integer","format":"int64"}]},"d":{"type":["string","null"]},"e":{"const":3},"f":{"type":"array"}},
 "required":["a","gone"]}`)))
	want := `{"properties":{"a":{"type":"string"},"b":{"type":"integer"},"d":{"nullable":true,"type":"string"},"e":{"enum":["3"],"type":"string"},"f":{"items":{"type":"string"},"type":"array"}},"required":["a"],"type":"object"}`
	if string(got) != want {
		t.Fatalf("\n got %s\nwant %s", got, want)
	}
	if SanitizeName("1 bad/name") != "_1_bad_name" {
		t.Fatal(SanitizeName("1 bad/name"))
	}
}
