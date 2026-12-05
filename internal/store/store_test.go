package store

import (
	"errors"
	"testing"

	"deprecatedapi/internal/model"
)

func TestUpdateRollsBackOnError(t *testing.T) {
	persistence := New(t.TempDir())
	if err := persistence.Initialize(model.NewState()); err != nil {
		t.Fatal(err)
	}
	before := persistence.View()
	expected := errors.New("validation failed")
	err := persistence.Update(func(state *model.State) error {
		state.Groups["grp-1"] = model.Group{ID: "grp-1", MigrationStatus: model.StatusConfirmed}
		return expected
	})
	if !errors.Is(err, expected) {
		t.Fatalf("got %v, want validation error", err)
	}
	after := persistence.View()
	if len(after.Groups) != len(before.Groups) {
		t.Fatal("failed update changed persisted state")
	}
}
