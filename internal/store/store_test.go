package store_test

import (
	"path/filepath"
	"testing"

	"idemprecon/internal/model"
	"idemprecon/internal/store"
)

func TestMutatePersistsAndReloads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "state.json")
	st, err := store.New(path)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}

	err = st.Mutate(func(records map[string]*model.Record) error {
		records["k1"] = &model.Record{Key: "k1", Status: model.StatusSuccess, Attempts: 2}
		return nil
	})
	if err != nil {
		t.Fatalf("mutate: %v", err)
	}

	if _, err := st.Get("k1"); err != nil {
		t.Fatalf("get before reload: %v", err)
	}

	reloaded, err := store.New(path)
	if err != nil {
		t.Fatalf("reload store: %v", err)
	}
	rec, err := reloaded.Get("k1")
	if err != nil {
		t.Fatalf("get after reload: %v", err)
	}
	if rec.Status != model.StatusSuccess || rec.Attempts != 2 {
		t.Fatalf("unexpected record after reload: %+v", rec)
	}
}

func TestMutateAbortKeepsDiskUntouched(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	st, _ := store.New(path)
	boom := model.ErrFrozen

	err := st.Mutate(func(records map[string]*model.Record) error {
		records["ghost"] = &model.Record{Key: "ghost"}
		return boom
	})
	if err != boom {
		t.Fatalf("expected abort error, got %v", err)
	}
	if st.Has("ghost") {
		t.Fatal("aborted mutation must not remain in memory")
	}

	reloaded, _ := store.New(path)
	if reloaded.Has("ghost") {
		t.Fatal("aborted mutation must not be persisted")
	}
}

func TestGetMissingReturnsNotFound(t *testing.T) {
	st, _ := store.New(filepath.Join(t.TempDir(), "state.json"))
	if _, err := st.Get("missing"); err != model.ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}
