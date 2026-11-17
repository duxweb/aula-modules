package secret

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestPersistentProjectKeyIsCreatedAndReused(t *testing.T) {
	t.Setenv("AULA_AI_ENCRYPTION_KEY", "")
	root := t.TempDir()
	first, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := first.Encrypt("test provider credential")
	if err != nil {
		t.Fatal(err)
	}
	second, err := Load(root)
	if err != nil || !bytes.Equal(first.Key, second.Key) {
		t.Fatalf("project key changed: %v", err)
	}
	opened, err := second.Decrypt(sealed)
	if err != nil || opened != "test provider credential" {
		t.Fatalf("decrypt=%q,%v", opened, err)
	}
	info, err := os.Stat(filepath.Join(root, "config", "ai.key"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("key permissions: %v,%v", info, err)
	}
}
