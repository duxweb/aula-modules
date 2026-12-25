package files

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/storage"
)

// ReadPublic reads a completed public system file or a legacy public disk
// reference. External URLs are never fetched and return (nil,false,nil).
func ReadPublic(ctx context.Context, kit *aula.Kit, ref string, limit int64) ([]byte, bool, error) {
	if kit == nil || kit.Storage() == nil {
		return nil, false, nil
	}
	u, err := url.Parse(strings.TrimSpace(ref))
	if err != nil {
		return nil, false, err
	}
	if u.IsAbs() || u.Host != "" || u.Path == "" || strings.HasPrefix(u.Path, "//") {
		return nil, false, nil
	}
	key := strings.TrimPrefix(u.Path, "/")
	name := storage.DiskPublic
	fromMetadata := false
	partitioned := kit.Partition(ctx) != ""
	switch {
	case strings.HasPrefix(key, "api/system/files/"):
		fromMetadata = true
		id, filename, found := strings.Cut(strings.TrimPrefix(key, "api/system/files/"), "/")
		if !found || id == "" || filename == "" || kit.DB() == nil {
			return nil, false, errors.New("invalid public file reference")
		}
		record, err := kit.DB().Use[model.UploadedFile]().Where("ID", id).Where("Completed", true).Where("Private", false).Where("Retired", false).First(ctx)
		if err != nil {
			return nil, false, err
		}
		if record == nil || record.Name != filename || record.Storage == storage.DiskPrivate {
			return nil, false, errors.New("public file not found")
		}
		name, key = record.Storage, record.Path
	case strings.HasPrefix(key, "admin/uploads/"):
		key = strings.TrimPrefix(key, "admin/uploads/")
	case strings.HasPrefix(key, "uploads/"):
		key = strings.TrimPrefix(key, "uploads/")
	default:
		if partitioned {
			return nil, false, errors.New("invalid public file reference")
		}
	}
	key, err = storage.CleanPath(key)
	if err != nil {
		return nil, false, err
	}
	if !fromMetadata && isBlockedPublicPrefix(key) {
		return nil, false, errors.New("invalid public file reference")
	}
	svc := service.StorageService{
		DB:                    kit.DB(),
		Registry:              kit.Storage(),
		Partition:             kit.Partition,
		AllowPrivateEndpoints: kit.Config() != nil && kit.Config().Get[bool]("app.system.allow_private_storage_endpoint"),
	}
	if kit.Setup() != nil {
		svc.Root = kit.Setup().Root()
	}
	disk, _, err := svc.Disk(ctx, name, false)
	if err != nil {
		return nil, false, err
	}
	reader, _, err := disk.Get(ctx, key)
	if err != nil {
		return nil, false, err
	}
	defer reader.Close()
	data, err := core.ReadAllLimit(reader, limit)
	return data, err == nil, err
}

func isBlockedPublicPrefix(key string) bool {
	lower := strings.ToLower(key)
	for _, prefix := range []string{"pending", "tenants", "partitions"} {
		if lower == prefix || strings.HasPrefix(lower, prefix+"/") {
			return true
		}
	}
	return false
}
