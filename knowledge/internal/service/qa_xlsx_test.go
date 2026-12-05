package service

import (
	"strings"
	"testing"
)

func TestQAXLSXTemplateRoundTripAndCSV(t *testing.T) {
	data, err := GenerateQATemplateXLSX()
	if err != nil {
		t.Fatalf("GenerateQATemplateXLSX: %v", err)
	}
	if len(data) < 200 {
		t.Fatalf("expected non-empty xlsx zip bytes, got %d", len(data))
	}

	pairs, err := ParseQAFile("knowledge-qa-template.xlsx", data)
	if err != nil {
		t.Fatalf("ParseQAFile xlsx: %v", err)
	}
	if len(pairs) != 2 {
		t.Fatalf("expected 2 sample Q&A pairs, got %d: %+v", len(pairs), pairs)
	}
	if !strings.Contains(pairs[0].Question, "重置管理员密码") || !strings.Contains(pairs[0].Answer, "账号管理") {
		t.Fatalf("unexpected first pair: %+v", pairs[0])
	}

	csvBytes := append([]byte{0xEF, 0xBB, 0xBF}, []byte("问题,回答\n如何导出报表,在报表列表点击导出按钮即可\n")...)
	csvPairs, err := ParseQAFile("faq.csv", csvBytes)
	if err != nil {
		t.Fatalf("ParseQAFile csv: %v", err)
	}
	if len(csvPairs) != 1 || csvPairs[0].Question != "如何导出报表" {
		t.Fatalf("unexpected csv pairs: %+v", csvPairs)
	}
}
