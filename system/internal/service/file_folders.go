package service

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/oro"
)

var (
	ErrFileFolderNotFound = errors.New("folder not found")
	ErrFileFolderName     = errors.New("a valid folder name is required")
	ErrFileFolderNotEmpty = errors.New("folder is not empty")
	ErrFileEdit           = errors.New("name or folder_id is required")
)

type FileFolderAccess struct {
	Grant aula.DataScopeGrant
	rows  map[uint64]*model.FileFolder
}

func (files *Files) Folders(ctx context.Context) (*FileFolderAccess, error) {
	grant, err := files.kit.ResolveDataScope(ctx, FileResource)
	if err != nil {
		return nil, err
	}
	query, err := aula.ScopedQuery(files.kit, ctx, FileResource, files.kit.DB().Use[model.FileFolder]().UsePrimary().Where("Retired", false), false)
	if err != nil {
		return nil, err
	}
	rows, err := query.Get(ctx)
	if err != nil {
		return nil, err
	}
	children := make(map[uint64][]*model.FileFolder)
	for _, row := range rows {
		if row.ID != 0 {
			children[row.ParentID] = append(children[row.ParentID], row)
		}
	}
	access := &FileFolderAccess{Grant: grant, rows: make(map[uint64]*model.FileFolder)}
	ids := []uint64{0}
	for i := 0; i < len(ids); i++ {
		for _, row := range children[ids[i]] {
			if access.rows[row.ID] == nil {
				access.rows[row.ID] = row
				ids = append(ids, row.ID)
			}
		}
	}
	return access, nil
}

func (access *FileFolderAccess) Readable(id uint64) bool {
	return id == 0 || access.rows[id] != nil
}

func (access *FileFolderAccess) Writable(id uint64) bool {
	if id == 0 {
		return access.Grant.Allows(access.Grant.ActorID, access.Grant.DepartmentID, true)
	}
	for id != 0 {
		row := access.rows[id]
		if row == nil || !access.Grant.Allows(row.OwnerID, row.DepartmentID, true) {
			return false
		}
		id = row.ParentID
	}
	return true
}

func (access *FileFolderAccess) Require(id uint64, write bool) error {
	if !access.Readable(id) {
		return ErrFileFolderNotFound
	}
	if write && !access.Writable(id) {
		return aula.ErrDataScopeDenied
	}
	return nil
}

func (access *FileFolderAccess) Filter(query *oro.ModelQuery[model.UploadedFile]) *oro.ModelQuery[model.UploadedFile] {
	if len(access.rows) <= 500 {
		ids := make([]any, 0, len(access.rows)+1)
		ids = append(ids, uint64(0))
		for id := range access.rows {
			ids = append(ids, id)
		}
		return query.Where(oro.Field("FolderID").In(ids...))
	}
	ids := make([]uint64, 0, len(access.rows)+1)
	ids = append(ids, 0)
	for id := range access.rows {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	clauses := make([]string, 0, (len(ids)+499)/500)
	for start := 0; start < len(ids); start += 500 {
		end := min(start+500, len(ids))
		parts := make([]string, end-start)
		for i, id := range ids[start:end] {
			parts[i] = strconv.FormatUint(id, 10)
		}
		clauses = append(clauses, "folder_id IN ("+strings.Join(parts, ", ")+")")
	}
	return query.Where(oro.RawCondition("(" + strings.Join(clauses, " OR ") + ")"))
}

func (access *FileFolderAccess) Children(parentID uint64) ([]*model.FileFolder, error) {
	if err := access.Require(parentID, false); err != nil {
		return nil, err
	}
	rows := make([]*model.FileFolder, 0)
	for _, row := range access.rows {
		if row.ParentID == parentID {
			rows = append(rows, row)
		}
	}
	slices.SortFunc(rows, func(a, b *model.FileFolder) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	return rows, nil
}

func (access *FileFolderAccess) Breadcrumbs(id uint64) ([]*model.FileFolder, error) {
	if err := access.Require(id, false); err != nil {
		return nil, err
	}
	rows := make([]*model.FileFolder, 0)
	for id != 0 {
		row := access.rows[id]
		rows = append(rows, row)
		id = row.ParentID
	}
	slices.Reverse(rows)
	return rows, nil
}

func (files *Files) CreateFolder(ctx context.Context, parentID uint64, name string) (*model.FileFolder, error) {
	name, err := FileName(name)
	if err != nil {
		return nil, ErrFileFolderName
	}
	access, err := files.Folders(ctx)
	if err != nil {
		return nil, err
	}
	if err := access.Require(parentID, true); err != nil {
		return nil, err
	}
	grant := access.Grant
	if !grant.Allows(grant.ActorID, grant.DepartmentID, true) {
		return nil, aula.ErrDataScopeDenied
	}
	var result *model.FileFolder
	err = files.withFoldersForWrite(ctx, access, []uint64{parentID}, func(tx *oro.DB) error {
		var err error
		result, err = tx.Use[model.FileFolder]().Create(ctx, &model.FileFolder{
			ParentID: parentID, Name: name, OwnerID: grant.ActorID, DepartmentID: grant.DepartmentID,
		})
		return err
	})
	return result, err
}

func (files *Files) RenameFolder(ctx context.Context, id uint64, name string) (*model.FileFolder, error) {
	access, err := files.Folders(ctx)
	if err != nil {
		return nil, err
	}
	if err := access.Require(id, true); err != nil {
		return nil, err
	}
	if id == 0 {
		return nil, aula.ErrDataScopeDenied
	}
	name, err = FileName(name)
	if err != nil {
		return nil, ErrFileFolderName
	}
	var result *model.FileFolder
	err = files.withFoldersForWrite(ctx, access, []uint64{id}, func(tx *oro.DB) error {
		query := activeFolderAtOwnership(tx, access.rows[id])
		if _, err := query.Update(ctx, oro.Map{"Name": name}); err != nil {
			return err
		}
		result, err = query.LockForUpdate().First(ctx)
		if err == nil && result == nil {
			return ErrFileFolderNotFound
		}
		return err
	})
	return result, err
}

func (files *Files) DeleteFolder(ctx context.Context, id uint64) error {
	access, err := files.Folders(ctx)
	if err != nil {
		return err
	}
	if err := access.Require(id, true); err != nil {
		return err
	}
	if id == 0 {
		return aula.ErrDataScopeDenied
	}
	return files.withFoldersForWrite(ctx, access, []uint64{id}, func(tx *oro.DB) error {
		child, err := tx.Use[model.FileFolder]().Where("ParentID", id).Where("Retired", false).LockForUpdate().First(ctx)
		if err != nil {
			return err
		}
		if child != nil {
			return ErrFileFolderNotEmpty
		}
		file, err := tx.Use[model.UploadedFile]().Where("FolderID", id).Where("Retired", false).LockForUpdate().First(ctx)
		if err != nil {
			return err
		}
		if file != nil {
			return ErrFileFolderNotEmpty
		}
		changed, err := activeFolderAtOwnership(tx, access.rows[id]).Update(ctx, oro.Map{"Retired": true})
		if err == nil && changed == 0 {
			return ErrFileFolderNotFound
		}
		return err
	})
}

func activeFolderAtOwnership(db *oro.DB, row *model.FileFolder) *oro.ModelQuery[model.FileFolder] {
	return db.Use[model.FileFolder]().Where("ID", row.ID).Where("ParentID", row.ParentID).
		Where("OwnerID", row.OwnerID).Where("DepartmentID", row.DepartmentID).Where("Retired", false)
}

func (files *Files) withFoldersForWrite(ctx context.Context, access *FileFolderAccess, ids []uint64, fn func(*oro.DB) error) error {
	locked := make(map[uint64]*model.FileFolder)
	for _, id := range ids {
		if err := access.Require(id, true); err != nil {
			return err
		}
		for id != 0 {
			row := access.rows[id]
			locked[id] = row
			id = row.ParentID
		}
	}
	order := make([]uint64, 0, len(locked))
	for id := range locked {
		order = append(order, id)
	}
	slices.Sort(order)
	return files.kit.DB().Transaction(ctx, func(tx *oro.DB) error {
		for _, id := range order {
			query := activeFolderAtOwnership(tx, locked[id])
			if _, err := query.SkipEvents().Update(ctx, oro.Map{"Retired": false}, oro.Omit("UpdatedAt")); err != nil {
				return err
			}
			row, err := query.LockForUpdate().First(ctx)
			if err != nil {
				return err
			}
			if row == nil {
				return ErrFileFolderNotFound
			}
		}
		return fn(tx)
	})
}
