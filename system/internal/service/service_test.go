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
	input := contract.CreateAdminInput{Username: admin.Username, Password: "long-and-secure-password", Name: "changed"}
	recovered, err := svc.CreateFirstAdmin(ctx, input)
	if err != nil || recovered.ID != admin.ID || recovered.Name != admin.Name {
		t.Fatalf("recover committed account: %+v, %v", recovered, err)
	}
	for _, other := range []contract.CreateAdminInput{{Username: input.Username, Password: "wrong-password"}, {Username: "different", Password: input.Password}} {
		if _, err := svc.CreateFirstAdmin(ctx, other); err == nil {
			t.Fatal("recovered with different credentials")
		}
	}
	stored, err := db.Use[model.Administrator]().SelectHidden("PasswordHash").Get(ctx)
	if err != nil || len(stored) != 1 || stored[0].PasswordHash != admin.PasswordHash {
		t.Fatalf("retries changed account count or hash: count=%d, err=%v", len(stored), err)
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
