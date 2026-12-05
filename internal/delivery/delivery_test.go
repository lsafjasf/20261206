package delivery

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"covergrid/internal/domain"
)

func TestCanDeliver(t *testing.T) {
	cases := map[Role]bool{
		RoleReader:   false,
		RoleReviewer: true,
		RoleOwner:    true,
	}
	for role, want := range cases {
		if CanDeliver(role) != want {
			t.Fatalf("CanDeliver(%s) = %v, want %v", role, !want, want)
		}
	}
	if ParseRole("") != RoleReader || ParseRole("root") != RoleReader {
		t.Fatalf("unknown role must fall back to reader")
	}
}

func TestDeliverPermissionAndFileMode(t *testing.T) {
	dir := t.TempDir()
	d, err := New(dir)
	if err != nil {
		t.Fatalf("new deliverer: %v", err)
	}
	defer d.Close()

	payload := map[string]string{"schemaVersion": domain.SchemaVersion}

	denied, err := d.Deliver(RoleReader, "run-0001", domain.ArtifactSnapshot, payload)
	if !errors.Is(err, ErrPermissionDenied) || denied.Status != domain.DeliveryDenied {
		t.Fatalf("reader delivery should be denied: rec=%+v err=%v", denied, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ArtifactFileName("run-0001", domain.ArtifactSnapshot))); !os.IsNotExist(err) {
		t.Fatalf("denied delivery must not create a file")
	}

	rec, err := d.Deliver(RoleReviewer, "run-0001", domain.ArtifactSnapshot, payload)
	if err != nil || rec.Status != domain.DeliveryDelivered {
		t.Fatalf("reviewer delivery: rec=%+v err=%v", rec, err)
	}
	info, err := os.Stat(filepath.Join(dir, ArtifactFileName("run-0001", domain.ArtifactSnapshot)))
	if err != nil {
		t.Fatalf("stat artifact: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("artifact mode = %o, want 0600", info.Mode().Perm())
	}

	data, gotInfo, err := d.ReadArtifact(ArtifactFileName("run-0001", domain.ArtifactSnapshot))
	if err != nil || len(data) == 0 || gotInfo.Size() == 0 {
		t.Fatalf("read artifact: data=%d err=%v", len(data), err)
	}
}

func TestReadArtifactRejectsTraversal(t *testing.T) {
	d, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("new deliverer: %v", err)
	}
	defer d.Close()

	for _, name := range []string{"../state.json", "/etc/passwd", "a/b.json", ".."} {
		if _, _, err := d.ReadArtifact(name); err == nil {
			t.Fatalf("traversal name %q must be rejected", name)
		}
	}
	if _, _, err := d.ReadArtifact("missing.json"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing artifact should return ErrNotFound, got %v", err)
	}
}
