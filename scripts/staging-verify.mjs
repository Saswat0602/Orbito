#!/usr/bin/env node
/**
 * Orbito Staging Release Verification Harness
 * Tests multi-user RBAC isolation, cross-device session revocation, concurrent edits (CAS 409),
 * concurrent Kanban board rank locking, AI/automation controls, Redis outage outbox fallback,
 * frontend reachability, and isolated PostgreSQL migration/backup/rollback convergence.
 */

import assert from 'node:assert/strict';
import { execSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const ROOT_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');

function loadDotEnv() {
  const envPath = path.join(ROOT_DIR, '.env');
  if (!fs.existsSync(envPath)) return;
  for (const raw of fs.readFileSync(envPath, 'utf8').split(/\r?\n/)) {
    const line = raw.trim();
    if (!line || line.startsWith('#')) continue;
    const eq = line.indexOf('=');
    if (eq === -1) continue;
    const key = line.slice(0, eq).trim();
    const val = line.slice(eq + 1).trim().replace(/^['"]|['"]$/g, '');
    if (!(key in process.env)) {
      process.env[key] = val;
    }
  }
}

loadDotEnv();

const API_URL = (process.env.STAGING_API_URL || 'http://localhost:3000/api').replace(/\/$/, '');
const FRONTEND_URL = (process.env.STAGING_FRONTEND_URL || 'http://localhost:3001').replace(/\/$/, '');
const PG_CONTAINER = process.env.STAGING_PG_CONTAINER || 'docker-postgres-1';
const REDIS_CONTAINER = process.env.STAGING_REDIS_CONTAINER || 'docker-redis-1';
const PG_USER = process.env.POSTGRES_USER || 'root';
const PG_DB = process.env.POSTGRES_DB || 'orbito';
const WITH_MIGRATIONS = process.argv.includes('--with-migrations');
const WITH_REDIS_OUTAGE = process.argv.includes('--with-redis-outage');

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

function logStep(title) {
  console.log(`\n▶ ${title}`);
}

function logPass(detail) {
  console.log(`  ✅ ${detail}`);
}

async function apiReq(method, endpointPath, { token, body, headers = {} } = {}) {
  const reqHeaders = {
    'Content-Type': 'application/json',
    ...headers,
  };
  if (token) {
    reqHeaders.Authorization = `Bearer ${token}`;
  }
  const res = await fetch(`${API_URL}${endpointPath}`, {
    method,
    headers: reqHeaders,
    body: body !== undefined ? JSON.stringify(body) : undefined,
  });
  const text = await res.text();
  let json = null;
  try {
    json = text ? JSON.parse(text) : null;
  } catch {
    json = { raw: text };
  }
  return { status: res.status, data: json, headers: res.headers };
}

function runDocker(cmd, extraEnv = {}) {
  return execSync(cmd, {
    cwd: ROOT_DIR,
    encoding: 'utf8',
    stdio: ['pipe', 'pipe', 'pipe'],
    env: { ...process.env, ...extraEnv },
  });
}

async function verifyFrontendReachability() {
  logStep('1. Checking API & Frontend Staging Endpoints');
  const health = await apiReq('GET', '/health');
  assert.equal(health.status, 200, `Expected /health 200, got ${health.status}`);
  assert.ok(health.data?.services?.database, 'Database health block missing');
  logPass(`/health returned 200 (${health.data?.status || 'ok'})`);

  const qHealth = await apiReq('GET', '/health/queue');
  assert.equal(qHealth.status, 200, `Expected /health/queue 200, got ${qHealth.status}`);
  logPass('/health/queue returned 200');

  for (const route of ['/login', '/workspaces']) {
    const res = await fetch(`${FRONTEND_URL}${route}`);
    assert.ok(res.status < 500, `Frontend ${route} returned ${res.status}`);
    const html = await res.text();
    assert.ok(html.includes('Orbito') || html.includes('__next'), `Frontend ${route} missing HTML markers`);
    logPass(`Frontend GET ${route} -> ${res.status}`);
  }
}

function verifyMigrationsAndRollback() {
  logStep('2. Verifying Migrations Forward Apply, Snapshot Backup, Rollback & Convergence (Isolated DB)');
  const verifyDb = 'orbito_staging_mig_verify';
  const baseUrl = process.env.DATABASE_URL || `postgresql://${PG_USER}:root@localhost:5433/${PG_DB}`;
  const verifyUrl = new URL(baseUrl);
  verifyUrl.pathname = `/${verifyDb}`;
  const verifyUrlStr = verifyUrl.toString();
  const dumpFile = '/tmp/orbito_mig_verify.dump';

  try {
    runDocker(`docker exec ${PG_CONTAINER} psql -U ${PG_USER} -d postgres -c "DROP DATABASE IF EXISTS ${verifyDb};"`);
    runDocker(`docker exec ${PG_CONTAINER} psql -U ${PG_USER} -d postgres -c "CREATE DATABASE ${verifyDb};"`);

    runDocker('npx --yes prisma@6 migrate deploy --schema=prisma/schema.prisma', {
      DATABASE_URL: verifyUrlStr,
    });
    const statusOut = runDocker('npx --yes prisma@6 migrate status --schema=prisma/schema.prisma', {
      DATABASE_URL: verifyUrlStr,
    });
    assert.ok(
      statusOut.includes('Database schema is up to date'),
      `Expected clean migration status, got: ${statusOut}`
    );
    logPass('All 5 migrations applied cleanly to isolated verification DB');

    // Verify key hardened tables/columns exist
    const schemaCheck = runDocker(
      `docker exec ${PG_CONTAINER} psql -U ${PG_USER} -d ${verifyDb} -tAc "SELECT count(*) FROM information_schema.columns WHERE (table_name='tasks' AND column_name='version') OR (table_name='workspaces' AND column_name='automations_paused');"`
    ).trim();
    assert.equal(schemaCheck, '2', 'Expected tasks.version and workspaces.automations_paused after deploy');

    const tableCheck = runDocker(
      `docker exec ${PG_CONTAINER} psql -U ${PG_USER} -d ${verifyDb} -tAc "SELECT count(*) FROM information_schema.tables WHERE table_schema='public' AND table_name IN ('user_sessions','background_job_outbox');"`
    ).trim();
    assert.equal(tableCheck, '2', 'Expected user_sessions and background_job_outbox tables');

    // Capture custom snapshot via pg_dump before rollback
    runDocker(`docker exec ${PG_CONTAINER} pg_dump -U ${PG_USER} -d ${verifyDb} -F c -f ${dumpFile}`);
    logPass('Captured pg_dump snapshot of migrated database');

    // Execute documented forward-down SQL rollback for the 4 Phase-B migrations
    const rollbackSQL = `
      DROP INDEX IF EXISTS "automation_rules_ws_status_idx";
      DROP INDEX IF EXISTS "rule_executions_created_at_idx";
      ALTER TABLE "automation_rules"
        DROP COLUMN IF EXISTS "max_runs_per_hour",
        DROP COLUMN IF EXISTS "consecutive_failures",
        DROP COLUMN IF EXISTS "paused_reason",
        DROP COLUMN IF EXISTS "paused_at";
      ALTER TABLE "workspaces" DROP COLUMN IF EXISTS "automations_paused";
      DELETE FROM "_prisma_migrations" WHERE migration_name = '20261210150000_automation_controls';

      DROP TABLE IF EXISTS "background_job_outbox";
      DELETE FROM "_prisma_migrations" WHERE migration_name = '20261210140000_background_job_outbox';

      ALTER TABLE "tasks" DROP COLUMN IF EXISTS "version";
      DELETE FROM "_prisma_migrations" WHERE migration_name = '20261210130000_task_optimistic_version';

      DROP TABLE IF EXISTS "user_sessions";
      DELETE FROM "_prisma_migrations" WHERE migration_name = '20261210120000_user_sessions';
    `;
    execSync(`docker exec -i ${PG_CONTAINER} psql -U ${PG_USER} -d ${verifyDb}`, {
      input: rollbackSQL,
      encoding: 'utf8',
      stdio: ['pipe', 'pipe', 'pipe'],
    });
    const postRollbackTables = runDocker(
      `docker exec ${PG_CONTAINER} psql -U ${PG_USER} -d ${verifyDb} -tAc "SELECT count(*) FROM information_schema.tables WHERE table_schema='public' AND table_name IN ('user_sessions','background_job_outbox');"`
    ).trim();
    assert.equal(postRollbackTables, '0', 'Rollback should drop user_sessions and background_job_outbox');
    logPass('Verified SQL rollback reverts expand migrations cleanly');

    // Re-apply via Prisma migrate deploy and verify clean idempotent convergence
    runDocker('npx --yes prisma@6 migrate deploy --schema=prisma/schema.prisma', {
      DATABASE_URL: verifyUrlStr,
    });
    const reconverged = runDocker('npx --yes prisma@6 migrate status --schema=prisma/schema.prisma', {
      DATABASE_URL: verifyUrlStr,
    });
    assert.ok(reconverged.includes('Database schema is up to date'), 'Re-deploy after rollback did not converge');
    logPass('Verified forward re-deploy after rollback converges to up-to-date');
  } finally {
    try {
      runDocker(`docker exec ${PG_CONTAINER} rm -f ${dumpFile}`);
    } catch {
      // ignore cleanup error
    }
    try {
      runDocker(`docker exec ${PG_CONTAINER} psql -U ${PG_USER} -d postgres -c "DROP DATABASE IF EXISTS ${verifyDb};"`);
    } catch {
      // ignore cleanup error
    }
  }
}

async function runCoreStagingChecks() {
  const stamp = Date.now();
  const pw = 'StagingVerify!2026';

  const mgrEmail = `staging-mgr-${stamp}@orbito.test`;
  const viewerEmail = `staging-viewer-${stamp}@orbito.test`;
  const otherEmail = `staging-other-${stamp}@orbito.test`;

  try {
    return await executeCoreStagingScenario({ stamp, pw, mgrEmail, viewerEmail, otherEmail });
  } finally {
    await cleanupSyntheticStagingRows([mgrEmail, viewerEmail, otherEmail]);
  }
}

async function executeCoreStagingScenario({ stamp, pw, mgrEmail, viewerEmail, otherEmail }) {

  logStep('3. Registering Multi-Tenant Users & Verifying Cross-Device Session Revocation');
  const regMgr = await apiReq('POST', '/auth/register', {
    body: { email: mgrEmail, password: pw, firstName: 'Staging', lastName: 'Manager' },
  });
  assert.equal(regMgr.status, 201, `Register manager failed: ${JSON.stringify(regMgr.data)}`);
  const mgrToken1 = regMgr.data.access_token;
  const mgrRefresh1 = regMgr.data.refresh_token;

  const loginMgr2 = await apiReq('POST', '/auth/login', {
    body: { email: mgrEmail, password: pw },
    headers: { 'User-Agent': 'Orbito-Staging-Secondary-Device/2.0' },
  });
  assert.equal(loginMgr2.status, 200, 'Second device login failed');
  const mgrToken2 = loginMgr2.data.access_token;

  const sessionsRes = await apiReq('GET', '/auth/sessions', { token: mgrToken2 });
  assert.equal(sessionsRes.status, 200, `List sessions failed: ${sessionsRes.status}`);
  const sessions = Array.isArray(sessionsRes.data) ? sessionsRes.data : sessionsRes.data?.sessions || [];
  assert.ok(sessions.length >= 2, `Expected >=2 sessions, got ${sessions.length}`);
  const sessionToRevoke = sessions.find((s) => !s.isCurrent);
  assert.ok(sessionToRevoke, 'Expected non-current session to revoke');

  const revRes = await apiReq('DELETE', `/auth/sessions/${sessionToRevoke.id}`, { token: mgrToken2 });
  assert.ok(revRes.status === 200 || revRes.status === 204, `Revoke session returned ${revRes.status}`);

  const revokedMe = await apiReq('GET', '/auth/me', { token: mgrToken1 });
  assert.equal(revokedMe.status, 401, `Expected revoked session token to get 401, got ${revokedMe.status}`);
  const revokedRefresh = await apiReq('POST', '/auth/refresh', {
    body: { refresh_token: mgrRefresh1 },
  });
  assert.equal(revokedRefresh.status, 401, `Expected revoked refresh token to get 401, got ${revokedRefresh.status}`);

  const activeMe = await apiReq('GET', '/auth/me', { token: mgrToken2 });
  assert.equal(activeMe.status, 200, 'Non-revoked secondary session should remain active');
  logPass('Cross-device session list, selective revoke, and immediate 401 enforcement passed');

  const regViewer = await apiReq('POST', '/auth/register', {
    body: { email: viewerEmail, password: pw, firstName: 'Staging', lastName: 'Viewer' },
  });
  assert.equal(regViewer.status, 201);
  const viewerToken = regViewer.data.access_token;
  const viewerId = regViewer.data.user.id;

  const regOther = await apiReq('POST', '/auth/register', {
    body: { email: otherEmail, password: pw, firstName: 'Other', lastName: 'Tenant' },
  });
  assert.equal(regOther.status, 201);
  const otherToken = regOther.data.access_token;
  const otherUserId = regOther.data.user.id;

  logStep('4. Setting Up Scoped Tenant Resources & Verifying Viewer + Cross-Tenant RBAC');
  const orgRes = await apiReq('POST', '/organizations', {
    token: mgrToken2,
    body: { name: `Staging Org ${stamp}` },
  });
  assert.equal(orgRes.status, 201, `Create org failed: ${JSON.stringify(orgRes.data)}`);
  const orgId = orgRes.data.id;

  const wsRes = await apiReq('POST', '/workspaces', {
    token: mgrToken2,
    body: { name: `Staging WS ${stamp}`, slug: `stg-ws-${stamp}`, organizationId: orgId },
  });
  assert.equal(wsRes.status, 201, `Create workspace failed: ${JSON.stringify(wsRes.data)}`);
  const wsId = wsRes.data.id;

  const projRes = await apiReq('POST', '/projects', {
    token: mgrToken2,
    body: {
      name: `Staging Proj ${stamp}`,
      slug: `stg-proj-${stamp}`,
      workspaceId: wsId,
      visibility: 'PRIVATE',
      color: '#3b82f6',
    },
  });
  assert.equal(projRes.status, 201, `Create project failed: ${JSON.stringify(projRes.data)}`);
  const projId = projRes.data.id;

  // Attempting to add an outsider directly to workspace must fail with 403 parent-org boundary check
  const outsiderWsAttempt = await apiReq('POST', '/workspace-members', {
    token: mgrToken2,
    body: { userId: otherUserId, workspaceId: wsId, role: 'VIEWER' },
  });
  assert.equal(outsiderWsAttempt.status, 403, `Expected parent-org check 403, got ${outsiderWsAttempt.status}`);

  const addOrgViewer = await apiReq('POST', '/organization-members', {
    token: mgrToken2,
    body: { userId: viewerId, organizationId: orgId, role: 'VIEWER' },
  });
  assert.equal(addOrgViewer.status, 201, `Add org viewer failed: ${JSON.stringify(addOrgViewer.data)}`);

  const addWsViewer = await apiReq('POST', '/workspace-members', {
    token: mgrToken2,
    body: { userId: viewerId, workspaceId: wsId, role: 'VIEWER' },
  });
  assert.equal(addWsViewer.status, 201, `Add workspace viewer failed: ${JSON.stringify(addWsViewer.data)}`);

  const addProjViewer = await apiReq('POST', '/project-members', {
    token: mgrToken2,
    body: { userId: viewerId, projectId: projId, role: 'VIEWER' },
  });
  assert.equal(addProjViewer.status, 201, `Add project viewer failed: ${JSON.stringify(addProjViewer.data)}`);

  // Create tasks in parallel under manager
  const createdTasks = await Promise.all(
    Array.from({ length: 6 }, (_, i) =>
      apiReq('POST', '/tasks', {
        token: mgrToken2,
        body: { title: `Concurrent Task ${i + 1}`, projectId: projId, priority: 'MEDIUM' },
      })
    )
  );
  for (const res of createdTasks) {
    assert.equal(res.status, 201, `Create task failed: ${JSON.stringify(res.data)}`);
  }
  const tasks = createdTasks.map((r) => r.data);
  const targetTask = tasks[0];

  // Viewer must stay read-only across task mutation endpoints
  const viewerCreate = await apiReq('POST', '/tasks', {
    token: viewerToken,
    body: { title: 'Blocked viewer task', projectId: projId },
  });
  assert.equal(viewerCreate.status, 403, `Viewer task create expected 403, got ${viewerCreate.status}`);

  const viewerPatch = await apiReq('PATCH', `/tasks/${targetTask.id}`, {
    token: viewerToken,
    body: { title: 'Blocked viewer edit' },
  });
  assert.equal(viewerPatch.status, 403, `Viewer task patch expected 403, got ${viewerPatch.status}`);

  // Other tenant must not access Private Project A
  const crossProj = await apiReq('GET', `/projects/${projId}`, { token: otherToken });
  assert.ok(crossProj.status === 403 || crossProj.status === 404, `Cross-tenant project GET expected 403/404, got ${crossProj.status}`);

  const crossTask = await apiReq('GET', `/tasks/${targetTask.id}`, { token: otherToken });
  assert.ok(crossTask.status === 403 || crossTask.status === 404, `Cross-tenant task GET expected 403/404, got ${crossTask.status}`);
  logPass('Viewer read-only and cross-tenant Private Project isolation passed');

  logStep('5. Concurrent Collaboration Load: Optimistic Locking (409) & Parallel Board Reorders');
  const staleVersion = targetTask.version ?? 1;
  const casResults = await Promise.all(
    Array.from({ length: 8 }, (_, idx) =>
      apiReq('PATCH', `/tasks/${targetTask.id}`, {
        token: mgrToken2,
        body: { title: `CAS Winner Attempt ${idx}`, expectedVersion: staleVersion },
      })
    )
  );
  const cas200 = casResults.filter((r) => r.status === 200).length;
  const cas409 = casResults.filter((r) => r.status === 409).length;
  assert.equal(cas200, 1, `Expected exactly 1 CAS winner (200), got ${cas200}`);
  assert.equal(cas409, 7, `Expected 7 CAS conflicts (409), got ${cas409}`);
  logPass(`8 concurrent versioned updates yielded 1 winner (200) and 7 conflicts (409)`);

  const reorderCalls = Array.from({ length: 12 }, (_, idx) => {
    const task = tasks[idx % tasks.length];
    const anchor = tasks[(idx + 1) % tasks.length];
    return apiReq('PATCH', `/task-ranks/${task.id}/reorder`, {
      token: mgrToken2,
      body: {
        scopeType: 'PROJECT',
        scopeId: projId,
        viewType: 'BOARD',
        beforeTaskId: anchor.id,
      },
    });
  });
  const reorderRes = await Promise.all(reorderCalls);
  for (const r of reorderRes) {
    assert.ok(r.status === 200 || r.status === 409, `Reorder expected 200/409, got ${r.status}: ${JSON.stringify(r.data)}`);
  }

  const orderedBoard = await apiReq('GET', `/tasks?projectId=${projId}&sortBy=rank&sortOrder=asc&viewType=BOARD&limit=20`, {
    token: mgrToken2,
  });
  assert.equal(orderedBoard.status, 200);
  const boardTasks = orderedBoard.data?.data || [];
  assert.equal(boardTasks.length, 6, 'All 6 tasks must remain present after concurrent reorders');
  const seenRanks = new Set();
  let prevRank = -Infinity;
  for (const t of boardTasks) {
    assert.ok(typeof t.rank === 'number' && Number.isFinite(t.rank), `Task ${t.id} missing numeric rank (${typeof t.rank})`);
    assert.ok(!seenRanks.has(t.rank), `Duplicate rank detected after concurrent reorder: ${t.rank}`);
    assert.ok(t.rank > prevRank, `Expected ascending rank order: ${prevRank} < ${t.rank}`);
    prevRank = t.rank;
    seenRanks.add(t.rank);
  }
  logPass('12 concurrent Kanban reorders converged with zero 5xx and unique ordered ranks');

  logStep('6. Verifying Bulk Update, AI Confirmed Changes RBAC, and Automation Pause & History');
  const bulkRes = await apiReq('POST', '/tasks/bulk-update', {
    token: mgrToken2,
    body: { taskIds: tasks.slice(0, 3).map((t) => t.id), priority: 'HIGH' },
  });
  assert.equal(bulkRes.status, 200, `Bulk update failed: ${JSON.stringify(bulkRes.data)}`);
  assert.equal(bulkRes.data.updatedCount, 3);
  logPass('Bulk field update applied cleanly');

  const aiViewerRes = await apiReq('POST', '/ai-chat/apply-changes', {
    token: viewerToken,
    body: {
      actions: [{ proposalId: 'p-1', actionType: 'UPDATE_TASK', taskId: targetTask.id, changes: { priority: 'LOW' } }],
    },
  });
  assert.equal(aiViewerRes.status, 403, `Viewer AI apply-changes expected 403, got ${aiViewerRes.status}`);

  const aiCrossRes = await apiReq('POST', '/ai-chat/apply-changes', {
    token: otherToken,
    body: {
      actions: [{ proposalId: 'p-2', actionType: 'UPDATE_TASK', taskId: targetTask.id, changes: { priority: 'LOW' } }],
    },
  });
  assert.ok(aiCrossRes.status === 403 || aiCrossRes.status === 404, `Cross-tenant AI apply-changes expected 403/404, got ${aiCrossRes.status}`);

  const aiMgrRes = await apiReq('POST', '/ai-chat/apply-changes', {
    token: mgrToken2,
    body: {
      actions: [{ proposalId: 'p-3', actionType: 'UPDATE_TASK', taskId: targetTask.id, changes: { priority: 'HIGHEST' } }],
    },
  });
  assert.equal(aiMgrRes.status, 200, `Manager AI apply-changes expected 200, got ${aiMgrRes.status}: ${JSON.stringify(aiMgrRes.data)}`);
  assert.ok(aiMgrRes.data?.results?.[0]?.taskUrl?.includes('/tasks/'), 'Expected canonical taskUrl deep link');
  logPass('AI apply-changes enforced caller RBAC (VIEWER=403, cross-tenant=403/404, MANAGER=200 + taskUrl)');

  const ruleRes = await apiReq('POST', '/automation/rules', {
    token: mgrToken2,
    body: {
      name: 'Staging Audit Rule',
      workspaceId: wsId,
      projectId: projId,
      triggerType: 'TASK_CREATED',
      actionType: 'SEND_NOTIFICATION',
      actionConfig: { userId: regMgr.data.user.id, message: 'Staging ping' },
      maxRunsPerHour: 25,
    },
  });
  assert.equal(ruleRes.status, 201, `Create automation rule failed: ${JSON.stringify(ruleRes.data)}`);
  assert.equal(ruleRes.data.maxRunsPerHour, 25);

  const viewerPause = await apiReq('PATCH', '/automation/controls', {
    token: viewerToken,
    body: { workspaceId: wsId, automationsPaused: true },
  });
  assert.equal(viewerPause.status, 403);

  const mgrPause = await apiReq('PATCH', '/automation/controls', {
    token: mgrToken2,
    body: { workspaceId: wsId, automationsPaused: true },
  });
  assert.equal(mgrPause.status, 200);
  assert.equal(mgrPause.data.automationsPaused, true);

  const mgrResume = await apiReq('PATCH', '/automation/controls', {
    token: mgrToken2,
    body: { workspaceId: wsId, automationsPaused: false },
  });
  assert.equal(mgrResume.status, 200);
  assert.equal(mgrResume.data.automationsPaused, false);

  const execHistory = await apiReq('GET', `/automation/executions?workspaceId=${wsId}&limit=10`, {
    token: viewerToken,
  });
  assert.equal(execHistory.status, 200);
  logPass('Automation controls (pause/resume RBAC, hourly limit, execution history) passed');

  if (WITH_REDIS_OUTAGE) {
    logStep('7. Verifying Redis Outage Outbox Fallback & Live Recovery');
    let pausedRedis = false;
    try {
      runDocker(`docker pause ${REDIS_CONTAINER}`);
      pausedRedis = true;
      await sleep(500);

      // Creating a task triggers automation queue -> falls back to background_job_outbox without failing API request
      const taskDuringOutage = await apiReq('POST', '/tasks', {
        token: mgrToken2,
        body: { title: 'Outage Resilient Task', projectId: projId, priority: 'HIGH' },
      });
      assert.equal(taskDuringOutage.status, 201, `Task creation during Redis outage expected 201, got ${taskDuringOutage.status}`);

      await sleep(300);
      const outboxCount = runDocker(
        `docker exec ${PG_CONTAINER} psql -U ${PG_USER} -d ${PG_DB} -tAc "SELECT count(*) FROM background_job_outbox;"`
      ).trim();
      assert.ok(Number(outboxCount) >= 1, `Expected >=1 durable outbox row during Redis outage, got ${outboxCount}`);
      logPass(`API remained 201 during Redis pause; outbox rows persisted: ${outboxCount}`);
    } finally {
      if (pausedRedis) {
        runDocker(`docker unpause ${REDIS_CONTAINER}`);
      }
    }

    // Poll until Redis, /health, and /health/queue outbox drain recover
    let recovered = false;
    for (let i = 0; i < 30; i++) {
      const [h, q] = await Promise.all([apiReq('GET', '/health'), apiReq('GET', '/health/queue')]);
      if (
        h.status === 200 &&
        h.data?.services?.redis?.status === 'up' &&
        q.status === 200 &&
        q.data?.redisAvailable === true &&
        (q.data?.outbox?.pending ?? 0) === 0
      ) {
        recovered = true;
        break;
      }
      await sleep(500);
    }
    assert.ok(recovered, 'Queue health did not recover after Redis unpause');
    logPass('Redis unpaused -> backend reconnected cleanly and /health/queue reported redis up');
  }
}

async function cleanupSyntheticStagingRows(emails) {
  const emailList = emails.map((e) => `'${e.replace(/'/g, "''")}'`).join(',');
  const sql = `
    DELETE FROM "organizations" WHERE name LIKE 'Staging Org %';
    DELETE FROM "users" WHERE email IN (${emailList});
  `;
  try {
    execSync(`docker exec -i ${PG_CONTAINER} psql -U ${PG_USER} -d ${PG_DB}`, {
      input: sql,
      encoding: 'utf8',
      stdio: ['pipe', 'pipe', 'pipe'],
    });
  } catch {
    // ignore cleanup errors if container is down
  }
}

async function main() {
  await verifyFrontendReachability();
  if (WITH_MIGRATIONS) {
    verifyMigrationsAndRollback();
  }
  await runCoreStagingChecks();
  console.log('\n🎉 ALL STAGING VERIFICATION CHECKS PASSED!\n');
}

main().catch((err) => {
  console.error('\n❌ Staging verification failed:', err);
  process.exit(1);
});
