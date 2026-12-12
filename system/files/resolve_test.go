package files

import (
	"context"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula/setup"
)

func TestLoadActiveStorageResolvesUploadSetting(t *testing.T) {
	ctx := context.Background()
	db, err := aula.OpenDatabase(ctx, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: "files.db"})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)

	if err := db.Register(model.Setting{}, model.Storage{}); err != nil {
		t.Fatalf("register storage tables: %v", err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatalf("sync storage tables: %v", err)
	}

	if _, err := db.Use[model.Storage]().Create(ctx, &model.Storage{
		Title:     "Qiniu",
		Name:      "qiniu",
		Driver:    "s3",
		URL:       "https://cdn.example.org",
		Bucket:    "media-test",
		Region:    "cn-east-1",
		Endpoint:  "https://s3.cn-east-1.qiniucs.com",
		Enabled:   true,
		AccessKey: "ak-test",
		SecretKey: "sk-test",
	}); err != nil {
		t.Fatalf("seed storage: %v", err)
	}
	if _, err := db.Use[model.Setting]().Create(ctx, &model.Setting{
		Key:   "system.upload",
		Value: `{"storage":"qiniu","mode":"backend"}`,
	}); err != nil {
		t.Fatalf("seed setting: %v", err)
	}

	st, err := ResolvePublicS3(ctx, db, "")
	if err != nil {
		t.Fatalf("LoadActiveStorage: %v", err)
	}
	if st.Name != "qiniu" || st.PublicBase != "https://cdn.example.org" {
		t.Fatalf("unexpected active storage: %+v", st)
	}
	if got := st.PublicURL("templates/abc.webp"); got != "https://cdn.example.org/templates/abc.webp" {
		t.Fatalf("PublicURL = %q", got)
	}
}
