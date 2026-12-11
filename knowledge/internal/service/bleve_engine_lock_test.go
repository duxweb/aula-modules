package service

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestLazyBleveEngineReturnsErrIndexLockedWhenContended(t *testing.T) {
	indexPath := filepath.Join(t.TempDir(), "bleve")
	first, err := OpenBleveEngine(indexPath)
	if err != nil {
		t.Fatalf("open first bleve index: %v", err)
	}
	t.Cleanup(func() { _ = first.Close() })

	second, err := NewLazyBleveEngine(indexPath)
	if err != nil {
		t.Fatalf("new lazy bleve engine: %v", err)
	}
	t.Cleanup(func() { _ = second.Close() })

	_, err = second.DocCount()
	if !errors.Is(err, ErrIndexLocked) {
		t.Fatalf("expected ErrIndexLocked when index is held by another engine, got: %v", err)
	}
}
