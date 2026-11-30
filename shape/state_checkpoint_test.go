package shape

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStateCheckpointPreservesPreviousOnEncodingFailure(t *testing.T) {
	dir := t.TempDir()
	original := &state{Request: "request", Rounds: []map[string]any{}}
	if err := saveState(dir, original); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "state.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("checkpoint mode = %o", info.Mode().Perm())
	}
	invalid := &state{Origin: map[string]any{"invalid": make(chan int)}}
	if err := saveState(dir, invalid); err == nil {
		t.Fatal("expected encoding failure")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("previous checkpoint changed")
	}
}
