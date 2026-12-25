package admin

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/contract"
	"github.com/duxweb/aula-modules/system/files"
	"github.com/duxweb/aula-modules/system/internal/model"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/lock"
	"github.com/duxweb/runa/route"
	"github.com/duxweb/runa/storage"
)

type uploadInput struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Type    string `json:"type"`
	Storage string `json:"storage"`
	Ticket  string `json:"ticket"`
}

type uploadTicket struct {
	URL      string            `json:"url"`
	Method   string            `json:"method"`
	Headers  map[string]string `json:"headers"`
	Complete map[string]string `json:"complete"`
}

type uploadedFile struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Path        string `json:"path"`
	Storage     string `json:"storage"`
	URL         string `json:"url"`
	Size        int64  `json:"size"`
	Type        string `json:"type"`
	ContentType string `json:"content_type"`
}

func uploadOwner(ctx *route.Context) string {
	info := aula.AuthInfo(ctx)
	if info == nil || info.Data["id"] == nil {
		return ""
	}
	return fmt.Sprint(info.Data["id"])
}

func isInlineImage(value string) bool { return files.InlineImage(value) }

func prepareUploadRecord(input uploadInput, settings service.UploadSettings, owner string) (*model.UploadedFile, error) {
	name := path.Base(strings.ReplaceAll(input.Name, `\`, "/"))
	if name == "." || name == "/" || len(name) > 255 || input.Size <= 0 || input.Size > settings.MaxSize<<20 {
		return nil, errors.New("invalid filename or file size exceeds the upload limit")
	}
	extension := strings.TrimPrefix(safeExtension(name), ".")
	allowed := false
	for _, value := range settings.Extensions {
		if extension == value {
			allowed = true
			break
		}
	}
	if !allowed {
		return nil, errors.New("file extension is not allowed")
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, err
	}
	id := hex.EncodeToString(random[:])
	contentType, _, _ := mime.ParseMediaType(input.Type)
	if !isInlineImage(contentType) {
		contentType = "application/octet-stream"
	}
	if owner == "" {
		return nil, errors.New("an administrator identity is required")
	}
	return &model.UploadedFile{ID: id, Name: name, Size: input.Size, Type: contentType, OwnerID: owner}, nil
}

func (state *storageState) prepare(ctx *route.Context, input uploadInput, settings service.UploadSettings, backend bool) (*model.UploadedFile, storage.Disk, *model.Storage, error) {
	record, err := prepareUploadRecord(input, settings, uploadOwner(ctx))
	if err != nil {
		return nil, nil, nil, err
	}
	if input.Storage == "" {
		input.Storage = settings.Storage
	}
	disk, configured, err := state.service.Disk(ctx.Context(), input.Storage, true)
	if err != nil {
		return nil, nil, nil, err
	}
	if !backend && settings.Mode == "direct" && (configured == nil || configured.Driver != "s3") {
		return nil, nil, nil, errors.New("direct uploads require an enabled S3 storage")
	}
	now := time.Now()
	record.Storage = input.Storage
	record.Path = "uploads/" + now.UTC().Format("2006/01") + "/" + record.ID + safeExtension(record.Name)
	record.ExpiresAt = now.Add(15 * time.Minute).Unix()
	record.Backend = backend || settings.Mode == "backend"
	return record, disk, configured, nil
}

func stagingPath(record *model.UploadedFile) string {
	return "pending/" + record.ID + path.Ext(record.Path)
}

func (state *storageState) signUpload(ctx *route.Context, input *uploadInput) (*struct {
	Data uploadTicket `json:"data"`
}, error) {
	settings, err := state.service.Settings(ctx.Context())
	if err != nil {
		return nil, ctx.Error(http.StatusBadRequest, err)
	}
	record, disk, _, err := state.prepare(ctx, *input, settings, false)
	if err != nil {
		return nil, ctx.Error(http.StatusBadRequest, err)
	}
	ticket := uploadTicket{Method: "PUT", Headers: map[string]string{"Content-Type": record.Type}, Complete: map[string]string{"ticket": record.ID}}
	if record.Backend {
		ticket.URL = "/api/system/uploads/" + record.ID
	} else {
		signed, err := disk.SignPut(ctx.Context(), stagingPath(record), 15*time.Minute, storage.ContentType(record.Type))
		if err != nil {
			return nil, err
		}
		ticket.URL, ticket.Method = signed.URL, signed.Method
		for name, value := range signed.Header {
			// Browsers supply Host themselves. It must never be set by XHR.
			if !strings.EqualFold(name, "Host") {
				ticket.Headers[name] = value
			}
		}
	}
	if err := state.kit.DB().TransactionContext(ctx.Context(), func(txCtx context.Context) error {
		if err := state.kit.Events().Emit(txCtx, contract.EventFileCreating, contract.FileCreatingEvent{
			ID:        record.ID,
			Size:      record.Size,
			Completed: false,
		}); err != nil {
			return err
		}
		_, err := state.kit.DB().Use[model.UploadedFile]().Create(txCtx, record)
		return err
	}); err != nil {
		return nil, err
	}
	return &struct {
		Data uploadTicket `json:"data"`
	}{Data: ticket}, nil
}

func (state *storageState) ticketLock(ctx *route.Context, id string, fn func() error) error {
	original := ctx.Context()
	defer ctx.SetContext(original)
	key := "aula:system:upload:" + id
	if part := state.kit.Partition(original); part != "" {
		key = fmt.Sprintf("aula:system:p:%d:%s:upload:%s", len(part), part, id)
	}
	return state.kit.Locker().With(ctx.Context(), key, func(callCtx context.Context) error { ctx.SetContext(callCtx); return fn() }, lock.AutoRenew(true))
}

func (state *storageState) receiveUpload(ctx *route.Context) error {
	if state.service.DB == nil {
		return ctx.Error(http.StatusNotFound, "Upload is unavailable before database configuration")
	}
	id := ctx.Param[string]("ticket")
	// Validate the ticket before acquiring a distributed lock on an unauthenticated endpoint.
	candidate, err := state.kit.DB().Use[model.UploadedFile]().Where("ID", id).Where("Private", false).First(ctx.Context())
	if err != nil {
		return err
	}
	if candidate == nil || candidate.Completed || !candidate.Backend || candidate.ExpiresAt < time.Now().Unix() {
		return ctx.Error(http.StatusNotFound, "Upload ticket is invalid or expired")
	}
	return state.ticketLock(ctx, id, func() error {
		record, err := state.kit.DB().Use[model.UploadedFile]().Where("ID", id).Where("Private", false).First(ctx.Context())
		if err != nil {
			return err
		}
		if record == nil || record.Completed || !record.Backend || record.ExpiresAt < time.Now().Unix() {
			return ctx.Error(http.StatusNotFound, "Upload ticket is invalid or expired")
		}
		disk, _, err := state.service.Disk(ctx.Context(), record.Storage, true)
		if err != nil {
			return ctx.Error(http.StatusBadRequest, err)
		}
		ctx.Request().Body = http.MaxBytesReader(ctx.Response(), ctx.Request().Body, record.Size)
		if err := streamUpload(ctx, disk, stagingPath(record), record, ctx.Request().Body, "Uploaded size does not match the ticket", "Uploaded content does not match the image type"); err != nil {
			return err
		}
		ctx.Response().WriteHeader(http.StatusNoContent)
		return nil
	})
}

func (state *storageState) completeUpload(ctx *route.Context, input *uploadInput) (*struct {
	Data uploadedFile `json:"data"`
}, error) {
	if strings.TrimSpace(input.Ticket) == "" {
		return nil, ctx.Error(http.StatusNotFound, "Upload ticket not found")
	}
	var result uploadedFile
	err := state.ticketLock(ctx, input.Ticket, func() error {
		record, err := state.kit.DB().Use[model.UploadedFile]().Where("ID", input.Ticket).Where("Private", false).First(ctx.Context())
		if err != nil {
			return err
		}
		if record == nil || record.OwnerID != uploadOwner(ctx) {
			return ctx.Error(http.StatusNotFound, "Upload ticket not found")
		}
		disk, configured, err := state.service.Disk(ctx.Context(), record.Storage, !record.Completed)
		if err != nil {
			return ctx.Error(http.StatusBadRequest, err)
		}
		if !record.Completed {
			if record.ExpiresAt < time.Now().Unix() {
				return ctx.Error(http.StatusBadRequest, "Upload ticket has expired")
			}
			objectPath := stagingPath(record)
			pending, err := disk.Exists(ctx.Context(), objectPath)
			if err != nil {
				return err
			}
			if !pending {
				objectPath = record.Path
			}
			reader, info, err := disk.Get(ctx.Context(), objectPath)
			if err != nil {
				return ctx.Error(http.StatusBadRequest, "Uploaded object is not available")
			}
			prefix, readErr := io.ReadAll(io.LimitReader(reader, 512))
			closeErr := reader.Close()
			if readErr != nil || closeErr != nil {
				return errors.Join(readErr, closeErr)
			}
			if info.Size != record.Size || (isInlineImage(record.Type) && http.DetectContentType(prefix) != record.Type) {
				_ = disk.Delete(ctx.Context(), objectPath)
				return ctx.Error(http.StatusBadRequest, "Uploaded object does not match the ticket")
			}
			if pending {
				// Publish under another key so replaying the signed PUT cannot replace a completed file.
				if err := disk.Move(ctx.Context(), objectPath, record.Path, storage.ContentType(record.Type), storage.CopyIfMatch(info.ETag)); err != nil {
					return err
				}
			}
			if err := state.kit.DB().TransactionContext(ctx.Context(), func(txCtx context.Context) error {
				changed, err := state.kit.DB().Use[model.UploadedFile]().Where("ID", record.ID).Where("Completed", false).Update(txCtx, oro.Map{"Completed": true})
				if err != nil || changed == 0 {
					return err
				}
				return state.kit.EmitAfterCommit(txCtx, contract.EventFileCompleted, contract.FileCompletedEvent{
					ID:   record.ID,
					Size: record.Size,
				})
			}); err != nil {
				return err
			}
			record.Completed = true
		}
		result = fileResult(record, configured)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &struct {
		Data uploadedFile `json:"data"`
	}{Data: result}, nil
}

func fileResult(record *model.UploadedFile, configured *model.Storage) uploadedFile {
	fileURL := "/api/system/files/" + record.ID + "/" + url.PathEscape(record.Name)
	if configured != nil && configured.URL != "" {
		fileURL = files.ObjectURL(configured.URL, configured.Prefix, record.Path)
	}
	return uploadedFile{ID: record.ID, Name: record.Name, Path: record.Path, Storage: record.Storage, URL: fileURL, Size: record.Size, Type: record.Type, ContentType: record.Type}
}

func withMultipartUpload(ctx *route.Context, settings service.UploadSettings, handle func(uploadInput, io.Reader) error) error {
	ctx.Request().Body = http.MaxBytesReader(ctx.Response(), ctx.Request().Body, (settings.MaxSize<<20)+(1<<20))
	file, header, err := ctx.Request().FormFile("file")
	if ctx.Request().MultipartForm != nil {
		defer ctx.Request().MultipartForm.RemoveAll()
	}
	if err != nil {
		return ctx.Error(http.StatusBadRequest, "A file within the upload limit is required")
	}
	defer file.Close()
	return handle(uploadInput{Name: header.Filename, Size: header.Size, Type: header.Header.Get("Content-Type")}, file)
}

func streamUpload(ctx *route.Context, disk storage.Disk, targetPath string, record *model.UploadedFile, src io.Reader, sizeMsg, typeMsg string) error {
	err := files.StreamUpload(ctx.Context(), disk, targetPath, record.Size, record.Type, src)
	var maxErr *http.MaxBytesError
	switch {
	case errors.Is(err, files.ErrUploadSize) || errors.As(err, &maxErr):
		return ctx.Error(http.StatusBadRequest, sizeMsg)
	case errors.Is(err, files.ErrUploadType):
		return ctx.Error(http.StatusBadRequest, typeMsg)
	default:
		return err
	}
}

func readUpload(ctx *route.Context, record *model.UploadedFile, file io.Reader) ([]byte, error) {
	data, err := core.ReadAllLimit(file, record.Size)
	if errors.Is(err, core.ErrTooLarge) {
		return nil, ctx.Error(http.StatusBadRequest, "Uploaded content does not match its metadata")
	}
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != record.Size || (isInlineImage(record.Type) && http.DetectContentType(data) != record.Type) {
		return nil, ctx.Error(http.StatusBadRequest, "Uploaded content does not match its metadata")
	}
	return data, nil
}

func (state *storageState) upload(ctx *route.Context) error {
	settings, err := state.service.Settings(ctx.Context())
	if err != nil {
		return err
	}
	return withMultipartUpload(ctx, settings, func(input uploadInput, file io.Reader) error {
		input.Storage = ctx.Request().FormValue("storage")
		record, disk, configured, err := state.prepare(ctx, input, settings, true)
		if err != nil {
			return ctx.Error(http.StatusBadRequest, err)
		}
		if err := streamUpload(ctx, disk, record.Path, record, file, "Uploaded content does not match its metadata", "Uploaded content does not match its metadata"); err != nil {
			return err
		}
		record.Completed = true
		if err := state.kit.DB().TransactionContext(ctx.Context(), func(txCtx context.Context) error {
			if err := state.kit.Events().Emit(txCtx, contract.EventFileCreating, contract.FileCreatingEvent{
				ID:        record.ID,
				Size:      record.Size,
				Completed: true,
			}); err != nil {
				return err
			}
			_, err := state.kit.DB().Use[model.UploadedFile]().Create(txCtx, record)
			return err
		}); err != nil {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx.Context()), 5*time.Second)
			defer cancel()
			_ = disk.Delete(cleanup, record.Path)
			return err
		}
		return ctx.JSON(map[string]any{"data": fileResult(record, configured)})
	})
}

func (state *storageState) download(ctx *route.Context) error {
	if state.service.DB == nil {
		return ctx.Error(http.StatusNotFound, "File not found")
	}
	record, err := state.kit.DB().Use[model.UploadedFile]().Where("ID", ctx.Param[string]("id")).Where("Completed", true).Where("Private", false).Where("Retired", false).First(ctx.Context())
	if err != nil {
		return err
	}
	if record == nil || record.Name != ctx.Param[string]("name") || record.Storage == storage.DiskPrivate {
		return ctx.Error(http.StatusNotFound, "File not found")
	}
	disk, _, err := state.service.Disk(ctx.Context(), record.Storage, false)
	if err != nil {
		return ctx.Error(http.StatusNotFound, "Storage is unavailable")
	}
	reader, info, err := disk.Get(ctx.Context(), record.Path)
	if err != nil {
		return ctx.Error(http.StatusNotFound, "File not found")
	}
	defer reader.Close()
	ctx.Response().Header().Set("Content-Type", record.Type)
	ctx.Response().Header().Set("X-Content-Type-Options", "nosniff")
	ctx.Response().Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	if !isInlineImage(record.Type) {
		ctx.Response().Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": record.Name}))
	}
	if seeker, ok := reader.(io.ReadSeeker); ok {
		http.ServeContent(ctx.Response(), ctx.Request(), record.Name, info.LastModified, seeker)
		return nil
	}
	ctx.Response().Header().Set("Content-Length", fmt.Sprint(info.Size))
	_, err = io.Copy(ctx.Response(), reader)
	return err
}

func safeExtension(filename string) string {
	extension := strings.ToLower(filepath.Ext(filepath.Base(filename)))
	if len(extension) < 2 || len(extension) > 12 {
		return ""
	}
	for _, char := range extension[1:] {
		if (char < 'a' || char > 'z') && (char < '0' || char > '9') {
			return ""
		}
	}
	return extension
}

func registerUploads(kit *aula.Kit) error {
	state := newStorageState(kit)
	for _, resource := range [][3]string{
		{"system.config", "Upload settings", "system.config.title"},
		{"system.upload", "File uploads", "system.uploads"},
	} {
		if err := kit.Permissions().Resource(resource[0], resource[1], resource[2]); err != nil {
			return err
		}
	}
	admin := kit.Admin()
	route.Get[emptyInput, uploadSettingsOutput](admin, "/system/config", func(ctx *route.Context, _ *emptyInput) (*uploadSettingsOutput, error) {
		settings, err := state.service.Settings(ctx.Context())
		return &uploadSettingsOutput{Data: settings}, err
	}).Name("system.config.show").Summary("Read system upload settings")
	route.Put[service.UploadSettings, uploadSettingsOutput](admin, "/system/config", func(ctx *route.Context, input *service.UploadSettings) (*uploadSettingsOutput, error) {
		if err := state.configure(ctx, func() error { return state.service.SaveSettings(ctx.Context(), *input) }); err != nil {
			return nil, ctx.Error(http.StatusBadRequest, err)
		}
		settings, err := state.service.Settings(ctx.Context())
		return &uploadSettingsOutput{Data: settings}, err
	}).Name("system.config.edit").Summary("Select default storage, upload mode and file limits").Meta(aula.AdminAPIRequireApproval, true)
	admin.Post("/upload", state.upload).Name("system.upload.create").Summary("Upload a file through the backend").
		Schema(route.TypedSchema[struct {
			File core.UploadFile `file:"file" required:"true" desc:"File to upload"`
		}, map[string]any]())
	route.Post[uploadInput, struct {
		Data uploadTicket `json:"data"`
	}](admin, "/upload/sign", state.signUpload).Name("system.upload.sign").Meta("labelKey", "system.action.uploadSign").Summary("Authorize an upload and issue a Lumi upload ticket")
	route.Post[uploadInput, struct {
		Data uploadedFile `json:"data"`
	}](admin, "/upload/complete", state.completeUpload).Name("system.upload.complete").Meta("labelKey", "system.action.uploadComplete").Summary("Verify and publish an owned upload")
	public := kit.RouteRegistry().Group("/api/system").SkipDoc()
	public.Put("/uploads/{ticket}", state.receiveUpload).Name("system.upload.receive").SkipAuth().SkipPermission()
	public.Get("/files/{id}/{name}", state.download).Name("system.upload.download").SkipAuth().SkipPermission()
	return nil
}
