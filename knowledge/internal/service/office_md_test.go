package service

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
)

func buildTestZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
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

func TestParseDocxToMarkdown(t *testing.T) {
	docxBytes := buildTestZip(t, map[string]string{
		"word/styles.xml": `<?xml version="1.0" encoding="UTF-8"?>
<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:style w:type="paragraph" w:styleId="Heading1">
    <w:name w:val="heading 1"/>
    <w:pPr><w:outlineLvl w:val="0"/></w:pPr>
  </w:style>
  <w:style w:type="paragraph" w:styleId="CnH2">
    <w:name w:val="标题 2"/>
    <w:pPr><w:outlineLvl w:val="1"/></w:pPr>
  </w:style>
</w:styles>`,
		"word/document.xml": `<?xml version="1.0" encoding="UTF-8"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body>
    <w:p>
      <w:pPr><w:pStyle w:val="Heading1"/></w:pPr>
      <w:r><w:t>产品手册</w:t></w:r>
    </w:p>
    <w:p>
      <w:r><w:t>欢迎使用 Aula 知识库系统。</w:t></w:r>
    </w:p>
    <w:p>
      <w:pPr><w:pStyle w:val="CnH2"/></w:pPr>
      <w:r><w:t>核心特性</w:t></w:r>
    </w:p>
    <w:p>
      <w:pPr><w:numPr><w:ilvl w:val="0"/><w:numId w:val="1"/></w:numPr></w:pPr>
      <w:r><w:t>纯 Go 零依赖解析</w:t></w:r>
    </w:p>
    <w:p>
      <w:pPr><w:numPr><w:ilvl w:val="1"/><w:numId w:val="1"/></w:numPr></w:pPr>
      <w:r><w:t>支持嵌套列表</w:t></w:r>
    </w:p>
    <w:tbl>
      <w:tr>
        <w:tc><w:p><w:r><w:t>格式</w:t></w:r></w:p></w:tc>
        <w:tc><w:p><w:r><w:t>能力</w:t></w:r></w:p></w:tc>
      </w:tr>
      <w:tr>
        <w:tc><w:p><w:r><w:t>DOCX</w:t></w:r></w:p></w:tc>
        <w:tc><w:p><w:r><w:t>标题与表格</w:t></w:r></w:p></w:tc>
      </w:tr>
    </w:tbl>
  </w:body>
</w:document>`,
	})

	md, err := ParseDocxToMarkdown(docxBytes)
	if err != nil {
		t.Fatalf("ParseDocxToMarkdown failed: %v", err)
	}
	for _, want := range []string{
		"# 产品手册",
		"欢迎使用 Aula 知识库系统。",
		"## 核心特性",
		"- 纯 Go 零依赖解析",
		"  - 支持嵌套列表",
		"| 格式 | 能力 |",
		"| --- | --- |",
		"| DOCX | 标题与表格 |",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("expected docx markdown to contain %q, got:\n%s", want, md)
		}
	}

	preview := BuildChunks(md, nil, ChunkOptions{Strategy: "heading", ChunkSize: 800})
	if len(preview.TOC) < 2 {
		t.Errorf("expected multi-section PageIndex TOC from docx headings, got %d nodes: %+v", len(preview.TOC), preview.TOC)
	}
}

func TestParsePptxToMarkdown(t *testing.T) {
	pptxBytes := buildTestZip(t, map[string]string{
		"ppt/slides/slide1.xml": `<?xml version="1.0" encoding="UTF-8"?>
<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">
  <p:cSld><p:spTree>
    <p:sp>
      <p:nvSpPr><p:cNvPr id="2" name="Title"/><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr>
      <p:txBody><a:p><a:r><a:t>季度汇报</a:t></a:r></a:p></p:txBody>
    </p:sp>
    <p:sp>
      <p:nvSpPr><p:cNvPr id="3" name="Body"/><p:nvPr/></p:nvSpPr>
      <p:txBody>
        <a:p><a:pPr lvl="0"/><a:r><a:t>目标达成率 120%</a:t></a:r></a:p>
        <a:p><a:pPr lvl="1"/><a:r><a:t>华东区增长显著</a:t></a:r></a:p>
      </p:txBody>
    </p:sp>
    <p:graphicFrame>
      <a:graphic><a:graphicData><a:tbl>
        <a:tr>
          <a:tc><a:txBody><a:p><a:r><a:t>区域</a:t></a:r></a:p></a:txBody></a:tc>
          <a:tc><a:txBody><a:p><a:r><a:t>营收</a:t></a:r></a:p></a:txBody></a:tc>
        </a:tr>
        <a:tr>
          <a:tc><a:txBody><a:p><a:r><a:t>华东</a:t></a:r></a:p></a:txBody></a:tc>
          <a:tc><a:txBody><a:p><a:r><a:t>500万</a:t></a:r></a:p></a:txBody></a:tc>
        </a:tr>
      </a:tbl></a:graphicData></a:graphic>
    </p:graphicFrame>
  </p:spTree></p:cSld>
</p:sld>`,
		"ppt/notesSlides/notesSlide1.xml": `<?xml version="1.0" encoding="UTF-8"?>
<p:notes xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">
  <p:cSld><p:spTree>
    <p:sp>
      <p:nvSpPr><p:cNvPr id="2" name="Notes"/><p:nvPr><p:ph type="body"/></p:nvPr></p:nvSpPr>
      <p:txBody><a:p><a:r><a:t>重点强调华东团队贡献</a:t></a:r></a:p></p:txBody>
    </p:sp>
  </p:spTree></p:cSld>
</p:notes>`,
		"ppt/slides/slide2.xml": `<?xml version="1.0" encoding="UTF-8"?>
<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">
  <p:cSld><p:spTree>
    <p:sp>
      <p:nvSpPr><p:cNvPr id="2" name="Title"/><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr>
      <p:txBody><a:p><a:r><a:t>第二页总结</a:t></a:r></a:p></p:txBody>
    </p:sp>
  </p:spTree></p:cSld>
</p:sld>`,
		"ppt/slides/slide10.xml": `<?xml version="1.0" encoding="UTF-8"?>
<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">
  <p:cSld><p:spTree>
    <p:sp>
      <p:nvSpPr><p:cNvPr id="2" name="Title"/><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr>
      <p:txBody><a:p><a:r><a:t>第十页致谢</a:t></a:r></a:p></p:txBody>
    </p:sp>
  </p:spTree></p:cSld>
</p:sld>`,
	})

	md, err := ParsePptxToMarkdown(pptxBytes)
	if err != nil {
		t.Fatalf("ParsePptxToMarkdown failed: %v", err)
	}
	for _, want := range []string{
		"# 第 1 页：季度汇报",
		"- 目标达成率 120%",
		"  - 华东区增长显著",
		"| 区域 | 营收 |",
		"| 华东 | 500万 |",
		"> 演讲备注：重点强调华东团队贡献",
		"# 第 2 页：第二页总结",
		"# 第 10 页：第十页致谢",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("expected pptx markdown to contain %q, got:\n%s", want, md)
		}
	}
	// Ensure numeric ordering (slide 2 appears before slide 10).
	if strings.Index(md, "第 2 页") > strings.Index(md, "第 10 页") {
		t.Errorf("expected slide 2 before slide 10, got:\n%s", md)
	}
}

// buildMinimalPDF creates a minimal valid PDF 1.4 document with two font sizes
// (20pt heading + 12pt body lines) for pure-Go PDF extraction testing.
func buildMinimalPDF() []byte {
	stream := strings.Join([]string{
		"BT",
		"/F1 20 Tf",
		"72 720 Td",
		"(Aula Knowledge Overview) Tj",
		"/F1 12 Tf",
		"0 -28 Td",
		"(This guide explains how pure Go PDF extraction works.) Tj",
		"0 -18 Td",
		"(It infers headings from font size ratios automatically.) Tj",
		"0 -18 Td",
		"(No external poppler binary is required.) Tj",
		"ET",
	}, "\n")

	objs := []string{
		"1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n",
		"2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n",
		"3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>\nendobj\n",
		"4 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n",
		fmt.Sprintf("5 0 obj\n<< /Length %d >>\nstream\n%s\nendstream\nendobj\n", len(stream), stream),
	}

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs)+1)
	for i, obj := range objs {
		offsets[i+1] = buf.Len()
		buf.WriteString(obj)
	}
	xrefOffset := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for i := 1; i <= len(objs); i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xrefOffset)
	return buf.Bytes()
}

func TestParsePDFToMarkdown(t *testing.T) {
	md, err := ParsePDFToMarkdown(context.Background(), buildMinimalPDF())
	if err != nil {
		t.Fatalf("ParsePDFToMarkdown failed: %v", err)
	}
	if !strings.Contains(md, "# Aula Knowledge Overview") {
		t.Errorf("expected inferred H1 heading in PDF markdown, got:\n%s", md)
	}
	if !strings.Contains(md, "pure Go PDF extraction") {
		t.Errorf("expected body text in PDF markdown, got:\n%s", md)
	}
}

func TestJSONAndTextBOMParsers(t *testing.T) {
	jsonRaw := []byte("\xEF\xBB\xBF{\"name\":\"aula\",\"features\":[\"bleve\",\"gse\"]}")
	pretty, err := (jsonFileParser{}).Parse(context.Background(), "config.json", jsonRaw)
	if err != nil {
		t.Fatalf("jsonFileParser failed: %v", err)
	}
	if !strings.Contains(pretty, "\n  \"name\": \"aula\"") {
		t.Errorf("expected pretty-indented JSON, got:\n%s", pretty)
	}

	mdRaw := []byte("\xEF\xBB\xBF# Title\r\n\r\nBody text\r\n")
	cleaned, err := (cleanTextFileParser{}).Parse(context.Background(), "doc.md", mdRaw)
	if err != nil {
		t.Fatalf("cleanTextFileParser failed: %v", err)
	}
	if strings.HasPrefix(cleaned, "\xEF\xBB\xBF") || strings.Contains(cleaned, "\r") {
		t.Errorf("expected BOM and CR stripped, got %q", cleaned)
	}
}
