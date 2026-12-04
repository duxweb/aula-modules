package service

import (
	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/ai/internal/model"
)

func RegisterReportDatasets(kit *aula.Kit) error {
	fields := []aula.ReportField{
		aula.ReportDimension("provider", "ProviderID", "Provider ID", "number"),
		aula.ReportDimension("model", "ModelName", "Model", "string"),
		aula.ReportDimension("source", "Source", "Source", "enum"),
		aula.ReportDimension("status", "Status", "Status", "enum"),
		aula.ReportDimension("created_at", "CreatedAt", "Created at", "datetime"),
		aula.ReportMeasure("prompt_tokens", "PromptTokens", "Prompt tokens", "number", "sum", "avg", "max", "min"),
		aula.ReportMeasure("completion_tokens", "CompletionTokens", "Completion tokens", "number", "sum", "avg", "max", "min"),
		aula.ReportMeasure("cached_tokens", "CachedTokens", "Cached tokens", "number", "sum", "avg", "max", "min"),
		aula.ReportMeasure("total_tokens", "TotalTokens", "Total tokens", "number", "sum", "avg", "max", "min"),
		aula.ReportMeasure("duration_ms", "Duration", "Duration (ms)", "duration_ms", "avg", "max", "sum", "min"),
		aula.ReportMeasure("ttft_ms", "TTFTMs", "Time to first token (ms)", "duration_ms", "avg", "max", "min"),
	}
	for i := range fields {
		fields[i].LabelKey = "ai.dataset.usage." + fields[i].Name
	}
	return kit.AddModelReportDataset[model.Usage](aula.ReportDataset{
		Key:         "ai.usage",
		Label:       "AI usage",
		LabelKey:    "ai.dataset.usage",
		Group:       "ai",
		Permission:  "ai.usage.list",
		DefaultSort: "-created_at",
		Fields:      fields,
	})
}
