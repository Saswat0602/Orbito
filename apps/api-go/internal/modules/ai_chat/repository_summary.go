package ai_chat

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
)

// ScopedSummaryQuery scopes AI context lookup to the authenticated caller and optional entity filters.
type ScopedSummaryQuery struct {
	UserID         uuid.UUID
	IsSuperAdmin   bool
	OrganizationID pgtype.UUID
	WorkspaceID    pgtype.UUID
	ProjectID      pgtype.UUID
}

// ScopedProjectInfo holds accessible project metadata for AI grounding.
type ScopedProjectInfo struct {
	ID            uuid.UUID
	Name          string
	Slug          string
	TaskPrefix    string
	Visibility    string
	WorkspaceID   uuid.UUID
	WorkspaceName string
	WorkspaceSlug string
}

// ScopedTaskInfo holds accessible task state for summaries and proposal validation.
type ScopedTaskInfo struct {
	ID             uuid.UUID
	Title          string
	Slug           string
	TaskNumber     int32
	Key            string
	Type           string
	Priority       string
	DueDate        *time.Time
	Version        int32
	ProjectID      uuid.UUID
	ProjectName    string
	ProjectSlug    string
	WorkspaceSlug  string
	StatusID       uuid.UUID
	StatusName     string
	StatusCategory string
	SprintID       *uuid.UUID
	SprintName     string
	AssigneeNames  string
}

// ScopedSprintInfo holds accessible active or planned sprint metrics.
type ScopedSprintInfo struct {
	ID            uuid.UUID
	Name          string
	Status        string
	StartDate     *time.Time
	EndDate       *time.Time
	ProjectID     uuid.UUID
	ProjectName   string
	ProjectSlug   string
	WorkspaceSlug string
	TotalTasks    int32
	DoneTasks     int32
}

// ScopedStatusInfo holds valid workflow statuses per accessible project.
type ScopedStatusInfo struct {
	ProjectID uuid.UUID
	ID        uuid.UUID
	Name      string
	Category  string
}

// ScopedMemberInfo holds active users assignable within accessible projects.
type ScopedMemberInfo struct {
	ProjectID uuid.UUID
	UserID    uuid.UUID
	Name      string
	Email     string
}

// ScopedSummaryData bundles all RBAC-filtered context visible to the caller.
type ScopedSummaryData struct {
	Projects []ScopedProjectInfo
	Tasks    []ScopedTaskInfo
	Sprints  []ScopedSprintInfo
	Statuses []ScopedStatusInfo
	Members  []ScopedMemberInfo
}

// LoadScopedSummaryData queries only workspaces, projects, sprints, and tasks the caller can access.
func (r *pgRepository) LoadScopedSummaryData(ctx context.Context, params ScopedSummaryQuery) (*ScopedSummaryData, error) {
	projRows, err := r.queries.ListScopedProjectsForSummary(ctx, sqlc.ListScopedProjectsForSummaryParams{
		OrganizationID: params.OrganizationID,
		WorkspaceID:    params.WorkspaceID,
		ProjectID:      params.ProjectID,
		IsAdmin:        params.IsSuperAdmin,
		UserID:         params.UserID,
	})
	if err != nil {
		return nil, err
	}

	out := &ScopedSummaryData{Projects: make([]ScopedProjectInfo, 0, len(projRows))}
	projectIDs := make([]uuid.UUID, 0, len(projRows))
	prefixByProject := make(map[uuid.UUID]string, len(projRows))

	for _, p := range projRows {
		prefix := p.TaskPrefix.String
		out.Projects = append(out.Projects, ScopedProjectInfo{
			ID:            p.ID,
			Name:          p.Name,
			Slug:          p.Slug,
			TaskPrefix:    prefix,
			Visibility:    p.Visibility,
			WorkspaceID:   p.WorkspaceID,
			WorkspaceName: p.WorkspaceName,
			WorkspaceSlug: p.WorkspaceSlug,
		})
		projectIDs = append(projectIDs, p.ID)
		prefixByProject[p.ID] = prefix
	}
	if len(projectIDs) == 0 {
		return out, nil
	}

	taskRows, err := r.queries.ListScopedTasksForSummary(ctx, projectIDs)
	if err != nil {
		return nil, err
	}
	out.Tasks = mapScopedTasks(taskRows, prefixByProject)

	sprintRows, err := r.queries.ListScopedSprintsForSummary(ctx, projectIDs)
	if err != nil {
		return nil, err
	}
	out.Sprints = mapScopedSprints(sprintRows)

	statusRows, err := r.queries.ListProjectStatusesForAI(ctx, projectIDs)
	if err != nil {
		return nil, err
	}
	out.Statuses = make([]ScopedStatusInfo, 0, len(statusRows))
	for _, st := range statusRows {
		out.Statuses = append(out.Statuses, ScopedStatusInfo{
			ProjectID: st.ProjectID,
			ID:        st.StatusID,
			Name:      st.StatusName,
			Category:  st.StatusCategory,
		})
	}

	if r.db != nil && r.db.Pool() != nil {
		memberRows, mErr := r.db.Pool().Query(ctx, `
			SELECT DISTINCT p.id AS project_id, u.id AS user_id,
			       TRIM(CONCAT(u.first_name, ' ', u.last_name)) AS full_name, u.email
			FROM projects p
			JOIN users u ON u.deleted_at IS NULL AND u.status = 'ACTIVE'::"UserStatus"
			LEFT JOIN project_members pm ON pm.project_id = p.id AND pm.user_id = u.id
			LEFT JOIN workspace_members wm ON wm.workspace_id = p.workspace_id AND wm.user_id = u.id
			WHERE p.id = ANY($1) AND (pm.user_id IS NOT NULL OR wm.user_id IS NOT NULL)
			ORDER BY full_name ASC
			LIMIT 100
		`, projectIDs)
		if mErr == nil {
			defer memberRows.Close()
			for memberRows.Next() {
				var m ScopedMemberInfo
				if sErr := memberRows.Scan(&m.ProjectID, &m.UserID, &m.Name, &m.Email); sErr == nil {
					if m.Name == "" {
						m.Name = m.Email
					}
					out.Members = append(out.Members, m)
				}
			}
		}
	}
	return out, nil
}

func mapScopedTasks(rows []sqlc.ListScopedTasksForSummaryRow, prefixes map[uuid.UUID]string) []ScopedTaskInfo {
	tasks := make([]ScopedTaskInfo, 0, len(rows))
	for _, t := range rows {
		var duePtr *time.Time
		if t.DueDate.Valid {
			ts := t.DueDate.Time.UTC()
			duePtr = &ts
		}
		var sprintIDPtr *uuid.UUID
		if t.SprintID.Valid {
			id := uuid.UUID(t.SprintID.Bytes)
			sprintIDPtr = &id
		}
		prefix := prefixes[t.ProjectID]
		key := t.Slug
		if prefix != "" && t.TaskNumber > 0 {
			key = prefix + "-" + itoa32(t.TaskNumber)
		}
		tasks = append(tasks, ScopedTaskInfo{
			ID:             t.ID,
			Title:          t.Title,
			Slug:           t.Slug,
			TaskNumber:     t.TaskNumber,
			Key:            key,
			Type:           t.Type,
			Priority:       t.Priority,
			DueDate:        duePtr,
			Version:        t.Version,
			ProjectID:      t.ProjectID,
			ProjectName:    t.ProjectName,
			ProjectSlug:    t.ProjectSlug,
			WorkspaceSlug:  t.WorkspaceSlug,
			StatusID:       t.StatusID,
			StatusName:     t.StatusName,
			StatusCategory: t.StatusCategory,
			SprintID:       sprintIDPtr,
			SprintName:     t.SprintName.String,
			AssigneeNames:  t.AssigneeNames,
		})
	}
	return tasks
}

func mapScopedSprints(rows []sqlc.ListScopedSprintsForSummaryRow) []ScopedSprintInfo {
	sprints := make([]ScopedSprintInfo, 0, len(rows))
	for _, sp := range rows {
		var startPtr, endPtr *time.Time
		if sp.StartDate.Valid {
			t := sp.StartDate.Time.UTC()
			startPtr = &t
		}
		if sp.EndDate.Valid {
			t := sp.EndDate.Time.UTC()
			endPtr = &t
		}
		sprints = append(sprints, ScopedSprintInfo{
			ID:            sp.ID,
			Name:          sp.Name,
			Status:        sp.Status,
			StartDate:     startPtr,
			EndDate:       endPtr,
			ProjectID:     sp.ProjectID,
			ProjectName:   sp.ProjectName,
			ProjectSlug:   sp.ProjectSlug,
			WorkspaceSlug: sp.WorkspaceSlug,
			TotalTasks:    sp.TotalTasks,
			DoneTasks:     sp.DoneTasks,
		})
	}
	return sprints
}

