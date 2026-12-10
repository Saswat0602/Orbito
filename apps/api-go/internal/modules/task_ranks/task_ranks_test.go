package task_ranks

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
	"github.com/orbito/api-go/internal/shared/apperror"
	"github.com/orbito/api-go/internal/shared/ctxhelper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockRepo struct {
	mu         sync.Mutex
	ranks      map[uuid.UUID]float64
	rebalanced bool
	maxRank    float64
}

func newMockRepo() *mockRepo {
	return &mockRepo{
		ranks: make(map[uuid.UUID]float64),
	}
}

func (m *mockRepo) RunInScopeTx(_ context.Context, _ sqlc.ScopeType, _ uuid.UUID, _ sqlc.ViewType, fn func(txRepo Repository) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return fn(m)
}

func (m *mockRepo) ListIDsForRebalance(_ context.Context, _ sqlc.ScopeType, _ uuid.UUID, _ sqlc.ViewType) ([]uuid.UUID, error) {
	ids := make([]uuid.UUID, 0, len(m.ranks))
	for id := range m.ranks {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		if m.ranks[ids[i]] == m.ranks[ids[j]] {
			return ids[i].String() < ids[j].String()
		}
		return m.ranks[ids[i]] < m.ranks[ids[j]]
	})
	return ids, nil
}

func (m *mockRepo) RebalanceRowsTx(_ context.Context, ids []uuid.UUID) error {
	m.rebalanced = true
	for i, id := range ids {
		m.ranks[id] = float64(i + 1)
	}
	return nil
}

func (m *mockRepo) ListUnrankedTopTasks(_ context.Context, _ sqlc.ScopeType, _ uuid.UUID, _ sqlc.ViewType) ([]uuid.UUID, error) {
	return nil, nil
}

func (m *mockRepo) GetMaxRankSingleScope(_ context.Context, _ sqlc.ScopeType, _ uuid.UUID, _ sqlc.ViewType) (float64, error) {
	return m.maxRank, nil
}

func (m *mockRepo) InsertRanksSkipConflictTx(_ context.Context, _ []sqlc.InsertTaskRankSkipConflictParams) error {
	return nil
}

func (m *mockRepo) GetTaskRank(_ context.Context, taskID uuid.UUID, _ sqlc.ScopeType, _ uuid.UUID, _ sqlc.ViewType) (*float64, error) {
	if v, ok := m.ranks[taskID]; ok {
		return &v, nil
	}
	return nil, nil
}

func (m *mockRepo) FindTrueAfterRank(_ context.Context, _ sqlc.ScopeType, _ uuid.UUID, _ sqlc.ViewType, beforeRank float64) (*float64, error) {
	var best *float64
	for _, r := range m.ranks {
		if r < beforeRank && (best == nil || r > *best) {
			v := r
			best = &v
		}
	}
	return best, nil
}

func (m *mockRepo) FindTrueBeforeRank(_ context.Context, _ sqlc.ScopeType, _ uuid.UUID, _ sqlc.ViewType, afterRank float64) (*float64, error) {
	var best *float64
	for _, r := range m.ranks {
		if r > afterRank && (best == nil || r < *best) {
			v := r
			best = &v
		}
	}
	return best, nil
}

func (m *mockRepo) UpsertTaskRank(_ context.Context, taskID uuid.UUID, _ sqlc.ScopeType, _ uuid.UUID, _ sqlc.ViewType, rank float64) error {
	m.ranks[taskID] = rank
	return nil
}

func TestComputeRankAndRebalance(t *testing.T) {
	assert.Equal(t, 1.0, ComputeRank(nil, nil))
	top := 2.0
	assert.Equal(t, 1.0, ComputeRank(nil, &top))
	bottom := 5.0
	assert.Equal(t, 6.0, ComputeRank(&bottom, nil))
	a, b := 1.0, 2.0
	assert.Equal(t, 1.5, ComputeRank(&a, &b))

	repo := newMockRepo()
	svc := NewService(repo)
	ctx := context.Background()

	scopeID := uuid.New().String()
	t1, t2, t3 := uuid.New(), uuid.New(), uuid.New()
	repo.ranks[t1] = 1.0
	repo.ranks[t2] = 1.0001 // closer than 0.0001 midpoint spacing -> triggers rebalance

	afterStr := t1.String()
	beforeStr := t2.String()
	err := svc.Reorder(ctx, t3, ReorderRequest{
		ScopeType:    "PROJECT",
		ScopeID:      scopeID,
		ViewType:     "BOARD",
		AfterTaskID:  &afterStr,
		BeforeTaskID: &beforeStr,
	})
	require.NoError(t, err)
	assert.True(t, repo.rebalanced)
}

type reorderTaskFunc func(context.Context, string, ReorderRequest, uuid.UUID, bool) error

func (f reorderTaskFunc) ReorderTask(ctx context.Context, taskID string, req ReorderRequest, userID uuid.UUID, isSuperAdmin bool) error {
	return f(ctx, taskID, req, userID, isSuperAdmin)
}

func TestTaskRanksHandler_Routes(t *testing.T) {
	taskID, userID, projectID := uuid.New(), uuid.New(), uuid.New()
	h := NewHandler(reorderTaskFunc(func(_ context.Context, gotTaskID string, req ReorderRequest, gotUserID uuid.UUID, isSuperAdmin bool) error {
		assert.Equal(t, taskID.String(), gotTaskID)
		assert.Equal(t, projectID.String(), req.ScopeID)
		assert.Equal(t, userID, gotUserID)
		assert.False(t, isSuperAdmin)
		return apperror.Forbidden("Ordering denied by task service")
	}))
	router := Routes(h, func(next http.Handler) http.Handler { return next })

	req := httptest.NewRequest(http.MethodGet, "/rebalance", nil)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)
	assert.Contains(t, rr.Body.String(), "Rebalance utility would go here")

	badReq := httptest.NewRequest(http.MethodPatch, "/"+uuid.New().String()+"/reorder", strings.NewReader(`{}`))
	badReq.Header.Set("Content-Type", "application/json")
	rr2 := httptest.NewRecorder()
	router.ServeHTTP(rr2, badReq)
	assert.Equal(t, http.StatusBadRequest, rr2.Code)

	body := fmt.Sprintf(`{"scopeType":"PROJECT","scopeId":%q,"viewType":"BOARD"}`, projectID)
	rankReq := httptest.NewRequest(http.MethodPatch, "/"+taskID.String()+"/reorder", strings.NewReader(body))
	rankReq.Header.Set("Content-Type", "application/json")
	rankReq = rankReq.WithContext(ctxhelper.WithUserID(rankReq.Context(), userID.String()))
	denied := httptest.NewRecorder()
	router.ServeHTTP(denied, rankReq)
	assert.Equal(t, http.StatusForbidden, denied.Code)
	assert.Contains(t, denied.Body.String(), "Ordering denied by task service")
}

func TestReorder_ConcurrentAndConflict(t *testing.T) {
	repo := newMockRepo()
	svc := NewService(repo)
	ctx := context.Background()
	scopeID := uuid.New()

	a, b := uuid.New(), uuid.New()
	repo.ranks[a] = 1.0
	repo.ranks[b] = 2.0

	// Inverted anchors (afterRank >= beforeRank) must return 409 Conflict instead of corrupting order.
	aStr, bStr := a.String(), b.String()
	err := svc.Reorder(ctx, uuid.New(), ReorderRequest{
		ScopeType:    "PROJECT",
		ScopeID:      scopeID.String(),
		ViewType:     "BOARD",
		AfterTaskID:  &bStr,
		BeforeTaskID: &aStr,
	})
	require.Error(t, err)
	assert.Equal(t, http.StatusConflict, apperror.Map(err).StatusCode)

	// Concurrent reorders insertion after 'a' must serialize cleanly and produce distinct monotonic ranks.
	const workers = 12
	ids := make([]uuid.UUID, workers)
	for i := range ids {
		ids[i] = uuid.New()
	}

	var wg sync.WaitGroup
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			after := a.String()
			errs[idx] = svc.Reorder(ctx, ids[idx], ReorderRequest{
				ScopeType:   "PROJECT",
				ScopeID:     scopeID.String(),
				ViewType:    "BOARD",
				AfterTaskID: &after,
			})
		}(i)
	}
	wg.Wait()

	for _, e := range errs {
		require.NoError(t, e)
	}

	seenRanks := make(map[float64]bool)
	for _, id := range ids {
		r, ok := repo.ranks[id]
		require.True(t, ok)
		assert.False(t, seenRanks[r], "duplicate rank assigned under concurrent reorder: %v", r)
		seenRanks[r] = true
		assert.Greater(t, r, repo.ranks[a])
		assert.Less(t, r, repo.ranks[b])
	}
}
