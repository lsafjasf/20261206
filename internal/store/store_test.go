package store

import (
	"path/filepath"
	"testing"
)

func TestAppendVersionKeepsHistory(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "e.json"))
	if err != nil {
		t.Fatal(err)
	}
	st.AppendVersion("a", "de-DE", "number", Version{Raw: "1", Localized: "1,00"})
	st.AppendVersion("a", "de-DE", "number", Version{Raw: "2", Localized: "2,00"})

	entry, ok := st.Get("a")
	if !ok || entry.Current != 2 || len(entry.Versions) != 2 {
		t.Fatalf("unexpected entry state: %+v", entry)
	}
	if v, _ := st.Latest("a"); v.Localized != "2,00" || v.Version != 2 {
		t.Fatalf("latest mismatch: %+v", v)
	}
	if entry.Versions[0].Localized != "1,00" {
		t.Fatal("historical version overwritten")
	}
}

func TestSaveReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "e.json")
	st, _ := Open(path)
	st.AppendVersion("b", "en-US", "currency", Version{Raw: "5", Localized: "$5.00", Manual: true})
	if err := st.Save(); err != nil {
		t.Fatal(err)
	}
	reloaded, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := reloaded.Get("b")
	if !ok || !entry.IsManualCurrent() {
		t.Fatalf("reload lost manual flag: %+v", entry)
	}
}

func TestMissingFileOpensEmpty(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "absent.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(st.All()) != 0 {
		t.Fatal("expected empty store")
	}
}
