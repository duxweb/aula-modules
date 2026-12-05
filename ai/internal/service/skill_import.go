package service

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
	"github.com/duxweb/oro"
)

const (
	MaxSkillArchiveBytes = 10 << 20 // 10 MiB archive cap
	MaxSkillFileBytes    = 512 << 10
	MaxSkillTotalBytes   = 4 << 20
	MaxSkillFiles        = 50
)

var allowedSkillTextExts = map[string]bool{
	".md": true, ".markdown": true, ".txt": true,
	".json": true, ".yaml": true, ".yml": true,
	".xml": true, ".csv": true, ".toml": true,
	".html": true, ".css": true,
}

var blockedScriptExts = map[string]bool{
	".py": true, ".sh": true, ".bash": true, ".zsh": true,
	".js": true, ".mjs": true, ".cjs": true, ".ts": true, ".tsx": true, ".jsx": true,
	".rb": true, ".pl": true, ".php": true, ".ps1": true, ".bat": true, ".cmd": true,
	".exe": true, ".so": true, ".dylib": true, ".dll": true, ".bin": true,
	".go": true, ".rs": true, ".c": true, ".cpp": true, ".java": true,
}

// skillHTTPClient can be overridden in tests to point at local httptest servers.
var skillHTTPClient *http.Client

var defaultSkillHTTPClient = newPublicSkillHTTPClient()

func newPublicSkillHTTPClient() *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        32,
			MaxIdleConnsPerHost: 8,
			IdleConnTimeout:     60 * time.Second,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				host, port, err := net.SplitHostPort(addr)
				if err != nil {
					return nil, err
				}
				ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
				if err != nil {
					return nil, err
				}
				if len(ips) == 0 {
					return nil, errors.New("no IP addresses resolved")
				}
				for _, ip := range ips {
					ip = ip.Unmap()
					if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
						return nil, fmt.Errorf("blocked non-public address %s", ip.String())
					}
					if ip.Is4() && netip.MustParsePrefix("100.64.0.0/10").Contains(ip) {
						return nil, fmt.Errorf("blocked shared address %s", ip.String())
					}
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].String(), port))
			},
		},
	}
}

func publicSkillHTTPClient() *http.Client {
	if skillHTTPClient != nil {
		return skillHTTPClient
	}
	return defaultSkillHTTPClient
}

func sanitizeSkillFilePath(raw string) (string, error) {
	p := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	p = strings.TrimPrefix(p, "./")
	if p == "" || strings.HasPrefix(p, "/") {
		return "", errors.New("invalid skill file path")
	}
	clean := path.Clean(p)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(clean, "\x00") || len(clean) > 255 {
		return "", errors.New("invalid skill file path")
	}
	for _, seg := range strings.Split(clean, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.HasPrefix(seg, ".") {
			return "", errors.New("invalid skill file path")
		}
	}
	return clean, nil
}

func isScriptFile(relPath string) bool {
	lower := strings.ToLower(relPath)
	if strings.HasPrefix(lower, "scripts/") || strings.Contains(lower, "/scripts/") {
		return true
	}
	return blockedScriptExts[strings.ToLower(path.Ext(lower))]
}

func isAllowedSkillTextFile(relPath string) bool {
	ext := strings.ToLower(path.Ext(relPath))
	return allowedSkillTextExts[ext]
}

// ParseSkillArchive reads a .zip or .skill archive into a pure-text ParsedSkill.
// Executable scripts (scripts/*, .py, .sh, .js, etc.) are skipped and reported in SkippedScripts.
func ParseSkillArchive(r io.Reader, subpath string) (ParsedSkill, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxSkillArchiveBytes+1))
	if err != nil {
		return ParsedSkill{}, err
	}
	if len(data) == 0 {
		return ParsedSkill{}, errors.New("skill archive is empty")
	}
	if len(data) > MaxSkillArchiveBytes {
		return ParsedSkill{}, errors.New("skill archive exceeds 10 MiB limit")
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return ParsedSkill{}, fmt.Errorf("invalid zip archive: %w", err)
	}
	if len(zr.File) > 4096 {
		return ParsedSkill{}, errors.New("skill archive contains too many entries")
	}

	// Collect non-directory entries and strip a single shared top-level directory (e.g. GitHub zipball root).
	type entry struct {
		name string
		file *zip.File
	}
	var rawEntries []entry
	topDirs := map[string]bool{}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "./")
		if name == "" || strings.HasPrefix(name, "__MACOSX/") || strings.HasSuffix(name, "/.DS_Store") || name == ".DS_Store" {
			continue
		}
		rawEntries = append(rawEntries, entry{name: name, file: f})
		if head, _, ok := strings.Cut(name, "/"); ok {
			topDirs[head] = true
		} else {
			topDirs[""] = true
		}
	}
	stripRoot := ""
	if len(topDirs) == 1 {
		for k := range topDirs {
			if k != "" {
				stripRoot = k + "/"
			}
		}
	}

	sub := strings.Trim(strings.ReplaceAll(strings.TrimSpace(subpath), "\\", "/"), "/")
	if strings.HasSuffix(strings.ToLower(sub), "/skill.md") {
		sub = path.Dir(sub)
	} else if strings.EqualFold(sub, "skill.md") {
		sub = ""
	}

	var skillMD string
	var files []SkillFileRecord
	var skippedScripts []string
	totalBytes := 0

	for _, item := range rawEntries {
		rel := strings.TrimPrefix(item.name, stripRoot)
		if sub != "" {
			if !strings.HasPrefix(rel, sub+"/") {
				continue
			}
			rel = strings.TrimPrefix(rel, sub+"/")
		}
		clean, err := sanitizeSkillFilePath(rel)
		if err != nil {
			continue
		}
		if isScriptFile(clean) {
			skippedScripts = append(skippedScripts, clean)
			continue
		}
		isSkillMD := strings.EqualFold(clean, "SKILL.md")
		if !isSkillMD && !isAllowedSkillTextFile(clean) {
			continue
		}
		if !isSkillMD && (len(files) >= MaxSkillFiles || totalBytes >= MaxSkillTotalBytes) {
			continue
		}
		rc, err := item.file.Open()
		if err != nil {
			return ParsedSkill{}, err
		}
		content, err := io.ReadAll(io.LimitReader(rc, MaxSkillFileBytes+1))
		_ = rc.Close()
		if err != nil {
			return ParsedSkill{}, err
		}
		if len(content) > MaxSkillFileBytes || !utf8.Valid(content) {
			continue
		}
		if isSkillMD {
			skillMD = string(content)
			continue
		}
		if len(files) >= MaxSkillFiles || totalBytes+len(content) > MaxSkillTotalBytes {
			continue
		}
		totalBytes += len(content)
		files = append(files, SkillFileRecord{
			Path:    clean,
			Content: string(content),
			Size:    len(content),
		})
	}

	if strings.TrimSpace(skillMD) == "" {
		return ParsedSkill{}, errors.New("SKILL.md not found in archive")
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	sort.Strings(skippedScripts)
	parsed := ParseSkillMarkdown(skillMD)
	if parsed.Slug == "" && sub != "" {
		parsed.Slug = slugifySkill(path.Base(sub))
	}
	if parsed.Name == "" && parsed.Slug != "" {
		parsed.Name = parsed.Slug
	}
	parsed.Files = files
	parsed.SkippedScripts = skippedScripts
	return parsed, nil
}

type githubLocation struct {
	Owner   string
	Repo    string
	Ref     string
	Subpath string
}

func parseGitHubURL(raw string) (githubLocation, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return githubLocation{}, false
	}
	// Shorthand: owner/repo or owner/repo/subpath
	if !strings.Contains(trimmed, "://") && !strings.HasPrefix(trimmed, "/") {
		parts := strings.Split(strings.Trim(trimmed, "/"), "/")
		if len(parts) >= 2 && !strings.Contains(parts[0], ".") {
			loc := githubLocation{Owner: parts[0], Repo: strings.TrimSuffix(parts[1], ".git"), Ref: "HEAD"}
			if len(parts) > 2 {
				loc.Subpath = strings.Join(parts[2:], "/")
			}
			return loc, true
		}
		return githubLocation{}, false
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Host != "github.com" && u.Host != "www.github.com") {
		return githubLocation{}, false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 {
		return githubLocation{}, false
	}
	loc := githubLocation{Owner: parts[0], Repo: strings.TrimSuffix(parts[1], ".git"), Ref: "HEAD"}
	if len(parts) >= 4 && (parts[2] == "tree" || parts[2] == "blob") {
		loc.Ref = parts[3]
		if len(parts) > 4 {
			loc.Subpath = strings.Join(parts[4:], "/")
		}
	}
	return loc, true
}

// ImportSkillFromURL fetches a pure-text skill package from a GitHub repo/path, direct zip/skill URL, or raw SKILL.md URL.
func ImportSkillFromURL(ctx context.Context, rawURL, token string) (ParsedSkill, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ParsedSkill{}, errors.New("enter a skill URL or GitHub path")
	}
	client := publicSkillHTTPClient()

	if gh, ok := parseGitHubURL(trimmed); ok {
		ref := gh.Ref
		if ref == "" {
			ref = "HEAD"
		}
		zipURL := fmt.Sprintf("https://api.github.com/repos/%s/%s/zipball/%s", url.PathEscape(gh.Owner), url.PathEscape(gh.Repo), url.PathEscape(ref))
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, zipURL, nil)
		if err != nil {
			return ParsedSkill{}, err
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "Aula-Skills-Importer")
		if strings.TrimSpace(token) != "" {
			req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
		}
		resp, err := client.Do(req)
		if err != nil {
			return ParsedSkill{}, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return ParsedSkill{}, fmt.Errorf("github fetch failed with HTTP %d", resp.StatusCode)
		}
		parsed, err := ParseSkillArchive(resp.Body, gh.Subpath)
		if err != nil {
			return ParsedSkill{}, err
		}
		parsed.SourceType = "github"
		parsed.SourceURL = trimmed
		parsed.SourceRef = ref
		return parsed, nil
	}

	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ParsedSkill{}, errors.New("enter a valid HTTP(S) URL or GitHub repository path")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, trimmed, nil)
	if err != nil {
		return ParsedSkill{}, err
	}
	req.Header.Set("User-Agent", "Aula-Skills-Importer")
	if strings.TrimSpace(token) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	}
	resp, err := client.Do(req)
	if err != nil {
		return ParsedSkill{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ParsedSkill{}, fmt.Errorf("skill download failed with HTTP %d", resp.StatusCode)
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	lowerPath := strings.ToLower(u.Path)
	if strings.HasSuffix(lowerPath, ".zip") || strings.HasSuffix(lowerPath, ".skill") || strings.Contains(ct, "application/zip") {
		parsed, err := ParseSkillArchive(resp.Body, "")
		if err != nil {
			return ParsedSkill{}, err
		}
		parsed.SourceType = "url"
		parsed.SourceURL = trimmed
		return parsed, nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxSkillFileBytes+1))
	if err != nil {
		return ParsedSkill{}, err
	}
	if len(raw) > MaxSkillFileBytes {
		return ParsedSkill{}, errors.New("SKILL.md exceeds 512 KiB limit")
	}
	parsed := ParseSkillMarkdown(string(raw))
	if strings.TrimSpace(parsed.Content) == "" {
		return ParsedSkill{}, errors.New("downloaded document is empty")
	}
	parsed.SourceType = "url"
	parsed.SourceURL = trimmed
	return parsed, nil
}

// LoadSkillFiles returns all pure-text reference files belonging to a skill.
func (state *Service) LoadSkillFiles(ctx context.Context, skillID uint64) ([]SkillFileRecord, error) {
	if skillID == 0 || state.Kit.DB() == nil {
		return nil, nil
	}
	rows, err := state.Kit.DB().Use[model.SkillFile]().Where("SkillID", skillID).OrderBy("Path").Get(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]SkillFileRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, SkillFileRecord{Path: row.Path, Content: row.Content, Size: row.Size})
	}
	return out, nil
}

// ListSkillFileCounts returns the count of pure-text reference files per skill ID.
func (state *Service) ListSkillFileCounts(ctx context.Context, skillIDs []uint64) (map[uint64]int, error) {
	out := map[uint64]int{}
	if len(skillIDs) == 0 || state.Kit.DB() == nil {
		return out, nil
	}
	raw := make([]any, len(skillIDs))
	for i, id := range skillIDs {
		raw[i] = id
	}
	rows, err := state.Kit.DB().Use[model.SkillFile]().Select("SkillID").Where(oro.Field("SkillID").In(raw...)).Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.SkillID]++
	}
	return out, nil
}

// ListSkillFilePaths returns sorted relative paths of pure-text reference files per skill ID.
func (state *Service) ListSkillFilePaths(ctx context.Context, skillIDs []uint64) (map[uint64][]string, error) {
	out := map[uint64][]string{}
	if len(skillIDs) == 0 || state.Kit.DB() == nil {
		return out, nil
	}
	raw := make([]any, len(skillIDs))
	for i, id := range skillIDs {
		raw[i] = id
	}
	rows, err := state.Kit.DB().Use[model.SkillFile]().Select("SkillID", "Path").Where(oro.Field("SkillID").In(raw...)).OrderBy("Path").Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.SkillID] = append(out[row.SkillID], row.Path)
	}
	return out, nil
}

// ReplaceSkillFiles replaces all pure-text reference files for a skill, validating paths and skipping scripts.
func (state *Service) ReplaceSkillFiles(ctx context.Context, skillID uint64, files []SkillFileRecord) ([]string, error) {
	var skipped []string
	seen := map[string]bool{}
	cleanFiles := make([]*model.SkillFile, 0, len(files))
	total := 0
	for _, f := range files {
		clean, err := sanitizeSkillFilePath(f.Path)
		if err != nil || seen[clean] {
			continue
		}
		if isScriptFile(clean) {
			skipped = append(skipped, clean)
			continue
		}
		if !isAllowedSkillTextFile(clean) || !utf8.ValidString(f.Content) {
			continue
		}
		if len(cleanFiles) >= MaxSkillFiles || len(f.Content) > MaxSkillFileBytes || total+len(f.Content) > MaxSkillTotalBytes {
			continue
		}
		seen[clean] = true
		total += len(f.Content)
		cleanFiles = append(cleanFiles, &model.SkillFile{
			SkillID: skillID,
			Path:    clean,
			Content: f.Content,
			Size:    len(f.Content),
		})
	}
	err := state.Kit.DB().Transaction(ctx, func(tx *oro.DB) error {
		if _, err := tx.Use[model.SkillFile]().Where("SkillID", skillID).Delete(ctx); err != nil {
			return err
		}
		for _, item := range cleanFiles {
			if _, err := tx.Use[model.SkillFile]().Create(ctx, item); err != nil {
				return err
			}
		}
		return nil
	})
	return skipped, err
}

// SaveSkillPackage creates or updates a pure-text skill package (used by both AI admin and optional extension markets).
func (state *Service) SaveSkillPackage(ctx context.Context, in aula.SkillInstallInput) (aula.SkillInstallResult, error) {
	name := strings.TrimSpace(in.Name)
	slug := strings.ToLower(strings.TrimSpace(in.Slug))
	if slug == "" && name != "" {
		slug = slugifySkill(name)
	}
	if name == "" {
		name = slug
	}
	if name == "" || !ValidSkillSlug(slug) {
		return aula.SkillInstallResult{}, errors.New("valid skill name and slug are required")
	}
	content := strings.TrimSpace(in.Content)
	if content == "" {
		return aula.SkillInstallResult{}, errors.New("skill instructions content is required")
	}
	mode := strings.TrimSpace(in.InjectMode)
	if mode != "always" && mode != "on_demand" {
		mode = "on_demand"
	}
	icon := strings.TrimSpace(in.Icon)
	if icon == "" {
		icon = "book-open-01"
	}
	color := strings.TrimSpace(in.Color)
	if color == "" {
		color = "#8b5cf6"
	}
	sourceType := strings.TrimSpace(in.SourceType)
	if sourceType == "" {
		sourceType = "manual"
	}
	existing, err := state.Kit.DB().Use[model.Skill]().Where("Slug", slug).First(ctx)
	if err != nil {
		return aula.SkillInstallResult{}, err
	}
	if existing != nil && !in.Overwrite {
		return aula.SkillInstallResult{}, fmt.Errorf("skill %q already exists", slug)
	}
	files := make([]SkillFileRecord, 0, len(in.Files))
	for _, f := range in.Files {
		files = append(files, SkillFileRecord{Path: f.Path, Content: f.Content, Size: len(f.Content)})
	}
	var skillID uint64
	updated := false
	if existing == nil {
		created, err := state.Kit.DB().Use[model.Skill]().Create(ctx, &model.Skill{
			Slug:        slug,
			Name:        name,
			Icon:        icon,
			Color:       color,
			Description: strings.TrimSpace(in.Description),
			Content:     content,
			InjectMode:  mode,
			SourceType:  sourceType,
			SourceURL:   strings.TrimSpace(in.SourceURL),
			SourceRef:   strings.TrimSpace(in.SourceRef),
			Version:     strings.TrimSpace(in.Version),
			Enabled:     true,
		})
		if err != nil {
			return aula.SkillInstallResult{}, err
		}
		skillID = created.ID
	} else {
		updated = true
		skillID = existing.ID
		if _, err := state.Kit.DB().Use[model.Skill]().Where("ID", existing.ID).Update(ctx, oro.Map{
			"Name":        name,
			"Icon":        icon,
			"Color":       color,
			"Description": strings.TrimSpace(in.Description),
			"Content":     content,
			"InjectMode":  mode,
			"SourceType":  sourceType,
			"SourceURL":   strings.TrimSpace(in.SourceURL),
			"SourceRef":   strings.TrimSpace(in.SourceRef),
			"Version":     strings.TrimSpace(in.Version),
		}); err != nil {
			return aula.SkillInstallResult{}, err
		}
	}
	skipped, err := state.ReplaceSkillFiles(ctx, skillID, files)
	if err != nil {
		return aula.SkillInstallResult{}, err
	}
	return aula.SkillInstallResult{
		ID:             skillID,
		Slug:           slug,
		Name:           name,
		Version:        strings.TrimSpace(in.Version),
		Updated:        updated,
		SkippedScripts: skipped,
	}, nil
}
