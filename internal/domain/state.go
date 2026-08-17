package domain

import "fmt"

// validTransitions defines the allowed status transitions for an application.
var validTransitions = map[ApplicationStatus][]ApplicationStatus{
	StatusSubmitted:   {StatusUnderReview, StatusWithdrawn, StatusRejected},
	StatusUnderReview: {StatusApproved, StatusRejected, StatusWithdrawn},
	StatusApproved:    {StatusAllocating},
	StatusAllocating:  {StatusAllocated, StatusAllocFailed},
	StatusAllocFailed: {StatusAllocating},
	StatusRejected:    {},
	StatusAllocated:   {},
	StatusWithdrawn:   {},
}

// CanTransition returns true if transitioning from one status to another is allowed.
func CanTransition(from, to ApplicationStatus) bool {
	allowed, ok := validTransitions[from]
	if !ok {
		return false
	}
	for _, s := range allowed {
		if s == to {
			return true
		}
	}
	return false
}

// ValidateTransition returns a wrapped error if the transition is not allowed.
func ValidateTransition(from, to ApplicationStatus) error {
	if !CanTransition(from, to) {
		return fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, from, to)
	}
	return nil
}

// IsTerminalStatus returns true if the status is a final state with no outgoing transitions.
func IsTerminalStatus(s ApplicationStatus) bool {
	switch s {
	case StatusRejected, StatusAllocated, StatusWithdrawn:
		return true
	default:
		return false
	}
}
