package cmsservice

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/runa/storage"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// The native image cell cannot attach the administrator's Authorization header.
// For a private upload on an authorized list row, supply a small raster thumbnail
// in the response. Ordinary media-library URLs go directly to the browser.
func (s *Service) listImage(ctx context.Context, raw string, row *model.Entry, field string) string {
	adminPrefix := "/api/admin/data/" + row.CollectionSlug + "/files/" + field + "/"
	publicPrefix := "/api/data/" + row.CollectionSlug + "/files/" + field + "/"
	prefix := ""
	switch {
	case strings.HasPrefix(raw, adminPrefix):
		prefix = adminPrefix
	case strings.HasPrefix(raw, publicPrefix):
		prefix = publicPrefix
	default:
		return raw
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	token := strings.TrimPrefix(parsed.Path, prefix)
	if !uploadToken.MatchString(token) || parsed.Query().Get("entry_id") != strconv.FormatUint(row.ID, 10) || !containsFile(row.Data[field], field, token) {
		return ""
	}
	ref := uploadRef{row.CollectionID, field, token}
	cache, err := s.Kit.Cache().Of[string]("")
	if err != nil {
		return ""
	}
	result, err := cache.Remember(ctx, "cms:thumbnail:"+ref.path(), time.Hour, func(ctx context.Context) (string, error) {
		disk, err := s.Kit.Storage().Of(storage.DiskPrivate)
		if err != nil {
			return "", err
		}
		file, _, err := disk.Get(ctx, ref.path())
		if err != nil {
			return "", err
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, MaxUploadBytes+1))
		if err != nil {
			return "", err
		}
		if int64(len(data)) > MaxUploadBytes {
			return "", nil
		}
		return imageThumbnail(data), nil
	})
	if err != nil {
		return ""
	}
	return result
}

func imageThumbnail(data []byte) string {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	// Limit decoded pixels, independently of the compressed file's byte limit.
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 24_000_000/cfg.Height {
		return ""
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return ""
	}
	const maxEdge = 72
	longest := max(cfg.Width, cfg.Height, maxEdge)
	w, h := max(1, cfg.Width*maxEdge/longest), max(1, cfg.Height*maxEdge/longest)
	thumb := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.ApproxBiLinear.Scale(thumb, thumb.Bounds(), src, src.Bounds(), draw.Src, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, thumb, &jpeg.Options{Quality: 75}); err != nil {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}
