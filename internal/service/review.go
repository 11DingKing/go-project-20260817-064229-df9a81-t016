package service

import (
	"context"
	"fmt"

	"supplyfund/internal/domain"
	"supplyfund/internal/store"
)

// ReviewRequest is the input for submitting an expert review.
type ReviewRequest struct {
	ApplicationID  string
	ExpertID       string
	Score          int
	Opinion        string
	Recommendation string
}

// SubmitReview records an expert's independent evaluation of an application.
// Multiple experts can review the same application concurrently because each
// review is stored independently and keyed by expert ID.
func (s *Service) SubmitReview(ctx context.Context, req ReviewRequest) (*domain.Review, error) {
	if req.ExpertID == "" || req.ApplicationID == "" {
		return nil, fmt.Errorf("%w: expert_id and application_id are required", domain.ErrInvalidInput)
	}
	if req.Score < 0 || req.Score > 100 {
		return nil, fmt.Errorf("%w: score must be 0-100", domain.ErrInvalidInput)
	}
	switch req.Recommendation {
	case "approve", "reject", "revise":
	default:
		return nil, fmt.Errorf("%w: recommendation must be approve/reject/revise", domain.ErrInvalidInput)
	}

	var result *domain.Review
	err := s.store.Mutate(ctx, func(m store.Mutator) error {
		app, err := m.GetApplication(req.ApplicationID)
		if err != nil {
			return err
		}
		if app.Status != domain.StatusSubmitted && app.Status != domain.StatusUnderReview {
			return fmt.Errorf("%w: application is not open for review (status=%s)",
				domain.ErrInvalidTransition, app.Status)
		}

		for _, r := range m.GetReviewsByApplication(req.ApplicationID) {
			if r.ExpertID == req.ExpertID {
				return fmt.Errorf("%w: expert %s already reviewed this application",
					domain.ErrInvalidInput, req.ExpertID)
			}
		}

		now := s.now()
		review := &domain.Review{
			ID:             m.NextID("REV"),
			ApplicationID:  req.ApplicationID,
			ExpertID:       req.ExpertID,
			Score:          req.Score,
			Opinion:        req.Opinion,
			Recommendation: req.Recommendation,
			CreatedAt:      now,
		}
		if err := m.PutReview(review); err != nil {
			return err
		}

		if app.Status == domain.StatusSubmitted {
			app.Status = domain.StatusUnderReview
		}
		app.ReviewCount++
		app.Version++
		app.UpdatedAt = now
		if err := m.PutApplication(app); err != nil {
			return err
		}

		m.AppendLog(s.newLog(m, req.ExpertID, "expert", "submit_review", "review", review.ID,
			fmt.Sprintf("app=%s score=%d rec=%s", req.ApplicationID, req.Score, req.Recommendation)))
		result = review
		return nil
	})
	return result, err
}

// ListReviews retrieves all reviews for an application.
func (s *Service) ListReviews(ctx context.Context, appID string) ([]*domain.Review, error) {
	return s.store.ListReviewsByApplication(ctx, appID)
}
