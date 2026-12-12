package admin

import (
	"context"
	"net/http"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/aula-modules/ai/internal/service"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/route"
)

type skillPayload struct {
	Slug        string                    `json:"slug" required:"true" desc:"Unique URL-safe skill identifier"`
	Name        string                    `json:"name" required:"true" desc:"Skill display name"`
	Icon        string                    `json:"icon" desc:"HugeIcons icon name"`
	Color       string                    `json:"color" desc:"Hex color"`
	Description string                    `json:"description" desc:"Short description for on-demand skill discovery"`
	Content     string                    `json:"content" required:"true" desc:"Markdown instruction content"`
	InjectMode  string                    `json:"inject_mode" desc:"Injection mode: always or on_demand"`
	SourceType  string                    `json:"source_type" desc:"Origin: manual, url, github, zip, or market"`
	SourceURL   string                    `json:"source_url" desc:"Origin URL or repository reference"`
	SourceRef   string                    `json:"source_ref" desc:"Origin branch, tag, or commit"`
	Version     string                    `json:"version" desc:"Skill version"`
	Files       []service.SkillFileRecord `json:"files" desc:"Pure-text reference or template files"`
	Enabled     *bool                     `json:"enabled" desc:"Whether the skill is enabled"`
}

type skillImportInput struct {
	Markdown string `json:"markdown" required:"true" desc:"SKILL.md markdown content with YAML frontmatter"`
}

type skillURLImportInput struct {
	URL       string `json:"url" required:"true" desc:"GitHub repo/path, zip URL, or raw SKILL.md URL"`
	Token     string `json:"token" desc:"Optional bearer token for private repositories"`
	Install   bool   `json:"install" desc:"Save immediately instead of returning a preview"`
	Overwrite bool   `json:"overwrite" desc:"Overwrite an existing skill with the same slug"`
}

type skillIDInput struct {
	ID uint64 `param:"id" desc:"Skill ID"`
}

type skillUpdateInput struct {
	ID uint64 `param:"id" desc:"Skill ID"`
	skillPayload
}

type skillView struct {
	ID          uint64                    `json:"id"`
	Slug        string                    `json:"slug"`
	Name        string                    `json:"name"`
	Icon        string                    `json:"icon"`
	Color       string                    `json:"color"`
	Description string                    `json:"description"`
	Content     string                    `json:"content"`
	InjectMode  string                    `json:"inject_mode"`
	SourceType  string                    `json:"source_type"`
	SourceURL   string                    `json:"source_url,omitempty"`
	SourceRef   string                    `json:"source_ref,omitempty"`
	Version     string                    `json:"version,omitempty"`
	FileCount   int                       `json:"file_count"`
	Files       []service.SkillFileRecord `json:"files,omitempty"`
	Enabled     bool                      `json:"enabled"`
}

func skillToView(item *model.Skill, fileCount int, files []service.SkillFileRecord) skillView {
	icon := item.Icon
	if icon == "" {
		icon = "book-open-01"
	}
	mode := item.InjectMode
	if mode == "" {
		mode = "on_demand"
	}
	sourceType := item.SourceType
	if sourceType == "" {
		sourceType = "manual"
	}
	if fileCount == 0 && len(files) > 0 {
		fileCount = len(files)
	}
	return skillView{
		ID:          item.ID,
		Slug:        item.Slug,
		Name:        item.Name,
		Icon:        icon,
		Color:       item.Color,
		Description: item.Description,
		Content:     item.Content,
		InjectMode:  mode,
		SourceType:  sourceType,
		SourceURL:   item.SourceURL,
		SourceRef:   item.SourceRef,
		Version:     item.Version,
		FileCount:   fileCount,
		Files:       files,
		Enabled:     item.Enabled,
	}
}

func registerSkills(kit *aula.Kit) error {
	state, err := controllerFor(kit)
	if err != nil {
		return err
	}
	if err := kit.Permissions().Resource("ai.skill", "Skills", "ai.skills"); err != nil {
		return err
	}
	if err := kit.Pages().Add(aula.PageRoute{
		Name:     "ai.skill.list",
		Path:     "/ai/skills",
		Module:   "pages/skills.js",
		Title:    "Skills",
		TitleKey: "ai.skills",
	}); err != nil {
		return err
	}
	if err := kit.Menus().Add(menu.Preset("ai.skill.list").Icon("book-open-01").Parent("ai.agents").Sort(20)); err != nil {
		return err
	}

	res := kit.Admin().Resource("/ai/skills").Name("ai.skill")
	aula.TypedList(res, func(ctx *route.Context, _ *struct{}) (*map[string]any, error) {
		rows, err := state.Kit.DB().Use[model.Skill]().OrderByDesc("ID").Get(ctx.Context())
		if err != nil {
			return nil, err
		}
		ids := make([]uint64, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, row.ID)
		}
		counts, err := state.ListSkillFileCounts(ctx.Context(), ids)
		if err != nil {
			return nil, err
		}
		out := make([]skillView, 0, len(rows))
		for _, row := range rows {
			out = append(out, skillToView(row, counts[row.ID], nil))
		}
		resp := map[string]any{"data": out, "meta": map[string]int{"total": len(out)}}
		return &resp, nil
	}).Summary("List AI skills")

	aula.TypedGet(res, "show", "/{id}", func(ctx *route.Context, in *skillIDInput) (*map[string]any, error) {
		row, err := state.Kit.DB().Use[model.Skill]().Where("ID", in.ID).First(ctx.Context())
		if err != nil {
			return nil, err
		}
		if row == nil {
			return nil, ctx.Error(http.StatusNotFound, "Skill not found")
		}
		files, err := state.LoadSkillFiles(ctx.Context(), row.ID)
		if err != nil {
			return nil, err
		}
		resp := map[string]any{"data": skillToView(row, len(files), files)}
		return &resp, nil
	}).Summary("Read an AI skill and its reference files")

	aula.TypedPost(res, "create", "", func(ctx *route.Context, input *skillPayload) (*map[string]any, error) {
		view, err := state.saveSkill(ctx, 0, *input)
		if err != nil {
			return nil, err
		}
		resp := map[string]any{"data": view}
		return &resp, nil
	}).Summary("Create an AI skill")

	aula.TypedPost(res, "import", "/import", func(ctx *route.Context, input *skillImportInput) (*map[string]any, error) {
		if strings.TrimSpace(input.Markdown) == "" {
			return nil, service.Invalid(map[string]string{"markdown": kit.Translator(ctx)("ai.error.skillContent", "Paste SKILL.md content")})
		}
		parsed := service.ParseSkillMarkdown(input.Markdown)
		parsed.SourceType = "manual"
		resp := map[string]any{"data": parsed}
		return &resp, nil
	}).Summary("Parse a SKILL.md document").SkipPermission()

	aula.TypedPost(res, "import_url", "/import-url", func(ctx *route.Context, input *skillURLImportInput) (*map[string]any, error) {
		parsed, err := service.ImportSkillFromURL(ctx.Context(), input.URL, input.Token)
		if err != nil {
			return nil, ctx.Error(http.StatusBadRequest, err)
		}
		if input.Install {
			files := make([]aula.SkillFileInput, 0, len(parsed.Files))
			for _, f := range parsed.Files {
				files = append(files, aula.SkillFileInput{Path: f.Path, Content: f.Content})
			}
			saved, err := state.SaveSkillPackage(ctx.Context(), aula.SkillInstallInput{
				Slug:        parsed.Slug,
				Name:        parsed.Name,
				Description: parsed.Description,
				Content:     parsed.Content,
				InjectMode:  parsed.InjectMode,
				Icon:        parsed.Icon,
				Color:       parsed.Color,
				SourceType:  parsed.SourceType,
				SourceURL:   parsed.SourceURL,
				SourceRef:   parsed.SourceRef,
				Version:     parsed.Version,
				Files:       files,
				Overwrite:   input.Overwrite,
			})
			if err != nil {
				return nil, ctx.Error(http.StatusBadRequest, err)
			}
			saved.SkippedScripts = append(parsed.SkippedScripts, saved.SkippedScripts...)
			resp := map[string]any{"data": saved}
			return &resp, nil
		}
		resp := map[string]any{"data": parsed}
		return &resp, nil
	}).Meta("labelKey", "ai.action.importSkillURL").Summary("Import a pure-text skill package from GitHub or URL")

	type skillZipUploadInput struct {
		File string `file:"file" desc:"Uploaded .zip or .skill archive"`
	}
	res.Post("import_zip", "/import-zip", func(ctx *route.Context) error {
		ctx.Request().Body = http.MaxBytesReader(ctx.Response(), ctx.Request().Body, service.MaxSkillArchiveBytes+(1<<20))
		if err := ctx.Request().ParseMultipartForm(4 << 20); err != nil {
			return ctx.Error(http.StatusBadRequest, "Upload a .zip or .skill archive")
		}
		if ctx.Request().MultipartForm != nil {
			defer ctx.Request().MultipartForm.RemoveAll()
		}
		file, _, err := ctx.Request().FormFile("file")
		if err != nil {
			return ctx.Error(http.StatusBadRequest, "Select a .zip or .skill file")
		}
		defer file.Close()
		parsed, err := service.ParseSkillArchive(file, "")
		if err != nil {
			return ctx.Error(http.StatusBadRequest, err)
		}
		parsed.SourceType = "zip"
		return ctx.JSON(map[string]any{"data": parsed})
	}).Meta("labelKey", "ai.action.importSkillZip").Summary("Parse an uploaded .zip or .skill archive").Schema(route.TypedSchema[skillZipUploadInput, map[string]any]())

	aula.TypedPut(res, "edit", "/{id}", func(ctx *route.Context, input *skillUpdateInput) (*map[string]any, error) {
		view, err := state.saveSkill(ctx, input.ID, input.skillPayload)
		if err != nil {
			return nil, err
		}
		resp := map[string]any{"data": view}
		return &resp, nil
	}).Summary("Update an AI skill")

	aula.TypedDelete(res, "delete", "/{id}", func(ctx *route.Context, in *skillIDInput) (*map[string]any, error) {
		deleted, err := state.Kit.DB().Use[model.Skill]().Where("ID", in.ID).Delete(ctx.Context())
		if err != nil {
			return nil, err
		}
		if deleted == 0 {
			return nil, ctx.Error(http.StatusNotFound, "Skill not found")
		}
		_, _ = state.Kit.DB().Use[model.SkillFile]().Where("SkillID", in.ID).Delete(ctx.Context())
		state.InvalidateAssistantMetaCache()
		resp := map[string]any{"deleted": true}
		return &resp, nil
	}).Summary("Delete an AI skill")

	return nil
}

func (state *controller) saveSkill(ctx *route.Context, id uint64, input skillPayload) (skillView, error) {
	callCtx := ctx.Context()
	translate := state.Kit.Translator(ctx)
	var existing *model.Skill
	if id != 0 {
		var err error
		existing, err = state.Kit.DB().Use[model.Skill]().Where("ID", id).First(callCtx)
		if err != nil {
			return skillView{}, err
		}
		if existing == nil {
			return skillView{}, &service.Failure{Status: http.StatusNotFound, Code: "skill_not_found", Message: "Skill not found"}
		}
		if input.Name == "" && input.Slug == "" && input.Content == "" && input.Enabled != nil {
			if _, err := state.Kit.DB().Use[model.Skill]().Where("ID", id).Update(callCtx, oro.Map{"Enabled": *input.Enabled}); err != nil {
				return skillView{}, err
			}
			state.InvalidateAssistantMetaCache()
			existing.Enabled = *input.Enabled
			fileCount, _ := state.Kit.DB().Use[model.SkillFile]().Where("SkillID", id).Count(callCtx)
			return skillToView(existing, int(fileCount), nil), nil
		}
	}

	invalid := map[string]string{}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		invalid["name"] = translate("ai.error.skillName", "Enter a skill name")
	}
	slug := strings.ToLower(strings.TrimSpace(input.Slug))
	if !service.ValidSkillSlug(slug) {
		invalid["slug"] = translate("ai.error.skillSlug", "Use lowercase letters, numbers, hyphens or underscores")
	}
	content := strings.TrimSpace(input.Content)
	if content == "" {
		invalid["content"] = translate("ai.error.skillContent", "Enter skill instructions")
	}
	icon := strings.TrimSpace(input.Icon)
	if icon == "" {
		icon = "book-open-01"
	}
	color := strings.TrimSpace(input.Color)
	if color != "" {
		if !assistantColorPattern.MatchString(color) {
			invalid["color"] = translate("ai.error.assistantColor", "Choose a valid hex color")
		} else {
			color = strings.ToLower(color)
		}
	}
	mode := strings.TrimSpace(input.InjectMode)
	if mode == "" {
		mode = "on_demand"
	}
	if mode != "on_demand" && mode != "always" {
		invalid["inject_mode"] = translate("ai.error.skillMode", "Choose on_demand or always")
	}
	if slug != "" {
		dup, err := state.Kit.DB().Use[model.Skill]().Where("Slug", slug).First(callCtx)
		if err != nil {
			return skillView{}, err
		}
		if dup != nil && dup.ID != id {
			invalid["slug"] = translate("ai.error.skillSlugDuplicate", "This skill slug is already used")
		}
	}
	if len(invalid) > 0 {
		return skillView{}, service.Invalid(invalid)
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	sourceType := strings.TrimSpace(input.SourceType)
	if sourceType == "" {
		if existing != nil && existing.SourceType != "" {
			sourceType = existing.SourceType
		} else {
			sourceType = "manual"
		}
	}
	var skillID uint64
	if err := state.Kit.DB().TransactionContext(callCtx, func(callCtx context.Context) error {
		if existing == nil {
			created, err := state.Kit.DB().Use[model.Skill]().Create(callCtx, &model.Skill{
				Slug:        slug,
				Name:        name,
				Icon:        icon,
				Color:       color,
				Description: strings.TrimSpace(input.Description),
				Content:     content,
				InjectMode:  mode,
				SourceType:  sourceType,
				SourceURL:   strings.TrimSpace(input.SourceURL),
				SourceRef:   strings.TrimSpace(input.SourceRef),
				Version:     strings.TrimSpace(input.Version),
				Enabled:     enabled,
			})
			if err != nil {
				return err
			}
			skillID = created.ID
		} else {
			skillID = existing.ID
			if _, err := state.Kit.DB().Use[model.Skill]().Where("ID", id).Update(callCtx, oro.Map{
				"Slug":        slug,
				"Name":        name,
				"Icon":        icon,
				"Color":       color,
				"Description": strings.TrimSpace(input.Description),
				"Content":     content,
				"InjectMode":  mode,
				"SourceType":  sourceType,
				"SourceURL":   strings.TrimSpace(input.SourceURL),
				"SourceRef":   strings.TrimSpace(input.SourceRef),
				"Version":     strings.TrimSpace(input.Version),
				"Enabled":     enabled,
			}); err != nil {
				return err
			}
		}
		if input.Files != nil {
			if _, err := state.ReplaceSkillFiles(callCtx, skillID, input.Files); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return skillView{}, err
	}
	state.InvalidateAssistantMetaCache()
	reloaded, err := state.Kit.DB().Use[model.Skill]().Where("ID", skillID).First(callCtx)
	if err != nil {
		return skillView{}, err
	}
	files, err := state.LoadSkillFiles(callCtx, skillID)
	if err != nil {
		return skillView{}, err
	}
	return skillToView(reloaded, len(files), files), nil
}
