// Package files exposes the official system module's file services to application code.
package files

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/storage"
)

var ErrNoPublicS3 = errors.New("system: no enabled S3 disk with public URL")

// PublicDisk exposes the ready-to-use disk without returning driver credentials.
type PublicDisk struct {
	Name       string
	Disk       storage.Disk
	PublicBase string
	Prefix     string
}

func (d *PublicDisk) PublicURL(key string) string {
	if d == nil || d.PublicBase == "" {
		return ""
	}
	return ObjectURL(d.PublicBase, d.Prefix, key)
}

// ObjectURL escapes each path component separately.
func ObjectURL(base, prefix, key string) string {
	object := strings.TrimLeft(key, "/")
	if prefix = strings.Trim(prefix, "/"); prefix != "" {
		object = prefix + "/" + object
	}
	segments := strings.Split(object, "/")
	for i, s := range segments {
		segments[i] = url.PathEscape(s)
	}
	return strings.TrimRight(base, "/") + "/" + strings.Join(segments, "/")
}

// ResolvePublicS3 resolves an explicit destination or the configured upload
// destination. An empty name permits fallback to the first enabled public S3 disk.
func ResolvePublicS3(ctx context.Context, db *oro.DB, name string) (*PublicDisk, error) {
	if db == nil {
		return nil, ErrNoPublicS3
	}
	svc := service.StorageService{DB: db}
	name = strings.TrimSpace(name)
	if name == "" {
		cfg, err := svc.Settings(ctx)
		if err != nil {
			return nil, err
		}
		q := db.Use[model.Storage]().Select("Name").Where("Enabled", true).Where("Driver", "s3").Where(oro.Field("URL").NotEq(""))
		var item *model.Storage
		if cfg.Storage != "" && cfg.Storage != "public" {
			item, err = q.Where("Name", cfg.Storage).First(ctx)
			if err != nil {
				return nil, err
			}
		}
		if item == nil {
			item, err = q.OrderBy("ID").First(ctx)
			if err != nil {
				return nil, err
			}
		}
		if item == nil {
			return nil, ErrNoPublicS3
		}
		name = item.Name
	}
	if name == "public" {
		return nil, ErrNoPublicS3
	}
	row, err := db.Use[model.Storage]().Where("Name", name).Where("Enabled", true).Where("Driver", "s3").First(ctx)
	if err != nil {
		return nil, err
	}
	if row == nil || strings.TrimSpace(row.URL) == "" {
		return nil, ErrNoPublicS3
	}
	disk, err := svc.ConfiguredDisk(row)
	if err != nil {
		return nil, err
	}
	return &PublicDisk{Name: row.Name, Disk: disk, PublicBase: strings.TrimRight(strings.TrimSpace(row.URL), "/"), Prefix: strings.Trim(row.Prefix, "/")}, nil
}
