package files

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/duxweb/runa/storage"
)

var (
	ErrUploadSize = errors.New("uploaded size does not match expected length")
	ErrUploadType = errors.New("uploaded image does not match expected content type")
)

// InlineImage reports which declared types are safe for inline display after sniffing.
func InlineImage(contentType string) bool {
	switch contentType {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return true
	}
	return false
}

// StreamUpload writes a new object with exact size validation and sniffs
// inline images before writing. Callers must supply a fresh, unique key and
// enforce their own file size policy. Failed uploads are removed.
func StreamUpload(ctx context.Context, disk storage.Disk, key string, size int64, contentType string, src io.Reader) error {
	if size < 0 || src == nil {
		return ErrUploadSize
	}
	if disk == nil {
		return errors.New("upload disk is required")
	}
	prefix, err := io.ReadAll(io.LimitReader(src, min(size, 512)))
	if err != nil {
		return errors.Join(ErrUploadSize, err)
	}
	if int64(len(prefix)) < min(size, 512) {
		return ErrUploadSize
	}
	if InlineImage(contentType) && http.DetectContentType(prefix) != contentType {
		return ErrUploadType
	}
	body := &io.LimitedReader{R: io.MultiReader(bytes.NewReader(prefix), src), N: size}
	err = disk.Put(ctx, key, body, storage.ContentType(contentType))
	if err == nil {
		if body.N != 0 {
			err = ErrUploadSize
		} else {
			var probe [1]byte
			if n, readErr := io.ReadFull(src, probe[:]); n != 0 || readErr != io.EOF {
				err = errors.Join(ErrUploadSize, readErr)
			}
		}
	}
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return errors.Join(err, disk.Delete(cleanup, key))
	}
	return nil
}
