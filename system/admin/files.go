package admin

import (
	"bufio"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/crud"
	"github.com/duxweb/runa/route"
)

type fileState struct {
	kit     *aula.Kit
	uploads *service.StorageService
	files   *service.Files
}

type uploadFileInput struct {
	File     core.UploadFile `file:"file" validate:"required"`
	FolderID *uint64         `query:"folder_id"`
}

type editFileInput struct {
	ID       string  `param:"id" json:"-"`
	Name     *string `json:"name"`
	FolderID *uint64 `json:"folder_id"`
}

type fileIDInput struct {
	ID string `param:"id"`
}

type fileOutput struct {
	Data contract.File `json:"data"`
}

type libraryFileView struct {
	contract.File
	Writable bool `json:"writable"`
}

func registerFiles(kit *aula.Kit) error {
	uploads := newStorageState(kit).service
	state := &fileState{kit: kit, uploads: uploads, files: service.NewFiles(kit, uploads.Root)}
	if err := aula.Resource[model.UploadedFile](kit, service.FileResource, "/files").
		Label("Files", "system.files").FrontendPath("/system/files").
		DataScope(aula.DataScopeFields{Owner: "OwnerID", Department: "DepartmentID"}).Search("Name").
		CRUD(func(builder *crud.Builder[model.UploadedFile, *oro.ModelQuery[model.UploadedFile]]) {
			builder.Actions(crud.ListAction, crud.ShowAction)
			builder.Query(func(ctx *crud.Context[model.UploadedFile], query *oro.ModelQuery[model.UploadedFile]) (*oro.ModelQuery[model.UploadedFile], error) {
				access, err := state.files.Folders(ctx.Context.Context())
				if err != nil {
					return nil, fileError(ctx.Context, err)
				}
				ctx.Set(fileFolderAccessKey, access)
				query = service.FileLibraryQuery(query)
				if ctx.Action == crud.ListAction {
					if values, parseErr := url.ParseQuery(ctx.Request().URL.RawQuery); parseErr == nil {
						if folderID, present, queryErr := fileFolderQuery(values, "folder_id"); queryErr == nil && present {
							if reqErr := access.Require(folderID, false); reqErr != nil {
								return nil, fileError(ctx.Context, reqErr)
							}
							return query, nil
						}
					}
				}
				return access.Filter(query), nil
			}).ListQuery(fileListQuery).Transform(func(ctx *crud.Context[model.UploadedFile], row *model.UploadedFile) libraryFileView {
				owner, _ := strconv.ParseUint(row.OwnerID, 10, 64)
				return libraryFileView{File: fileView(row), Writable: aula.CurrentDataScope(ctx).Allows(owner, row.DepartmentID, true) && ctx.Get[*service.FileFolderAccess](fileFolderAccessKey).Writable(row.FolderID)}
			}, crud.ListAction, crud.ShowAction)
			builder.Meta(func(ctx *crud.Context[model.UploadedFile], _ crud.Result[model.UploadedFile]) core.Map {
				grant := aula.CurrentDataScope(ctx)
				folderID, _, _ := fileFolderQuery(ctx.Request().URL.Query(), "folder_id")
				canCreate := aula.Allowed(kit, ctx.Context, "system.file.create") && grant.Allows(grant.ActorID, grant.DepartmentID, true) && ctx.Get[*service.FileFolderAccess](fileFolderAccessKey).Writable(folderID)
				canMove := aula.Allowed(kit, ctx.Context, "system.file.edit") && ctx.Get[*service.FileFolderAccess](fileFolderAccessKey).Writable(folderID)
				return core.Map{"can_upload": canCreate, "can_create": canCreate, "can_move_in": canMove}
			}, crud.ListAction)
			item := route.SchemaOf(contract.File{})
			item.Properties["writable"] = &route.TypeSchema{Type: "boolean"}
			list := builder.Route(crud.ListAction).Summary("List files")
			list.SchemaDef.InputFields = append(list.SchemaDef.InputFields, route.InputSchema[struct {
				Kind     string  `query:"kind" description:"Filter by file kind: image, document, video, audio or other"`
				Kinds    string  `query:"kinds" description:"Optional single comma-separated list of distinct file kinds: image, document, video, audio or other (e.g. image,document). OR within kinds, AND with kind and other filters. Empty, unknown or duplicate values and repeated parameters are rejected"`
				FolderID *uint64 `query:"folder_id" description:"Omit for the whole library; 0 selects the root folder"`
			}]()...)
			list.SchemaDef.Response.Properties["data"].Items = item
			list.SchemaDef.Response.Properties["extra"] = route.SchemaOf(struct {
				CanUpload bool `json:"can_upload"`
				CanCreate bool `json:"can_create"`
				CanMoveIn bool `json:"can_move_in"`
			}{})
			show := builder.Route(crud.ShowAction).Summary("Show file metadata")
			show.SchemaDef.Response = item
		}).Register(); err != nil {
		return err
	}
	if err := kit.Pages().Add(aula.PageRoute{Name: "system.file.list", Path: "/system/files", Module: "pages/files.js", Title: "Files", TitleKey: "system.files", Icon: "file"}); err != nil {
		return err
	}
	if err := kit.Menus().AddTo("system.config", menu.Preset("system.file.list")); err != nil {
		return err
	}
	resource := kit.Admin().Resource("/files").Name(service.FileResource)
	audit := audited(kit)
	resource.Post("create", "", state.create).Use(audit).Status(http.StatusCreated).
		Schema(route.TypedSchema[uploadFileInput, fileOutput]()).Summary("Upload a private file")
	aula.TypedPatch(resource, "edit", "/{id}", state.edit).Use(audit).Summary("Rename or move a file")
	aula.TypedPut(resource, "edit", "/{id}", state.edit).Use(audit).SkipDoc().Summary("Rename or move a file")
	aula.TypedDelete(resource, "delete", "/{id}", state.delete).Use(audit).Summary("Retire an unreferenced file")
	resource.Get("download", "/{id}/download", state.download).Meta("labelKey", "system.file.download").
		Schema(fileDownloadSchema[fileIDInput]()).Summary("Download a file or preview safe media")
	state.registerFolders()
	state.registerAttachments()
	return nil
}

func fileListQuery(ctx *crud.Context[model.UploadedFile], query *oro.ModelQuery[model.UploadedFile]) (*oro.ModelQuery[model.UploadedFile], error) {
	values, err := url.ParseQuery(ctx.Request().URL.RawQuery)
	if err != nil {
		return nil, ctx.Error(http.StatusBadRequest, "invalid file list query encoding")
	}
	folderID, present, err := fileFolderQuery(values, "folder_id")
	if err != nil {
		return nil, err
	}
	if present {
		if err := ctx.Get[*service.FileFolderAccess](fileFolderAccessKey).Require(folderID, false); err != nil {
			return nil, fileError(ctx.Context, err)
		}
		query = query.Where("FolderID", folderID)
	}
	query = query.OrderByDesc("UploadedAt").OrderByDesc("ID")
	if kinds, present := values["kind"]; present {
		var condition oro.Condition
		var valid bool
		if len(kinds) == 1 {
			condition, valid = fileKindCondition(kinds[0])
		}
		if !valid {
			return nil, ctx.Error(http.StatusBadRequest, "kind must be image, document, video, audio or other")
		}
		query = query.Where(condition)
	}
	if kinds, present := values["kinds"]; present {
		message := "kinds must be a single comma-separated list of distinct values: image, document, video, audio or other"
		if len(kinds) != 1 {
			return nil, ctx.Error(http.StatusBadRequest, message)
		}
		conditions := make([]oro.Condition, 0, 5)
		seen := make(map[string]bool, 5)
		for _, kind := range strings.Split(kinds[0], ",") {
			condition, valid := fileKindCondition(kind)
			if !valid || seen[kind] {
				return nil, ctx.Error(http.StatusBadRequest, message)
			}
			seen[kind] = true
			conditions = append(conditions, condition)
		}
		query = query.Where(oro.Or(conditions...))
	}
	return query, nil
}

func fileKindCondition(kind string) (oro.Condition, bool) {
	field := oro.Field("Type")
	image := oro.And(field.IsNotNull(), field.StartsWith("image/"))
	video := oro.And(field.IsNotNull(), field.StartsWith("video/"))
	audio := oro.And(field.IsNotNull(), field.StartsWith("audio/"))
	switch kind {
	case "image":
		return image, true
	case "document":
		return documentFileType(), true
	case "video":
		return video, true
	case "audio":
		return audio, true
	case "other":
		return oro.Not(oro.Or(image, documentFileType(), video, audio)), true
	}
	return oro.Condition{}, false
}

func documentFileType() oro.Condition {
	field := oro.Field("Type")
	declared := oro.Or(field.StartsWith("text/"),
		field.StartsWith("application/vnd.openxmlformats-officedocument."),
		field.StartsWith("application/vnd.oasis.opendocument."),
		field.In("application/pdf", "application/rtf", "application/msword", "application/vnd.ms-excel", "application/vnd.ms-powerpoint",
			"application/vnd.ms-word.document.macroenabled.12", "application/vnd.ms-word.template.macroenabled.12",
			"application/vnd.ms-excel.sheet.macroenabled.12", "application/vnd.ms-excel.sheet.binary.macroenabled.12", "application/vnd.ms-excel.template.macroenabled.12",
			"application/vnd.ms-powerpoint.presentation.macroenabled.12", "application/vnd.ms-powerpoint.slideshow.macroenabled.12", "application/vnd.ms-powerpoint.template.macroenabled.12"))
	var suffixes []oro.Condition
	for _, ext := range strings.Fields("pdf txt csv tsv md rtf doc docx docm dot dotx dotm xls xlsx xlsm xlsb xlt xltx xltm ppt pptx pptm pps ppsx ppsm pot potx potm odt ods odp odg odf ott ots otp") {
		suffixes = append(suffixes, oro.RawCondition("lower(name) like ?", "%."+ext))
	}
	generic := oro.Or(field.IsNull(), field.In("", "application/octet-stream"))
	return oro.Or(oro.And(field.IsNotNull(), declared), oro.And(generic, oro.Field("Name").IsNotNull(), oro.Or(suffixes...)))
}

func (state *fileState) create(ctx *route.Context) error {
	grant, err := state.kit.ResolveDataScope(ctx.Context(), service.FileResource)
	if err != nil {
		return fileError(ctx, err)
	}
	if !grant.Allows(grant.ActorID, grant.DepartmentID, true) {
		return ctx.Error(http.StatusForbidden, aula.ErrDataScopeDenied)
	}
	return state.uploadPrivate(ctx, grant, nil, func(row *model.UploadedFile) error {
		return ctx.Status(http.StatusCreated).JSON(fileOutput{Data: fileView(row)})
	})
}

func (state *fileState) uploadPrivate(ctx *route.Context, grant aula.DataScopeGrant, parent *service.FileParent, respond func(*model.UploadedFile) error) error {
	var folderID uint64
	if parent == nil {
		var err error
		folderID, _, err = fileFolderQuery(ctx.Request().URL.Query(), "folder_id")
		if err != nil {
			return err
		}
		access, err := state.files.Folders(ctx.Context())
		if err != nil {
			return fileError(ctx, err)
		}
		if err := access.Require(folderID, true); err != nil {
			return fileError(ctx, err)
		}
	}
	settings, err := state.uploads.PrivateFileSettings(ctx.Context())
	if err != nil {
		return fileError(ctx, err)
	}
	return withMultipartUpload(ctx, settings, func(input uploadInput, file io.Reader) error {
		row, err := prepareUploadRecord(input, settings, strconv.FormatUint(grant.ActorID, 10))
		if err != nil {
			return ctx.Error(http.StatusBadRequest, err)
		}
		row.Name, err = service.FileName(row.Name)
		if err != nil {
			return fileError(ctx, err)
		}
		data, err := readUpload(ctx, row, file)
		if err != nil {
			return err
		}
		row.MediaType = detectPrivateFileMedia(data)
		if row.MediaType != "" {
			row.Type = row.MediaType
		} else if declared, _, err := mime.ParseMediaType(input.Type); err == nil && strings.Contains(declared, "/") && len(declared) <= 128 && !isInlineImage(declared) {
			row.Type = declared
		}
		row.DepartmentID, row.FolderID = grant.DepartmentID, folderID
		if err := state.files.Store(ctx.Context(), row, data, parent); err != nil {
			return fileError(ctx, err)
		}
		return respond(row)
	})
}

func (state *fileState) edit(ctx *route.Context, input *editFileInput) (*fileOutput, error) {
	row, err := state.files.Edit(ctx.Context(), input.ID, input.Name, input.FolderID)
	if err != nil {
		return nil, fileError(ctx, err)
	}
	return &fileOutput{Data: fileView(row)}, nil
}

func (state *fileState) delete(ctx *route.Context, input *fileIDInput) (*successOutput, error) {
	if err := state.files.Archive(ctx.Context(), input.ID); err != nil {
		return nil, fileError(ctx, err)
	}
	return &successOutput{Data: map[string]bool{"ok": true}}, nil
}

func (state *fileState) download(ctx *route.Context) error {
	return state.downloadPrivate(ctx, func() (*model.UploadedFile, error) {
		return state.files.Library(ctx.Context(), ctx.Param[string]("id"), false)
	})
}

func (state *fileState) downloadPrivate(ctx *route.Context, lookup func() (*model.UploadedFile, error)) (err error) {
	header := ctx.Response().Header()
	header.Set("Cache-Control", "private, no-store")
	header.Add("Vary", "Authorization")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	scheme, token, found := strings.Cut(ctx.Request().Header.Get("Authorization"), " ")
	if !found || !strings.EqualFold(scheme, "Bearer") || strings.TrimSpace(token) == "" {
		return ctx.Error(http.StatusUnauthorized, "A Bearer token is required")
	}
	defer func() { _ = writeLog(ctx, state.kit.DB(), "operation", signedInID(ctx), err == nil) }()
	row, err := lookup()
	if err != nil {
		return fileError(ctx, err)
	}
	reader, info, err := state.files.Open(ctx.Context(), row)
	if err != nil {
		return fileError(ctx, err)
	}
	defer reader.Close()
	buffered := bufio.NewReaderSize(reader, privateFileMediaPrefixSize)
	prefix, err := buffered.Peek(privateFileMediaPrefixSize)
	if err != nil && !errors.Is(err, io.EOF) {
		return fileError(ctx, err)
	}
	contentType, disposition := "application/octet-stream", "attachment"
	if detected := detectPrivateFileMedia(prefix); detected != "" {
		contentType = detected
		if force := ctx.Query[string]("download"); force != "1" && force != "true" {
			disposition = "inline"
		}
	}
	header.Set("Content-Type", contentType)
	header.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": row.Name}))
	header.Set("Content-Length", strconv.FormatInt(info.Size, 10))
	_, err = io.Copy(ctx.Response(), buffered)
	return err
}

func fileDownloadSchema[Input any]() route.SchemaInfo {
	return route.SchemaInfo{InputFields: route.InputSchema[Input](), Response: &route.TypeSchema{Type: "string", Format: "binary"}, ResponseContentType: "application/octet-stream"}
}

func fileView(row *model.UploadedFile) contract.File {
	return contract.File{ID: row.ID, Name: row.Name, Size: row.Size, Type: row.Type, DepartmentID: row.DepartmentID, FolderID: row.FolderID,
		CreatedAt: time.UnixMilli(row.UploadedAt).UTC(), Previewable: isInlineImage(row.Type), MediaKind: privateFileMediaKind(row.MediaType)}
}

func fileError(ctx *route.Context, err error) error {
	switch {
	case errors.Is(err, service.ErrFileNotFound):
		return ctx.Error(http.StatusNotFound, "File not found")
	case errors.Is(err, service.ErrFileFolderNotFound):
		return ctx.Error(http.StatusNotFound, "Folder not found")
	case errors.Is(err, service.ErrFileFolderNotEmpty):
		return ctx.Error(http.StatusConflict, "Folder is not empty")
	case errors.Is(err, service.ErrFileFolderName), errors.Is(err, service.ErrFileFolderFlat), errors.Is(err, service.ErrFileEdit):
		return ctx.Error(http.StatusBadRequest, err)
	case errors.Is(err, service.ErrFileInUse):
		return ctx.Error(http.StatusConflict, "File is referenced by a record")
	case errors.Is(err, service.ErrFileName):
		return ctx.Error(http.StatusBadRequest, service.ErrFileName)
	case errors.Is(err, aula.ErrDataScopeDenied):
		return ctx.Error(http.StatusForbidden, aula.ErrDataScopeDenied)
	default:
		var httpErr *route.HTTPError
		if errors.As(err, &httpErr) {
			return httpErr
		}
		return ctx.Error(http.StatusInternalServerError, "File operation failed")
	}
}
