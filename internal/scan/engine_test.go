package scan_test

import (
	"path/filepath"
	"testing"

	"deprecatedapi/internal/catalog"
	"deprecatedapi/internal/model"
	"deprecatedapi/internal/scan"
)

func TestUnknownArgumentNeverBecomesAutomatic(t *testing.T) {
	repositoryCatalog, err := catalog.Load(filepath.Join("..", "..", "mockdata", "repositories.json"))
	if err != nil {
		t.Fatal(err)
	}
	version, ok := repositoryCatalog.Version("go-sdk-v1.4.0")
	if !ok {
		t.Fatal("Go mock version missing")
	}
	symbol, ok := repositoryCatalog.Symbol(version.ID, "go-legacy-lookup")
	if !ok {
		t.Fatal("deprecated Go symbol missing")
	}
	suggestion := scan.Suggest(version, symbol, []model.CallArgument{
		{Name: "key", Value: "invoice"},
		{Name: "timeout_ms", Value: 3000},
	})
	if suggestion.Automatic {
		t.Fatal("unknown timeout_ms parameter was replaced automatically")
	}
	if len(suggestion.UnknownArguments) != 1 || suggestion.UnknownArguments[0] != "timeout_ms" {
		t.Fatalf("unknown arguments = %v", suggestion.UnknownArguments)
	}

	safe := scan.Suggest(version, symbol, []model.CallArgument{{Name: "key", Value: "invoice"}})
	if !safe.Automatic {
		t.Fatalf("known parameter mapping was rejected: %+v", safe)
	}
}

func TestUnknownNamedArgumentIsReported(t *testing.T) {
	repositoryCatalog, err := catalog.Load(filepath.Join("..", "..", "mockdata", "repositories.json"))
	if err != nil {
		t.Fatal(err)
	}
	version, _ := repositoryCatalog.Version("js-sdk-3.2.0")
	symbol, _ := repositoryCatalog.Symbol(version.ID, "js-legacy-request")
	suggestion := scan.Suggest(version, symbol, []model.CallArgument{
		{Name: "url", Value: "/v1/items"},
		{Name: "invented_option", Value: true},
	})
	if suggestion.Automatic {
		t.Fatal("unknown named argument was replaced automatically")
	}
	if len(suggestion.UnknownArguments) != 1 || suggestion.UnknownArguments[0] != "invented_option" {
		t.Fatalf("unknown arguments = %v", suggestion.UnknownArguments)
	}
}

func TestGroupIDUsesLanguageVersionAndBatch(t *testing.T) {
	base := scan.GroupID("go", "example.com/acme/sdk", "v1.4.0", "2026-11-A")
	if again := scan.GroupID("go", "example.com/acme/sdk", "v1.4.0", "2026-11-A"); base != again {
		t.Fatal("group id is not deterministic")
	}
	variants := []string{
		scan.GroupID("python", "example.com/acme/sdk", "v1.4.0", "2026-11-A"),
		scan.GroupID("go", "example.com/acme/sdk", "v1.5.0", "2026-11-A"),
		scan.GroupID("go", "example.com/acme/sdk", "v1.4.0", "2026-11-B"),
	}
	for _, variant := range variants {
		if variant == base {
			t.Fatal("a grouping dimension does not change the group id")
		}
	}
}
