-- name: GetUserByID :one
SELECT id, email, username, first_name, last_name, avatar, bio, timezone, language, mobile_number, role, status,
       password, refresh_token, reset_token, reset_token_expiry, default_organization_id,
       last_login_at, created_at, updated_at, deleted_at, source, external_id, external_provider
FROM users
WHERE id = $1 AND deleted_at IS NULL;

-- name: GetUserByEmail :one
SELECT id, email, username, first_name, last_name, avatar, bio, timezone, language, mobile_number, role, status,
       password, refresh_token, reset_token, reset_token_expiry, default_organization_id,
       last_login_at, created_at, updated_at, deleted_at, source, external_id, external_provider
FROM users
WHERE LOWER(email) = LOWER($1) AND deleted_at IS NULL;

-- name: GetUserByUsername :one
SELECT id, email, username, first_name, last_name, avatar, bio, timezone, language, mobile_number, role, status,
       password, refresh_token, reset_token, reset_token_expiry, default_organization_id,
       last_login_at, created_at, updated_at, deleted_at, source, external_id, external_provider
FROM users
WHERE LOWER(username) = LOWER($1) AND deleted_at IS NULL;

-- name: CountSuperAdmins :one
SELECT COUNT(*) FROM users
WHERE role = 'SUPER_ADMIN' AND deleted_at IS NULL;

-- name: CountTotalUsers :one
SELECT COUNT(*) FROM users
WHERE deleted_at IS NULL;

-- name: CreateUser :one
INSERT INTO users (
    id, email, username, first_name, last_name, password, role, status,
    timezone, language, email_verified, preferences, "onboardInfo",
    default_organization_id, source, external_id, external_provider, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8,
    $9, $10, $11, $12, $13,
    $14, $15, $16, $17, NOW(), NOW()
)
RETURNING id, email, username, first_name, last_name, avatar, bio, timezone, language, role, status,
          password, refresh_token, reset_token, reset_token_expiry, default_organization_id,
          last_login_at, created_at, updated_at, deleted_at, source, external_id, external_provider;

-- name: UpdateUserLastLogin :exec
UPDATE users
SET last_login_at = NOW(),
    updated_at = NOW()
WHERE id = $1;

-- name: UpdateUserRole :exec
UPDATE users
SET role = $2,
    updated_at = NOW()
WHERE id = $1;

-- name: UpdateUserRefreshToken :exec
UPDATE users
SET refresh_token = $2,
    updated_at = NOW()
WHERE id = $1;

-- name: SetUserResetToken :exec
UPDATE users
SET reset_token = $2,
    reset_token_expiry = $3,
    updated_at = NOW()
WHERE id = $1;

-- name: GetUserByResetToken :one
SELECT id, email, username, first_name, last_name, avatar, bio, timezone, language, role, status,
       password, refresh_token, reset_token, reset_token_expiry, default_organization_id,
       last_login_at, created_at, updated_at, deleted_at, source, external_id, external_provider
FROM users
WHERE reset_token = $1 AND reset_token_expiry > NOW() AND deleted_at IS NULL;

-- name: UpdateUserPassword :exec
UPDATE users
SET password = $2,
    reset_token = NULL,
    reset_token_expiry = NULL,
    updated_at = NOW()
WHERE id = $1;

-- name: UpdateUserStatus :one
UPDATE users
SET status = $2,
    updated_at = NOW()
WHERE id = $1 AND deleted_at IS NULL
RETURNING id, email, username, first_name, last_name, avatar, bio, timezone, language, mobile_number, role, status,
          last_login_at, created_at, updated_at, deleted_at;

-- name: UpdateUserEmailVerified :exec
UPDATE users
SET email_verified = $2,
    updated_at = NOW()
WHERE id = $1 AND deleted_at IS NULL;

-- name: UpdateUserProfile :one
UPDATE users
SET first_name = COALESCE(NULLIF(@first_name::text, ''), first_name),
    last_name = COALESCE(NULLIF(@last_name::text, ''), last_name),
    username = COALESCE(NULLIF(@username::text, ''), username),
    avatar = CASE WHEN @set_avatar::boolean THEN NULLIF(@avatar::text, '') ELSE avatar END,
    bio = CASE WHEN @set_bio::boolean THEN NULLIF(@bio::text, '') ELSE bio END,
    timezone = COALESCE(NULLIF(@timezone::text, ''), timezone),
    language = COALESCE(NULLIF(@language::text, ''), language),
    mobile_number = CASE WHEN @set_mobile_number::boolean THEN NULLIF(@mobile_number::text, '') ELSE mobile_number END,
    updated_at = NOW()
WHERE id = @id AND deleted_at IS NULL
RETURNING id, email, username, first_name, last_name, avatar, bio, timezone, language, mobile_number, role, status,
          last_login_at, created_at, updated_at, deleted_at;

-- name: ListUsers :many
SELECT id, email, username, first_name, last_name, avatar, bio, timezone, language, mobile_number, role, status,
       last_login_at, created_at, updated_at, deleted_at
FROM users
WHERE deleted_at IS NULL
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;

-- name: DeleteUserSoft :exec
UPDATE users
SET deleted_at = NOW(),
    deleted_by = $2
WHERE id = $1;

-- name: FindInvitationByToken :one
SELECT id, token, invitee_email, status, expires_at, workspace_id, role
FROM invitations
WHERE token = $1;

-- name: AddOrganizationMember :exec
INSERT INTO organization_members (
    id, user_id, organization_id, role, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, NOW(), NOW()
) ON CONFLICT (user_id, organization_id) DO NOTHING;

-- name: GetOrganizationByID :one
SELECT id, name, slug FROM organizations WHERE id = $1 AND deleted_at IS NULL;

-- name: CheckUsersShareOrganization :one
SELECT EXISTS (
    SELECT 1
    FROM organization_members om1
    JOIN organization_members om2 ON om1.organization_id = om2.organization_id
    WHERE om1.user_id = $1 AND om2.user_id = $2
) AS shared;

-- name: GetPublicUserByID :one
SELECT id, email, first_name, last_name, avatar, mobile_number, bio, timezone, role
FROM users
WHERE id = $1 AND deleted_at IS NULL;

-- name: GetPublicUserByUsername :one
SELECT id, email, first_name, last_name, avatar, mobile_number, bio, timezone, role
FROM users
WHERE LOWER(username) = LOWER($1) AND deleted_at IS NULL;

-- name: CreateUserWithProfile :one
INSERT INTO users (
    id, email, username, first_name, last_name, password, role, status,
    timezone, language, mobile_number, avatar, bio, email_verified,
    default_organization_id, source, created_at, updated_at
) VALUES (
    @id, @email, @username, @first_name, @last_name, @password, @role, @status,
    @timezone, @language, @mobile_number, @avatar, @bio, @email_verified,
    @default_organization_id, @source, NOW(), NOW()
)
RETURNING id, email, username, first_name, last_name, avatar, bio, timezone, language, mobile_number, role, status,
          password, refresh_token, reset_token, reset_token_expiry, default_organization_id,
          last_login_at, created_at, updated_at, deleted_at, source, external_id, external_provider;

-- name: CreateUserSession :one
INSERT INTO user_sessions (
    id, user_id, refresh_token_hash, user_agent, device_name, ip_address, last_active_at, expires_at, created_at, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, NOW(), $7, NOW(), NOW()
)
RETURNING id, user_id, refresh_token_hash, previous_token_hash, user_agent, device_name, ip_address, last_active_at, expires_at, revoked_at, created_at, updated_at;

-- name: GetUserSessionByID :one
SELECT id, user_id, refresh_token_hash, previous_token_hash, user_agent, device_name, ip_address, last_active_at, expires_at, revoked_at, created_at, updated_at
FROM user_sessions
WHERE id = $1;

-- name: IsUserSessionActive :one
SELECT EXISTS (
    SELECT 1
    FROM user_sessions
    WHERE id = $1
      AND user_id = $2
      AND revoked_at IS NULL
      AND expires_at > NOW()
) AS active;

-- name: TouchUserSessionActivity :exec
UPDATE user_sessions
SET last_active_at = NOW(),
    ip_address = COALESCE(NULLIF(@ip_address::text, ''), ip_address),
    updated_at = NOW()
WHERE id = @id
  AND user_id = @user_id
  AND revoked_at IS NULL
  AND expires_at > NOW()
  AND last_active_at < NOW() - INTERVAL '1 minute';

-- name: ListActiveUserSessionsByUserID :many
SELECT id, user_id, user_agent, device_name, ip_address, last_active_at, expires_at, created_at
FROM user_sessions
WHERE user_id = $1
  AND revoked_at IS NULL
  AND expires_at > NOW()
ORDER BY last_active_at DESC, created_at DESC;

-- name: RotateUserSessionToken :one
UPDATE user_sessions
SET previous_token_hash = refresh_token_hash,
    refresh_token_hash = @new_refresh_token_hash,
    user_agent = COALESCE(NULLIF(@user_agent::text, ''), user_agent),
    device_name = COALESCE(NULLIF(@device_name::text, ''), device_name),
    ip_address = COALESCE(NULLIF(@ip_address::text, ''), ip_address),
    last_active_at = NOW(),
    expires_at = @expires_at,
    updated_at = NOW()
WHERE id = @id
  AND user_id = @user_id
  AND refresh_token_hash = @expected_refresh_token_hash
  AND revoked_at IS NULL
  AND expires_at > NOW()
RETURNING id, user_id, refresh_token_hash, previous_token_hash, user_agent, device_name, ip_address, last_active_at, expires_at, revoked_at, created_at, updated_at;

-- name: RevokeUserSessionByID :one
UPDATE user_sessions
SET revoked_at = NOW(),
    updated_at = NOW()
WHERE id = $1
  AND user_id = $2
  AND revoked_at IS NULL
RETURNING id;

-- name: RevokeOtherUserSessionsByUserID :execrows
UPDATE user_sessions
SET revoked_at = NOW(),
    updated_at = NOW()
WHERE user_id = $1
  AND id <> $2
  AND revoked_at IS NULL;

-- name: RevokeAllUserSessionsByUserID :exec
UPDATE user_sessions
SET revoked_at = NOW(),
    updated_at = NOW()
WHERE user_id = $1
  AND revoked_at IS NULL;
