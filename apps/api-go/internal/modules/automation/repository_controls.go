package automation

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
)

func (r *pgRepository) GetWorkspaceControls(ctx context.Context, wsID uuid.UUID) (*sqlc.GetWorkspaceAutomationPauseStateRow, error) {
	row, err := r.queries.GetWorkspaceAutomationPauseState(ctx, wsID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

func (r *pgRepository) IsWorkspacePaused(ctx context.Context, wsID uuid.UUID) (bool, error) {
	row, err := r.GetWorkspaceControls(ctx, wsID)
	if err != nil || row == nil {
		return false, err
	}
	return row.AutomationsPaused, nil
}

func (r *pgRepository) SetWorkspacePaused(ctx context.Context, wsID uuid.UUID, paused bool) (bool, error) {
	row, err := r.queries.SetWorkspaceAutomationPaused(ctx, sqlc.SetWorkspaceAutomationPausedParams{
		ID:                wsID,
		AutomationsPaused: paused,
	})
	if err != nil {
		return false, err
	}
	return row.AutomationsPaused, nil
}

func (r *pgRepository) CountWorkspaceExecutionsSince(ctx context.Context, wsID uuid.UUID, since time.Time) (int64, error) {
	return r.queries.CountWorkspaceExecutionsSince(ctx, sqlc.CountWorkspaceExecutionsSinceParams{
		WorkspaceID: pgtype.UUID{Bytes: wsID, Valid: true},
		CreatedAt:   pgtype.Timestamp{Time: since.UTC(), Valid: true},
	})
}

func (r *pgRepository) CountRuleExecutionsSince(ctx context.Context, ruleID uuid.UUID, since time.Time) (int64, error) {
	return r.queries.CountRuleExecutionsSince(ctx, sqlc.CountRuleExecutionsSinceParams{
		RuleID:    ruleID,
		CreatedAt: pgtype.Timestamp{Time: since.UTC(), Valid: true},
	})
}

func (r *pgRepository) RecordRuleFailureAndMaybePause(ctx context.Context, ruleID uuid.UUID, threshold int32, reason string) (*sqlc.RecordRuleFailureAndMaybePauseRow, error) {
	row, err := r.queries.RecordRuleFailureAndMaybePause(ctx, sqlc.RecordRuleFailureAndMaybePauseParams{
		ID:                  ruleID,
		ConsecutiveFailures: threshold,
		PausedReason:        pgtype.Text{String: reason, Valid: reason != ""},
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

func (r *pgRepository) ListExecutionsFiltered(ctx context.Context, params sqlc.ListRuleExecutionsFilteredParams) ([]sqlc.ListRuleExecutionsFilteredRow, int64, error) {
	items, err := r.queries.ListRuleExecutionsFiltered(ctx, params)
	if err != nil {
		return nil, 0, err
	}
	total, err := r.queries.CountRuleExecutionsFiltered(ctx, sqlc.CountRuleExecutionsFilteredParams{
		RuleID:      params.RuleID,
		WorkspaceID: params.WorkspaceID,
		ProjectID:   params.ProjectID,
		Success:     params.Success,
	})
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

