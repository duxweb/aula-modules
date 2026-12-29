package model

import (
	"time"

	"github.com/duxweb/oro"
)

// ScheduledJob stores one administrator-configured cron schedule bound to a registered task.
type ScheduledJob struct {
	oro.Model
	ManagedKey      string     `json:"managed_key,omitempty"`
	OwnerID         uint64     `json:"owner_id"`
	Name            string     `json:"name"`
	NameKey         string     `json:"name_key,omitempty"`
	TaskKey         string     `json:"task_key"`
	CronExpr        string     `json:"cron_expr"`
	Timezone        string     `json:"timezone"`
	Mode            string     `json:"mode"`
	Queue           string     `json:"queue"`
	Params          string     `json:"params"`
	AllowConcurrent bool       `json:"allow_concurrent"`
	Enabled         bool       `json:"enabled"`
	Description     string     `json:"description"`
	LastRunAt       *time.Time `json:"last_run_at,omitempty"`
	LastStatus      string     `json:"last_status"`
	LastDurationMs  int64      `json:"last_duration_ms"`
	LastError       string     `json:"last_error"`
	NextRunAt       *time.Time `json:"next_run_at,omitempty"`
	RunCount        int64      `json:"run_count"`
	FailCount       int64      `json:"fail_count"`
}

func (ScheduledJob) Define(s *oro.SchemaBuilder) {
	s.Table("system_scheduled_jobs")
	s.Field("ManagedKey").String().Size(128).Default("").Index()
	s.Field("OwnerID").UnsignedBigInt().Default(0)
	s.Field("Name").String().Size(128)
	s.Field("NameKey").String().Size(128).Default("")
	s.Field("TaskKey").String().Size(128).Index()
	s.Field("CronExpr").String().Size(64)
	s.Field("Timezone").String().Size(64).Default("")
	s.Field("Mode").String().Size(16).Default("queue")
	s.Field("Queue").String().Size(64).Default("default")
	s.Field("Params").Text()
	s.Field("AllowConcurrent").Bool().Default(false)
	s.Field("Enabled").Bool().Default(true).Index()
	s.Field("Description").String().Size(255).Default("")
	s.Field("LastRunAt").Timestamp().Nullable()
	s.Field("LastStatus").String().Size(32).Default("")
	s.Field("LastDurationMs").BigInt().Default(0)
	s.Field("LastError").Text()
	s.Field("NextRunAt").Timestamp().Nullable()
	s.Field("RunCount").BigInt().Default(0)
	s.Field("FailCount").BigInt().Default(0)
}

// ScheduleRunLog records each cron, manual, or AI-triggered execution of a scheduled job.
type ScheduleRunLog struct {
	oro.Model
	JobID      uint64     `json:"job_id"`
	JobName    string     `json:"job_name"`
	TaskKey    string     `json:"task_key"`
	Trigger    string     `json:"trigger"`
	Mode       string     `json:"mode"`
	Queue      string     `json:"queue"`
	QueueJobID string     `json:"queue_job_id"`
	Status     string     `json:"status"`
	Params     string     `json:"params"`
	Error      string     `json:"error"`
	DurationMs int64      `json:"duration_ms"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

func (ScheduleRunLog) Define(s *oro.SchemaBuilder) {
	s.Table("system_schedule_logs")
	s.Field("JobID").UnsignedBigInt().Index()
	s.Field("JobName").String().Size(128)
	s.Field("TaskKey").String().Size(128).Index()
	s.Field("Trigger").String().Size(32)
	s.Field("Mode").String().Size(16)
	s.Field("Queue").String().Size(64)
	s.Field("QueueJobID").String().Size(128).Default("")
	s.Field("Status").String().Size(32).Index()
	s.Field("Params").Text()
	s.Field("Error").Text()
	s.Field("DurationMs").BigInt().Default(0)
	s.Field("StartedAt").Timestamp().Index()
	s.Field("FinishedAt").Timestamp().Nullable()
}

// QueueJobRecord tracks jobs pushed to and executed by Runa's multi-worker queues.
type QueueJobRecord struct {
	oro.Model
	JobID      string     `json:"job_id"`
	Queue      string     `json:"queue"`
	Worker     string     `json:"worker"`
	JobName    string     `json:"job_name"`
	TaskName   string     `json:"task_name"`
	Status     string     `json:"status"`
	Attempt    int        `json:"attempt"`
	MaxAttempt int        `json:"max_attempt"`
	Payload    string     `json:"payload"`
	Meta       string     `json:"meta,omitempty"`
	Error      string     `json:"error"`
	DurationMs int64      `json:"duration_ms"`
	QueuedAt   time.Time  `json:"queued_at"`
	RunAt      time.Time  `json:"run_at"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

func (QueueJobRecord) Define(s *oro.SchemaBuilder) {
	s.Table("system_queue_jobs")
	s.Field("JobID").String().Size(128).Unique()
	s.Field("Queue").String().Size(64).Index()
	s.Field("Worker").String().Size(64).Default("").Index()
	s.Field("JobName").String().Size(128).Index()
	s.Field("TaskName").String().Size(128).Default("").Index()
	s.Field("Status").String().Size(32).Index()
	s.Field("Attempt").Int().Default(0)
	s.Field("MaxAttempt").Int().Default(0)
	s.Field("Payload").Text()
	s.Field("Meta").Text().Nullable()
	s.Field("Error").Text()
	s.Field("DurationMs").BigInt().Default(0)
	s.Field("QueuedAt").Timestamp().Index()
	s.Field("RunAt").Timestamp()
	s.Field("StartedAt").Timestamp().Nullable()
	s.Field("FinishedAt").Timestamp().Nullable()
}
