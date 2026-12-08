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

func TestPackageEncryptDecryptUsesLoadedProjectKey(t *testing.T) {
	t.Setenv("AULA_AI_ENCRYPTION_KEY", "")
	root := t.TempDir()
	codec, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := Encrypt("package-level-secret")
	if err != nil {
		t.Fatalf("package Encrypt failed after Load(root): %v", err)
	}
	openedByCodec, err := codec.Decrypt(sealed)
	if err != nil || openedByCodec != "package-level-secret" {
		t.Fatalf("codec.Decrypt(Encrypt(...)) = %q, %v", openedByCodec, err)
	}
	sealedByCodec, err := codec.Encrypt("codec-level-secret")
	if err != nil {
		t.Fatal(err)
	}
	openedByPkg, err := Decrypt(sealedByCodec)
	if err != nil || openedByPkg != "codec-level-secret" {
		t.Fatalf("package Decrypt(codec.Encrypt(...)) = %q, %v", openedByPkg, err)
	}
}
