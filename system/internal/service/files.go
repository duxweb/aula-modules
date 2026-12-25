package service

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/storage"
)

const FileResource = "system.file"

var (
	ErrFileNotFound = errors.New("file not found")
	ErrFileInUse    = errors.New("file is referenced by a record")
	ErrFileName     = errors.New("a valid file name is required")
	errPrivateDisk  = errors.New("private file storage is unavailable")
)

type Files struct {
	kit  *aula.Kit
	root string
}

func NewFiles(kit *aula.Kit, root string) *Files {
	return &Files{kit: kit, root: filepath.Join(root, "storage", "system-private-files")}
}

func activePrivateFiles(query *oro.ModelQuery[model.UploadedFile]) *oro.ModelQuery[model.UploadedFile] {
	return query.Where("Private", true).Where("Storage", storage.DiskPrivate).Where("Completed", true).Where("Retired", false)
}

func FileLibraryQuery(query *oro.ModelQuery[model.UploadedFile]) *oro.ModelQuery[model.UploadedFile] {
	return activePrivateFiles(query).Where("Exclusive", false)
}

func FileName(value string) (string, error) {
	name := strings.TrimSpace(value)
	if name == "" || name == "." || name == ".." || len(name) > 255 || !utf8.ValidString(name) ||
		strings.ContainsAny(name, `/\`) || strings.ContainsFunc(name, unicode.IsControl) {
		return "", ErrFileName
	}
	return name, nil
}

func privateObjectKey(id string) string { return "objects/" + id }

func (files *Files) rootFor(ctx context.Context) string {
	part := files.kit.Partition(ctx)
	if part == "" {
		return files.root
	}
	return filepath.Join(files.root, "partitions", safePartitionDir(part))
}

func ensurePrivateDir(dir string, create bool) error {
	info, err := os.Lstat(dir)
	if os.IsNotExist(err) && create {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return errPrivateDisk
		}
		info, err = os.Lstat(dir)
	}
	if err != nil || !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return errPrivateDisk
	}
	return nil
}

func (files *Files) disk(ctx context.Context, create bool) (storage.Disk, error) {
	root := files.rootFor(ctx)
	if files.kit.Partition(ctx) != "" {
		for _, parent := range []string{files.root, filepath.Join(files.root, "partitions")} {
			if err := ensurePrivateDir(parent, create); err != nil {
				return nil, err
			}
		}
	}
	if err := ensurePrivateDir(root, create); err != nil {
		return nil, err
	}
	return storage.New(storage.Root(root)).Of(storage.DiskPrivate)
}

func (files *Files) Store(ctx context.Context, row *model.UploadedFile, data []byte, parent *FileParent) error {
	var access *FileFolderAccess
	if parent == nil {
		var err error
		access, err = files.Folders(ctx)
		if err != nil {
			return err
		}
		if err := access.Require(row.FolderID, true); err != nil {
			return err
		}
	} else {
		row.FolderID = 0
	}
	disk, err := files.disk(ctx, true)
	if err != nil {
		return err
	}
	row.Storage, row.Path = storage.DiskPrivate, privateObjectKey(row.ID)
	row.Private, row.Completed, row.Backend, row.Exclusive = true, true, true, parent != nil
	row.UploadedAt = time.Now().UnixMilli()
	db := files.kit.DB()
	if err := disk.Put(ctx, row.Path, bytes.NewReader(data), storage.ContentType(row.Type)); err != nil {
		return files.discardUnpublished(ctx, disk, row, errPrivateDisk)
	}
	write := func(tx *oro.DB) error {
		txCtx := oro.WithTx(ctx, tx)
		if err := files.kit.Events().Emit(txCtx, contract.EventFileCreating, contract.FileCreatingEvent{
			ID:        row.ID,
			Size:      row.Size,
			Completed: true,
		}); err != nil {
			return err
		}
		if _, err := tx.Use[model.UploadedFile]().Create(txCtx, row); err != nil {
			return err
		}
		if parent != nil {
			_, err := tx.Use[model.FileReference]().Create(txCtx, parent.reference(row.ID))
			return err
		}
		return nil
	}
	if parent == nil {
		err = files.withFoldersForWrite(ctx, access, []uint64{row.FolderID}, write)
	} else {
		err = db.Transaction(ctx, write)
	}
	if err != nil {
		return files.discardUnpublished(ctx, disk, row, err)
	}
	return nil
}

func (files *Files) discardUnpublished(ctx context.Context, disk storage.Disk, row *model.UploadedFile, cause error) error {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	// A failed commit response may still represent a successful commit.
	count, err := files.kit.DB().Use[model.UploadedFile]().UsePrimary().Where("ID", row.ID).Count(cleanup)
	if err != nil {
		return errors.Join(cause, err)
	}
	if count == 0 {
		if delErr := disk.Delete(cleanup, row.Path); delErr != nil {
			return errors.Join(cause, delErr)
		}
		return cause
	}
	return cause
}

func (files *Files) Library(ctx context.Context, id string, write bool) (*model.UploadedFile, error) {
	query, err := aula.ScopedQuery(files.kit, ctx, FileResource, FileLibraryQuery(files.kit.DB().Use[model.UploadedFile]()).Where("ID", id), write)
	if errors.Is(err, aula.ErrDataScopeDenied) {
		return nil, ErrFileNotFound
	}
	if err != nil {
		return nil, err
	}
	row, err := findFile(ctx, query)
	if err != nil {
		return nil, err
	}
	access, err := files.Folders(ctx)
	if err != nil {
		return nil, err
	}
	if err := access.Require(row.FolderID, write); err != nil {
		return nil, err
	}
	return row, nil
}

func findFile(ctx context.Context, query *oro.ModelQuery[model.UploadedFile]) (*model.UploadedFile, error) {
	row, err := query.First(ctx)
	if row == nil && err == nil {
		err = ErrFileNotFound
	}
	return row, err
}

func (files *Files) Rename(ctx context.Context, id, name string) (*model.UploadedFile, error) {
	return files.Edit(ctx, id, &name, nil)
}

func (files *Files) Edit(ctx context.Context, id string, name *string, folderID *uint64) (*model.UploadedFile, error) {
	row, err := files.Library(ctx, id, true)
	if err != nil {
		return nil, err
	}
	if name == nil && folderID == nil {
		return nil, ErrFileEdit
	}
	values := oro.Map{}
	if name != nil {
		value, err := FileName(*name)
		if err != nil {
			return nil, err
		}
		if value != row.Name {
			values["Name"] = value
		}
	}
	access, err := files.Folders(ctx)
	if err != nil {
		return nil, err
	}
	ids := []uint64{row.FolderID}
	if folderID != nil {
		ids = append(ids, *folderID)
		if err := access.Require(*folderID, true); err != nil {
			return nil, err
		}
		if *folderID != row.FolderID {
			values["FolderID"] = *folderID
		}
	}
	if len(values) == 0 {
		return row, nil
	}
	var changed int64
	err = files.withFoldersForWrite(ctx, access, ids, func(tx *oro.DB) error {
		var err error
		changed, err = activeFileAtOwnership(tx, row).Update(ctx, values)
		return err
	})
	if err != nil {
		return nil, err
	}
	if changed == 0 {
		return findFile(ctx, activeFileAtOwnership(files.kit.DB(), row).UsePrimary())
	}
	if value, ok := values["Name"]; ok {
		row.Name = value.(string)
	}
	if folderID != nil {
		row.FolderID = *folderID
	}
	return row, nil
}

func (files *Files) Archive(ctx context.Context, id string) error {
	row, err := files.Library(ctx, id, true)
	if err != nil {
		return err
	}
	return files.withActiveFileForWrite(ctx, row, func(tx *oro.DB, current *model.UploadedFile) error {
		count, err := tx.Use[model.FileReference]().Where("FileID", id).Count(ctx)
		if err != nil {
			return err
		}
		if count > 0 {
			return ErrFileInUse
		}
		return retireFile(ctx, tx, current)
	})
}

func retireFile(ctx context.Context, db *oro.DB, row *model.UploadedFile) error {
	changed, err := activeFileAtOwnership(db, row).Update(ctx, oro.Map{"Retired": true})
	if err == nil && changed == 0 {
		return ErrFileNotFound
	}
	return err
}

func activeFileAtOwnership(db *oro.DB, row *model.UploadedFile) *oro.ModelQuery[model.UploadedFile] {
	return activePrivateFiles(db.Use[model.UploadedFile]()).Where("ID", row.ID).Where("Exclusive", row.Exclusive).
		Where("OwnerID", row.OwnerID).Where("DepartmentID", row.DepartmentID).Where("FolderID", row.FolderID)
}

func (files *Files) withActiveFileForWrite(ctx context.Context, expected *model.UploadedFile, fn func(*oro.DB, *model.UploadedFile) error) error {
	return files.kit.DB().Transaction(ctx, func(tx *oro.DB) error {
		query := activeFileAtOwnership(tx, expected)
		// Take the write lock before reading references, including on SQLite.
		if _, err := query.SkipEvents().Update(ctx, oro.Map{"Retired": false}); err != nil {
			return err
		}
		row, err := findFile(ctx, query)
		if err != nil {
			return err
		}
		return fn(tx, row)
	})
}

func (files *Files) Open(ctx context.Context, row *model.UploadedFile) (io.ReadCloser, storage.FileInfo, error) {
	if _, err := hex.DecodeString(row.ID); err != nil || len(row.ID) != 32 || row.Path != privateObjectKey(row.ID) ||
		!row.Private || !row.Completed || row.Retired || row.Storage != storage.DiskPrivate {
		return nil, storage.FileInfo{}, ErrFileNotFound
	}
	disk, err := files.disk(ctx, false)
	if err != nil {
		return nil, storage.FileInfo{}, err
	}
	reader, info, err := disk.Get(ctx, row.Path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, storage.FileInfo{}, ErrFileNotFound
		}
		return nil, storage.FileInfo{}, errPrivateDisk
	}
	if info.Size != row.Size {
		_ = reader.Close()
		return nil, storage.FileInfo{}, ErrFileNotFound
	}
	return reader, info, nil
}
