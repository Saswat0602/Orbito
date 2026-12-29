#!/usr/bin/env node
/**
 * Orbito Production Readiness & Pre-Flight Verification Script
 * Validates configuration, security keys, database, redis, and compiled assets.
 */

const fs = require('fs');
const path = require('path');
const { execSync } = require('child_process');

const ROOT_DIR = path.resolve(__dirname, '..');
let errors = 0;
let warnings = 0;

console.log('\n===============================================================');
console.log('🛡️  ORBITO ENTERPRISE PRODUCTION READINESS AUDIT');
console.log('===============================================================\n');

function check(label, condition, errorMsg, isWarning = false) {
  if (condition) {
    console.log(`  ✅ [PASS] ${label}`);
  } else if (isWarning) {
    console.log(`  ⚠️  [WARN] ${label}: ${errorMsg}`);
    warnings++;
  } else {
    console.log(`  ❌ [FAIL] ${label}: ${errorMsg}`);
    errors++;
  }
}

// 1. Check Build Artifacts
console.log('📦 1. Verifying Compiled Production Artifacts...');
check(
  'Shared Types Compiled',
  fs.existsSync(path.join(ROOT_DIR, 'packages/types/dist/index.js')),
  'packages/types/dist/index.js is missing. Run: npm run build:types'
);

check(
  'Go Backend Binary',
  fs.existsSync(path.join(ROOT_DIR, 'apps/api-go/bin/api')),
  'apps/api-go/bin/api is missing. Run: npm run build:api-go'
);

check(
  'Frontend Standalone Build',
  fs.existsSync(path.join(ROOT_DIR, 'apps/frontend/.next/standalone')),
  'apps/frontend/.next/standalone is missing. Run: npm run build:frontend'
);

check(
  'Go orbitoctl Binary Built',
  fs.existsSync(path.join(ROOT_DIR, 'apps/api-go/bin/orbitoctl')),
  'apps/api-go/bin/orbitoctl is missing. Run: npm run ctl --workspace=@orbito/api-go'
);

// 1b. Check built artifacts aren't stale relative to HEAD commit timestamp
try {
  const headTs = Number(execSync('git log -1 --format=%ct', { cwd: ROOT_DIR, encoding: 'utf8', stdio: ['pipe', 'pipe', 'pipe'] }).trim());
  const apiBin = path.join(ROOT_DIR, 'apps/api-go/bin/api');
  if (fs.existsSync(apiBin) && headTs > 0) {
    const binTs = Math.floor(fs.statSync(apiBin).mtimeMs / 1000);
    if (binTs < headTs) {
      check('Go API Binary Freshness', false, 'apps/api-go/bin/api predates HEAD commit. Rebuild via: npm run build:api-go', process.env.NODE_ENV !== 'production');
    } else {
      check('Go API Binary Freshness', true, '');
    }
  }
  const nextBuildId = path.join(ROOT_DIR, 'apps/frontend/.next/BUILD_ID');
  if (fs.existsSync(nextBuildId) && headTs > 0) {
    const nextTs = Math.floor(fs.statSync(nextBuildId).mtimeMs / 1000);
    if (nextTs < headTs) {
      check('Frontend Build Freshness', false, 'apps/frontend/.next/BUILD_ID predates HEAD commit. Rebuild via: npm run build:frontend', process.env.NODE_ENV !== 'production');
    } else {
      check('Frontend Build Freshness', true, '');
    }
  }
} catch {
  // git may be absent inside minimal release containers
}

// 2. Check Docker & Orchestration Files
console.log('\n🐳 2. Verifying Container & Deployment Configuration...');
check(
  'Production Docker Compose File',
  fs.existsSync(path.join(ROOT_DIR, 'docker-compose.prod.yml')),
  'docker-compose.prod.yml is missing'
);

check(
  'Go Backend Production Dockerfile',
  fs.existsSync(path.join(ROOT_DIR, 'apps/api-go/deploy/Dockerfile')),
  'apps/api-go/deploy/Dockerfile is missing'
);

check(
  'Frontend Production Dockerfile',
  fs.existsSync(path.join(ROOT_DIR, 'docker/Dockerfile.frontend.prod')),
  'docker/Dockerfile.frontend.prod is missing'
);

check(
  'Nginx Reverse Proxy Config',
  fs.existsSync(path.join(ROOT_DIR, 'docker/nginx/nginx.conf')),
  'docker/nginx/nginx.conf is missing'
);

check(
  'GitHub Actions CI/CD Pipeline',
  fs.existsSync(path.join(ROOT_DIR, '.github/workflows/ci.yml')),
  '.github/workflows/ci.yml is missing'
);

// 3. Environment & Security Hygiene
console.log('\n🔐 3. Auditing Security Keys & Environment Templates...');
check(
  'Root .env.example Template',
  fs.existsSync(path.join(ROOT_DIR, '.env.example')),
  '.env.example is missing in root'
);

check(
  'Frontend .env.example Template',
  fs.existsSync(path.join(ROOT_DIR, 'apps/frontend/.env.example')),
  'apps/frontend/.env.example is missing'
);

// Check active .env if present
const envPath = path.join(ROOT_DIR, '.env');

if (fs.existsSync(envPath)) {
  const envContent = fs.readFileSync(envPath, 'utf8');

  const checkSecret = (key, defaultVal) => {
    const match = envContent.match(new RegExp(`^${key}=["']?([^"'\r\n]+)["']?`, 'm'));
    const val = match ? match[1] : null;
    const isDefault = !val || val === defaultVal;
    return { val, isDefault };
  };

  const jwt = checkSecret('JWT_SECRET', 'orbito-jwt-super-secret-development-key-change-in-prod');
  const refresh = checkSecret('JWT_REFRESH_SECRET', 'orbito-jwt-refresh-secret-development-key-change-in-prod');
  const encKey = checkSecret('ENCRYPTION_KEY', '0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef');

  if (process.env.NODE_ENV === 'production') {
    check('JWT Secret Hardened', !jwt.isDefault, 'Production must not use default JWT_SECRET');
    check('JWT Refresh Secret Hardened', !refresh.isDefault, 'Production must not use default JWT_REFRESH_SECRET');
    check('Encryption Key Hardened', !encKey.isDefault, 'Production must not use default ENCRYPTION_KEY');
  } else {
    check(
      'JWT Secrets Configured',
      !!jwt.val && !!refresh.val,
      'JWT secrets are not defined in .env'
    );
    if (jwt.isDefault || refresh.isDefault || encKey.isDefault) {
      console.log('  ⚠️  [INFO] Currently using development secrets. In production, rotate via: openssl rand -base64 32');
      warnings++;
    }
  }
} else {
  console.log('  ⚠️  [WARN] No active .env file detected in workspace root.');
  warnings++;
}

// Load .env values into process.env if not already defined
const envFilePath = path.join(ROOT_DIR, '.env');
if (fs.existsSync(envFilePath)) {
  for (const rawLine of fs.readFileSync(envFilePath, 'utf8').split(/\r?\n/)) {
    const line = rawLine.trim();
    if (!line || line.startsWith('#')) continue;
    const eqIdx = line.indexOf('=');
    if (eqIdx === -1) continue;
    const k = line.slice(0, eqIdx).trim();
    const v = line.slice(eqIdx + 1).trim().replace(/^['"]|['"]$/g, '');
    if (!(k in process.env)) {
      process.env[k] = v;
    }
  }
}

// 4. Database Migrations Status (fail closed — never report false green)
console.log('\n🗄️  4. Checking Database Migrations...');
try {
  const migrationStatus = execSync(
    './apps/api-go/bin/orbitoctl db migrate status',
    { cwd: ROOT_DIR, encoding: 'utf8', stdio: ['pipe', 'pipe', 'pipe'], env: process.env }
  );
  const isUpToDate = !migrationStatus.includes('Pending');
  check('Goose Database Migrations In Sync', isUpToDate, migrationStatus.trim());
} catch (err) {
  check(
    'Goose Database Migrations In Sync',
    false,
    'Failed to query database migration status. Ensure PostgreSQL is reachable and orbitoctl is built.'
  );
}

// Summary
console.log('\n===============================================================');
console.log(`🏁 AUDIT COMPLETE: ${errors} Failures, ${warnings} Warnings`);
console.log('===============================================================');

if (errors === 0) {
  console.log('\n🎉 ALL PRODUCTION READINESS CRITERIA PASSED! Ready for deployment.\n');
  process.exit(0);
} else {
  console.log(`\n❌ Found ${errors} blocking issue(s). Resolve them before production deploy.\n`);
  process.exit(1);
}

