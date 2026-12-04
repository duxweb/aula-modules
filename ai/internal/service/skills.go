package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/ai/tool"
	"go.yaml.in/yaml/v4"
)

var skillSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,95}$`)

// ParsedSkill is the result of parsing a SKILL.md document with optional YAML frontmatter.
type ParsedSkill struct {
	Slug           string            `json:"slug"`
	Name           string            `json:"name"`
	Icon           string            `json:"icon,omitempty"`
	Color          string            `json:"color,omitempty"`
	Description    string            `json:"description"`
	InjectMode     string            `json:"inject_mode"`
	Version        string            `json:"version,omitempty"`
	Content        string            `json:"content"`
	Files          []SkillFileRecord `json:"files,omitempty"`
	SkippedScripts []string          `json:"skipped_scripts,omitempty"`
	SourceType     string            `json:"source_type,omitempty"`
	SourceURL      string            `json:"source_url,omitempty"`
	SourceRef      string            `json:"source_ref,omitempty"`
}

// SkillFileRecord represents one pure-text reference or template file inside a skill package.
type SkillFileRecord struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Size    int    `json:"size,omitempty"`
}

// ParseSkillMarkdown parses a SKILL.md document with full YAML frontmatter support.
func ParseSkillMarkdown(raw string) ParsedSkill {
	text := strings.ReplaceAll(raw, "\r\n", "\n")
	trimmed := strings.TrimSpace(text)
	result := ParsedSkill{InjectMode: "on_demand"}
	body := trimmed
	if strings.HasPrefix(trimmed, "---\n") {
		rest := trimmed[4:]
		if idx := strings.Index(rest, "\n---"); idx >= 0 {
			header := rest[:idx]
			after := rest[idx+4:]
			if nl := strings.IndexByte(after, '\n'); nl >= 0 {
				body = strings.TrimSpace(after[nl+1:])
			} else {
				body = strings.TrimSpace(after)
			}
			var meta struct {
				Slug        string         `yaml:"slug"`
				Name        string         `yaml:"name"`
				Description string         `yaml:"description"`
				InjectMode  string         `yaml:"inject_mode"`
				Mode        string         `yaml:"mode"`
				Version     string         `yaml:"version"`
				Icon        string         `yaml:"icon"`
				Color       string         `yaml:"color"`
				Metadata    map[string]any `yaml:"metadata"`
			}
			if err := yaml.Unmarshal([]byte(header), &meta); err == nil {
				result.Slug = strings.TrimSpace(meta.Slug)
				result.Name = strings.TrimSpace(meta.Name)
				result.Description = strings.TrimSpace(meta.Description)
				result.Version = strings.TrimSpace(meta.Version)
				result.Icon = strings.TrimSpace(meta.Icon)
				result.Color = strings.TrimSpace(meta.Color)
				mode := strings.TrimSpace(meta.InjectMode)
				if mode == "" {
					mode = strings.TrimSpace(meta.Mode)
				}
				if mode == "always" || mode == "on_demand" {
					result.InjectMode = mode
				}
				if result.Version == "" && meta.Metadata != nil {
					if v, ok := meta.Metadata["version"]; ok {
						result.Version = strings.TrimSpace(fmt.Sprint(v))
					}
				}
			}
		}
	}
	if result.Name == "" {
		for _, line := range strings.Split(body, "\n") {
			if strings.HasPrefix(line, "# ") {
				result.Name = strings.TrimSpace(strings.TrimPrefix(line, "# "))
				break
			}
		}
	}
	if result.Slug == "" && result.Name != "" {
		result.Slug = slugifySkill(result.Name)
	}
	result.Content = body
	return result
}

func slugifySkill(name string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 96 {
		out = out[:96]
	}
	return out
}

// ValidSkillSlug reports whether slug matches the safe skill identifier syntax.
func ValidSkillSlug(slug string) bool {
	return skillSlugPattern.MatchString(slug)
}

// LoadAssistantSkills fetches enabled skills bound to an assistant in stable order.
func (state *Service) LoadAssistantSkills(ctx context.Context, assistant *model.Assistant) ([]model.Skill, error) {
	ids := decodeUint64List(assistant.SkillIDs)
	if len(ids) == 0 {
		return nil, nil
	}
	raw := make([]any, len(ids))
	for i, id := range ids {
		raw[i] = id
	}
	rows, err := state.Kit.DB().Use[model.Skill]().Where("Enabled", true).Where(oro.Field("ID").In(raw...)).Get(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[uint64]model.Skill, len(rows))
	for _, row := range rows {
		byID[row.ID] = *row
	}
	out := make([]model.Skill, 0, len(rows))
	for _, id := range ids {
		if sk, ok := byID[id]; ok {
			out = append(out, sk)
		}
	}
	return out, nil
}

// ApplySkills augments an assistant's system instruction with always-injected skills
// and a concise index of on-demand skills (loaded via skill.load).
func ApplySkills(instruction string, skills []model.Skill) string {
	if len(skills) == 0 {
		return instruction
	}
	var b strings.Builder
	b.WriteString(instruction)
	var onDemand []model.Skill
	for _, sk := range skills {
		if sk.InjectMode == "always" {
			b.WriteString("\n\n<skill name=\"")
			b.WriteString(sk.Slug)
			b.WriteString("\">\n")
			b.WriteString(strings.TrimSpace(sk.Content))
			b.WriteString("\n</skill>")
		} else {
			onDemand = append(onDemand, sk)
		}
	}
	if len(onDemand) > 0 {
		b.WriteString("\n\nAvailable on-demand skills (call `skill.load` with the skill slug when relevant):\n")
		for _, sk := range onDemand {
			b.WriteString(fmt.Sprintf("- `%s`: %s\n", sk.Slug, sk.Description))
		}
	}
	return b.String()
}

type loadSkillInput struct {
	Slug string `json:"slug" jsonschema:"description=The slug of the skill to load"`
}

type loadSkillOutput struct {
	Slug        string   `json:"slug"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Content     string   `json:"content"`
	Files       []string `json:"files,omitempty"`
}

type readSkillFileInput struct {
	Slug string `json:"slug" jsonschema:"description=The slug of the skill that owns the reference file"`
	Path string `json:"path" jsonschema:"description=Relative path of the reference file returned by skill.load"`
}

type readSkillFileOutput struct {
	Slug    string `json:"slug"`
	Path    string `json:"path"`
	Content string `json:"content"`
}

func (state *Service) registerSkillLoader(ctx context.Context, registry *tool.Registry, skills []model.Skill) error {
	if len(skills) == 0 {
		return nil
	}
	onDemandBySlug := map[string]model.Skill{}
	allBySlug := map[string]model.Skill{}
	ids := make([]uint64, 0, len(skills))
	for _, sk := range skills {
		allBySlug[sk.Slug] = sk
		ids = append(ids, sk.ID)
		if sk.InjectMode != "always" {
			onDemandBySlug[sk.Slug] = sk
		}
	}
	filePaths, err := state.ListSkillFilePaths(ctx, ids)
	if err != nil {
		return err
	}
	if len(onDemandBySlug) > 0 {
		if err := registry.Register(tool.Define[loadSkillInput, loadSkillOutput]{
			Name:        "skill.load",
			Description: "Load the full instructions and available reference file paths of an on-demand skill by its slug",
			Permission:  "ai.skill.read",
			Risk:        tool.Read,
			Handler: func(_ context.Context, input loadSkillInput) (loadSkillOutput, error) {
				sk, ok := onDemandBySlug[strings.TrimSpace(input.Slug)]
				if !ok {
					return loadSkillOutput{}, errors.New("skill not found or not attached to this assistant")
				}
				return loadSkillOutput{
					Slug:        sk.Slug,
					Name:        sk.Name,
					Description: sk.Description,
					Content:     sk.Content,
					Files:       filePaths[sk.ID],
				}, nil
			},
		}); err != nil {
			return err
		}
	}
	hasAnyFiles := false
	for _, paths := range filePaths {
		if len(paths) > 0 {
			hasAnyFiles = true
			break
		}
	}
	if hasAnyFiles {
		if err := registry.Register(tool.Define[readSkillFileInput, readSkillFileOutput]{
			Name:        "skill.read_file",
			Description: "Read a pure-text reference or template file inside an attached skill package",
			Permission:  "ai.skill.read",
			Risk:        tool.Read,
			Handler: func(callCtx context.Context, input readSkillFileInput) (readSkillFileOutput, error) {
				sk, ok := allBySlug[strings.TrimSpace(input.Slug)]
				if !ok {
					return readSkillFileOutput{}, errors.New("skill not found or not attached to this assistant")
				}
				cleanPath, err := sanitizeSkillFilePath(input.Path)
				if err != nil {
					return readSkillFileOutput{}, err
				}
				row, err := state.Kit.DB().Use[model.SkillFile]().Where("SkillID", sk.ID).Where("Path", cleanPath).First(callCtx)
				if err != nil {
					return readSkillFileOutput{}, err
				}
				if row == nil {
					return readSkillFileOutput{}, errors.New("skill reference file not found")
				}
				return readSkillFileOutput{Slug: sk.Slug, Path: row.Path, Content: row.Content}, nil
			},
		}); err != nil {
			return err
		}
	}
	return nil
}
