package cmsservice

import (
	"errors"
	"testing"

	"github.com/duxweb/aula"
)

func TestTranslateError(t *testing.T) {
	zh := map[string]string{
		"cms.validation.invalidEntry": "请检查表单填写内容",
		"cms.validation.unique":       "该值已存在",
		"cms.validation.required":     "此项必填",
		"cms.validation.email":        "请输入有效邮箱",
		"cms.validation.minValue":     "最小值为 %s",
		"cms.validation.precision":    "最多保留 %s 位小数",
	}
	trZh := func(key, fallback string) string {
		if v, ok := zh[key]; ok {
			return v
		}
		return fallback
	}
	trEn := func(_, fallback string) string { return fallback }

	// Single-field unique conflict updates both top-level message and field message.
	uniqueErr := TranslateError(invalid("phone", "Value already exists"), trZh)
	var fe *aula.FieldError
	if !errors.As(uniqueErr, &fe) {
		t.Fatalf("expected FieldError, got %T", uniqueErr)
	}
	if fe.Message != "该值已存在" || fe.Fields["phone"] != "该值已存在" {
		t.Fatalf("zh unique = %+v", fe)
	}

	uniqueEn := TranslateError(invalid("phone", "Value already exists"), trEn)
	if !errors.As(uniqueEn, &fe) || fe.Message != "Value already exists" || fe.Fields["phone"] != "Value already exists" {
		t.Fatalf("en unique = %+v", fe)
	}

	// Multi-field entry validation translates known keys and preserves custom messages.
	multi := aula.FieldErrors("Invalid entry", map[string]string{
		"name":   "This field is required",
		"email":  "Enter a valid email address",
		"age":    "Minimum is 10",
		"amount": "Use at most 2 decimal places",
		"custom": "Custom hook rule",
	})
	translated := TranslateError(multi, trZh)
	if !errors.As(translated, &fe) {
		t.Fatalf("expected FieldError, got %T", translated)
	}
	if fe.Message != "请检查表单填写内容" {
		t.Fatalf("message = %q", fe.Message)
	}
	want := map[string]string{
		"name":   "此项必填",
		"email":  "请输入有效邮箱",
		"age":    "最小值为 10",
		"amount": "最多保留 2 位小数",
		"custom": "Custom hook rule",
	}
	for k, w := range want {
		if fe.Fields[k] != w {
			t.Fatalf("field %s = %q, want %q", k, fe.Fields[k], w)
		}
	}

	// Non-FieldError passes through unchanged.
	plain := errors.New("boom")
	if TranslateError(plain, trZh) != plain {
		t.Fatal("non-FieldError should pass through unchanged")
	}
}
