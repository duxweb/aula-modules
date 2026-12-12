package cmsservice

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/storage"
	"github.com/duxweb/runa/task"
)

const MaxUploadBytes int64 = 8 << 20

type UploadedFile struct {
	URL  string `json:"url"`
	Name string `json:"name"`
}
type uploadRef struct {
	CollectionID uint64
	Field, Token string
}
type fileTicket struct {
	CollectionID uint64 `json:"collection_id"`
	EntryID      uint64 `json:"entry_id,omitempty"`
	Field        string `json:"field"`
	Token        string `json:"token"`
	Admin        bool   `json:"admin,omitempty"`
}

func (ref uploadRef) path() string {
	return fmt.Sprintf("data/forms/%d/%s/%s", ref.CollectionID, ref.Field, ref.Token)
}

func (s *Service) issueFileTicket(ctx context.Context, ticket fileTicket, ttl time.Duration) (string, error) {
	if s.Kit == nil || s.Kit.Cache() == nil {
		return "", nil
	}
	store, err := s.Kit.Cache().Of[fileTicket]("")
	if err != nil {
		return "", err
	}
	var raw [16]byte
	if _, err = rand.Read(raw[:]); err != nil {
		return "", err
	}
	id := hex.EncodeToString(raw[:])
	if err = store.Set(ctx, "cms:file-ticket:"+id, ticket, ttl); err != nil {
		return "", err
	}
	return id, nil
}

func (s *Service) lookupFileTicket(ctx context.Context, id string) (fileTicket, bool) {
	if id == "" || s.Kit == nil || s.Kit.Cache() == nil {
		return fileTicket{}, false
	}
	store, err := s.Kit.Cache().Of[fileTicket]("")
	if err != nil {
		return fileTicket{}, false
	}
	t, ok, err := store.Get(ctx, "cms:file-ticket:"+id)
	if err != nil || !ok {
		return fileTicket{}, false
	}
	return t, true
}

func (s *Service) revokeUploadTickets(ctx context.Context, col *model.Collection, data map[string]any) {
	if s.Kit == nil || s.Kit.Cache() == nil || col == nil || len(data) == 0 {
		return
	}
	index, err := s.Kit.Cache().Of[string]("")
	if err != nil {
		return
	}
	tickets, err := s.Kit.Cache().Of[fileTicket]("")
	if err != nil {
		return
	}
	var visit func(any)
	visit = func(v any) {
		switch x := v.(type) {
		case string:
			raw, _, _ := strings.Cut(x, "?")
			if field, token, ok := parseStoredFile(raw); ok {
				refKey := "cms:upload-ticket:" + (uploadRef{col.ID, field, token}).path()
				if id, ok, err := index.Get(ctx, refKey); err == nil && ok && id != "" {
					_ = tickets.Delete(ctx, "cms:file-ticket:"+id)
					_ = index.Delete(ctx, refKey)
				}
			}
		case map[string]any:
			for _, u := range x {
				visit(u)
			}
		case []any:
			for _, u := range x {
				visit(u)
			}
		}
	}
	visit(data)
}

var uploadToken = regexp.MustCompile(`^[0-9a-f]{32}\.[a-z0-9]{2,5}$`)
var safeUploads = map[string]string{".pdf": "application/pdf", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp", ".txt": "text/plain", ".csv": "text/plain"}

func uploadURL(slug, field, token string) string {
	return "/api/data/" + slug + "/files/" + field + "/" + token
}
func getFileField(col *model.Collection, key string) (model.FieldSchema, error) {
	for _, f := range col.Fields {
		if f.Key == key && f.Public && (f.Type == "file" || f.Type == "image") {
			return f, nil
		}
	}
	return model.FieldSchema{}, &aula.HTTPError{Status: 404, Message: "Attachment field not found"}
}
func acceptedFile(f model.FieldSchema, ext, detected string) bool {
	if f.Type == "image" && !strings.HasPrefix(detected, "image/") {
		return false
	}
	if f.Accept == "" {
		return true
	}
	for _, v := range strings.Split(f.Accept, ",") {
		v = strings.ToLower(strings.TrimSpace(v))
		if v == ext || v == detected || strings.HasSuffix(v, "/*") && strings.HasPrefix(detected, strings.TrimSuffix(v, "*")) {
			return true
		}
	}
	return false
}
func (s *Service) StorePublicFile(ctx context.Context, col *model.Collection, key, name string, reader io.Reader) (UploadedFile, error) {
	f, err := getFileField(col, key)
	if err != nil {
		return UploadedFile{}, err
	}
	name = path.Base(strings.ReplaceAll(name, "\\", "/"))
	ext := strings.ToLower(path.Ext(name))
	data, err := io.ReadAll(io.LimitReader(reader, MaxUploadBytes+1))
	if err != nil {
		return UploadedFile{}, err
	}
	if len(data) == 0 || int64(len(data)) > MaxUploadBytes {
		return UploadedFile{}, aula.FieldErrors("Invalid attachment size", map[string]string{key: "Use a file up to 8 MiB"})
	}
	kind, _, _ := mime.ParseMediaType(http.DetectContentType(data))
	if safeUploads[ext] != kind || !acceptedFile(f, ext, kind) {
		return UploadedFile{}, aula.FieldErrors("Unsupported attachment", map[string]string{key: "File type does not match the field"})
	}
	var id [16]byte
	rand.Read(id[:])
	token := hex.EncodeToString(id[:]) + ext
	ref := uploadRef{col.ID, key, token}
	disk, err := s.Kit.Storage().Of(storage.DiskPrivate)
	if err != nil {
		return UploadedFile{}, err
	}
	if err = disk.Put(ctx, ref.path(), bytes.NewReader(data), storage.ContentType(kind)); err != nil {
		return UploadedFile{}, err
	}
	if _, err = s.Kit.Tasks().Dispatch(ctx, "data.upload.cleanup", ref, task.Queue("data"), task.Delay(24*time.Hour)); err != nil {
		return UploadedFile{}, errors.Join(err, disk.Delete(context.WithoutCancel(ctx), ref.path()))
	}
	link := uploadURL(col.Slug, key, token)
	if ticketID, ticketErr := s.issueFileTicket(ctx, fileTicket{CollectionID: col.ID, Field: key, Token: token}, 30*time.Minute); ticketErr == nil && ticketID != "" {
		if index, err := s.Kit.Cache().Of[string](""); err == nil {
			_ = index.Set(ctx, "cms:upload-ticket:"+ref.path(), ticketID, 30*time.Minute)
		}
		link += "?ticket=" + ticketID
	}
	return UploadedFile{link, name}, nil
}
func (s *Service) ValidatePublicUpload(ctx context.Context, col *model.Collection, key, raw string) error {
	clean, _, _ := strings.Cut(raw, "?")
	token := path.Base(clean)
	if !uploadToken.MatchString(token) || clean != uploadURL(col.Slug, key, token) {
		return aula.FieldErrors("Invalid attachment", map[string]string{key: "Select a file uploaded to this field"})
	}
	ref := uploadRef{col.ID, key, token}
	disk, e := s.Kit.Storage().Of(storage.DiskPrivate)
	if e != nil {
		return e
	}
	ok, e := disk.Exists(ctx, ref.path())
	if e != nil {
		return e
	}
	if !ok {
		return aula.FieldErrors("Attachment expired", map[string]string{key: "Upload this file again"})
	}
	return nil
}

// A stored link may still contain the collection's previous slug. The physical object
// belongs to a collection ID and a field, neither of which changes when the slug is renamed.
func parseStoredFile(raw string) (field, token string, ok bool) {
	ref, ok := strings.CutPrefix(raw, "/api/data/")
	if !ok {
		return "", "", false
	}
	parts := strings.Split(ref, "/")
	if len(parts) != 4 || parts[0] == "" || parts[1] != "files" || parts[2] == "" || !uploadToken.MatchString(parts[3]) {
		return "", "", false
	}
	return parts[2], parts[3], true
}
func containsFile(v any, field, token string) bool {
	switch item := v.(type) {
	case string:
		key, id, ok := parseStoredFile(item)
		return ok && key == field && id == token
	case []any:
		for _, one := range item {
			if containsFile(one, field, token) {
				return true
			}
		}
	case map[string]any:
		return containsFile(item["url"], field, token)
	}
	return false
}
func (s *Service) ReadFile(ctx context.Context, slug, key, token string, id uint64, ticket string, public bool) (io.ReadCloser, storage.FileInfo, error) {
	missing := &aula.HTTPError{Status: 404, Message: "Attachment not found"}
	if !uploadToken.MatchString(token) {
		return nil, storage.FileInfo{}, missing
	}
	if public && ticket != "" {
		t, ok := s.lookupFileTicket(ctx, ticket)
		if !ok || t.Field != key || t.Token != token {
			return nil, storage.FileInfo{}, missing
		}
		if t.Admin {
			if id == 0 || t.EntryID != id {
				return nil, storage.FileInfo{}, missing
			}
			col, err := enabledCollection(ctx, s.Kit.DB(), slug, false)
			if err != nil || col == nil || col.ID != t.CollectionID {
				return nil, storage.FileInfo{}, missing
			}
			row, err := s.Kit.DB().Use[model.Entry]().Where("CollectionID", t.CollectionID).Where("ID", id).First(ctx)
			if err != nil {
				return nil, storage.FileInfo{}, err
			}
			if row == nil || !containsFile(row.Data[key], key, token) {
				return nil, storage.FileInfo{}, missing
			}
		} else {
			if id != 0 || t.EntryID != 0 {
				return nil, storage.FileInfo{}, missing
			}
			col, err := s.PublicCollection(ctx, slug, true)
			if err != nil || col == nil || col.ID != t.CollectionID {
				return nil, storage.FileInfo{}, missing
			}
		}
		ref := uploadRef{t.CollectionID, key, token}
		disk, err := s.Kit.Storage().Of(storage.DiskPrivate)
		if err != nil {
			return nil, storage.FileInfo{}, err
		}
		return disk.Get(ctx, ref.path())
	}
	if id == 0 {
		return nil, storage.FileInfo{}, missing
	}
	var row *model.Entry
	var err error
	if public {
		row, err = s.PublicEntry(ctx, slug, id)
	} else {
		row, err = s.Entry(ctx, slug, id)
	}
	if err != nil {
		return nil, storage.FileInfo{}, err
	}
	if row == nil || !containsFile(row.Data[key], key, token) {
		return nil, storage.FileInfo{}, missing
	}
	ref := uploadRef{row.CollectionID, key, token}
	disk, err := s.Kit.Storage().Of(storage.DiskPrivate)
	if err != nil {
		return nil, storage.FileInfo{}, err
	}
	return disk.Get(ctx, ref.path())
}
func (s *Service) expireUpload(ctx context.Context, ref uploadRef) error {
	// Keep submitted attachments, discard uploads abandoned before a submission.
	if !uploadToken.MatchString(ref.Token) {
		return errors.New("invalid upload token")
	}
	q := s.Kit.DB().Use[model.Entry]().UsePrimary().Where("CollectionID", ref.CollectionID).Where("Data", "like", "%"+ref.Token+"%")
	n, err := q.Count(ctx)
	if err != nil || n > 0 {
		return err
	}
	disk, err := s.Kit.Storage().Of(storage.DiskPrivate)
	if err != nil {
		return err
	}
	return disk.Delete(ctx, ref.path())
}

// Attach the owning entry to download URLs, letting downloads recheck its current read permission.
// For admin entries, issue a short-lived ticket so browser <img> and download links work without Bearer headers.
func (s *Service) entryFiles(ctx context.Context, data map[string]any, slug string, colID, id uint64, public bool) map[string]any {
	var visit func(any) any
	visit = func(v any) any {
		switch x := v.(type) {
		case string:
			if key, token, ok := parseStoredFile(x); ok {
				base := uploadURL(slug, key, token)
				if !public {
					if s != nil {
						if ticket, err := s.issueFileTicket(ctx, fileTicket{CollectionID: colID, EntryID: id, Field: key, Token: token, Admin: true}, 15*time.Minute); err == nil && ticket != "" {
							return base + "?entry_id=" + strconv.FormatUint(id, 10) + "&ticket=" + ticket
						}
					}
					base = strings.Replace(base, "/api/data/", "/api/admin/data/", 1)
				}
				return base + "?entry_id=" + strconv.FormatUint(id, 10)
			}
		case map[string]any:
			r := make(map[string]any, len(x))
			for k, u := range x {
				r[k] = visit(u)
			}
			return r
		case []any:
			r := make([]any, len(x))
			for i, u := range x {
				r[i] = visit(u)
			}
			return r
		}
		return v
	}
	return visit(data).(map[string]any)
}
func cleanEntryFileLinks(data map[string]any) {
	var clean func(any) any
	clean = func(v any) any {
		switch x := v.(type) {
		case string:
			if (strings.HasPrefix(x, "/api/admin/data/") || strings.HasPrefix(x, "/api/data/")) && strings.Contains(x, "/files/") {
				raw, _, _ := strings.Cut(x, "?")
				if uploadToken.MatchString(path.Base(raw)) {
					return strings.Replace(raw, "/api/admin/data/", "/api/data/", 1)
				}
			}
		case map[string]any:
			for k, a := range x {
				x[k] = clean(a)
			}
		case []any:
			for i, a := range x {
				x[i] = clean(a)
			}
		}
		return v
	}
	clean(data)
}
func PublicEntryDocument(row *model.Entry) map[string]any {
	var svc *Service
	fields := svc.entryFiles(context.Background(), map[string]any(row.Data), row.CollectionSlug, row.CollectionID, row.ID, true)
	fields["id"] = row.ID
	return fields
}

// uploadRefs only accepts private form URLs belonging to their own field.
// Other links, including references in free text, are not deletion candidates.
func uploadRefs(collectionID uint64, data model.Document) map[uploadRef]struct{} {
	refs := map[uploadRef]struct{}{}
	for key, value := range data {
		if !keyPattern.MatchString(key) {
			continue
		}
		values, ok := sliceValue(value)
		if !ok {
			values = []any{value}
		}
		for _, item := range values {
			if obj, ok := item.(map[string]any); ok {
				item = obj["url"]
			}
			link, ok := item.(string)
			if !ok {
				continue
			}
			raw, _, _ := strings.Cut(link, "?")
			if field, token, valid := parseStoredFile(raw); valid && field == key {
				refs[uploadRef{collectionID, field, token}] = struct{}{}
			}
		}
	}
	return refs
}

// Retire uploaded objects only after the entry transaction commits. Reuse the
// delayed cleanup worker's reference check so shared files survive edits.
func (s *Service) retireUploads(ctx context.Context, tx *oro.DB, id uint64, old, next model.Document) error {
	if len(old) == 0 {
		return nil
	}
	refs := uploadRefs(id, old)
	if len(refs) == 0 {
		return nil
	}
	for keep := range uploadRefs(id, next) {
		delete(refs, keep)
	}
	if len(refs) == 0 {
		return nil
	}
	return tx.OnCommit(func() {
		done, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		for ref := range refs {
			if err := s.expireUpload(done, ref); err != nil {
				retry, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				_, dispatchErr := s.Kit.Tasks().Dispatch(retry, "data.upload.cleanup", ref, task.Queue("data"))
				stop()
				if dispatchErr != nil {
					s.Kit.Logger().ErrorContext(ctx, "CMS attachment cleanup failed", "error", errors.Join(err, dispatchErr))
				}
			}
		}
	})
}
