package main

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/orbito/api-go/internal/platform/crypto"
)

type seeder struct {
	pool *pgxpool.Pool
}

func newSeeder(pool *pgxpool.Pool) *seeder {
	return &seeder{pool: pool}
}

func (s *seeder) seedAdmin(ctx context.Context) error {
	fmt.Println("Seeding admin user...")
	passwordHash, err := crypto.HashPassword(defaultSeedPassword)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	admin := seedUsers[0]
	id, err := s.upsertUser(ctx, admin, passwordHash, nil)
	if err != nil {
		return err
	}
	fmt.Printf("  + %s (%s) [%s]\n", admin.Email, admin.Role, id)
	return nil
}

func (s *seeder) seedAll(ctx context.Context) error {
	fmt.Println("Seeding Orbito users, organization, workspace, project, and tasks...")

	passwordHash, err := crypto.HashPassword(defaultSeedPassword)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	userIDs := make(map[string]uuid.UUID, len(seedUsers))
	for _, u := range seedUsers {
		id, upsertErr := s.upsertUser(ctx, u, passwordHash, nil)
		if upsertErr != nil {
			return upsertErr
		}
		userIDs[u.Key] = id
		fmt.Printf("  + user %-24s role=%-11s status=%s\n", u.Email, u.Role, u.Status)
	}

	adminID := userIDs["admin"]
	orgID, err := s.upsertOrganization(ctx, adminID)
	if err != nil {
		return err
	}
	fmt.Printf("  + organization Orbito Inc. (%s)\n", orgID)

	if err := s.ensureDefaultOrgSetting(ctx, orgID); err != nil {
		return err
	}

	for _, u := range seedUsers {
		uid := userIDs[u.Key]
		if err := s.setUserDefaultOrg(ctx, uid, orgID); err != nil {
			return err
		}
		if err := s.upsertOrgMember(ctx, uid, orgID, u.OrgRole, adminID); err != nil {
			return err
		}
	}

	workflowID, statusIDs, err := s.upsertDefaultWorkflow(ctx, orgID, adminID)
	if err != nil {
		return err
	}
	fmt.Printf("  + workflow Default Workflow (%s)\n", workflowID)

	workspaceID, err := s.upsertWorkspace(ctx, orgID, adminID)
	if err != nil {
		return err
	}
	fmt.Printf("  + workspace Engineering Hub (%s)\n", workspaceID)

	for _, u := range seedUsers {
		if u.Status != "ACTIVE" {
			continue
		}
		if err := s.upsertWorkspaceMember(ctx, userIDs[u.Key], workspaceID, u.OrgRole, adminID); err != nil {
			return err
		}
	}

	projectID, err := s.upsertProject(ctx, workspaceID, workflowID, adminID)
	if err != nil {
		return err
	}
	fmt.Printf("  + project Orbito Core (%s)\n", projectID)

	for _, u := range seedUsers {
		if u.Status != "ACTIVE" {
			continue
		}
		if err := s.upsertProjectMember(ctx, userIDs[u.Key], projectID, u.OrgRole, adminID); err != nil {
			return err
		}
	}

	sprintID, err := s.upsertSprint(ctx, projectID, adminID)
	if err != nil {
		return err
	}

	labelIDs, err := s.upsertLabels(ctx, projectID, adminID)
	if err != nil {
		return err
	}

	for _, t := range demoTasks {
		if err := s.upsertTask(ctx, projectID, sprintID, statusIDs, labelIDs, userIDs, t); err != nil {
			return err
		}
	}

	fmt.Printf("Done! Seeded %d login accounts (password: %s).\n", len(seedUsers), defaultSeedPassword)
	return nil
}

func (s *seeder) upsertUser(ctx context.Context, u seedUser, passwordHash string, defaultOrgID *uuid.UUID) (uuid.UUID, error) {
	id := deterministicID("user:" + u.Key)
	var avatar *string
	if u.Avatar != "" {
		avatar = &u.Avatar
	}

	var returnedID uuid.UUID
	err := s.pool.QueryRow(ctx, `
		INSERT INTO users (
			id, email, username, first_name, last_name, avatar, bio,
			timezone, language, mobile_number, role, status, email_verified,
			password, default_organization_id, source, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7,
			$8, 'en', $9, $10::"Role", $11::"UserStatus", $12,
			$13, $14, 'MANUAL'::"UserSource", NOW(), NOW()
		)
		ON CONFLICT (email) DO UPDATE SET
			username = EXCLUDED.username,
			first_name = EXCLUDED.first_name,
			last_name = EXCLUDED.last_name,
			avatar = COALESCE(EXCLUDED.avatar, users.avatar),
			bio = EXCLUDED.bio,
			timezone = EXCLUDED.timezone,
			mobile_number = EXCLUDED.mobile_number,
			role = EXCLUDED.role,
			status = EXCLUDED.status,
			email_verified = EXCLUDED.email_verified,
			password = EXCLUDED.password,
			deleted_at = NULL,
			deleted_by = NULL,
			updated_at = NOW()
		RETURNING id
	`, id, u.Email, u.Username, u.FirstName, u.LastName, avatar, u.Bio,
		u.Timezone, u.MobileNumber, u.Role, u.Status, u.EmailVerified,
		passwordHash, defaultOrgID,
	).Scan(&returnedID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("upsert user %s: %w", u.Email, err)
	}
	return returnedID, nil
}

func (s *seeder) upsertOrganization(ctx context.Context, ownerID uuid.UUID) (uuid.UUID, error) {
	id := deterministicID("org:orbito-inc")
	settingsJSON := `{"allowPublicSignup":false,"defaultUserRole":"MEMBER","requireEmailVerification":true,"enableTimeTracking":true,"enableAutomation":true,"timezone":"UTC"}`
	avatar := "https://images.unsplash.com/photo-1560472354-b33ff0c44a43?w=150"

	var orgID uuid.UUID
	err := s.pool.QueryRow(ctx, `
		INSERT INTO organizations (
			id, name, slug, description, avatar, website, settings,
			owner_id, created_by_id, updated_by_id, created_at, updated_at, archive
		) VALUES (
			$1, 'Orbito Inc.', 'orbito-inc',
			'A comprehensive task management solution for modern teams',
			$2, 'https://orbito.io', $3::jsonb,
			$4, $4, $4, NOW(), NOW(), false
		)
		ON CONFLICT (slug) DO UPDATE SET
			name = EXCLUDED.name,
			description = EXCLUDED.description,
			archive = false,
			updated_at = NOW()
		RETURNING id
	`, id, avatar, settingsJSON, ownerID).Scan(&orgID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("upsert organization: %w", err)
	}
	return orgID, nil
}

func (s *seeder) ensureDefaultOrgSetting(ctx context.Context, orgID uuid.UUID) error {
	var existingID uuid.UUID
	err := s.pool.QueryRow(ctx, `SELECT id FROM settings WHERE key = 'default_organization_id' AND "userId" IS NULL LIMIT 1`).Scan(&existingID)
	if err == nil {
		_, err = s.pool.Exec(ctx, `UPDATE settings SET value = $2, updated_at = NOW() WHERE id = $1`, existingID, orgID.String())
		return err
	}
	if err != pgx.ErrNoRows {
		return fmt.Errorf("query default_organization_id setting: %w", err)
	}

	_, err = s.pool.Exec(ctx, `
		INSERT INTO settings (id, key, value, description, category, is_encrypted, "userId", created_at, updated_at)
		VALUES ($1, 'default_organization_id', $2, 'Default organization for new users', 'organization', false, NULL, NOW(), NOW())
	`, deterministicID("setting:default_organization_id"), orgID.String())
	if err != nil {
		return fmt.Errorf("insert default_organization_id setting: %w", err)
	}
	return nil
}

func (s *seeder) setUserDefaultOrg(ctx context.Context, userID, orgID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE users
		SET default_organization_id = COALESCE(default_organization_id, $2),
		    updated_at = NOW()
		WHERE id = $1
	`, userID, orgID)
	if err != nil {
		return fmt.Errorf("set default_organization_id for %s: %w", userID, err)
	}
	return nil
}

func (s *seeder) upsertOrgMember(ctx context.Context, userID, orgID uuid.UUID, role string, actorID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO organization_members (
			id, role, joined_at, user_id, organization_id,
			created_by_id, updated_by_id, created_at, updated_at, is_default
		) VALUES (
			$1, $2::"Role", NOW(), $3, $4,
			$5, $5, NOW(), NOW(), true
		)
		ON CONFLICT (user_id, organization_id) DO UPDATE SET
			role = EXCLUDED.role,
			is_default = true,
			updated_at = NOW()
	`, deterministicID("org-member:"+userID.String()+":"+orgID.String()), role, userID, orgID, actorID)
	if err != nil {
		return fmt.Errorf("upsert org member: %w", err)
	}
	return nil
}

func (s *seeder) upsertDefaultWorkflow(ctx context.Context, orgID, actorID uuid.UUID) (uuid.UUID, map[string]uuid.UUID, error) {
	var workflowID uuid.UUID
	err := s.pool.QueryRow(ctx, `
		SELECT id FROM workflows WHERE organization_id = $1 AND is_default = true LIMIT 1
	`, orgID).Scan(&workflowID)
	if err == pgx.ErrNoRows {
		workflowID = deterministicID("workflow:default:" + orgID.String())
		_, err = s.pool.Exec(ctx, `
			INSERT INTO workflows (
				id, name, description, is_default, organization_id,
				created_by_id, updated_by_id, created_at, updated_at
			) VALUES (
				$1, 'Default Workflow', 'Auto-generated default workflow for Orbito',
				true, $2, $3, $3, NOW(), NOW()
			)
			ON CONFLICT (id) DO NOTHING
		`, workflowID, orgID, actorID)
	}
	if err != nil {
		return uuid.Nil, nil, fmt.Errorf("ensure default workflow: %w", err)
	}

	statusIDs := make(map[string]uuid.UUID, len(defaultStatuses))
	for _, st := range defaultStatuses {
		var statusID uuid.UUID
		err := s.pool.QueryRow(ctx, `
			INSERT INTO task_statuses (
				id, name, color, category, position, is_default, workflow_id,
				created_by_id, updated_by_id, created_at, updated_at
			) VALUES (
				$1, $2, $3, $4::"StatusCategory", $5, $6, $7,
				$8, $8, NOW(), NOW()
			)
			ON CONFLICT (workflow_id, name) DO UPDATE SET
				color = EXCLUDED.color,
				category = EXCLUDED.category,
				position = EXCLUDED.position,
				is_default = EXCLUDED.is_default,
				deleted_at = NULL,
				updated_at = NOW()
			RETURNING id
		`, deterministicID("status:"+workflowID.String()+":"+st.Name),
			st.Name, st.Color, st.Category, st.Position, st.IsDefault, workflowID, actorID,
		).Scan(&statusID)
		if err != nil {
			return uuid.Nil, nil, fmt.Errorf("upsert status %s: %w", st.Name, err)
		}
		statusIDs[st.Name] = statusID
	}

	for _, tr := range defaultTransitions {
		fromID := statusIDs[tr[0]]
		toID := statusIDs[tr[1]]
		_, err := s.pool.Exec(ctx, `
			INSERT INTO status_transitions (
				id, name, workflow_id, from_status_id, to_status_id,
				created_by_id, updated_by_id, created_at, updated_at
			) VALUES (
				$1, $2, $3, $4, $5, $6, $6, NOW(), NOW()
			)
			ON CONFLICT (workflow_id, from_status_id, to_status_id) DO NOTHING
		`, deterministicID("transition:"+workflowID.String()+":"+tr[0]+"->"+tr[1]),
			tr[0]+" to "+tr[1], workflowID, fromID, toID, actorID)
		if err != nil {
			return uuid.Nil, nil, fmt.Errorf("upsert transition %s->%s: %w", tr[0], tr[1], err)
		}
	}

	return workflowID, statusIDs, nil
}

func (s *seeder) upsertWorkspace(ctx context.Context, orgID, actorID uuid.UUID) (uuid.UUID, error) {
	id := deterministicID("workspace:engineering-hub")
	var wsID uuid.UUID
	err := s.pool.QueryRow(ctx, `
		INSERT INTO workspaces (
			id, name, slug, description, color, organization_id, path,
			created_by_id, updated_by_id, created_at, updated_at, archive
		) VALUES (
			$1, 'Engineering Hub', 'engineering-hub',
			'Core product engineering, design, and DevOps workspace',
			'#6366f1', $2, 'engineering-hub',
			$3, $3, NOW(), NOW(), false
		)
		ON CONFLICT (organization_id, slug) DO UPDATE SET
			name = EXCLUDED.name,
			description = EXCLUDED.description,
			archive = false,
			updated_at = NOW()
		RETURNING id
	`, id, orgID, actorID).Scan(&wsID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("upsert workspace: %w", err)
	}
	return wsID, nil
}

func (s *seeder) upsertWorkspaceMember(ctx context.Context, userID, wsID uuid.UUID, role string, actorID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO workspace_members (
			id, role, joined_at, user_id, workspace_id,
			created_by_id, updated_by_id, created_at, updated_at
		) VALUES (
			$1, $2::"Role", NOW(), $3, $4,
			$5, $5, NOW(), NOW()
		)
		ON CONFLICT (user_id, workspace_id) DO UPDATE SET
			role = EXCLUDED.role,
			updated_at = NOW()
	`, deterministicID("ws-member:"+userID.String()+":"+wsID.String()), role, userID, wsID, actorID)
	if err != nil {
		return fmt.Errorf("upsert workspace member: %w", err)
	}
	return nil
}

func (s *seeder) upsertProject(ctx context.Context, wsID, workflowID, actorID uuid.UUID) (uuid.UUID, error) {
	id := deterministicID("project:orbito-core")
	var projID uuid.UUID
	err := s.pool.QueryRow(ctx, `
		INSERT INTO projects (
			id, name, slug, task_prefix, description, color,
			status, priority, visibility, workflow_id, workspace_id,
			created_by_id, updated_by_id, created_at, updated_at, archive
		) VALUES (
			$1, 'Orbito Core', 'orbito-core', 'ORB',
			'Core Orbito platform features, API parity, and UI workflows',
			'#6366f1', 'ACTIVE'::"ProjectStatus", 'HIGH'::"ProjectPriority", 'INTERNAL'::"ProjectVisibility",
			$2, $3, $4, $4, NOW(), NOW(), false
		)
		ON CONFLICT (slug) DO UPDATE SET
			name = EXCLUDED.name,
			description = EXCLUDED.description,
			workflow_id = EXCLUDED.workflow_id,
			workspace_id = EXCLUDED.workspace_id,
			archive = false,
			updated_at = NOW()
		RETURNING id
	`, id, workflowID, wsID, actorID).Scan(&projID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("upsert project: %w", err)
	}
	return projID, nil
}

func (s *seeder) upsertProjectMember(ctx context.Context, userID, projID uuid.UUID, role string, actorID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO project_members (
			id, role, joined_at, user_id, project_id,
			created_by_id, updated_by_id, created_at, updated_at
		) VALUES (
			$1, $2::"Role", NOW(), $3, $4,
			$5, $5, NOW(), NOW()
		)
		ON CONFLICT (user_id, project_id) DO UPDATE SET
			role = EXCLUDED.role,
			updated_at = NOW()
	`, deterministicID("proj-member:"+userID.String()+":"+projID.String()), role, userID, projID, actorID)
	if err != nil {
		return fmt.Errorf("upsert project member: %w", err)
	}
	return nil
}

func (s *seeder) upsertSprint(ctx context.Context, projID, actorID uuid.UUID) (uuid.UUID, error) {
	id := deterministicID("sprint:orb-sprint-1")
	start := time.Now().UTC().AddDate(0, 0, -3)
	end := start.AddDate(0, 0, 14)

	var sprintID uuid.UUID
	err := s.pool.QueryRow(ctx, `
		INSERT INTO sprints (
			id, name, slug, goal, status, is_default, archive,
			start_date, end_date, project_id, created_by_id, updated_by_id, created_at, updated_at
		) VALUES (
			$1, 'Sprint 1', 'sprint-1',
			'Deliver core authentication, workspace navigation, and board workflows',
			'ACTIVE'::"SprintStatus", true, false,
			$2, $3, $4, $5, $5, NOW(), NOW()
		)
		ON CONFLICT (project_id, slug) DO UPDATE SET
			name = EXCLUDED.name,
			status = EXCLUDED.status,
			is_default = true,
			archive = false,
			updated_at = NOW()
		RETURNING id
	`, id, start, end, projID, actorID).Scan(&sprintID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("upsert sprint: %w", err)
	}
	return sprintID, nil
}

func (s *seeder) upsertLabels(ctx context.Context, projID, actorID uuid.UUID) (map[string]uuid.UUID, error) {
	out := make(map[string]uuid.UUID, len(defaultLabels))
	for _, l := range defaultLabels {
		var labelID uuid.UUID
		err := s.pool.QueryRow(ctx, `
			INSERT INTO labels (
				id, name, color, description, project_id,
				created_by_id, updated_by_id, created_at, updated_at
			) VALUES (
				$1, $2, $3, $4, $5,
				$6, $6, NOW(), NOW()
			)
			ON CONFLICT (project_id, name) DO UPDATE SET
				color = EXCLUDED.color,
				description = EXCLUDED.description,
				updated_at = NOW()
			RETURNING id
		`, deterministicID("label:"+projID.String()+":"+l.Name), l.Name, l.Color, l.Description, projID, actorID).Scan(&labelID)
		if err != nil {
			return nil, fmt.Errorf("upsert label %s: %w", l.Name, err)
		}
		out[l.Name] = labelID
	}
	return out, nil
}

func (s *seeder) upsertTask(
	ctx context.Context,
	projID, sprintID uuid.UUID,
	statusIDs, labelIDs, userIDs map[string]uuid.UUID,
	t seedTask,
) error {
	statusID := statusIDs[t.StatusName]
	reporterID := userIDs[t.ReporterKey]
	assigneeID := userIDs[t.AssigneeKey]
	slug := fmt.Sprintf("orb-%d", t.Number)

	var taskID uuid.UUID
	err := s.pool.QueryRow(ctx, `
		INSERT INTO tasks (
			id, title, description, type, priority, task_number, slug,
			story_points, project_id, status_id, sprint_id,
			created_by_id, updated_by_id, created_at, updated_at, is_archived
		) VALUES (
			$1, $2, $3, $4::"TaskType", $5::"TaskPriority", $6, $7,
			$8, $9, $10, $11,
			$12, $12, NOW(), NOW(), false
		)
		ON CONFLICT (project_id, task_number) DO UPDATE SET
			title = EXCLUDED.title,
			description = EXCLUDED.description,
			type = EXCLUDED.type,
			priority = EXCLUDED.priority,
			status_id = EXCLUDED.status_id,
			sprint_id = EXCLUDED.sprint_id,
			story_points = EXCLUDED.story_points,
			is_archived = false,
			updated_at = NOW()
		RETURNING id
	`, deterministicID("task:"+t.Key), t.Title, t.Description, t.Type, t.Priority, t.Number, slug,
		t.StoryPoints, projID, statusID, sprintID, reporterID,
	).Scan(&taskID)
	if err != nil {
		return fmt.Errorf("upsert task %s: %w", slug, err)
	}

	if _, err := s.pool.Exec(ctx, `
		INSERT INTO task_assignees (task_id, user_id, created_at)
		VALUES ($1, $2, NOW())
		ON CONFLICT (task_id, user_id) DO NOTHING
	`, taskID, assigneeID); err != nil {
		return fmt.Errorf("assign task %s: %w", slug, err)
	}

	if _, err := s.pool.Exec(ctx, `
		INSERT INTO task_reporters (task_id, user_id, created_at)
		VALUES ($1, $2, NOW())
		ON CONFLICT (task_id, user_id) DO NOTHING
	`, taskID, reporterID); err != nil {
		return fmt.Errorf("report task %s: %w", slug, err)
	}

	if labelID, ok := labelIDs[t.LabelName]; ok {
		if _, err := s.pool.Exec(ctx, `
			INSERT INTO task_labels (task_id, label_id, created_by_id, updated_by_id, created_at, updated_at)
			VALUES ($1, $2, $3, $3, NOW(), NOW())
			ON CONFLICT (task_id, label_id) DO NOTHING
		`, taskID, labelID, reporterID); err != nil {
			return fmt.Errorf("label task %s: %w", slug, err)
		}
	}

	for _, view := range []string{"LIST", "BOARD", "GANTT"} {
		if _, err := s.pool.Exec(ctx, `
			INSERT INTO task_ranks (id, task_id, scope_type, scope_id, view_type, rank)
			VALUES ($1, $2, 'PROJECT'::"ScopeType", $3, $4::"ViewType", $5)
			ON CONFLICT (task_id, scope_type, scope_id, view_type) DO UPDATE SET rank = EXCLUDED.rank
		`, deterministicID("rank:"+t.Key+":"+view), taskID, projID, view, float64(t.Number)*1000); err != nil {
			return fmt.Errorf("rank task %s (%s): %w", slug, view, err)
		}
	}

	return nil
}

func (s *seeder) clear(ctx context.Context) error {
	fmt.Println("Clearing seeded Orbito data...")
	emails := make([]string, 0, len(seedUsers))
	for _, u := range seedUsers {
		emails = append(emails, u.Email)
	}

	// Clean seeded org/project/workspace data first, then seeded users
	queries := []string{
		`DELETE FROM tasks WHERE project_id IN (SELECT id FROM projects WHERE slug = 'orbito-core')`,
		`DELETE FROM labels WHERE project_id IN (SELECT id FROM projects WHERE slug = 'orbito-core')`,
		`DELETE FROM sprints WHERE project_id IN (SELECT id FROM projects WHERE slug = 'orbito-core')`,
		`DELETE FROM projects WHERE slug = 'orbito-core'`,
		`DELETE FROM workspaces WHERE slug = 'engineering-hub' AND organization_id IN (SELECT id FROM organizations WHERE slug = 'orbito-inc')`,
		`DELETE FROM status_transitions WHERE workflow_id IN (SELECT id FROM workflows WHERE organization_id IN (SELECT id FROM organizations WHERE slug = 'orbito-inc'))`,
		`DELETE FROM task_statuses WHERE workflow_id IN (SELECT id FROM workflows WHERE organization_id IN (SELECT id FROM organizations WHERE slug = 'orbito-inc'))`,
		`DELETE FROM workflows WHERE organization_id IN (SELECT id FROM organizations WHERE slug = 'orbito-inc')`,
		`DELETE FROM organizations WHERE slug = 'orbito-inc'`,
		`DELETE FROM settings WHERE key = 'default_organization_id' AND "userId" IS NULL`,
	}
	for _, q := range queries {
		if _, err := s.pool.Exec(ctx, q); err != nil {
			return fmt.Errorf("clear query %q: %w", q, err)
		}
	}

	if _, err := s.pool.Exec(ctx, `DELETE FROM users WHERE email = ANY($1)`, emails); err != nil {
		return fmt.Errorf("delete seeded users: %w", err)
	}
	fmt.Println("Seeded data cleared.")
	return nil
}
