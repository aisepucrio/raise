-- name: InsertCredential :one
INSERT INTO credentials (
    platform, kind, label, public_fields, secret_hints,
    secret_ciphertext, secret_nonce, encryption_key_version, status,
    last_tested_at, last_test_result, created_by
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, now(), $10, $11)
RETURNING *;

-- name: ListCredentials :many
SELECT * FROM credentials
WHERE deleted_at IS NULL
  AND (sqlc.narg(platform)::text IS NULL OR platform = sqlc.narg(platform))
ORDER BY platform, id;

-- name: GetCredential :one
SELECT * FROM credentials WHERE id = $1 AND deleted_at IS NULL;

-- name: SoftDeleteCredential :execrows
UPDATE credentials SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL;

-- name: RecordTestResult :one
UPDATE credentials
SET status = $2, last_tested_at = now(), last_test_result = $3
WHERE id = $1
RETURNING *;

-- name: MarkCredentialInvalid :exec
UPDATE credentials
SET status = 'invalid', last_test_result = jsonb_build_object('ok', false, 'reason', sqlc.arg(reason)::text)
WHERE id = $1 AND status = 'active';

-- name: PickCredential :one
-- The active credential with the most remaining quota in the given scope,
-- skipping accounts currently in cooldown. Credentials without known quota
-- (never used) or whose window has reset are preferred; random() spreads load
-- between equally good candidates.
SELECT c.* FROM credentials c
LEFT JOIN credential_quotas q ON q.credential_id = c.id AND q.scope = sqlc.arg(scope)
LEFT JOIN credential_cooldowns cd
       ON cd.platform = c.platform
      AND cd.scope = sqlc.arg(scope)
      AND cd.account_key = COALESCE(NULLIF(lower(btrim(c.last_test_result->>'identity')), ''), 'cred:' || c.id::text)
WHERE c.platform = sqlc.arg(platform)
  AND c.status = 'active'
  AND c.deleted_at IS NULL
  AND (q.credential_id IS NULL OR q.requests_remaining > 0 OR q.resets_at <= now())
  AND (cd.cooldown_until IS NULL OR cd.cooldown_until <= now())
ORDER BY CASE WHEN q.credential_id IS NULL OR q.resets_at <= now() THEN 2147483647 ELSE q.requests_remaining END DESC,
         random()
LIMIT 1;

-- name: ListActiveCredentialIDs :many
SELECT id FROM credentials
WHERE platform = $1 AND status = 'active' AND deleted_at IS NULL
ORDER BY id;

-- name: GetActiveCredential :one
SELECT * FROM credentials
WHERE id = $1 AND platform = $2 AND status = 'active' AND deleted_at IS NULL;

-- name: ExhaustedUntil :one
-- When the credential becomes available again in scope, if it is currently
-- exhausted or its account is in cooldown.
SELECT available_at::timestamptz FROM (
    SELECT GREATEST(
        CASE WHEN q.requests_remaining <= 0 AND q.resets_at > now() THEN q.resets_at END,
        CASE WHEN cd.cooldown_until > now() THEN cd.cooldown_until END
    ) AS available_at
    FROM credentials c
    LEFT JOIN credential_quotas q ON q.credential_id = c.id AND q.scope = sqlc.arg(scope)
    LEFT JOIN credential_cooldowns cd
           ON cd.platform = c.platform
          AND cd.scope = sqlc.arg(scope)
          AND cd.account_key = COALESCE(NULLIF(lower(btrim(c.last_test_result->>'identity')), ''), 'cred:' || c.id::text)
    WHERE c.id = sqlc.arg(credential_id)
) t
WHERE available_at IS NOT NULL;

-- name: ConsumeQuota :exec
-- Optimistic local decrement; stops at 1 so only an authoritative API response
-- marks a credential exhausted at 0.
UPDATE credential_quotas SET requests_remaining = requests_remaining - 1
WHERE credential_id = $1 AND scope = $2 AND requests_remaining > 1 AND resets_at > now();

-- name: UpsertQuota :exec
-- Monotonic within the same resets_at window so slow out-of-order responses
-- never overwrite a fresher, lower remaining count with a stale higher value.
INSERT INTO credential_quotas (credential_id, scope, request_limit, requests_remaining, resets_at, observed_at)
VALUES ($1, $2, $3, $4, $5, now())
ON CONFLICT (credential_id, scope) DO UPDATE SET
    request_limit = CASE
        WHEN EXCLUDED.resets_at >= credential_quotas.resets_at THEN EXCLUDED.request_limit
        ELSE credential_quotas.request_limit
    END,
    requests_remaining = CASE
        WHEN EXCLUDED.resets_at > credential_quotas.resets_at THEN EXCLUDED.requests_remaining
        WHEN EXCLUDED.resets_at = credential_quotas.resets_at THEN LEAST(credential_quotas.requests_remaining, EXCLUDED.requests_remaining)
        ELSE credential_quotas.requests_remaining
    END,
    resets_at   = GREATEST(credential_quotas.resets_at, EXCLUDED.resets_at),
    observed_at = now();

-- name: UpsertCooldown :exec
INSERT INTO credential_cooldowns (platform, scope, account_key, cooldown_until)
VALUES ($1, $2, $3, $4)
ON CONFLICT (platform, scope, account_key) DO UPDATE SET
    cooldown_until = GREATEST(credential_cooldowns.cooldown_until, EXCLUDED.cooldown_until);

-- name: NextQuotaReset :one
-- Earliest time any active credential for platform/scope becomes available
-- again, considering both primary quota exhaustion and account cooldowns.
SELECT available_at::timestamptz FROM (
    SELECT GREATEST(
        CASE WHEN q.requests_remaining <= 0 AND q.resets_at > now() THEN q.resets_at END,
        CASE WHEN cd.cooldown_until > now() THEN cd.cooldown_until END
    ) AS available_at
    FROM credentials c
    LEFT JOIN credential_quotas q ON q.credential_id = c.id AND q.scope = sqlc.arg(scope)
    LEFT JOIN credential_cooldowns cd
           ON cd.platform = c.platform
          AND cd.scope = sqlc.arg(scope)
          AND cd.account_key = COALESCE(NULLIF(lower(btrim(c.last_test_result->>'identity')), ''), 'cred:' || c.id::text)
    WHERE c.platform = sqlc.arg(platform)
      AND c.status = 'active'
      AND c.deleted_at IS NULL
) t
WHERE available_at IS NOT NULL
ORDER BY available_at
LIMIT 1;

