package service

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ParseDocxToMarkdown converts a .docx OpenXML archive into structured Markdown
// preserving headings (via styles.xml / outlineLvl), nested bullet lists, and GFM tables.
func ParseDocxToMarkdown(data []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("invalid docx archive: %w", err)
	}
	if len(zr.File) > 4096 {
		return "", errors.New("docx archive contains too many entries")
	}
	byName := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		byName[f.Name] = f
	}
	docFile, ok := byName["word/document.xml"]
	if !ok {
		return "", errors.New("docx archive missing word/document.xml")
	}

	budget := &tabularBudget{remaining: maxTabularExpandedBytes}

	styleHeadings := map[string]int{}
	if styleFile, ok := byName["word/styles.xml"]; ok {
		if rc, err := budget.open(styleFile); err == nil {
			styleHeadings = parseDocxStyleHeadings(rc)
			_ = rc.Close()
		}
	}

	rc, err := budget.open(docFile)
	if err != nil {
		return "", err
	}
	defer rc.Close()

	blocks, err := parseDocxBody(rc, styleHeadings)
	if err != nil {
		return "", err
	}
	md := cleanText(strings.Join(blocks, "\n\n"), true)
	if md == "" {
		return "", errors.New("docx contains no extractable text")
	}
	return md, nil
}

func parseDocxStyleHeadings(r io.Reader) map[string]int {
	out := make(map[string]int)
	dec := xml.NewDecoder(r)

	inStyle := false
	styleID := ""
	styleName := ""
	outlineLvl := -1

	for {
		tok, err := dec.Token()
		if err != nil {
			return out
		}
		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "style":
				inStyle = true
				styleID = ""
				styleName = ""
				outlineLvl = -1
				for _, a := range el.Attr {
					if a.Name.Local == "styleId" {
						styleID = strings.TrimSpace(a.Value)
					}
				}
			case "name":
				if inStyle {
					for _, a := range el.Attr {
						if a.Name.Local == "val" {
							styleName = strings.TrimSpace(a.Value)
						}
					}
				}
			case "outlineLvl":
				if inStyle {
					for _, a := range el.Attr {
						if a.Name.Local == "val" {
							if v, convErr := strconv.Atoi(strings.TrimSpace(a.Value)); convErr == nil && v >= 0 && v <= 5 {
								outlineLvl = v + 1
							}
						}
					}
				}
			}
		case xml.EndElement:
			if el.Name.Local == "style" && inStyle {
				if styleID != "" {
					lvl := outlineLvl
					if lvl <= 0 {
						lvl = inferHeadingLevelFromName(styleName)
					}
					if lvl <= 0 {
						lvl = inferHeadingLevelFromName(styleID)
					}
					if lvl >= 1 && lvl <= 6 {
						out[styleID] = lvl
					}
				}
				inStyle = false
			}
		}
	}
}

var headingNumRe = regexp.MustCompile(`(?i)^(?:heading|标题|title)\s*([1-6])$`)

func inferHeadingLevelFromName(name string) int {
	s := strings.TrimSpace(name)
	if s == "" {
		return 0
	}
	if m := headingNumRe.FindStringSubmatch(s); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil && n >= 1 && n <= 6 {
			return n
		}
	}
	switch strings.ToLower(s) {
	case "title", "标题":
		return 1
	case "subtitle", "副标题":
		return 2
	}
	return 0
}

func parseDocxBody(r io.Reader, styleHeadings map[string]int) ([]string, error) {
	dec := xml.NewDecoder(r)
	var blocks []string

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return blocks, nil
		}
		if err != nil {
			return nil, err
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "body" {
			continue
		}
		// Walk direct children of <w:body> until </w:body>
		for {
			child, err := dec.Token()
			if errors.Is(err, io.EOF) {
				return blocks, nil
			}
			if err != nil {
				return nil, err
			}
			switch el := child.(type) {
			case xml.StartElement:
				switch el.Name.Local {
				case "p":
					block, err := readDocxParagraph(dec, styleHeadings)
					if err != nil {
						return nil, err
					}
					if block != "" {
						blocks = append(blocks, block)
					}
				case "tbl":
					tbl, err := readDocxTable(dec)
					if err != nil {
						return nil, err
					}
					if tbl != "" {
						blocks = append(blocks, tbl)
					}
				default:
					if err := dec.Skip(); err != nil {
						return nil, err
					}
				}
			case xml.EndElement:
				if el.Name.Local == "body" {
					return blocks, nil
				}
			}
		}
	}
}

func readDocxParagraph(dec *xml.Decoder, styleHeadings map[string]int) (string, error) {
	depth := 1
	var textBuf strings.Builder
	pStyle := ""
	outlineLvl := -1
	isList := false
	listLevel := 0
	inPPr := false
	inNumPr := false

	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		switch el := tok.(type) {
		case xml.StartElement:
			depth++
			switch el.Name.Local {
			case "pPr":
				inPPr = true
			case "numPr":
				if inPPr {
					inNumPr = true
					isList = true
				}
			case "ilvl":
				if inNumPr {
					for _, a := range el.Attr {
						if a.Name.Local == "val" {
							if v, convErr := strconv.Atoi(strings.TrimSpace(a.Value)); convErr == nil && v >= 0 {
								listLevel = v
							}
						}
					}
				}
			case "pStyle":
				if inPPr {
					for _, a := range el.Attr {
						if a.Name.Local == "val" {
							pStyle = strings.TrimSpace(a.Value)
						}
					}
				}
			case "outlineLvl":
				if inPPr {
					for _, a := range el.Attr {
						if a.Name.Local == "val" {
							if v, convErr := strconv.Atoi(strings.TrimSpace(a.Value)); convErr == nil && v >= 0 && v <= 5 {
								outlineLvl = v + 1
							}
						}
					}
				}
			case "t":
				var s string
				if err := dec.DecodeElement(&s, &el); err != nil {
					return "", err
				}
				depth-- // DecodeElement consumed the matching EndElement
				textBuf.WriteString(s)
			case "tab":
				textBuf.WriteByte(' ')
			case "br", "cr":
				textBuf.WriteByte('\n')
			}
		case xml.EndElement:
			depth--
			switch el.Name.Local {
			case "pPr":
				inPPr = false
			case "numPr":
				inNumPr = false
			}
		}
	}

	raw := strings.TrimSpace(textBuf.String())
	if raw == "" {
		return "", nil
	}

	headingLvl := outlineLvl
	if headingLvl <= 0 && pStyle != "" {
		headingLvl = styleHeadings[pStyle]
		if headingLvl <= 0 {
			headingLvl = inferHeadingLevelFromName(pStyle)
		}
	}
	if headingLvl >= 1 && headingLvl <= 6 {
		single := strings.Join(strings.Fields(raw), " ")
		return strings.Repeat("#", headingLvl) + " " + single, nil
	}
	if isList {
		if listLevel > 4 {
			listLevel = 4
		}
		return strings.Repeat("  ", listLevel) + "- " + raw, nil
	}
	return raw, nil
}

func readDocxTable(dec *xml.Decoder) (string, error) {
	depth := 1
	var rows [][]string
	var curRow []string
	var cellParts []string
	var curPara strings.Builder
	inRow := false
	inCell := false
	inPara := false

	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		switch el := tok.(type) {
		case xml.StartElement:
			depth++
			switch el.Name.Local {
			case "tr":
				inRow = true
				curRow = nil
			case "tc":
				if inRow {
					inCell = true
					cellParts = nil
				}
			case "p":
				if inCell {
					inPara = true
					curPara.Reset()
				}
			case "t":
				if inPara {
					var s string
					if err := dec.DecodeElement(&s, &el); err != nil {
						return "", err
					}
					depth--
					curPara.WriteString(s)
				}
			case "tab", "br", "cr":
				if inPara {
					curPara.WriteByte(' ')
				}
			}
		case xml.EndElement:
			depth--
			switch el.Name.Local {
			case "p":
				if inPara {
					if t := strings.TrimSpace(curPara.String()); t != "" {
						cellParts = append(cellParts, t)
					}
					inPara = false
				}
			case "tc":
				if inCell {
					curRow = append(curRow, strings.Join(cellParts, " "))
					inCell = false
				}
			case "tr":
				if inRow {
					if len(curRow) > 0 {
						rows = append(rows, curRow)
					}
					inRow = false
				}
			}
		}
	}
	return renderMarkdownTable(rows), nil
}

func renderMarkdownTable(rows [][]string) string {
	if len(rows) == 0 {
		return ""
	}
	colCount := 0
	for _, r := range rows {
		if len(r) > colCount {
			colCount = len(r)
		}
	}
	if colCount == 0 {
		return ""
	}
	escapeCell := func(s string) string {
		s = normalizeCellText(s)
		s = strings.ReplaceAll(s, "|", `\|`)
		return s
	}
	var b strings.Builder
	writeRow := func(r []string) {
		b.WriteString("|")
		for i := 0; i < colCount; i++ {
			val := ""
			if i < len(r) {
				val = escapeCell(r[i])
			}
			b.WriteString(" ")
			b.WriteString(val)
			b.WriteString(" |")
		}
		b.WriteByte('\n')
	}

	writeRow(rows[0])
	b.WriteString("|")
	for i := 0; i < colCount; i++ {
		b.WriteString(" --- |")
	}
	b.WriteByte('\n')
	for _, r := range rows[1:] {
		writeRow(r)
	}
	return strings.TrimRight(b.String(), "\n")
}

var pptxSlideNumRe = regexp.MustCompile(`^ppt/slides/slide(\d+)\.xml$`)

// ParsePptxToMarkdown converts a .pptx presentation into slide-ordered Markdown
// preserving slide titles, bullet hierarchies, GFM tables, and speaker notes.
func ParsePptxToMarkdown(data []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("invalid pptx archive: %w", err)
	}
	if len(zr.File) > 4096 {
		return "", errors.New("pptx archive contains too many entries")
	}
	byName := make(map[string]*zip.File, len(zr.File))
	type slideEntry struct {
		num  int
		file *zip.File
	}
	var slides []slideEntry
	for _, f := range zr.File {
		byName[f.Name] = f
		if m := pptxSlideNumRe.FindStringSubmatch(f.Name); len(m) == 2 {
			if n, convErr := strconv.Atoi(m[1]); convErr == nil {
				slides = append(slides, slideEntry{num: n, file: f})
			}
		}
	}
	if len(slides) == 0 {
		return "", errors.New("pptx archive contains no slides")
	}
	sort.Slice(slides, func(i, j int) bool { return slides[i].num < slides[j].num })

	budget := &tabularBudget{remaining: maxTabularExpandedBytes}
	sections := make([]string, 0, len(slides))

	for _, s := range slides {
		rc, err := budget.open(s.file)
		if err != nil {
			return "", err
		}
		slideMD, parseErr := parsePptxSlide(rc, s.num)
		_ = rc.Close()
		if parseErr != nil {
			return "", parseErr
		}
		notesPath := fmt.Sprintf("ppt/notesSlides/notesSlide%d.xml", s.num)
		if nf, ok := byName[notesPath]; ok {
			if nrc, nErr := budget.open(nf); nErr == nil {
				notes := parsePptxNotes(nrc)
				_ = nrc.Close()
				if notes != "" {
					if slideMD != "" {
						slideMD += "\n\n> 演讲备注：" + notes
					} else {
						slideMD = fmt.Sprintf("# 第 %d 页\n\n> 演讲备注：%s", s.num, notes)
					}
				}
			}
		}
		if slideMD != "" {
			sections = append(sections, slideMD)
		}
	}

	md := cleanText(strings.Join(sections, "\n\n"), true)
	if md == "" {
		return "", errors.New("pptx contains no extractable text")
	}
	return md, nil
}

func parsePptxSlide(r io.Reader, slideNum int) (string, error) {
	dec := xml.NewDecoder(r)
	var title string
	var blocks []string

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", err
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "sp":
			phType, paras, err := readPptxShape(dec)
			if err != nil {
				return "", err
			}
			switch phType {
			case "sldNum", "ftr", "dt":
				continue
			case "title", "ctrTitle":
				if title == "" && len(paras) > 0 {
					title = strings.Join(paras, " ")
				}
			case "subTitle":
				if len(paras) > 0 {
					blocks = append(blocks, "## "+strings.Join(paras, " "))
				}
			default:
				if len(paras) > 0 {
					blocks = append(blocks, strings.Join(paras, "\n"))
				}
			}
		case "tbl":
			tbl, err := readDrawingTable(dec)
			if err != nil {
				return "", err
			}
			if tbl != "" {
				blocks = append(blocks, tbl)
			}
		}
	}

	if title == "" && len(blocks) == 0 {
		return "", nil
	}
	header := fmt.Sprintf("# 第 %d 页", slideNum)
	if title != "" {
		header = fmt.Sprintf("# 第 %d 页：%s", slideNum, strings.Join(strings.Fields(title), " "))
	}
	if len(blocks) == 0 {
		return header, nil
	}
	return header + "\n\n" + strings.Join(blocks, "\n\n"), nil
}

func readPptxShape(dec *xml.Decoder) (string, []string, error) {
	depth := 1
	phType := ""
	var paras []string
	var curPara strings.Builder
	inPara := false
	paraLvl := 0
	hasExplicitLvl := false

	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return "", nil, err
		}
		switch el := tok.(type) {
		case xml.StartElement:
			depth++
			switch el.Name.Local {
			case "ph":
				for _, a := range el.Attr {
					if a.Name.Local == "type" {
						phType = strings.TrimSpace(a.Value)
					}
				}
			case "p":
				inPara = true
				curPara.Reset()
				paraLvl = 0
				hasExplicitLvl = false
			case "pPr":
				if inPara {
					for _, a := range el.Attr {
						if a.Name.Local == "lvl" {
							if v, convErr := strconv.Atoi(strings.TrimSpace(a.Value)); convErr == nil && v >= 0 {
								paraLvl = v
								hasExplicitLvl = true
							}
						}
					}
				}
			case "t":
				if inPara {
					var s string
					if err := dec.DecodeElement(&s, &el); err != nil {
						return "", nil, err
					}
					depth--
					curPara.WriteString(s)
				}
			case "br":
				if inPara {
					curPara.WriteByte(' ')
				}
			}
		case xml.EndElement:
			depth--
			if el.Name.Local == "p" && inPara {
				text := strings.TrimSpace(curPara.String())
				if text != "" {
					if hasExplicitLvl && phType != "title" && phType != "ctrTitle" && phType != "subTitle" {
						lvl := paraLvl
						if lvl > 4 {
							lvl = 4
						}
						text = strings.Repeat("  ", lvl) + "- " + text
					}
					paras = append(paras, text)
				}
				inPara = false
			}
		}
	}
	return phType, paras, nil
}

func readDrawingTable(dec *xml.Decoder) (string, error) {
	depth := 1
	var rows [][]string
	var curRow []string
	var cellParts []string
	var curPara strings.Builder
	inRow := false
	inCell := false
	inPara := false

	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		switch el := tok.(type) {
		case xml.StartElement:
			depth++
			switch el.Name.Local {
			case "tr":
				inRow = true
				curRow = nil
			case "tc":
				if inRow {
					inCell = true
					cellParts = nil
				}
			case "p":
				if inCell {
					inPara = true
					curPara.Reset()
				}
			case "t":
				if inPara {
					var s string
					if err := dec.DecodeElement(&s, &el); err != nil {
						return "", err
					}
					depth--
					curPara.WriteString(s)
				}
			case "br":
				if inPara {
					curPara.WriteByte(' ')
				}
			}
		case xml.EndElement:
			depth--
			switch el.Name.Local {
			case "p":
				if inPara {
					if t := strings.TrimSpace(curPara.String()); t != "" {
						cellParts = append(cellParts, t)
					}
					inPara = false
				}
			case "tc":
				if inCell {
					curRow = append(curRow, strings.Join(cellParts, " "))
					inCell = false
				}
			case "tr":
				if inRow {
					if len(curRow) > 0 {
						rows = append(rows, curRow)
					}
					inRow = false
				}
			}
		}
	}
	return renderMarkdownTable(rows), nil
}

func parsePptxNotes(r io.Reader) string {
	dec := xml.NewDecoder(r)
	var parts []string
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "sp" {
			continue
		}
		phType, paras, err := readPptxShape(dec)
		if err != nil {
			break
		}
		if phType == "sldNum" || phType == "sldImg" || phType == "ftr" || phType == "dt" {
			continue
		}
		parts = append(parts, paras...)
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

type docxFileParser struct{}

func (docxFileParser) Parse(_ context.Context, _ string, data []byte) (string, error) {
	return ParseDocxToMarkdown(data)
}

type pptxFileParser struct{}

func (pptxFileParser) Parse(_ context.Context, _ string, data []byte) (string, error) {
	return ParsePptxToMarkdown(data)
}

type jsonFileParser struct{}

func (jsonFileParser) Parse(_ context.Context, _ string, data []byte) (string, error) {
	cleaned := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, cleaned, "", "  "); err == nil {
		return strings.TrimSpace(pretty.String()), nil
	}
	if !utf8.Valid(cleaned) {
		return strings.TrimSpace(strings.ToValidUTF8(string(cleaned), " ")), nil
	}
	return strings.TrimSpace(string(cleaned)), nil
}

type cleanTextFileParser struct{}

func (cleanTextFileParser) Parse(_ context.Context, _ string, data []byte) (string, error) {
	cleaned := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	text := string(cleaned)
	if !utf8.Valid(cleaned) {
		text = strings.ToValidUTF8(text, " ")
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	return strings.TrimSpace(text), nil
}
