package service

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	maxTabularExpandedBytes int64 = 64 << 20 // 64 MiB expanded XML safety budget
	tabularTOCBucketSize          = 500
)

// TabularCell is one non-empty cell paired with its aligned column header.
type TabularCell struct {
	Header string
	Value  string
}

// TabularRow is one non-empty data row in a worksheet or CSV file.
type TabularRow struct {
	RowNum int
	Cells  []TabularCell
}

// TabularSheet is one parsed worksheet (or CSV table) with ordered headers and data rows.
type TabularSheet struct {
	Name    string
	Headers []string
	Rows    []TabularRow
}

// IsTabularExtension reports whether ext is a supported spreadsheet/tabular extension.
func IsTabularExtension(ext string) bool {
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case ".xlsx", ".csv":
		return true
	default:
		return false
	}
}

// ParseTabularFile extracts structured sheets and header-aligned rows from .xlsx or .csv data.
func ParseTabularFile(filename string, data []byte) ([]TabularSheet, error) {
	if len(data) == 0 {
		return nil, errors.New("tabular file is empty")
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filename)))
	switch ext {
	case ".xlsx":
		return parseTabularXLSX(data)
	case ".csv":
		return parseTabularCSV(filename, data)
	default:
		return nil, fmt.Errorf("unsupported tabular file format %q", ext)
	}
}

type tabularBudget struct {
	remaining int64
}

func (b *tabularBudget) open(f *zip.File) (io.ReadCloser, error) {
	if b.remaining <= 0 || f.UncompressedSize64 > uint64(maxTabularExpandedBytes) {
		return nil, errors.New("spreadsheet exceeds 64 MiB expanded XML limit")
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	return &tabularLimitedReader{rc: rc, budget: b}, nil
}

type tabularLimitedReader struct {
	rc     io.ReadCloser
	budget *tabularBudget
}

func (r *tabularLimitedReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	limit := r.budget.remaining + 1
	if limit <= 0 {
		return 0, errors.New("spreadsheet exceeds 64 MiB expanded XML limit")
	}
	if int64(len(p)) > limit {
		p = p[:limit]
	}
	n, err := r.rc.Read(p)
	r.budget.remaining -= int64(n)
	if r.budget.remaining < 0 {
		return n, errors.New("spreadsheet exceeds 64 MiB expanded XML limit")
	}
	return n, err
}

func (r *tabularLimitedReader) Close() error {
	return r.rc.Close()
}

type xlsxSheetRef struct {
	Name   string
	Target string
}

func parseTabularXLSX(data []byte) ([]TabularSheet, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("invalid xlsx archive: %w", err)
	}
	if len(zr.File) > 4096 {
		return nil, errors.New("xlsx archive contains too many entries")
	}
	byName := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		byName[f.Name] = f
	}

	budget := &tabularBudget{remaining: maxTabularExpandedBytes}

	var shared []string
	if sstFile, ok := byName["xl/sharedStrings.xml"]; ok {
		rc, err := budget.open(sstFile)
		if err != nil {
			return nil, err
		}
		shared, err = streamSharedStrings(rc)
		_ = rc.Close()
		if err != nil {
			return nil, err
		}
	}

	sheetRefs := resolveXLSXSheetRefs(byName, budget)
	if len(sheetRefs) == 0 {
		return nil, errors.New("xlsx workbook contains no worksheets")
	}

	sheets := make([]TabularSheet, 0, len(sheetRefs))
	for _, ref := range sheetRefs {
		zf, ok := byName[ref.Target]
		if !ok {
			continue
		}
		rc, err := budget.open(zf)
		if err != nil {
			return nil, err
		}
		sheet, parseErr := streamTabularSheet(rc, ref.Name, shared)
		_ = rc.Close()
		if parseErr != nil {
			return nil, parseErr
		}
		if len(sheet.Rows) > 0 {
			sheets = append(sheets, sheet)
		}
	}
	return sheets, nil
}

func resolveXLSXSheetRefs(byName map[string]*zip.File, budget *tabularBudget) []xlsxSheetRef {
	rels := map[string]string{}
	if relFile, ok := byName["xl/_rels/workbook.xml.rels"]; ok {
		if rc, err := budget.open(relFile); err == nil {
			dec := xml.NewDecoder(rc)
			for {
				tok, err := dec.Token()
				if err != nil {
					break
				}
				se, ok := tok.(xml.StartElement)
				if !ok || se.Name.Local != "Relationship" {
					continue
				}
				var id, target string
				for _, attr := range se.Attr {
					switch attr.Name.Local {
					case "Id":
						id = attr.Value
					case "Target":
						target = attr.Value
					}
				}
				if id != "" && target != "" {
					rels[id] = normalizeXLSXTarget(target)
				}
			}
			_ = rc.Close()
		}
	}

	var refs []xlsxSheetRef
	if wbFile, ok := byName["xl/workbook.xml"]; ok {
		if rc, err := budget.open(wbFile); err == nil {
			dec := xml.NewDecoder(rc)
			for {
				tok, err := dec.Token()
				if err != nil {
					break
				}
				se, ok := tok.(xml.StartElement)
				if !ok || se.Name.Local != "sheet" {
					continue
				}
				var name, rID string
				for _, attr := range se.Attr {
					switch attr.Name.Local {
					case "name":
						name = strings.TrimSpace(attr.Value)
					case "id":
						rID = strings.TrimSpace(attr.Value)
					}
				}
				if target, ok := rels[rID]; ok && target != "" {
					if name == "" {
						name = fmt.Sprintf("Sheet%d", len(refs)+1)
					}
					refs = append(refs, xlsxSheetRef{Name: name, Target: target})
				}
			}
			_ = rc.Close()
		}
	}
	if len(refs) > 0 {
		return refs
	}

	// Fallback: sorted xl/worksheets/sheet*.xml
	var names []string
	for name := range byName {
		if strings.HasPrefix(name, "xl/worksheets/sheet") && strings.HasSuffix(name, ".xml") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for i, target := range names {
		refs = append(refs, xlsxSheetRef{
			Name:   fmt.Sprintf("Sheet%d", i+1),
			Target: target,
		})
	}
	return refs
}

func normalizeXLSXTarget(target string) string {
	t := strings.TrimSpace(strings.ReplaceAll(target, "\\", "/"))
	t = strings.TrimPrefix(t, "/")
	if strings.HasPrefix(t, "xl/") {
		return path.Clean(t)
	}
	return path.Clean("xl/" + t)
}

func streamSharedStrings(r io.Reader) ([]string, error) {
	dec := xml.NewDecoder(r)
	values := make([]string, 0, 256)
	var cur strings.Builder
	inItem := false
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return values, nil
		}
		if err != nil {
			return nil, err
		}
		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "si":
				inItem = true
				cur.Reset()
			case "t":
				if inItem {
					var s string
					if err := dec.DecodeElement(&s, &el); err != nil {
						return nil, err
					}
					cur.WriteString(s)
				}
			}
		case xml.EndElement:
			if el.Name.Local == "si" && inItem {
				values = append(values, cur.String())
				inItem = false
			}
		}
	}
}

func normalizeCellText(raw string) string {
	s := strings.ReplaceAll(raw, "\r\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

func streamTabularSheet(r io.Reader, sheetName string, shared []string) (TabularSheet, error) {
	dec := xml.NewDecoder(r)

	var headersMap map[int]string
	var orderedHeaders []string
	var rows []TabularRow

	inRow := false
	rowNum := 0
	rowSeq := 0
	cellIdx := 0
	rowCells := make(map[int]string)

	inCell := false
	cellCol := 0
	cellType := ""
	var cellBuf strings.Builder

	flushRow := func() {
		if len(rowCells) == 0 {
			return
		}
		cols := make([]int, 0, len(rowCells))
		for col := range rowCells {
			cols = append(cols, col)
		}
		sort.Ints(cols)

		if headersMap == nil {
			headersMap = make(map[int]string, len(cols))
			orderedHeaders = make([]string, 0, len(cols))
			for _, col := range cols {
				h := rowCells[col]
				headersMap[col] = h
				orderedHeaders = append(orderedHeaders, h)
			}
			return
		}

		cells := make([]TabularCell, 0, len(cols))
		for _, col := range cols {
			val := rowCells[col]
			if val == "" {
				continue
			}
			hdr := headersMap[col]
			if hdr == "" {
				hdr = fmt.Sprintf("列%d", col+1)
			}
			cells = append(cells, TabularCell{Header: hdr, Value: val})
		}
		if len(cells) > 0 {
			rn := rowNum
			if rn <= 0 {
				rn = rowSeq
			}
			rows = append(rows, TabularRow{RowNum: rn, Cells: cells})
		}
	}

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return TabularSheet{
				Name:    sheetName,
				Headers: orderedHeaders,
				Rows:    rows,
			}, nil
		}
		if err != nil {
			return TabularSheet{}, err
		}
		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "row":
				inRow = true
				rowSeq++
				rowNum = rowSeq
				cellIdx = 0
				for k := range rowCells {
					delete(rowCells, k)
				}
				for _, attr := range el.Attr {
					if attr.Name.Local == "r" {
						if n, parseErr := strconv.Atoi(strings.TrimSpace(attr.Value)); parseErr == nil && n > 0 {
							rowNum = n
						}
					}
				}
			case "c":
				if !inRow {
					continue
				}
				inCell = true
				cellType = ""
				cellBuf.Reset()
				var ref string
				for _, attr := range el.Attr {
					switch attr.Name.Local {
					case "r":
						ref = attr.Value
					case "t":
						cellType = attr.Value
					}
				}
				cellCol = columnIndexFromRef(ref, cellIdx)
				cellIdx = cellCol + 1
			case "v", "t":
				if inCell {
					var text string
					if err := dec.DecodeElement(&text, &el); err != nil {
						return TabularSheet{}, err
					}
					cellBuf.WriteString(text)
				}
			}
		case xml.EndElement:
			switch el.Name.Local {
			case "c":
				if !inCell {
					continue
				}
				rawVal := cellBuf.String()
				var text string
				switch cellType {
				case "s":
					idx, convErr := strconv.Atoi(strings.TrimSpace(rawVal))
					if convErr == nil && idx >= 0 && idx < len(shared) {
						text = shared[idx]
					}
				case "b":
					if strings.TrimSpace(rawVal) == "1" {
						text = "TRUE"
					} else if strings.TrimSpace(rawVal) == "0" {
						text = "FALSE"
					}
				default:
					text = rawVal
				}
				text = normalizeCellText(text)
				if text != "" && cellCol >= 0 {
					rowCells[cellCol] = text
				}
				inCell = false
			case "row":
				if inRow {
					flushRow()
					inRow = false
				}
			}
		}
	}
}

func parseTabularCSV(filename string, data []byte) ([]TabularSheet, error) {
	rawRows, err := parseCSVRows(data)
	if err != nil {
		return nil, fmt.Errorf("failed to parse csv: %w", err)
	}
	sheetName := strings.TrimSuffix(filepath.Base(strings.TrimSpace(filename)), filepath.Ext(strings.TrimSpace(filename)))
	if sheetName == "" {
		sheetName = "CSV"
	}

	var headersMap map[int]string
	var orderedHeaders []string
	var rows []TabularRow

	for rIdx, r := range rawRows {
		nonEmpty := make([]int, 0, len(r))
		vals := make(map[int]string, len(r))
		for cIdx, raw := range r {
			v := normalizeCellText(raw)
			if v != "" {
				nonEmpty = append(nonEmpty, cIdx)
				vals[cIdx] = v
			}
		}
		if len(nonEmpty) == 0 {
			continue
		}
		if headersMap == nil {
			headersMap = make(map[int]string, len(nonEmpty))
			orderedHeaders = make([]string, 0, len(nonEmpty))
			for _, col := range nonEmpty {
				headersMap[col] = vals[col]
				orderedHeaders = append(orderedHeaders, vals[col])
			}
			continue
		}
		cells := make([]TabularCell, 0, len(nonEmpty))
		for _, col := range nonEmpty {
			hdr := headersMap[col]
			if hdr == "" {
				hdr = fmt.Sprintf("列%d", col+1)
			}
			cells = append(cells, TabularCell{Header: hdr, Value: vals[col]})
		}
		rows = append(rows, TabularRow{
			RowNum: rIdx + 1,
			Cells:  cells,
		})
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return []TabularSheet{{
		Name:    sheetName,
		Headers: orderedHeaders,
		Rows:    rows,
	}}, nil
}

// BuildTabularChunks converts parsed spreadsheet sheets into row-isolated, header-labeled chunks
// and a compact sheet/range PageIndex TOC.
func BuildTabularChunks(sheets []TabularSheet, opts ChunkOptions) ChunkPreview {
	opts = opts.normalized()
	rowLimit := opts.ChunkSize * 3
	if rowLimit < 3000 {
		rowLimit = 3000
	}
	if rowLimit > 10000 {
		rowLimit = 10000
	}

	chunks := make([]ChunkDraft, 0)
	toc := make([]TOCNode, 0, len(sheets))
	totalChars := 0

	for sheetIdx, sheet := range sheets {
		if len(sheet.Rows) == 0 {
			continue
		}
		sheetStartSeq := len(chunks) + 1
		rowChunkRanges := make([][2]int, 0, len(sheet.Rows))

		for _, row := range sheet.Rows {
			fields := make([]string, 0, len(row.Cells))
			for _, c := range row.Cells {
				fields = append(fields, c.Header+": "+c.Value)
			}
			if len(fields) == 0 {
				continue
			}

			headingPath := fmt.Sprintf("%s > 第 %d 行", sheet.Name, row.RowNum)
			rowStartSeq := len(chunks) + 1

			joined := strings.Join(fields, "\n")
			if utf8.RuneCountInString(joined) <= rowLimit {
				cc := utf8.RuneCountInString(joined)
				totalChars += cc
				chunks = append(chunks, ChunkDraft{
					Seq:         len(chunks) + 1,
					HeadingPath: headingPath,
					Content:     joined,
					CharCount:   cc,
				})
			} else {
				pieces := splitOversizedTabularRow(fields, rowLimit)
				for _, piece := range pieces {
					cc := utf8.RuneCountInString(piece)
					totalChars += cc
					chunks = append(chunks, ChunkDraft{
						Seq:         len(chunks) + 1,
						HeadingPath: headingPath,
						Content:     piece,
						CharCount:   cc,
					})
				}
			}
			rowChunkRanges = append(rowChunkRanges, [2]int{rowStartSeq, len(chunks)})
		}

		sheetEndSeq := len(chunks)
		if sheetEndSeq < sheetStartSeq {
			continue
		}

		toc = append(toc, TOCNode{
			ID:         fmt.Sprintf("sheet-%d", sheetIdx+1),
			Title:      sheet.Name,
			Level:      1,
			ChunkStart: sheetStartSeq,
			ChunkEnd:   sheetEndSeq,
			Summary:    formatSheetTOCSummary(len(rowChunkRanges), sheet.Headers),
		})

		if len(rowChunkRanges) > tabularTOCBucketSize {
			for bStart := 0; bStart < len(rowChunkRanges); bStart += tabularTOCBucketSize {
				bEnd := bStart + tabularTOCBucketSize
				if bEnd > len(rowChunkRanges) {
					bEnd = len(rowChunkRanges)
				}
				toc = append(toc, TOCNode{
					ID:         fmt.Sprintf("sheet-%d-range-%d", sheetIdx+1, bStart/tabularTOCBucketSize+1),
					Title:      fmt.Sprintf("第 %d–%d 行", bStart+1, bEnd),
					Level:      2,
					ChunkStart: rowChunkRanges[bStart][0],
					ChunkEnd:   rowChunkRanges[bEnd-1][1],
				})
			}
		}
	}

	return ChunkPreview{
		Chunks:      chunks,
		TOC:         toc,
		TotalChunks: len(chunks),
		TotalChars:  totalChars,
	}
}

func splitOversizedTabularRow(fields []string, rowLimit int) []string {
	prefixLines := fields
	if len(prefixLines) > 2 {
		prefixLines = fields[:2]
	}
	prefix := strings.Join(prefixLines, "\n")
	prefixRunes := utf8.RuneCountInString(prefix)
	if prefixRunes > rowLimit/3 {
		prefix = ""
		prefixRunes = 0
	}

	var pieces []string
	var cur strings.Builder
	curRunes := 0

	flush := func() {
		s := strings.TrimSpace(cur.String())
		if s != "" {
			pieces = append(pieces, s)
		}
		cur.Reset()
		curRunes = 0
	}

	startContinuation := func() {
		if prefix != "" && len(pieces) > 0 {
			cur.WriteString(prefix)
			curRunes = prefixRunes
		}
	}

	for _, field := range fields {
		fRunes := utf8.RuneCountInString(field)
		if fRunes > rowLimit {
			flush()
			budget := rowLimit
			if len(pieces) > 0 && prefixRunes > 0 {
				budget = rowLimit - prefixRunes - 1
				if budget < 200 {
					budget = rowLimit
				}
			}
			for _, sub := range splitRunesSmart(field, budget, 0) {
				if len(pieces) > 0 && prefix != "" && !strings.HasPrefix(sub, prefix) {
					pieces = append(pieces, prefix+"\n"+sub)
				} else {
					pieces = append(pieces, sub)
				}
			}
			continue
		}

		if curRunes == 0 && len(pieces) > 0 {
			startContinuation()
		}
		addLen := fRunes
		if curRunes > 0 {
			addLen++ // newline
		}
		if curRunes > 0 && curRunes+addLen > rowLimit {
			flush()
			startContinuation()
		}
		if curRunes > 0 {
			cur.WriteByte('\n')
			curRunes++
		}
		cur.WriteString(field)
		curRunes += fRunes
	}
	flush()
	return pieces
}

func formatSheetTOCSummary(rowCount int, headers []string) string {
	if len(headers) == 0 {
		return fmt.Sprintf("共 %d 行", rowCount)
	}
	const maxPreview = 8
	if len(headers) <= maxPreview {
		return fmt.Sprintf("共 %d 行，字段：%s", rowCount, strings.Join(headers, "、"))
	}
	return fmt.Sprintf("共 %d 行，字段：%s 等 %d 列", rowCount, strings.Join(headers[:maxPreview], "、"), len(headers))
}

// tabularFileParser implements rag.Parser for .xlsx and .csv files so direct Parse callers
// also receive header-aligned "列名: 值" Markdown text.
type tabularFileParser struct{}

func (tabularFileParser) Parse(_ context.Context, filename string, data []byte) (string, error) {
	sheets, err := ParseTabularFile(filename, data)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	for i, sheet := range sheets {
		if len(sheet.Rows) == 0 {
			continue
		}
		if i > 0 {
			out.WriteString("\n\n")
		}
		out.WriteString("# ")
		out.WriteString(sheet.Name)
		for _, row := range sheet.Rows {
			out.WriteString("\n\n")
			for j, c := range row.Cells {
				if j > 0 {
					out.WriteByte('\n')
				}
				out.WriteString(c.Header)
				out.WriteString(": ")
				out.WriteString(c.Value)
			}
		}
	}
	return strings.TrimSpace(out.String()), nil
}
