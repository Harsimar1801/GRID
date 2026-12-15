package execution

import "time"

// RecoveryEvent contains public identifiers only. The attempt ID is distinct
// from the private credential used to submit a result.
type RecoveryEvent struct {
	ID         int64      `json:"id"`
	JobID      string     `json:"job_id"`
	TaskID     string     `json:"task_id"`
	AttemptID  string     `json:"attempt_id"`
	WorkerID   string     `json:"worker_id"`
	Ordinal    int        `json:"ordinal"`
	Event      string     `json:"event"`
	Reason     string     `json:"reason"`
	RetryAt    *time.Time `json:"retry_at"`
	ObservedAt time.Time  `json:"observed_at"`
}
