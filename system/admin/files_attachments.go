package admin

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/route"
)

type fileParentInput struct {
	Resource string `param:"resource"`
	ID       uint64 `param:"id"`
}

type fileAttachmentInput struct {
	Resource string `param:"resource"`
	ID       uint64 `param:"id"`
	FileID   string `param:"file_id"`
}

type uploadAttachmentInput struct {
	Resource string          `param:"resource"`
	ID       uint64          `param:"id"`
	File     core.UploadFile `file:"file" validate:"required"`
}

type attachmentOutput struct {
	Data contract.FileAttachment `json:"data"`
}

type attachmentListOutput struct {
	Data []contract.FileAttachment `json:"data"`
}

func (state *fileState) registerAttachments() {
	admin := state.kit.Admin()
	path := "/file-attachments/{resource}/{id}"
	attachmentPath := path + "/{file_id}"
	audit := audited(state.kit)
	admin.Get(path, state.attachments).Name("system.file.attachmentList").SkipPermission().
		Schema(route.TypedSchema[fileParentInput, attachmentListOutput]()).Summary("List the accessible attachments of a record")
	admin.Post(path, state.uploadAttachment).Name("system.file.attachmentCreate").SkipPermission().Use(audit).Status(http.StatusCreated).
		Schema(route.TypedSchema[uploadAttachmentInput, attachmentOutput]()).Summary("Upload an exclusive attachment to a record")
	admin.Put(attachmentPath, state.linkAttachment).Name("system.file.attachmentLink").SkipPermission().Use(audit).
		Schema(route.TypedSchema[fileAttachmentInput, attachmentOutput]()).Summary("Attach a file from the library to a record")
	admin.Delete(attachmentPath, state.detachAttachment).Name("system.file.attachmentDetach").SkipPermission().Use(audit).
		Schema(route.TypedSchema[fileAttachmentInput, successOutput]()).Summary("Detach an attachment without deleting its bytes")
	admin.Get(attachmentPath+"/download", state.downloadAttachment).Name("system.file.attachmentDownload").SkipPermission().
		Schema(fileDownloadSchema[fileAttachmentInput]()).Summary("Download an accessible record attachment")
}

func (state *fileState) attachmentParent(ctx *route.Context, write bool) (service.FileParent, error) {
	resource := ctx.Param[string]("resource")
	enabled, err := contract.FileParentEnabled(ctx.Context(), state.kit, resource)
	if err != nil && !errors.Is(err, aula.ErrNoHandler) {
		return service.FileParent{}, fileError(ctx, err)
	}
	if !enabled {
		return service.FileParent{}, ctx.Error(http.StatusNotFound, "Record not found")
	}
	action := ".show"
	if write {
		action = ".edit"
	}
	permission := resource + action
	if !state.kit.Permissions().Names()[permission] {
		return service.FileParent{}, ctx.Error(http.StatusNotFound, "Record not found")
	}
	if !aula.Allowed(state.kit, ctx, permission) {
		return service.FileParent{}, ctx.Error(http.StatusForbidden, "Record action is not granted")
	}
	id, parseErr := strconv.ParseUint(ctx.Param[string]("id"), 10, 64)
	if parseErr != nil || id == 0 {
		return service.FileParent{}, ctx.Error(http.StatusNotFound, "Record not found")
	}
	found, err := state.kit.DataScopeRecord(ctx.Context(), resource, id, write)
	if err != nil && !errors.Is(err, aula.ErrDataScopeDenied) {
		return service.FileParent{}, fileError(ctx, err)
	}
	if !found {
		return service.FileParent{}, ctx.Error(http.StatusNotFound, "Record not found")
	}
	return service.FileParent{Resource: resource, ID: id}, nil
}

func (state *fileState) attachments(ctx *route.Context) error {
	parent, err := state.attachmentParent(ctx, false)
	if err != nil {
		return err
	}
	items, err := state.files.Attachments(ctx.Context(), parent, aula.Allowed(state.kit, ctx, service.FileResource+".show"))
	if err != nil {
		return fileError(ctx, err)
	}
	response := make([]contract.FileAttachment, 0, len(items))
	for _, item := range items {
		response = append(response, attachmentView(item))
	}
	return ctx.JSON(attachmentListOutput{Data: response})
}

func (state *fileState) uploadAttachment(ctx *route.Context) error {
	parent, err := state.attachmentParent(ctx, true)
	if err != nil {
		return err
	}
	grant, err := state.kit.ResolveDataScope(ctx.Context(), parent.Resource)
	if err != nil {
		return fileError(ctx, err)
	}
	return state.uploadPrivate(ctx, grant, &parent, func(row *model.UploadedFile) error {
		return ctx.Status(http.StatusCreated).JSON(attachmentOutput{Data: attachmentView(row)})
	})
}

func (state *fileState) linkAttachment(ctx *route.Context) error {
	parent, err := state.attachmentParent(ctx, true)
	if err != nil {
		return err
	}
	if !aula.Allowed(state.kit, ctx, service.FileResource+".show") {
		return ctx.Error(http.StatusForbidden, "File access is not granted")
	}
	row, err := state.files.Link(ctx.Context(), parent, ctx.Param[string]("file_id"))
	if err != nil {
		return fileError(ctx, err)
	}
	return ctx.JSON(attachmentOutput{Data: attachmentView(row)})
}

func (state *fileState) detachAttachment(ctx *route.Context) error {
	parent, err := state.attachmentParent(ctx, true)
	if err != nil {
		return err
	}
	row, err := state.accessibleAttachment(ctx, parent, "show")
	if err != nil {
		return err
	}
	if err := state.files.Detach(ctx.Context(), parent, row); err != nil {
		return fileError(ctx, err)
	}
	return ctx.JSON(successOutput{Data: map[string]bool{"ok": true}})
}

func (state *fileState) downloadAttachment(ctx *route.Context) error {
	return state.downloadPrivate(ctx, func() (*model.UploadedFile, error) {
		parent, err := state.attachmentParent(ctx, false)
		if err != nil {
			return nil, err
		}
		return state.accessibleAttachment(ctx, parent, "download")
	})
}

func (state *fileState) accessibleAttachment(ctx *route.Context, parent service.FileParent, fileAction string) (*model.UploadedFile, error) {
	row, err := state.files.Attachment(ctx.Context(), parent, ctx.Param[string]("file_id"))
	if err != nil {
		return nil, fileError(ctx, err)
	}
	if !row.Exclusive {
		if !aula.Allowed(state.kit, ctx, service.FileResource+"."+fileAction) {
			return nil, ctx.Error(http.StatusForbidden, "File access is not granted")
		}
		row, err = state.files.Library(ctx.Context(), row.ID, false)
		if err != nil {
			return nil, fileError(ctx, err)
		}
	}
	return row, nil
}

func attachmentView(row *model.UploadedFile) contract.FileAttachment {
	kind := "library"
	if row.Exclusive {
		kind = "exclusive"
	}
	return contract.FileAttachment{File: fileView(row), Kind: kind}
}
