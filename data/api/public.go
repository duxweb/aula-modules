package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/data/internal/cmsservice"
	"github.com/duxweb/aula-modules/data/internal/model"
	"github.com/duxweb/aula-modules/data/internal/spec"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/route"
)

type slugInput struct {
	Slug string `param:"slug"`
}
type entryPath struct {
	slugInput
	ID uint64 `param:"id"`
}
type publicSubmit struct {
	slugInput
	Data map[string]any `json:"data" desc:"Public field values"`
}
type uploadPath struct {
	slugInput
	Field string          `param:"field"`
	File  core.UploadFile `file:"file" validate:"required"`
}
type publicList struct {
	slugInput
	Keyword  string `query:"keyword"`
	Page     int    `query:"page"`
	PageSize int    `query:"pageSize"`
	Sort     string `query:"sort"`
}
type filePath struct {
	slugInput
	Field   string `param:"field"`
	Token   string `param:"token"`
	EntryID uint64 `query:"entry_id"`
	Ticket  string `query:"ticket"`
}
type controller struct {
	k *aula.Kit
	s *cmsservice.Service
}

func Register(k *aula.Kit, s *cmsservice.Service) {
	c := controller{k, s}
	g := k.RouteRegistry().Group("/api/data").SkipDoc().SkipAuth().SkipPermission()
	g.Get("/{slug}", c.list).Name("data.public.list").Summary("List published public entries").Schema(route.TypedSchema[publicList, map[string]any]())
	g.Get("/{slug}/{id}", c.show).Name("data.public.show").Summary("Read a published public entry").Schema(route.TypedSchema[entryPath, map[string]any]())
	g.Get("/{slug}/form.json", c.form).Name("data.public.form").Summary("Read a public submission form").Schema(route.TypedSchema[slugInput, spec.Spec]())
	g.Post("/{slug}/submit", c.submit).Name("data.public.submit").Summary("Submit a public form").Schema(route.TypedSchema[publicSubmit, map[string]any]())
	g.Post("/{slug}/uploads/{field}", c.upload).Name("data.public.upload").Summary("Upload a public form attachment").Schema(route.TypedSchema[uploadPath, cmsservice.UploadedFile]())
	g.Get("/{slug}/files/{field}/{token}", c.file(true)).Name("data.public.file").Summary("Download a published public field attachment").Schema(route.TypedSchema[filePath, []byte]())
	k.Admin().Get("/data/{slug}/files/{field}/{token}", c.file(false)).Name("data.entry.file").SkipPermission().Summary("Download an entry attachment").Schema(route.TypedSchema[filePath, []byte]())
	c.shell()
}
func (c controller) list(r *route.Context) error {
	result, err := c.s.PublicEntries(r.Context(), r.Param[string]("slug"), cmsservice.ParseEntryQuery(r.Request().URL.Query()))
	if err != nil {
		return err
	}
	rows := make([]map[string]any, 0, len(result.Items))
	for _, row := range result.Items {
		rows = append(rows, cmsservice.PublicEntryDocument(row))
	}
	return r.JSON(map[string]any{"data": rows, "meta": map[string]any{"total": result.Total}})
}
func (c controller) show(r *route.Context) error {
	row, err := c.s.PublicEntry(r.Context(), r.Param[string]("slug"), r.Param[uint64]("id"))
	if err != nil {
		return err
	}
	return r.JSON(map[string]any{"data": cmsservice.PublicEntryDocument(row)})
}
func (c controller) form(r *route.Context) error {
	col, err := c.s.PublicCollection(r.Context(), r.Param[string]("slug"), true)
	if err != nil {
		return err
	}
	locale := r.Lang()
	if locale == "" {
		locale = r.Request().Header.Get("Accept-Language")
	}
	if err = c.publicOptions(r.Context(), col.Fields, locale); err != nil {
		return err
	}
	r.Set("Cache-Control", "no-store")
	return r.JSON(spec.CompileFormSpec(*col, spec.FormSpecOptions{Mode: "public_form"}))
}
func (c controller) publicOptions(ctx context.Context, fields []model.FieldSchema, language string) error {
	for i := range fields {
		f := &fields[i]
		if !f.Public {
			continue
		}
		if f.Dictionary != "" {
			options, err := c.s.DictionaryOptions(ctx, f.Dictionary, language)
			if err != nil {
				return err
			}
			f.Options = options
			f.Dictionary = ""
		}
		if f.Relation != nil {
			f.Options = nil
			if f.Relation.Collection != "" {
				target, err := c.s.PublicCollection(ctx, f.Relation.Collection, false)
				var missing *aula.HTTPError
				if err != nil && !(errors.As(err, &missing) && missing.Status == http.StatusNotFound) {
					return err
				}
				if target != nil {
					f.PublicOptionsResource = target.Slug
					f.PublicOptionsLabel = "id"
					label := f.Relation.LabelField
					if label == "" || label == "title" {
						label = target.TitleField
					}
					for _, field := range target.Fields {
						if field.Public && field.Key == label {
							f.PublicOptionsLabel = field.Key
							break
						}
					}
				}
			}
		}
		if err := c.publicOptions(ctx, f.Subfields, language); err != nil {
			return err
		}
	}
	return nil
}
func (c controller) allow(r *route.Context, upload bool) (*model.Collection, error) {
	col, err := c.s.PublicCollection(r.Context(), r.Param[string]("slug"), true)
	if err != nil {
		return nil, err
	}
	if upload {
		err = c.s.AllowUpload(r.Context(), col, r.IP())
	} else {
		err = c.s.AllowSubmission(r.Context(), col, r.IP())
	}
	if err != nil {
		if e, ok := err.(*aula.HTTPError); ok && e.Status == 429 {
			r.Set("Retry-After", "60")
		}
		return nil, err
	}
	return col, nil
}
func (c controller) submit(r *route.Context) error {
	col, e := c.allow(r, false)
	if e != nil {
		return e
	}
	body := http.MaxBytesReader(r.Response(), r.Request().Body, 2<<20)
	defer body.Close()
	var data map[string]any
	dec := json.NewDecoder(body)
	if e = dec.Decode(&data); e != nil || data == nil {
		return r.Error(400, "Expected a JSON object")
	}
	if dec.Decode(new(any)) != io.EOF {
		return r.Error(400, "Expected a single JSON object")
	}
	if scoped, ok := data["data"].(map[string]any); ok {
		data = scoped
	}
	row, e := c.s.Submit(r.Context(), col.Slug, r.IP(), data)
	if e != nil {
		return cmsservice.TranslateError(e, c.k.Translator(r))
	}
	return r.JSON(map[string]any{"data": map[string]any{"id": row.ID}, "message": col.Access.SubmitSuccessMessage})
}
func (c controller) upload(r *route.Context) error {
	col, e := c.allow(r, true)
	if e != nil {
		return e
	}
	req := r.Request()
	req.Body = http.MaxBytesReader(r.Response(), req.Body, cmsservice.MaxUploadBytes+(1<<16))
	if e = req.ParseMultipartForm(1 << 20); e != nil {
		return r.Error(400, "Invalid multipart upload")
	}
	if req.MultipartForm != nil {
		defer req.MultipartForm.RemoveAll()
	}
	reader, h, e := req.FormFile("file")
	if e != nil {
		return r.Error(400, "Select a file")
	}
	defer reader.Close()
	out, e := c.s.StorePublicFile(r.Context(), col, r.Param[string]("field"), h.Filename, reader)
	if e != nil {
		return e
	}
	return r.JSON(out)
}
func (c controller) file(public bool) route.Handler {
	return func(r *route.Context) error {
		token := r.Param[string]("token")
		reader, info, err := c.s.ReadFile(r.Context(), r.Param[string]("slug"), r.Param[string]("field"), token, r.Query[uint64]("entry_id"), r.Query[string]("ticket"), public)
		if err != nil {
			return err
		}
		defer reader.Close()
		kind := info.ContentType
		if kind == "" {
			kind = "application/octet-stream"
		}
		r.Set("X-Content-Type-Options", "nosniff")
		r.Set("Cache-Control", "private, no-store")
		if !strings.HasPrefix(kind, "image/") {
			r.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", "attachment"+path.Ext(token)))
		}
		r.Set("Content-Type", kind)
		_, err = io.Copy(r.Response(), reader)
		return err
	}
}
func (c controller) shell() {
	g := c.k.RouteRegistry().Group("/data/forms").SkipDoc().SkipAuth().SkipPermission()
	g.Get("/{slug}", func(r *route.Context) error {
		col, e := c.s.PublicCollection(r.Context(), r.Param[string]("slug"), true)
		if e != nil {
			return e
		}
		r.Set("Cache-Control", "no-store")
		r.Set("Content-Type", "text/html; charset=utf-8")
		return c.k.RenderLumiShell(r.Response(), col.Name, "/data/forms/config.json")
	}).Name("data.forms.page")
	g.Get("/config.json", func(r *route.Context) error {
		locale := r.Lang()
		if locale == "" {
			locale = c.k.Locale(r.Request().Header.Get("Accept-Language"))
		}
		locales := c.k.Locales()
		translations := make(map[string]string, len(locales))
		for _, loc := range locales {
			translations[loc] = "/admin/i18n/" + url.PathEscape(loc)
		}
		fallback := "en-US"
		if _, ok := translations[fallback]; !ok {
			if len(locales) > 0 {
				fallback = locales[0]
			} else {
				fallback = locale
			}
		}
		manifest := map[string]any{"app": map[string]any{"id": "data-public", "title": "Forms"}, "routes": []any{map[string]any{"name": "data.public", "path": "/:slug", "public": true, "page": map[string]string{"module": "/admin/assets/data/pages/cms/public-form.js"}}}}
		return r.JSON(map[string]any{"basename": "/data/forms", "modules": []string{"/admin/assets/data/pages/cms/public-shell.js"}, "data": map[string]any{"url": "/api/data", "auth": false}, "auth": map[string]any{"tokenKey": "data-public"}, "panels": map[string]any{"manifestAuth": "public", "manifest": manifest}, "i18n": map[string]any{"locale": locale, "fallbackLocale": fallback, "translations": translations}})
	}).Name("data.forms.config")
}
