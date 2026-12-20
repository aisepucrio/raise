package credential

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"raise/internal/credential/sqlc"
	"raise/internal/jobkit"
	"raise/internal/platform"
)

const credCacheTTL = 45 * time.Second

type credCacheKey struct {
	id         int64
	keyVersion int32
}

type credCacheEntry struct {
	cred      platform.Credential
	expiresAt time.Time
}

// Pool leases credentials to jobs. It implements platform.Leaser.
//
// Selection happens in SQL (most remaining quota wins, ties broken randomly)
// without row locks, so many workers can lease concurrently; quota counts are
// optimistic and corrected by the values platforms report from API responses.
// Decrypted credentials are cached in memory for a short TTL keyed by
// (id, encryption_key_version) while Postgres remains authoritative for
// active status, quotas and cooldowns.
type Pool struct {
	q    *sqlc.Queries
	keys *Keyring
	now  func() time.Time

	mu    sync.RWMutex
	cache map[credCacheKey]credCacheEntry
}

func NewPool(pool *pgxpool.Pool, keys *Keyring) *Pool {
	return &Pool{
		q:     sqlc.New(pool),
		keys:  keys,
		now:   time.Now,
		cache: map[credCacheKey]credCacheEntry{},
	}
}

func (p *Pool) decryptCached(row sqlc.Credential) (platform.Credential, error) {
	key := credCacheKey{id: row.ID, keyVersion: row.EncryptionKeyVersion}
	now := p.now()

	p.mu.RLock()
	entry, ok := p.cache[key]
	p.mu.RUnlock()
	if ok && now.Before(entry.expiresAt) {
		return entry.cred, nil
	}

	cred, err := decrypt(p.keys, row)
	if err != nil {
		return platform.Credential{}, err
	}
	p.mu.Lock()
	for k, e := range p.cache {
		if !now.Before(e.expiresAt) {
			delete(p.cache, k)
		}
	}
	p.cache[key] = credCacheEntry{cred: cred, expiresAt: now.Add(credCacheTTL)}
	p.mu.Unlock()
	return cred, nil
}

// Evict removes all cached entries for the given credential ID.
func (p *Pool) Evict(id int64) {
	p.mu.Lock()
	for k := range p.cache {
		if k.id == id {
			delete(p.cache, k)
		}
	}
	p.mu.Unlock()
}

func (p *Pool) Lease(ctx context.Context, pid platform.ID, scope string) (platform.Lease, error) {
	row, err := p.q.PickCredential(ctx, sqlc.PickCredentialParams{Platform: string(pid), Scope: scope})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, p.unavailable(ctx, pid, scope)
	}
	if err != nil {
		return nil, err
	}
	if err := p.q.ConsumeQuota(ctx, sqlc.ConsumeQuotaParams{CredentialID: row.ID, Scope: scope}); err != nil {
		return nil, err
	}
	cred, err := p.decryptCached(row)
	if err != nil {
		return nil, err
	}
	return &lease{pool: p, q: p.q, cred: cred, scope: scope, accountKey: accountKeyFor(row)}, nil
}

func (p *Pool) Candidates(ctx context.Context, pid platform.ID) ([]int64, error) {
	return p.q.ListActiveCredentialIDs(ctx, string(pid))
}

func (p *Pool) LeaseID(ctx context.Context, pid platform.ID, scope string, id int64) (platform.Lease, error) {
	row, err := p.q.GetActiveCredential(ctx, sqlc.GetActiveCredentialParams{ID: id, Platform: string(pid)})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w: credential %d of platform %s is invalid or deleted", jobkit.ErrNoCredential, id, pid)
	}
	if err != nil {
		return nil, err
	}
	reset, err := p.q.ExhaustedUntil(ctx, sqlc.ExhaustedUntilParams{CredentialID: id, Scope: scope})
	switch {
	case err == nil:
		return nil, &jobkit.RateLimitedError{Platform: string(pid), ResetAt: reset}
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, err
	}
	if err := p.q.ConsumeQuota(ctx, sqlc.ConsumeQuotaParams{CredentialID: id, Scope: scope}); err != nil {
		return nil, err
	}
	cred, err := p.decryptCached(row)
	if err != nil {
		return nil, err
	}
	return &lease{pool: p, q: p.q, cred: cred, scope: scope, accountKey: accountKeyFor(row)}, nil
}

// unavailable explains why no credential could be leased: either all are
// exhausted/cooled down until a known time, or there are none at all. If a
// cooldown or quota window expired between PickCredential and NextQuotaReset,
// we snooze briefly instead of falsely returning ErrNoCredential.
func (p *Pool) unavailable(ctx context.Context, pid platform.ID, scope string) error {
	reset, err := p.q.NextQuotaReset(ctx, sqlc.NextQuotaResetParams{Platform: string(pid), Scope: scope})
	if err == nil {
		return &jobkit.RateLimitedError{Platform: string(pid), ResetAt: reset}
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	active, err := p.q.ListActiveCredentialIDs(ctx, string(pid))
	if err != nil {
		return err
	}
	if len(active) > 0 {
		return &jobkit.RateLimitedError{Platform: string(pid), ResetAt: p.now().Add(time.Second), Exact: true}
	}
	return fmt.Errorf("%w for platform %s", jobkit.ErrNoCredential, pid)
}

func accountKeyFor(row sqlc.Credential) string {
	if len(row.LastTestResult) > 0 {
		var res struct {
			Identity string `json:"identity"`
		}
		if json.Unmarshal(row.LastTestResult, &res) == nil {
			if id := strings.ToLower(strings.TrimSpace(res.Identity)); id != "" {
				return id
			}
		}
	}
	return "cred:" + strconv.FormatInt(row.ID, 10)
}

type lease struct {
	pool       *Pool
	q          *sqlc.Queries
	cred       platform.Credential
	scope      string
	accountKey string
}

func (l *lease) Credential() platform.Credential { return l.cred }

func (l *lease) Report(ctx context.Context, q platform.Quota) error {
	return l.q.UpsertQuota(ctx, sqlc.UpsertQuotaParams{
		CredentialID:      l.cred.ID,
		Scope:             q.Scope,
		RequestLimit:      int32(q.RequestLimit),
		RequestsRemaining: int32(q.RequestsRemaining),
		ResetsAt:          q.ResetsAt,
	})
}

func (l *lease) Cooldown(ctx context.Context, until time.Time) error {
	return l.q.UpsertCooldown(ctx, sqlc.UpsertCooldownParams{
		Platform:      string(l.cred.Platform),
		Scope:         l.scope,
		AccountKey:    l.accountKey,
		CooldownUntil: until,
	})
}

func (l *lease) Invalidate(ctx context.Context, reason string) error {
	l.pool.Evict(l.cred.ID)
	return l.q.MarkCredentialInvalid(ctx, sqlc.MarkCredentialInvalidParams{ID: l.cred.ID, Reason: reason})
}
