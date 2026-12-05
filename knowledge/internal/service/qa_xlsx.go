package service

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

// GenerateQATemplateXLSX creates a minimal, standards-compliant OpenXML .xlsx
// workbook with UTF-8 Chinese headers ("问题", "回答") and sample rows.
func GenerateQATemplateXLSX() ([]byte, error) {
	rows := [][]string{
		{"问题", "回答"},
		{"如何重置管理员密码", "请前往「系统管理 - 账号管理」，选择对应账号点击编辑即可重置密码。"},
		{"知识库支持哪些文件格式", "支持 Markdown、TXT、PDF、Word、Excel、PPT、CSV、JSON、YAML 与 HTML 等常见文档格式。"},
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	files := map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>
  <Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>
  <Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>
</Types>`,
		"_rels/.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>
</Relationships>`,
		"xl/workbook.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets>
    <sheet name="QA" sheetId="1" r:id="rId1"/>
  </sheets>
</workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>
  <Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>
</Relationships>`,
		"xl/styles.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <fonts count="1"><font><sz val="11"/><name val="Calibri"/></font></fonts>
  <fills count="1"><fill><patternFill patternType="none"/></fill></fills>
  <borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>
  <cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>
  <cellXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/></cellXfs>
</styleSheet>`,
		"xl/worksheets/sheet1.xml": buildSheetXML(rows),
	}

	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		if _, err := io.WriteString(w, content); err != nil {
			_ = zw.Close()
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func buildSheetXML(rows [][]string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	b.WriteString(`<cols><col min="1" max="1" width="36" customWidth="1"/><col min="2" max="2" width="64" customWidth="1"/></cols>`)
	b.WriteString(`<sheetData>`)
	for rIdx, row := range rows {
		rowNum := rIdx + 1
		fmt.Fprintf(&b, `<row r="%d">`, rowNum)
		for cIdx, val := range row {
			col := string(rune('A' + cIdx))
			var escaped bytes.Buffer
			_ = xml.EscapeText(&escaped, []byte(val))
			fmt.Fprintf(&b, `<c r="%s%d" t="inlineStr"><is><t>%s</t></is></c>`, col, rowNum, escaped.String())
		}
		b.WriteString(`</row>`)
	}
	b.WriteString(`</sheetData></worksheet>`)
	return b.String()
}

// ParseQAFile extracts Q&A pairs from an uploaded .xlsx or .csv file.
func ParseQAFile(filename string, data []byte) ([]QAPair, error) {
	if len(data) == 0 {
		return nil, errors.New("uploaded Q&A file is empty")
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filename)))
	var rows [][]string
	var err error
	switch ext {
	case ".xlsx":
		rows, err = parseXLSXRows(data)
	case ".csv", ".txt":
		rows, err = parseCSVRows(data)
	default:
		return nil, fmt.Errorf("unsupported Q&A file format %q (use .xlsx or .csv)", ext)
	}
	if err != nil {
		return nil, err
	}
	pairs := extractQAPairs(rows)
	if len(pairs) == 0 {
		return nil, errors.New("no valid Q&A rows found in file")
	}
	return pairs, nil
}

func parseCSVRows(data []byte) ([][]string, error) {
	cleaned := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	reader := csv.NewReader(bytes.NewReader(cleaned))
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	return reader.ReadAll()
}

type xlsxSharedStrings struct {
	Items []struct {
		Text string `xml:"t"`
		Runs []struct {
			Text string `xml:"t"`
		} `xml:"r"`
	} `xml:"si"`
}

type xlsxWorksheet struct {
	Rows []struct {
		Cells []struct {
			Ref    string `xml:"r,attr"`
			Type   string `xml:"t,attr"`
			Value  string `xml:"v"`
			Inline struct {
				Text string `xml:"t"`
				Runs []struct {
					Text string `xml:"t"`
				} `xml:"r"`
			} `xml:"is"`
		} `xml:"c"`
	} `xml:"sheetData>row"`
}

func parseXLSXRows(data []byte) ([][]string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("invalid xlsx archive: %w", err)
	}
	var shared []string
	var sheetFile *zip.File
	for _, f := range zr.File {
		switch {
		case f.Name == "xl/sharedStrings.xml":
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			var sst xlsxSharedStrings
			decErr := xml.NewDecoder(rc).Decode(&sst)
			_ = rc.Close()
			if decErr != nil {
				return nil, decErr
			}
			shared = make([]string, 0, len(sst.Items))
			for _, item := range sst.Items {
				if item.Text != "" || len(item.Runs) == 0 {
					shared = append(shared, item.Text)
					continue
				}
				var sb strings.Builder
				for _, r := range item.Runs {
					sb.WriteString(r.Text)
				}
				shared = append(shared, sb.String())
			}
		case f.Name == "xl/worksheets/sheet1.xml" || (sheetFile == nil && strings.HasPrefix(f.Name, "xl/worksheets/sheet") && strings.HasSuffix(f.Name, ".xml")):
			sheetFile = f
		}
	}
	if sheetFile == nil {
		return nil, errors.New("xlsx workbook contains no worksheet")
	}
	rc, err := sheetFile.Open()
	if err != nil {
		return nil, err
	}
	var ws xlsxWorksheet
	decErr := xml.NewDecoder(rc).Decode(&ws)
	_ = rc.Close()
	if decErr != nil {
		return nil, fmt.Errorf("failed to parse worksheet xml: %w", decErr)
	}

	out := make([][]string, 0, len(ws.Rows))
	for _, r := range ws.Rows {
		row := make([]string, 2)
		for idx, c := range r.Cells {
			col := columnIndexFromRef(c.Ref, idx)
			if col < 0 || col > 1 {
				continue
			}
			var text string
			switch c.Type {
			case "s":
				var sIdx int
				if _, err := fmt.Sscanf(strings.TrimSpace(c.Value), "%d", &sIdx); err == nil && sIdx >= 0 && sIdx < len(shared) {
					text = shared[sIdx]
				}
			case "inlineStr":
				if c.Inline.Text != "" || len(c.Inline.Runs) == 0 {
					text = c.Inline.Text
				} else {
					var sb strings.Builder
					for _, run := range c.Inline.Runs {
						sb.WriteString(run.Text)
					}
					text = sb.String()
				}
			default:
				text = c.Value
			}
			row[col] = text
		}
		out = append(out, row)
	}
	return out, nil
}

func columnIndexFromRef(ref string, fallback int) int {
	if ref == "" {
		return fallback
	}
	col := 0
	seen := false
	for i := 0; i < len(ref); i++ {
		ch := ref[i]
		if ch >= 'A' && ch <= 'Z' {
			col = col*26 + int(ch-'A'+1)
			seen = true
		} else if ch >= 'a' && ch <= 'z' {
			col = col*26 + int(ch-'a'+1)
			seen = true
		} else {
			break
		}
	}
	if !seen {
		return fallback
	}
	return col - 1
}

func extractQAPairs(rows [][]string) []QAPair {
	var pairs []QAPair
	for i, row := range rows {
		if len(row) == 0 {
			continue
		}
		q := strings.TrimSpace(row[0])
		a := ""
		if len(row) > 1 {
			a = strings.TrimSpace(row[1])
		}
		if q == "" && a == "" {
			continue
		}
		if i == 0 && isQAHeaderRow(q, a) {
			continue
		}
		if q == "" {
			continue
		}
		pairs = append(pairs, QAPair{Question: q, Answer: a})
	}
	return pairs
}

func isQAHeaderRow(q, a string) bool {
	ql := strings.ToLower(strings.TrimSpace(q))
	al := strings.ToLower(strings.TrimSpace(a))
	qMatch := ql == "question" || ql == "q" || ql == "问题" || ql == "问"
	aMatch := al == "answer" || al == "a" || al == "回答" || al == "答案" || al == "答" || al == ""
	return qMatch && aMatch
}
