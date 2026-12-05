package service

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"
)

func buildTestMultiSheetXLSX(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	files := map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
</Types>`,
		"xl/workbook.xml": `<?xml version="1.0" encoding="UTF-8"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets>
    <sheet name="体检数据" sheetId="1" r:id="rId1"/>
    <sheet name="复查记录" sheetId="2" r:id="rId2"/>
  </sheets>
</workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>
  <Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="/xl/worksheets/sheet2.xml"/>
</Relationships>`,
		"xl/sharedStrings.xml": `<?xml version="1.0" encoding="UTF-8"?>
<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" count="6" uniqueCount="6">
  <si><t>姓名</t></si>
  <si><t>部门</t></si>
  <si><t>收缩压</t></si>
  <si><r><t>健康</t></r><r><t>建议</t></r></si>
  <si><t>张三</t></si>
  <si><t>控制盐分摄入</t></si>
</sst>`,
		// Row 2 intentionally omits B2 and C2 to verify coordinate-based header alignment!
		"xl/worksheets/sheet1.xml": `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1">
      <c r="A1" t="s"><v>0</v></c>
      <c r="B1" t="s"><v>1</v></c>
      <c r="C1" t="s"><v>2</v></c>
      <c r="D1" t="s"><v>3</v></c>
    </row>
    <row r="2">
      <c r="A2" t="s"><v>4</v></c>
      <c r="D2" t="s"><v>5</v></c>
    </row>
    <row r="3">
      <c r="A3" t="inlineStr"><is><t>李四</t></is></c>
      <c r="C3"><v>138</v></c>
    </row>
  </sheetData>
</worksheet>`,
		"xl/worksheets/sheet2.xml": `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1">
      <c r="A1" t="inlineStr"><is><t>编号</t></is></c>
      <c r="B1" t="inlineStr"><is><t>复查结果</t></is></c>
    </row>
    <row r="2">
      <c r="A2"><v>1001</v></c>
      <c r="B2" t="inlineStr"><is><t>正常</t></is></c>
    </row>
  </sheetData>
</worksheet>`,
	}

	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := io.WriteString(w, content); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func TestParseTabularXLSXSparseAndMultiSheet(t *testing.T) {
	data := buildTestMultiSheetXLSX(t)
	sheets, err := ParseTabularFile("report.xlsx", data)
	if err != nil {
		t.Fatalf("ParseTabularFile failed: %v", err)
	}
	if len(sheets) != 2 {
		t.Fatalf("expected 2 sheets, got %d", len(sheets))
	}
	if sheets[0].Name != "体检数据" || sheets[1].Name != "复查记录" {
		t.Fatalf("unexpected sheet names: %q, %q", sheets[0].Name, sheets[1].Name)
	}

	preview := BuildTabularChunks(sheets, ChunkOptions{ChunkSize: 800})
	if preview.TotalChunks != 3 {
		t.Fatalf("expected 3 row chunks, got %d", preview.TotalChunks)
	}

	first := preview.Chunks[0]
	if first.HeadingPath != "体检数据 > 第 2 行" {
		t.Errorf("unexpected heading path: %q", first.HeadingPath)
	}
	if !strings.Contains(first.Content, "姓名: 张三") || !strings.Contains(first.Content, "健康建议: 控制盐分摄入") {
		t.Errorf("expected D2 aligned with header 健康建议, got:\n%s", first.Content)
	}
	if strings.Contains(first.Content, "部门:") || strings.Contains(first.Content, "收缩压:") {
		t.Errorf("expected empty columns B2/C2 to be skipped, got:\n%s", first.Content)
	}

	second := preview.Chunks[1]
	if !strings.Contains(second.Content, "姓名: 李四") || !strings.Contains(second.Content, "收缩压: 138") {
		t.Errorf("unexpected second row content:\n%s", second.Content)
	}

	third := preview.Chunks[2]
	if third.HeadingPath != "复查记录 > 第 2 行" || !strings.Contains(third.Content, "复查结果: 正常") {
		t.Errorf("unexpected sheet2 chunk: %+v", third)
	}

	if len(preview.TOC) != 2 {
		t.Fatalf("expected 2 sheet TOC nodes, got %d", len(preview.TOC))
	}
	for _, node := range preview.TOC {
		if strings.Contains(node.Title, "·") || strings.Contains(node.Summary, "·") {
			t.Errorf("TOC node must not contain middot: %+v", node)
		}
	}
}

func TestParseTabularCSVWithBOMAndOversizedRow(t *testing.T) {
	longNote := strings.Repeat("建议低盐低脂饮食并定期复查血压指标。", 190) // ~3420 runes > 3000 rowLimit
	csvText := "\xEF\xBB\xBF姓名,部门,空列,详细问诊记录\n" +
		"王五,研发部,,常规体检正常\n" +
		"赵六,运营部,," + longNote + "\n"

	sheets, err := ParseTabularFile("records.csv", []byte(csvText))
	if err != nil {
		t.Fatalf("ParseTabularFile csv failed: %v", err)
	}
	if len(sheets) != 1 || sheets[0].Name != "records" {
		t.Fatalf("unexpected csv sheets: %+v", sheets)
	}

	preview := BuildTabularChunks(sheets, ChunkOptions{ChunkSize: 800})
	if preview.TotalChunks < 3 {
		t.Fatalf("expected normal row (1 chunk) + oversized row (>=2 chunks), got %d", preview.TotalChunks)
	}
	if strings.Contains(preview.Chunks[0].Content, "空列:") {
		t.Errorf("expected empty csv cell skipped, got:\n%s", preview.Chunks[0].Content)
	}
	if preview.Chunks[0].HeadingPath != "records > 第 2 行" {
		t.Errorf("unexpected row 1 heading path: %q", preview.Chunks[0].HeadingPath)
	}
	// Continuation chunks of the oversized row must preserve identity prefix ("姓名: 赵六\n部门: 运营部").
	lastChunk := preview.Chunks[len(preview.Chunks)-1]
	if !strings.Contains(lastChunk.Content, "姓名: 赵六") || !strings.Contains(lastChunk.Content, "部门: 运营部") {
		t.Errorf("expected oversized continuation chunk to retain identity prefix, got:\n%s", lastChunk.Content)
	}
}

func TestTabularTOCBucketingLargeSheet(t *testing.T) {
	rows := make([]TabularRow, 0, 1200)
	for i := 1; i <= 1200; i++ {
		rows = append(rows, TabularRow{
			RowNum: i + 1,
			Cells: []TabularCell{
				{Header: "姓名", Value: fmt.Sprintf("员工%d", i)},
				{Header: "指标", Value: "正常"},
			},
		})
	}
	preview := BuildTabularChunks([]TabularSheet{{
		Name:    "大表汇总",
		Headers: []string{"姓名", "指标"},
		Rows:    rows,
	}}, ChunkOptions{ChunkSize: 800})

	if preview.TotalChunks != 1200 {
		t.Fatalf("expected 1200 chunks, got %d", preview.TotalChunks)
	}
	// 1 level-1 sheet node + 3 level-2 500-row buckets (1-500, 501-1000, 1001-1200) = 4 TOC nodes
	if len(preview.TOC) != 4 {
		t.Fatalf("expected 4 TOC nodes, got %d: %+v", len(preview.TOC), preview.TOC)
	}
	if preview.TOC[0].Level != 1 || preview.TOC[0].ChunkStart != 1 || preview.TOC[0].ChunkEnd != 1200 {
		t.Errorf("unexpected root TOC node: %+v", preview.TOC[0])
	}
	if preview.TOC[3].Level != 2 || preview.TOC[3].ChunkStart != 1001 || preview.TOC[3].ChunkEnd != 1200 {
		t.Errorf("unexpected last bucket TOC node: %+v", preview.TOC[3])
	}
}
