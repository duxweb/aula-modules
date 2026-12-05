package service

import (
	"encoding/csv"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// ChunkOptions configures how source content is split into chunks and PageIndex TOC nodes.
type ChunkOptions struct {
	Strategy            string `json:"chunk_strategy,omitempty"`
	ChunkSize           int    `json:"chunk_size,omitempty"`
	ChunkOverlap        int    `json:"chunk_overlap,omitempty"`
	Delimiter           string `json:"chunk_delimiter,omitempty"`
	NormalizeWhitespace *bool  `json:"normalize_whitespace,omitempty"`
}

func (o ChunkOptions) normalized() ChunkOptions {
	out := o
	if out.Strategy == "" {
		out.Strategy = "heading"
	}
	if out.ChunkSize < 100 {
		out.ChunkSize = 800
	}
	if out.ChunkSize > 10000 {
		out.ChunkSize = 10000
	}
	if out.ChunkOverlap < 0 {
		out.ChunkOverlap = 0
	}
	if out.ChunkOverlap > out.ChunkSize/2 {
		out.ChunkOverlap = out.ChunkSize / 2
	}
	return out
}

// QAPair represents a single question-answer entry for FAQ/QA knowledge ingestion.
type QAPair struct {
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

// TOCNode represents a PageIndex hierarchical heading outline node.
type TOCNode struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Level      int    `json:"level"`
	ChunkStart int    `json:"chunk_start"`
	ChunkEnd   int    `json:"chunk_end"`
	Summary    string `json:"summary,omitempty"`
}

// ChunkDraft is an unsaved chunk produced by the chunker for ingestion or live preview.
type ChunkDraft struct {
	Seq         int    `json:"seq"`
	HeadingPath string `json:"heading_path,omitempty"`
	Content     string `json:"content"`
	Answer      string `json:"answer,omitempty"`
	CharCount   int    `json:"char_count"`
}

// ChunkPreview is returned by /knowledge/preview-chunks.
type ChunkPreview struct {
	Chunks      []ChunkDraft `json:"chunks"`
	TOC         []TOCNode    `json:"toc"`
	TotalChunks int          `json:"total_chunks"`
	TotalChars  int          `json:"total_chars"`
}

var (
	mdHeadingRe = regexp.MustCompile(`^(#{1,6})\s+(.+?)\s*#*\s*$`)
	multiBlank  = regexp.MustCompile(`\n{3,}`)
)

func cleanText(text string, normalize bool) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	if normalize {
		lines := strings.Split(text, "\n")
		for i, line := range lines {
			lines[i] = strings.TrimRight(line, " \t")
		}
		text = strings.Join(lines, "\n")
		text = multiBlank.ReplaceAllString(text, "\n\n")
	}
	return strings.TrimSpace(text)
}

func summarizeText(s string, maxRunes int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	s = strings.Join(strings.Fields(s), " ")
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "…"
}

// BuildChunks splits text or QA pairs according to opts and generates a PageIndex TOC.
func BuildChunks(text string, pairs []QAPair, opts ChunkOptions) ChunkPreview {
	opts = opts.normalized()
	norm := true
	if opts.NormalizeWhitespace != nil {
		norm = *opts.NormalizeWhitespace
	}

	if opts.Strategy == "qa" || len(pairs) > 0 {
		qaPairs := pairs
		if len(qaPairs) == 0 && strings.TrimSpace(text) != "" {
			qaPairs = ParseQAText(text)
		}
		return buildQAChunks(qaPairs)
	}

	cleaned := cleanText(text, norm)
	if cleaned == "" {
		return ChunkPreview{Chunks: []ChunkDraft{}, TOC: []TOCNode{}}
	}

	switch opts.Strategy {
	case "fixed":
		return buildFixedChunks(cleaned, opts.ChunkSize, opts.ChunkOverlap)
	case "delimiter":
		delim := opts.Delimiter
		if delim == "" {
			delim = "\n\n"
		}
		delim = strings.ReplaceAll(delim, `\n`, "\n")
		return buildDelimiterChunks(cleaned, delim, opts.ChunkSize, opts.ChunkOverlap)
	default:
		return buildHeadingChunks(cleaned, opts.ChunkSize, opts.ChunkOverlap)
	}
}

func buildQAChunks(pairs []QAPair) ChunkPreview {
	chunks := make([]ChunkDraft, 0, len(pairs))
	toc := make([]TOCNode, 0, len(pairs))
	totalChars := 0
	for _, p := range pairs {
		q := strings.TrimSpace(p.Question)
		a := strings.TrimSpace(p.Answer)
		if q == "" && a == "" {
			continue
		}
		if q == "" {
			q = summarizeText(a, 60)
		}
		seq := len(chunks) + 1
		cc := utf8.RuneCountInString(q) + utf8.RuneCountInString(a)
		totalChars += cc
		chunks = append(chunks, ChunkDraft{
			Seq:         seq,
			HeadingPath: summarizeText(q, 80),
			Content:     q,
			Answer:      a,
			CharCount:   cc,
		})
		toc = append(toc, TOCNode{
			ID:         fmt.Sprintf("qa-%d", seq),
			Title:      summarizeText(q, 80),
			Level:      1,
			ChunkStart: seq,
			ChunkEnd:   seq,
			Summary:    summarizeText(a, 100),
		})
	}
	return ChunkPreview{Chunks: chunks, TOC: toc, TotalChunks: len(chunks), TotalChars: totalChars}
}

// ParseQAText parses CSV (question,answer) or Q:/A: blocks into QA pairs.
func ParseQAText(text string) []QAPair {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil
	}
	// Try Q: / A: block format first if present.
	if strings.Contains(trimmed, "Q:") || strings.Contains(trimmed, "问：") || strings.Contains(trimmed, "问:") {
		var out []QAPair
		var curQ, curA strings.Builder
		mode := ""
		flush := func() {
			q := strings.TrimSpace(curQ.String())
			a := strings.TrimSpace(curA.String())
			if q != "" || a != "" {
				out = append(out, QAPair{Question: q, Answer: a})
			}
			curQ.Reset()
			curA.Reset()
		}
		for _, line := range strings.Split(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\n") {
			l := strings.TrimSpace(line)
			switch {
			case strings.HasPrefix(l, "Q:") || strings.HasPrefix(l, "q:") || strings.HasPrefix(l, "问：") || strings.HasPrefix(l, "问:"):
				if curQ.Len() > 0 || curA.Len() > 0 {
					flush()
				}
				mode = "q"
				curQ.WriteString(strings.TrimSpace(trimQAPrefix(l)))
			case strings.HasPrefix(l, "A:") || strings.HasPrefix(l, "a:") || strings.HasPrefix(l, "答：") || strings.HasPrefix(l, "答:"):
				mode = "a"
				curA.WriteString(strings.TrimSpace(trimQAPrefix(l)))
			default:
				if mode == "q" {
					if curQ.Len() > 0 {
						curQ.WriteByte('\n')
					}
					curQ.WriteString(line)
				} else if mode == "a" {
					if curA.Len() > 0 {
						curA.WriteByte('\n')
					}
					curA.WriteString(line)
				}
			}
		}
		flush()
		if len(out) > 0 {
			return out
		}
	}
	// Fallback: CSV parsing.
	r := csv.NewReader(strings.NewReader(trimmed))
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err == nil && len(rows) > 0 {
		out := make([]QAPair, 0, len(rows))
		for i, row := range rows {
			if len(row) < 2 {
				continue
			}
			q := strings.TrimSpace(row[0])
			a := strings.TrimSpace(row[1])
			if i == 0 && (strings.EqualFold(q, "question") || q == "问题" || strings.EqualFold(q, "q")) {
				continue
			}
			if q != "" || a != "" {
				out = append(out, QAPair{Question: q, Answer: a})
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

func trimQAPrefix(line string) string {
	for _, p := range []string{"Q:", "q:", "A:", "a:", "问：", "问:", "答：", "答:"} {
		if strings.HasPrefix(line, p) {
			return strings.TrimPrefix(line, p)
		}
	}
	return line
}

type mdSection struct {
	level   int
	title   string
	path    string
	content string
}

func buildHeadingChunks(text string, chunkSize, overlap int) ChunkPreview {
	lines := strings.Split(text, "\n")
	var stack []struct {
		level int
		title string
	}
	var sections []mdSection
	var curBuf strings.Builder
	curLevel := 0
	curTitle := ""
	curPath := ""

	flush := func() {
		body := strings.TrimSpace(curBuf.String())
		if body != "" {
			sections = append(sections, mdSection{
				level:   curLevel,
				title:   curTitle,
				path:    curPath,
				content: body,
			})
		}
		curBuf.Reset()
	}

	inCodeFence := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inCodeFence = !inCodeFence
		}
		if !inCodeFence {
			if m := mdHeadingRe.FindStringSubmatch(trimmed); len(m) == 3 {
				flush()
				lvl := len(m[1])
				title := strings.TrimSpace(m[2])
				for len(stack) > 0 && stack[len(stack)-1].level >= lvl {
					stack = stack[:len(stack)-1]
				}
				stack = append(stack, struct {
					level int
					title string
				}{level: lvl, title: title})
				parts := make([]string, len(stack))
				for i, item := range stack {
					parts[i] = item.title
				}
				curLevel = lvl
				curTitle = title
				curPath = strings.Join(parts, " > ")
				continue
			}
		}
		if curBuf.Len() > 0 {
			curBuf.WriteByte('\n')
		}
		curBuf.WriteString(line)
	}
	flush()

	if len(sections) == 0 {
		return buildFixedChunks(text, chunkSize, overlap)
	}

	chunks := make([]ChunkDraft, 0, len(sections))
	toc := make([]TOCNode, 0, len(sections))
	totalChars := 0

	for i, sec := range sections {
		pieces := splitRunesSmart(sec.content, chunkSize, overlap)
		if len(pieces) == 0 {
			continue
		}
		startSeq := len(chunks) + 1
		for _, piece := range pieces {
			seq := len(chunks) + 1
			cc := utf8.RuneCountInString(piece)
			totalChars += cc
			chunks = append(chunks, ChunkDraft{
				Seq:         seq,
				HeadingPath: sec.path,
				Content:     piece,
				CharCount:   cc,
			})
		}
		endSeq := len(chunks)
		nodeTitle := sec.title
		nodeLevel := sec.level
		if nodeTitle == "" {
			nodeTitle = summarizeText(pieces[0], 40)
			nodeLevel = 1
		}
		toc = append(toc, TOCNode{
			ID:         fmt.Sprintf("sec-%d", i+1),
			Title:      nodeTitle,
			Level:      nodeLevel,
			ChunkStart: startSeq,
			ChunkEnd:   endSeq,
			Summary:    summarizeText(pieces[0], 110),
		})
	}
	return ChunkPreview{Chunks: chunks, TOC: toc, TotalChunks: len(chunks), TotalChars: totalChars}
}

func buildFixedChunks(text string, chunkSize, overlap int) ChunkPreview {
	pieces := splitRunesSmart(text, chunkSize, overlap)
	chunks := make([]ChunkDraft, 0, len(pieces))
	totalChars := 0
	for i, piece := range pieces {
		cc := utf8.RuneCountInString(piece)
		totalChars += cc
		chunks = append(chunks, ChunkDraft{
			Seq:       i + 1,
			Content:   piece,
			CharCount: cc,
		})
	}
	var toc []TOCNode
	if len(chunks) > 0 {
		toc = []TOCNode{{
			ID:         "sec-1",
			Title:      summarizeText(chunks[0].Content, 50),
			Level:      1,
			ChunkStart: 1,
			ChunkEnd:   len(chunks),
			Summary:    summarizeText(chunks[0].Content, 110),
		}}
	}
	return ChunkPreview{Chunks: chunks, TOC: toc, TotalChunks: len(chunks), TotalChars: totalChars}
}

func buildDelimiterChunks(text, delim string, chunkSize, overlap int) ChunkPreview {
	rawParts := strings.Split(text, delim)
	chunks := make([]ChunkDraft, 0, len(rawParts))
	toc := make([]TOCNode, 0, len(rawParts))
	totalChars := 0
	for _, part := range rawParts {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		subPieces := splitRunesSmart(p, chunkSize, overlap)
		startSeq := len(chunks) + 1
		for _, sp := range subPieces {
			seq := len(chunks) + 1
			cc := utf8.RuneCountInString(sp)
			totalChars += cc
			chunks = append(chunks, ChunkDraft{
				Seq:       seq,
				Content:   sp,
				CharCount: cc,
			})
		}
		endSeq := len(chunks)
		toc = append(toc, TOCNode{
			ID:         fmt.Sprintf("part-%d", len(toc)+1),
			Title:      summarizeText(p, 50),
			Level:      1,
			ChunkStart: startSeq,
			ChunkEnd:   endSeq,
			Summary:    summarizeText(p, 110),
		})
	}
	return ChunkPreview{Chunks: chunks, TOC: toc, TotalChunks: len(chunks), TotalChars: totalChars}
}

// splitRunesSmart splits text into chunks up to chunkSize runes, preferring paragraph
// or sentence boundaries before hard splitting, with rune-accurate overlap.
func splitRunesSmart(text string, chunkSize, overlap int) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	runes := []rune(text)
	if len(runes) <= chunkSize {
		return []string{text}
	}
	var out []string
	start := 0
	n := len(runes)
	for start < n {
		end := start + chunkSize
		if end >= n {
			part := strings.TrimSpace(string(runes[start:n]))
			if part != "" {
				out = append(out, part)
			}
			break
		}
		// Prefer splitting at a paragraph or sentence boundary in the last 30% of the window.
		cut := end
		minBreak := start + (chunkSize*7)/10
		for i := end; i > minBreak; i-- {
			r := runes[i-1]
			if r == '\n' || r == '。' || r == '！' || r == '？' || r == '.' || r == '!' || r == '?' || r == ';' || r == '；' {
				cut = i
				break
			}
		}
		part := strings.TrimSpace(string(runes[start:cut]))
		if part != "" {
			out = append(out, part)
		}
		next := cut - overlap
		if next <= start {
			next = cut
		}
		start = next
	}
	return out
}
