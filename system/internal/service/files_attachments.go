package service

import (
	"context"
	"errors"
	"sort"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
)

type FileParent struct {
	Resource string
	ID       uint64
}

func (parent FileParent) refs(db *oro.DB) *oro.ModelQuery[model.FileReference] {
	return db.Use[model.FileReference]().Where("ParentResource", parent.Resource).Where("ParentID", parent.ID)
}

func (parent FileParent) reference(id string) *model.FileReference {
	return &model.FileReference{FileID: id, ParentResource: parent.Resource, ParentID: parent.ID}
}

func (files *Files) attached(parent FileParent) *oro.ModelQuery[model.UploadedFile] {
	db := files.kit.DB()
	return activePrivateFiles(db.Use[model.UploadedFile]()).WhereIn("ID", oro.Query(parent.refs(db).Select("FileID")))
}

func (files *Files) Attachments(ctx context.Context, parent FileParent, includeLibrary bool) ([]*model.UploadedFile, error) {
	query := files.attached(parent)
	rows, err := query.Where("Exclusive", true).Get(ctx)
	if err != nil {
		return nil, err
	}
	if includeLibrary {
		library, err := aula.ScopedQuery(files.kit, ctx, FileResource, query.Where("Exclusive", false), false)
		if err != nil && !errors.Is(err, aula.ErrDataScopeDenied) {
			return nil, err
		}
		if library != nil {
			access, err := files.Folders(ctx)
			if err != nil {
				return nil, err
			}
			reused, err := access.Filter(library).Get(ctx)
			if err != nil {
				return nil, err
			}
			rows = append(rows, reused...)
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].UploadedAt != rows[j].UploadedAt {
			return rows[i].UploadedAt > rows[j].UploadedAt
		}
		return rows[i].ID > rows[j].ID
	})
	return rows, nil
}

func (files *Files) Attachment(ctx context.Context, parent FileParent, id string) (*model.UploadedFile, error) {
	return findFile(ctx, files.attached(parent).Where("ID", id))
}

func (files *Files) Link(ctx context.Context, parent FileParent, id string) (*model.UploadedFile, error) {
	expected, err := files.Library(ctx, id, false)
	if err != nil {
		return nil, err
	}
	var result *model.UploadedFile
	err = files.withActiveFileForWrite(ctx, expected, func(tx *oro.DB, row *model.UploadedFile) error {
		references := parent.refs(tx)
		existing, err := references.Where("FileID", id).First(ctx)
		if err != nil {
			return err
		}
		if existing == nil {
			if _, err := references.Create(ctx, parent.reference(id)); err != nil {
				return err
			}
		}
		result = row
		return nil
	})
	return result, err
}

func (files *Files) Detach(ctx context.Context, parent FileParent, expected *model.UploadedFile) error {
	return files.withActiveFileForWrite(ctx, expected, func(tx *oro.DB, row *model.UploadedFile) error {
		deleted, err := parent.refs(tx).Where("FileID", row.ID).Delete(ctx)
		if err != nil {
			return err
		}
		if deleted == 0 {
			return ErrFileNotFound
		}
		if !row.Exclusive {
			return nil
		}
		return retireFile(ctx, tx, row)
	})
}
