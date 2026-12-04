package admin

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/runa/route"
)

const fileFolderAccessKey = "system.file.folder_access"

type fileFolderView struct {
	ID       uint64 `json:"id"`
	ParentID uint64 `json:"parent_id"`
	Name     string `json:"name"`
}

type fileFolderChildView struct {
	ID        uint64 `json:"id"`
	ParentID  uint64 `json:"parent_id"`
	Name      string `json:"name"`
	CanCreate bool   `json:"can_create"`
	CanRename bool   `json:"can_rename"`
	CanDelete bool   `json:"can_delete"`
}

type fileFolderIDInput struct {
	ID uint64 `param:"id" json:"-"`
}

type renameFileFolderInput struct {
	ID   uint64 `param:"id" json:"-"`
	Name string `json:"name"`
}

type fileBreadcrumb struct {
	ID   uint64 `json:"id"`
	Name string `json:"name"`
}

type fileFolderListInput struct {
	ParentID uint64 `query:"parent_id"`
}

type createFileFolderInput struct {
	ParentID uint64 `json:"parent_id"`
	Name     string `json:"name"`
}

type fileFolderOutput struct {
	Data fileFolderView `json:"data"`
}

type fileFolderExtra struct {
	Breadcrumbs []fileBreadcrumb `json:"breadcrumbs"`
	CanCreate   bool             `json:"can_create"`
	CanUpload   bool             `json:"can_upload"`
	CanMoveIn   bool             `json:"can_move_in"`
}

type fileFolderListOutput struct {
	Data  []fileFolderChildView `json:"data"`
	Extra fileFolderExtra       `json:"extra"`
}

func (state *fileState) registerFolders() {
	admin := state.kit.Admin()
	admin.Get("/file-folders", state.folderList).Name("system.file.folderList").SkipPermission().
		Schema(route.TypedSchema[fileFolderListInput, fileFolderListOutput]()).Summary("List accessible file folders")
	admin.Post("/file-folders", state.folderCreate).Name("system.file.folderCreate").SkipPermission().Use(audited(state.kit)).Status(http.StatusCreated).
		Schema(route.TypedSchema[createFileFolderInput, fileFolderOutput]()).Summary("Create a logical file folder")
	admin.Patch("/file-folders/{id}", state.folderRename).Name("system.file.folderRename").SkipPermission().Use(audited(state.kit)).
		Schema(route.TypedSchema[renameFileFolderInput, fileFolderOutput]()).Summary("Rename a logical file folder")
	admin.Delete("/file-folders/{id}", state.folderDelete).Name("system.file.folderDelete").SkipPermission().Use(audited(state.kit)).
		Schema(route.TypedSchema[fileFolderIDInput, successOutput]()).Summary("Retire an empty logical file folder")
}

func fileFolderQuery(values url.Values, name string) (uint64, bool, error) {
	items, present := values[name]
	if !present {
		return 0, false, nil
	}
	if len(items) != 1 || items[0] == "" || strings.ContainsFunc(items[0], func(r rune) bool { return r < '0' || r > '9' }) {
		return 0, true, &route.HTTPError{Status: http.StatusBadRequest, Message: name + " must be a non-negative integer"}
	}
	id, err := strconv.ParseUint(items[0], 10, 64)
	if err != nil {
		return 0, true, &route.HTTPError{Status: http.StatusBadRequest, Message: name + " must be a non-negative integer"}
	}
	return id, true, nil
}

func folderView(row *model.FileFolder) fileFolderView {
	return fileFolderView{ID: row.ID, ParentID: row.ParentID, Name: row.Name}
}

func (state *fileState) folderList(ctx *route.Context) error {
	if !aula.Allowed(state.kit, ctx, service.FileResource+".list") {
		return ctx.Error(http.StatusForbidden, "system.file.list is required")
	}
	parentID, _, err := fileFolderQuery(ctx.Request().URL.Query(), "parent_id")
	if err != nil {
		return err
	}
	access, err := state.files.Folders(ctx.Context())
	if err != nil {
		return fileError(ctx, err)
	}
	rows, err := access.Children(parentID)
	if err != nil {
		return fileError(ctx, err)
	}
	breadcrumbs, err := access.Breadcrumbs(parentID)
	if err != nil {
		return fileError(ctx, err)
	}
	write := access.Writable(parentID) && access.Grant.Allows(access.Grant.ActorID, access.Grant.DepartmentID, true)
	response := fileFolderListOutput{Data: make([]fileFolderChildView, 0, len(rows)), Extra: fileFolderExtra{
		Breadcrumbs: make([]fileBreadcrumb, 0, len(breadcrumbs)),
		CanCreate:   write && aula.Allowed(state.kit, ctx, service.FileResource+".create"),
		CanUpload:   write && aula.Allowed(state.kit, ctx, service.FileResource+".create"),
		CanMoveIn:   access.Writable(parentID) && aula.Allowed(state.kit, ctx, service.FileResource+".edit"),
	}}
	for _, row := range rows {
		writable := access.Writable(row.ID)
		response.Data = append(response.Data, fileFolderChildView{
			ID: row.ID, ParentID: row.ParentID, Name: row.Name,
			CanCreate: writable && access.Grant.Allows(access.Grant.ActorID, access.Grant.DepartmentID, true) && aula.Allowed(state.kit, ctx, service.FileResource+".create"),
			CanRename: writable && aula.Allowed(state.kit, ctx, service.FileResource+".edit"),
			CanDelete: writable && aula.Allowed(state.kit, ctx, service.FileResource+".delete"),
		})
	}
	for _, row := range breadcrumbs {
		response.Extra.Breadcrumbs = append(response.Extra.Breadcrumbs, fileBreadcrumb{ID: row.ID, Name: row.Name})
	}
	return ctx.JSON(response)
}

func (state *fileState) folderCreate(ctx *route.Context) error {
	if !aula.Allowed(state.kit, ctx, service.FileResource+".create") {
		return ctx.Error(http.StatusForbidden, "system.file.create is required")
	}
	input, err := ctx.Input[createFileFolderInput]()
	if err != nil {
		return err
	}
	row, err := state.files.CreateFolder(ctx.Context(), input.ParentID, input.Name)
	if err != nil {
		return fileError(ctx, err)
	}
	return ctx.Status(http.StatusCreated).JSON(fileFolderOutput{Data: folderView(row)})
}

func (state *fileState) folderMutationID(ctx *route.Context, permission string) (uint64, error) {
	id, _, err := fileFolderQuery(url.Values{"id": {ctx.Param[string]("id")}}, "id")
	if err != nil {
		return 0, err
	}
	access, err := state.files.Folders(ctx.Context())
	if err != nil {
		return 0, fileError(ctx, err)
	}
	if err := access.Require(id, false); err != nil {
		return 0, fileError(ctx, err)
	}
	if !aula.Allowed(state.kit, ctx, permission) {
		return 0, ctx.Error(http.StatusForbidden, permission+" is required")
	}
	if id == 0 {
		return 0, ctx.Error(http.StatusForbidden, "Root folder cannot be changed")
	}
	if err := access.Require(id, true); err != nil {
		return 0, fileError(ctx, err)
	}
	return id, nil
}

func (state *fileState) folderRename(ctx *route.Context) error {
	id, err := state.folderMutationID(ctx, service.FileResource+".edit")
	if err != nil {
		return err
	}
	input, err := ctx.Input[renameFileFolderInput]()
	if err != nil {
		return err
	}
	row, err := state.files.RenameFolder(ctx.Context(), id, input.Name)
	if err != nil {
		return fileError(ctx, err)
	}
	return ctx.JSON(fileFolderOutput{Data: folderView(row)})
}

func (state *fileState) folderDelete(ctx *route.Context) error {
	id, err := state.folderMutationID(ctx, service.FileResource+".delete")
	if err != nil {
		return err
	}
	if err := state.files.DeleteFolder(ctx.Context(), id); err != nil {
		return fileError(ctx, err)
	}
	return ctx.JSON(successOutput{Data: map[string]bool{"ok": true}})
}
