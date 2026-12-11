package admin

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/service"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/route"
)

// maxLanguagePack bounds an uploaded language pack.
const maxLanguagePack = 2 << 20

type languageController struct {
	kit       *aula.Kit
	languages *service.Languages
}

// registerLanguages mounts language management. Module locale files stay
// the base of every text; what an administrator adds or changes here is
// stored and layered over them.
type languageCodeInput struct {
	Code string `param:"code" desc:"Locale code (e.g. zh-CN, en-US)"`
}

type languageCreateInput struct {
	Code string `json:"code" required:"true" desc:"BCP-47 locale code"`
	Name string `json:"name" required:"true" desc:"Language display name"`
}

type languageUpdateInput struct {
	Code    string  `param:"code" desc:"Locale code"`
	Name    *string `json:"name" desc:"Updated language display name"`
	Enabled *bool   `json:"enabled" desc:"Whether the language is enabled"`
}

type languageExportInput struct {
	Code    string `param:"code" desc:"Locale code"`
	Missing string `query:"missing" desc:"Set to 1 or true to export only missing keys"`
}

type languageImportInput struct {
	Code string            `param:"code" desc:"Locale code"`
	Pack map[string]string `body:"json" desc:"JSON object mapping translation keys to localized strings"`
}

func registerLanguages(kit *aula.Kit, languages *service.Languages) error {
	c := &languageController{kit: kit, languages: languages}
	if err := kit.Permissions().Resource("system.language", "Languages", "system.languages"); err != nil {
		return err
	}
	if err := kit.Pages().Add(aula.PageRoute{Name: "system.language.list", Path: "/system/languages", Module: "pages/languages.js", Title: "Languages", TitleKey: "system.languages"}); err != nil {
		return err
	}
	if err := kit.Menus().Add(menu.Preset("system.language.list").Icon("translate").Parent("system.config")); err != nil {
		return err
	}
	resource := kit.Admin().Resource("/system/languages").Name("system.language")
	resource.Get("list", "", c.list).Summary("List languages").Schema(route.TypedSchema[emptyInput, core.Map]())
	resource.Post("create", "", c.create).Summary("Add a language").Use(audited(kit)).Schema(route.TypedSchema[languageCreateInput, core.Map]())
	resource.Put("edit", "/{code}", c.update).Summary("Rename, enable or disable a language").Use(audited(kit)).Schema(route.TypedSchema[languageUpdateInput, core.Map]())
	resource.Delete("delete", "/{code}", c.remove).Summary("Delete an added language and its texts").Use(audited(kit)).Schema(route.TypedSchema[languageCodeInput, core.Map]())
	resource.Get("export", "/{code}/export", c.export).Summary("Download a language pack").Schema(route.TypedSchema[languageExportInput, map[string]string]())
	resource.Post("import", "/{code}/import", c.importPack).Summary("Import a language pack").Use(audited(kit)).Schema(route.TypedSchema[languageImportInput, core.Map]())
	return nil
}

// languageFailure turns a language validation error into a field error or
// a 404, in the requester's language.
func languageFailure(kit *aula.Kit, ctx *route.Context, err error) error {
	var invalid *service.LanguageError
	if !errors.As(err, &invalid) {
		return err
	}
	key := "system.language.error." + invalid.Code
	if invalid.Missing {
		return ctx.Error(http.StatusNotFound, key)
	}
	message := kit.Translator(ctx)(key, invalid.Message)
	return aula.FieldErrors(message, map[string]string{invalid.Field: message})
}

func (c *languageController) list(ctx *route.Context) error {
	items, err := c.languages.List(ctx.Context())
	if err != nil {
		return err
	}
	ctx.Response().Header().Set("Cache-Control", "no-store")
	return ctx.JSON(core.Map{"data": items})
}

func (c *languageController) create(ctx *route.Context) error {
	var request struct {
		Values struct {
			Code string `json:"code"`
			Name string `json:"name"`
		} `body:"json"`
	}
	if err := ctx.Bind(&request); err != nil {
		return ctx.Error(http.StatusBadRequest, err)
	}
	item, err := c.languages.Create(ctx.Context(), request.Values.Code, request.Values.Name)
	if err != nil {
		return languageFailure(c.kit, ctx, err)
	}
	return ctx.JSON(core.Map{"data": item})
}

func (c *languageController) update(ctx *route.Context) error {
	// A field left out keeps its value, so the list's switch sends enabled alone.
	var request struct {
		Values struct {
			Name    *string `json:"name"`
			Enabled *bool   `json:"enabled"`
		} `body:"json"`
	}
	if err := ctx.Bind(&request); err != nil {
		return ctx.Error(http.StatusBadRequest, err)
	}
	item, err := c.languages.Update(ctx.Context(), ctx.Param[string]("code"), request.Values.Name, request.Values.Enabled)
	if err != nil {
		return languageFailure(c.kit, ctx, err)
	}
	return ctx.JSON(core.Map{"data": item})
}

func (c *languageController) remove(ctx *route.Context) error {
	if err := c.languages.Delete(ctx.Context(), ctx.Param[string]("code")); err != nil {
		return languageFailure(c.kit, ctx, err)
	}
	return ctx.JSON(core.Map{"data": core.Map{"ok": true}})
}

// export downloads a language pack: one JSON object of key → text, the
// format of a module locale file and of an import.
func (c *languageController) export(ctx *route.Context) error {
	code := ctx.Param[string]("code")
	missing := ctx.Query[string]("missing")
	pack, err := c.languages.Export(ctx.Context(), code, missing == "1" || missing == "true")
	if err != nil {
		return languageFailure(c.kit, ctx, err)
	}
	// Keys are written in order, so two exports can be compared.
	body, err := json.MarshalIndent(pack, "", "  ")
	if err != nil {
		return err
	}
	header := ctx.Response().Header()
	header.Set("Cache-Control", "no-store")
	header.Set("Content-Disposition", `attachment; filename="`+code+`.json"`)
	return ctx.Blob("application/json; charset=utf-8", append(body, '\n'))
}

// importPack reads a language pack from a JSON body or an uploaded file.
func (c *languageController) importPack(ctx *route.Context) error {
	translate := c.kit.Translator(ctx)
	invalid := func() error {
		message := translate("system.language.error.pack", "A language pack is a JSON object of keys and texts")
		return aula.FieldErrors(message, map[string]string{"file": message})
	}
	tooLarge := func(err error) bool {
		var limit *http.MaxBytesError
		return errors.As(err, &limit)
	}
	large := func() error {
		return ctx.Error(http.StatusRequestEntityTooLarge, "system.language.error.packLarge")
	}
	request := ctx.Request()
	request.Body = http.MaxBytesReader(ctx.Response(), request.Body, maxLanguagePack)
	var reader io.Reader = request.Body
	if mediaType, _, _ := mime.ParseMediaType(request.Header.Get("Content-Type")); strings.HasPrefix(mediaType, "multipart/") {
		file, _, err := request.FormFile("file")
		if request.MultipartForm != nil {
			defer request.MultipartForm.RemoveAll()
		}
		if tooLarge(err) {
			return large()
		}
		if err != nil {
			return invalid()
		}
		defer file.Close()
		reader = file
	}
	data, err := io.ReadAll(reader)
	if tooLarge(err) {
		return large()
	}
	if err != nil {
		return ctx.Error(http.StatusBadRequest, err)
	}
	var pack map[string]string
	if err := json.Unmarshal(data, &pack); err != nil || pack == nil {
		return invalid()
	}
	result, err := c.languages.Import(ctx.Context(), ctx.Param[string]("code"), pack)
	if err != nil {
		return languageFailure(c.kit, ctx, err)
	}
	return ctx.JSON(core.Map{"data": result})
}
