package main

import (
	"encoding/json"
	"os"
	"testing"
)

func TestSearchableLanguageCatalogMatchesEngineValidation(t *testing.T) {
	data, err := os.ReadFile("../desktop/locales/languages.json")
	if err != nil {
		t.Fatal(err)
	}
	var labels map[string]string
	if err = json.Unmarshal(data, &labels); err != nil {
		t.Fatal(err)
	}
	if len(labels) != 58 {
		t.Fatalf("expected 58 unique language options, got %d", len(labels))
	}
	for code, nativeName := range labels {
		if nativeName == "" || !language.MatchString(code) {
			t.Fatalf("language picker and engine validation disagree on %q (%q)", code, nativeName)
		}
	}
}
