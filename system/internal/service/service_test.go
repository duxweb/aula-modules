package service

import (
	"context"
	"strings"
	"testing"

	"github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/oro/driver/sqlite"
	"golang.org/x/crypto/bcrypt"
)

func TestFirstAdministratorCanAuthenticate(t *testing.T) {
	ctx := context.Background()
	db, err := oro.Open(oro.Config{Connections: map[string]oro.ConnectionConfig{"default": {Driver: sqlite.Open(":memory:")}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	if err := db.Register(model.Administrator{}, model.Role{}, model.Session{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	svc := &Service{DB: db}
	if _, err := svc.CreateFirstAdmin(ctx, contract.CreateAdminInput{Username: "admin", Password: "long-and-secure-password", Name: "Administrator"}); err != nil {
		t.Fatal(err)
	}
	admin, err := db.Use[model.Administrator]().SelectHidden("PasswordHash").Where("Username", "admin").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if admin == nil {
		t.Fatal("administrator was not stored")
	}
	if !admin.Enabled {
		t.Fatal("new administrator is disabled")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(admin.PasswordHash), []byte("long-and-secure-password")); err != nil {
		t.Fatalf("stored password hash does not match the password: %v", err)
	}
	result, err := svc.Login(ctx, "admin", "long-and-secure-password", false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Token == "" || result.User.Username != "admin" || len(result.Permissions) != 1 || result.Permissions[0] != "*" {
		t.Fatalf("login result = %#v", result)
	}
}

func TestHashPasswordLength(t *testing.T) {
	if _, err := HashPassword("12345"); err == nil {
		t.Fatal("expected error for 5-character ASCII password")
	}
	if _, err := HashPassword("密码123"); err == nil {
		t.Fatal("expected error for 5-character multi-byte password")
	}
	hash, err := HashPassword("123456")
	if err != nil {
		t.Fatalf("unexpected error for 6-character password: %v", err)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte("123456")); err != nil {
		t.Fatalf("stored password hash does not match 6-character password: %v", err)
	}
	if _, err := HashPassword(strings.Repeat("a", 73)); err == nil {
		t.Fatal("expected error for password exceeding 72 bytes")
	}
}
