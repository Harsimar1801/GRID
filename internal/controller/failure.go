package controller

import (
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/checkpoint"
)

// Legacy clients send the retry flag alone. For classified failures the
// controller enforces retry policy and rejects contradictory reports.
func classifyFailure(r *checkpoint.Report, f *pb.Failure) bool {
	if f == nil {
		return false
	}
	r.Retryable = f.Retryable
	switch f.Classification {
	case pb.FailureClass_FAILURE_CLASS_UNSPECIFIED:
		return true
	case pb.FailureClass_FAILURE_CLASS_TIMEOUT:
		r.FailureClass = "timeout"
	case pb.FailureClass_FAILURE_CLASS_RUNTIME:
		r.FailureClass = "runtime"
	case pb.FailureClass_FAILURE_CLASS_TRANSFER:
		r.FailureClass = "transfer"
	case pb.FailureClass_FAILURE_CLASS_POWER_POLICY:
		r.FailureClass = "power_policy"
	case pb.FailureClass_FAILURE_CLASS_INVALID_INPUT:
		r.FailureClass = "invalid_input"
		return !f.Retryable
	case pb.FailureClass_FAILURE_CLASS_RESOURCE_LIMIT:
		r.FailureClass = "resource_limit"
		return !f.Retryable
	default:
		return false
	}
	return f.Retryable
}
