package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dslipak/pdf"
)

type pdfLine struct {
	page     int
	text     string
	fontSize float64
}

// ParsePDFToMarkdown extracts structured Markdown from PDF bytes in pure Go (using dslipak/pdf),
// inferring headings from font size ratios and falling back to pdftotext if installed.
func ParsePDFToMarkdown(ctx context.Context, data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.New("PDF file is empty")
	}

	md, pureErr := extractPDFPureGo(data)
	if pureErr == nil && strings.TrimSpace(md) != "" {
		return md, nil
	}

	// Optional fallback to Poppler pdftotext when installed on the host.
	if bin, lookErr := exec.LookPath("pdftotext"); lookErr == nil {
		if popplerMD, err := extractPDFWithPoppler(ctx, bin, data); err == nil && strings.TrimSpace(popplerMD) != "" {
			return popplerMD, nil
		}
	}

	if pureErr != nil {
		return "", pureErr
	}
	return "", errors.New("PDF contains no extractable text (it may be a scanned image PDF)")
}

func extractPDFPureGo(data []byte) (result string, err error) {
	defer func() {
		if r := recover(); r != nil {
			result = ""
			err = fmt.Errorf("failed to parse PDF structure: %v", r)
		}
	}()

	reader, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("invalid PDF document: %w", err)
	}
	numPages := reader.NumPage()
	if numPages <= 0 {
		return "", errors.New("PDF contains no pages")
	}

	var allLines []pdfLine
	var fontSizes []float64

	for p := 1; p <= numPages; p++ {
		page := reader.Page(p)
		if page.V.IsNull() {
			continue
		}
		rows := groupPDFTextIntoRows(page.Content().Text)
		for _, row := range rows {
			text, domFont := assemblePDFRow(row)
			if text == "" {
				continue
			}
			allLines = append(allLines, pdfLine{page: p, text: text, fontSize: domFont})
			if domFont > 0 {
				fontSizes = append(fontSizes, domFont)
			}
		}
	}

	if len(allLines) == 0 {
		return "", nil
	}

	bodyFont := medianFloat64(fontSizes)
	hasInferredHeading := false

	type renderedLine struct {
		page      int
		text      string
		isHeading bool
		isBullet  bool
	}
	rendered := make([]renderedLine, 0, len(allLines))
	for _, ln := range allLines {
		t := strings.TrimSpace(ln.text)
		if t == "" {
			continue
		}
		runes := utf8.RuneCountInString(t)
		if bodyFont > 0 && ln.fontSize > 0 && runes <= 80 && !strings.HasSuffix(t, "。") && !strings.HasSuffix(t, ".") {
			if ln.fontSize >= bodyFont*1.45 {
				rendered = append(rendered, renderedLine{page: ln.page, text: "# " + t, isHeading: true})
				hasInferredHeading = true
				continue
			}
			if ln.fontSize >= bodyFont*1.20 {
				rendered = append(rendered, renderedLine{page: ln.page, text: "## " + t, isHeading: true})
				hasInferredHeading = true
				continue
			}
		}
		if bullet, ok := trimPDFBullet(t); ok {
			rendered = append(rendered, renderedLine{page: ln.page, text: "- " + bullet, isBullet: true})
			continue
		}
		rendered = append(rendered, renderedLine{page: ln.page, text: t})
	}

	addPageHeadings := numPages > 1 && !hasInferredHeading
	var blocks []string
	var curPara strings.Builder
	lastPage := 0

	flushPara := func() {
		if s := strings.TrimSpace(curPara.String()); s != "" {
			blocks = append(blocks, s)
		}
		curPara.Reset()
	}

	for _, rl := range rendered {
		if addPageHeadings && rl.page != lastPage {
			flushPara()
			blocks = append(blocks, fmt.Sprintf("## 第 %d 页", rl.page))
			lastPage = rl.page
		}
		if rl.isHeading || rl.isBullet {
			flushPara()
			blocks = append(blocks, rl.text)
			continue
		}
		if curPara.Len() > 0 {
			if endsWithCJK(curPara.String()) && startsWithCJK(rl.text) {
				curPara.WriteString(rl.text)
			} else {
				curPara.WriteByte(' ')
				curPara.WriteString(rl.text)
			}
		} else {
			curPara.WriteString(rl.text)
		}
	}
	flushPara()

	return cleanText(strings.Join(blocks, "\n\n"), true), nil
}

func groupPDFTextIntoRows(texts []pdf.Text) [][]pdf.Text {
	if len(texts) == 0 {
		return nil
	}
	sorted := make([]pdf.Text, len(texts))
	copy(sorted, texts)
	// PDF Y increases bottom-to-top; sort strictly by Y desc, then X asc.
	// Row-level Y tolerance is applied during grouping immediately below.
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Y != sorted[j].Y {
			return sorted[i].Y > sorted[j].Y
		}
		return sorted[i].X < sorted[j].X
	})

	var rows [][]pdf.Text
	var cur []pdf.Text
	curY := sorted[0].Y

	for _, t := range sorted {
		tol := math.Max(t.FontSize*0.35, 2.0)
		if len(cur) > 0 && math.Abs(t.Y-curY) > tol {
			sort.SliceStable(cur, func(i, j int) bool { return cur[i].X < cur[j].X })
			rows = append(rows, cur)
			cur = nil
			curY = t.Y
		}
		cur = append(cur, t)
	}
	if len(cur) > 0 {
		sort.SliceStable(cur, func(i, j int) bool { return cur[i].X < cur[j].X })
		rows = append(rows, cur)
	}
	return rows
}

func assemblePDFRow(content []pdf.Text) (string, float64) {
	if len(content) == 0 {
		return "", 0
	}
	var b strings.Builder
	fontWeight := make(map[int]int) // rounded fontSize*10 -> rune count
	prevEndX := math.NaN()

	for _, t := range content {
		s := t.S
		if s == "" {
			continue
		}
		if !math.IsNaN(prevEndX) && t.X-prevEndX > math.Max(t.FontSize*0.25, 2.0) {
			if b.Len() > 0 {
				last := b.String()[b.Len()-1]
				if last != ' ' && !strings.HasPrefix(s, " ") {
					b.WriteByte(' ')
				}
			}
		}
		b.WriteString(s)
		if t.W > 0 {
			prevEndX = t.X + t.W
		} else {
			prevEndX = t.X + t.FontSize*0.5*float64(utf8.RuneCountInString(s))
		}
		if t.FontSize > 0 {
			bucket := int(math.Round(t.FontSize * 10))
			fontWeight[bucket] += utf8.RuneCountInString(strings.TrimSpace(s))
		}
	}

	text := strings.TrimSpace(b.String())
	if text == "" {
		return "", 0
	}
	bestBucket := 0
	bestCount := -1
	for bucket, cnt := range fontWeight {
		if cnt > bestCount {
			bestCount = cnt
			bestBucket = bucket
		}
	}
	return text, float64(bestBucket) / 10.0
}

func medianFloat64(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	cp := make([]float64, len(vals))
	copy(cp, vals)
	sort.Float64s(cp)
	mid := len(cp) / 2
	if len(cp)%2 == 0 {
		return (cp[mid-1] + cp[mid]) / 2
	}
	return cp[mid]
}

func trimPDFBullet(s string) (string, bool) {
	for _, prefix := range []string{"•", "●", "▪", "◦", "■", "◆", "○", "·"} {
		if strings.HasPrefix(s, prefix) {
			rest := strings.TrimSpace(strings.TrimPrefix(s, prefix))
			if rest != "" {
				return rest, true
			}
		}
	}
	return "", false
}

func endsWithCJK(s string) bool {
	r, _ := utf8.DecodeLastRuneInString(s)
	return unicode.Is(unicode.Han, r)
}

func startsWithCJK(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.Is(unicode.Han, r)
}

func extractPDFWithPoppler(ctx context.Context, binary string, data []byte) (string, error) {
	cmd := exec.CommandContext(ctx, binary, "-layout", "-", "-")
	cmd.Stdin = bytes.NewReader(data)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return cleanText(out.String(), true), nil
}

type pdfFileParser struct{}

func (pdfFileParser) Parse(ctx context.Context, _ string, data []byte) (string, error) {
	return ParsePDFToMarkdown(ctx, data)
}
