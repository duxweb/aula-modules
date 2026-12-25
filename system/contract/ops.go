package contract

import "github.com/duxweb/aula"

// RunningJobs lists payloads and metadata of queue jobs currently recorded as running.
// Job payloads and metadata may contain application data; this request is strictly in-process.
var RunningJobs = aula.RequestOf[RunningJobsInput, []RunningJob]("system.queue.running")

type RunningJobsInput struct {
	Target
}

type RunningJob struct {
	JobID   string
	Payload string
	Meta    string
}
