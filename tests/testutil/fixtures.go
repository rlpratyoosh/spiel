package testutil

import (
	"path/filepath"
	"runtime"
	"testing"

	"spiel/data"
	"spiel/internal/dataset"
)

func RepoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("failed to locate testutil path")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func LoadEmbeddedBundle(t *testing.T) *dataset.Bundle {
	t.Helper()
	b, err := dataset.LoadAll("", data.FS)
	if err != nil {
		t.Fatalf("load embedded dataset bundle: %v", err)
	}
	return b
}
