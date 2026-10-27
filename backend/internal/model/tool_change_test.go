package model

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCatalogDiffCanonicalAndComplete(t *testing.T) {
	old, err := NormalizeCatalog([]CatalogTool{{Name: "x", Definition: json.RawMessage(`{"name":"x","inputSchema":{"type":"object","properties":{"a/b~c":{"default":9007199254740993}}},"description":"old"}`)}})
	if err != nil {
		t.Fatal(err)
	}
	same, err := NormalizeCatalog([]CatalogTool{{Name: "x", Definition: json.RawMessage(`{ "description":"old", "inputSchema":{"properties":{"a/b~c":{"default":9007199254740993}},"type":"object"},"name":"x" }`)}})
	if err != nil {
		t.Fatal(err)
	}
	if len(CatalogDiff(old, same)) != 0 {
		t.Fatal("formatting created false change")
	}
	if !strings.Contains(string(same[0].Definition), "9007199254740993") {
		t.Fatal("integer precision lost")
	}
	next, err := NormalizeCatalog([]CatalogTool{{Name: "x", Definition: json.RawMessage(`{"name":"x","inputSchema":{"type":"object","properties":{"a/b~c":{"default":null}}},"description":"new","annotations":{"readOnlyHint":true}}`)}, {Name: "new", Definition: json.RawMessage(`{"name":"new"}`)}})
	if err != nil {
		t.Fatal(err)
	}
	diff := CatalogDiff(old, next)
	a, u, r := ChangeCounts(diff)
	if a != 1 || u != 1 || r != 0 {
		t.Fatalf("counts %d %d %d", a, u, r)
	}
	fields := diff[1].Fields
	paths := map[string]FieldChange{}
	for _, f := range fields {
		paths[f.Path] = f
	}
	if len(paths) != 3 || string(paths["/inputSchema/properties/a~1b~0c/default"].After) != "null" {
		t.Fatalf("missing changes: %+v", fields)
	}
	if _, err := NormalizeCatalog(append(old, old...)); err == nil {
		t.Fatal("duplicate names accepted")
	}
}

func TestCanonicalJSONRejectsTrailingInput(t *testing.T) {
	for _, value := range []string{`{} {}`, `{} trailing`} {
		if _, err := CanonicalJSON([]byte(value)); err == nil {
			t.Fatalf("invalid definition accepted: %s", value)
		}
	}
}
