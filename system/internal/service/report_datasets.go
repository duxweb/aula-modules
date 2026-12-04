package service

import (
	"github.com/duxweb/aula"
	"github.com/duxweb/aula-modules/system/internal/model"
)

func RegisterReportDatasets(kit *aula.Kit) error {
	logs := []aula.ReportField{
		aula.ReportDimension("kind", "Kind", "Log type", "string"),
		aula.ReportDimension("action", "Action", "Action", "string"),
		aula.ReportDimension("success", "Success", "Success", "bool"),
		aula.ReportDimension("ip", "IP", "IP address", "string"),
		aula.ReportDimension("created_at", "CreatedAt", "Created at", "datetime"),
	}
	for i := range logs {
		logs[i].LabelKey = "system.dataset.logs." + logs[i].Name
	}
	if err := kit.AddModelReportDataset[model.Log](aula.ReportDataset{
		Key:         "system.logs",
		Label:       "Audit logs",
		LabelKey:    "system.dataset.logs",
		Group:       "system",
		Permission:  "system.log.list",
		DefaultSort: "-created_at",
		Fields:      logs,
	}); err != nil {
		return err
	}
	jobs := []aula.ReportField{
		aula.ReportDimension("queue", "Queue", "Queue", "string"),
		aula.ReportDimension("worker", "Worker", "Worker", "string"),
		aula.ReportDimension("task_name", "TaskName", "Task name", "string"),
		aula.ReportDimension("status", "Status", "Status", "enum"),
		aula.ReportDimension("queued_at", "QueuedAt", "Queued at", "datetime"),
		aula.ReportMeasure("duration_ms", "DurationMs", "Duration (ms)", "duration_ms", "avg", "max", "min", "sum"),
		aula.ReportMeasure("attempt", "Attempt", "Attempt", "number", "avg", "max", "sum"),
	}
	for i := range jobs {
		jobs[i].LabelKey = "system.dataset.queue_jobs." + jobs[i].Name
	}
	return kit.AddModelReportDataset[model.QueueJobRecord](aula.ReportDataset{
		Key:         "system.queue_jobs",
		Label:       "Queue jobs",
		LabelKey:    "system.dataset.queue_jobs",
		Group:       "system",
		Permission:  "system.queue.list",
		DefaultSort: "-queued_at",
		Fields:      jobs,
	})
}
