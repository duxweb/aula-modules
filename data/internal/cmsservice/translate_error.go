package cmsservice

import (
	"errors"
	"fmt"
	"strings"

	"github.com/duxweb/aula"
)

var validationMessageKeys = map[string]string{
	"Value already exists":                                   "cms.validation.unique",
	"Slug is already in use":                                 "cms.validation.slugInUse",
	"This field is required":                                 "cms.validation.required",
	"Enter a valid email address":                            "cms.validation.email",
	"Enter a valid phone number":                             "cms.validation.phone",
	"Enter an HTTP or HTTPS URL":                             "cms.validation.url",
	"Value does not match the required pattern":              "cms.validation.pattern",
	"Enter a valid number":                                   "cms.validation.number",
	"Enter a boolean value":                                  "cms.validation.boolean",
	"Enter a valid ISO date or date-time":                    "cms.validation.date",
	"Select an available option":                             "cms.validation.option",
	"Select an available related record":                     "cms.validation.relation",
	"Select a valid file":                                    "cms.validation.file",
	"Invalid number of files":                                "cms.validation.fileCount",
	"Invalid indexed value or length exceeds 255 characters": "cms.validation.indexedLength",
	"Singleton already contains an entry":                    "cms.validation.singletonExists",
}

// TranslateError localizes user-facing CMS field validation errors using the request's translator.
func TranslateError(err error, translate aula.Translate) error {
	if err == nil || translate == nil {
		return err
	}
	var fe *aula.FieldError
	if !errors.As(err, &fe) {
		return err
	}
	fields := make(map[string]string, len(fe.Fields))
	var single string
	for path, msg := range fe.Fields {
		translated := translateFieldMessage(msg, translate)
		fields[path] = translated
		single = translated
	}
	message := fe.Message
	if len(fields) == 1 && (message == "" || message == "Invalid entry" || message == "Invalid CMS input") {
		message = single
	} else if message == "Invalid entry" || message == "Invalid CMS input" {
		message = translate("cms.validation.invalidEntry", message)
	}
	return aula.FieldErrors(message, fields)
}

func translateFieldMessage(msg string, translate aula.Translate) string {
	if key, ok := validationMessageKeys[msg]; ok {
		return translate(key, msg)
	}
	if value, ok := strings.CutPrefix(msg, "Minimum is "); ok {
		return fmt.Sprintf(translate("cms.validation.minValue", "Minimum is %s"), value)
	}
	if value, ok := strings.CutPrefix(msg, "Maximum is "); ok {
		return fmt.Sprintf(translate("cms.validation.maxValue", "Maximum is %s"), value)
	}
	if rest, ok := strings.CutPrefix(msg, "Use at most "); ok {
		if value, ok := strings.CutSuffix(rest, " decimal places"); ok {
			return fmt.Sprintf(translate("cms.validation.precision", "Use at most %s decimal places"), value)
		}
	}
	return msg
}
