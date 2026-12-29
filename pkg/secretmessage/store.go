package secretmessage

import (
	"context"
	"crypto/cipher"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/redis/go-redis/v9/maintnotifications"
)

// ErrNotFound is returned when a secret or team does not exist (or a secret has expired).
var ErrNotFound = errors.New("not found")

// Store persists secrets and installed workspaces.
type Store interface {
	// SaveSecret stores the encrypted secret until s.ExpiresAt.
	SaveSecret(ctx context.Context, s *Secret) error
	// TakeSecret atomically returns and deletes a secret, so it can only be read once.
	TakeSecret(ctx context.Context, id string) (*Secret, error)
	// SaveTeam creates or updates an installed workspace.
	SaveTeam(ctx context.Context, t *Team) error
	GetTeam(ctx context.Context, id string) (*Team, error)
	// TeamExists reports whether a workspace has installed psst before.
	TeamExists(ctx context.Context, id string) (bool, error)
	// CountTeams returns the number of installed workspaces.
	CountTeams(ctx context.Context) (int, error)
	Ping(ctx context.Context) error

	// Web notes (see notes_store.go).
	SaveNote(ctx context.Context, n *Note) error
	NoteNeedsPassword(ctx context.Context, id string) (bool, error)
	OpenNote(ctx context.Context, id, verifier string) (ciphertext string, failures int, err error)
	// Count adds to the usage counters (see stats.go).
	Count(ctx context.Context, event, teamID string) error
	// Allow is a fixed-window rate limit: true while key has been hit at most limit times.
	Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, error)
}

const (
	secretKeyPrefix = "psst:secret:"
	teamKeyPrefix   = "psst:team:"
)

// RedisStore keeps secrets as plain keys with a TTL (Redis removes them on expiry)
// and teams as hashes with no TTL. Team access tokens are encrypted with tokenKey.
type RedisStore struct {
	client    *redis.Client
	tokenAEAD cipher.AEAD
}

// NewRedisStore needs the 32-byte key used to encrypt workspace tokens (see ParseTokenKey).
func NewRedisStore(client *redis.Client, tokenKey []byte) (*RedisStore, error) {
	aead, err := newTokenAEAD(tokenKey)
	if err != nil {
		return nil, err
	}
	return &RedisStore{client: client, tokenAEAD: aead}, nil
}

// NewRedisClient builds a client from a redis:// or rediss:// URL (e.g. Upstash).
func NewRedisClient(redisURL string) (*redis.Client, error) {
	opts, err := redis.ParseURL(redisURL)
	if err != nil {
		return nil, fmt.Errorf("parsing redis url: %w", err)
	}
	// Upstash doesn't support CLIENT SETINFO / MAINT_NOTIFICATIONS; skip them on connect.
	opts.DisableIdentity = true
	opts.MaintNotificationsConfig = &maintnotifications.Config{Mode: maintnotifications.ModeDisabled}
	opts.PoolSize = 10
	return redis.NewClient(opts), nil
}

func (r *RedisStore) SaveSecret(ctx context.Context, s *Secret) error {
	ttl := time.Until(s.ExpiresAt)
	// A zero TTL would make the key persist forever in Redis, so refuse it.
	if ttl <= 0 {
		return errors.New("secret expiry must be in the future")
	}
	return r.client.Set(ctx, secretKeyPrefix+s.ID, s.Value, ttl).Err()
}

func (r *RedisStore) TakeSecret(ctx context.Context, id string) (*Secret, error) {
	val, err := r.client.GetDel(ctx, secretKeyPrefix+id).Result()
	if errors.Is(err, redis.Nil) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &Secret{ID: id, Value: val}, nil
}

func (r *RedisStore) SaveTeam(ctx context.Context, t *Team) error {
	key := teamKeyPrefix + t.ID
	now := time.Now().UTC().Format(time.RFC3339)
	sealed, err := sealToken(r.tokenAEAD, t.ID, t.AccessToken)
	if err != nil {
		return fmt.Errorf("encrypting team token: %w", err)
	}
	_, err = r.client.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.HSet(ctx, key,
			"access_token", sealed,
			"scope", t.Scope,
			"name", t.Name,
			"updated_at", now,
		)
		p.HSetNX(ctx, key, "created_at", now)
		return nil
	})
	return err
}

func (r *RedisStore) GetTeam(ctx context.Context, id string) (*Team, error) {
	m, err := r.client.HGetAll(ctx, teamKeyPrefix+id).Result()
	if err != nil {
		return nil, err
	}
	if len(m) == 0 {
		return nil, ErrNotFound
	}
	token, legacy, err := openToken(r.tokenAEAD, id, m["access_token"])
	if err != nil {
		return nil, err
	}
	if legacy {
		// Stored before tokens were encrypted: encrypt it now. Best effort; the next read retries.
		if sealed, sealErr := sealToken(r.tokenAEAD, id, token); sealErr == nil {
			r.client.HSet(ctx, teamKeyPrefix+id, "access_token", sealed)
		}
	}
	t := &Team{ID: id, AccessToken: token, Scope: m["scope"], Name: m["name"]}
	t.CreatedAt, _ = time.Parse(time.RFC3339, m["created_at"])
	t.UpdatedAt, _ = time.Parse(time.RFC3339, m["updated_at"])
	return t, nil
}

func (r *RedisStore) TeamExists(ctx context.Context, id string) (bool, error) {
	n, err := r.client.Exists(ctx, teamKeyPrefix+id).Result()
	return n > 0, err
}

func (r *RedisStore) CountTeams(ctx context.Context) (int, error) {
	count := 0
	iter := r.client.Scan(ctx, 0, teamKeyPrefix+"*", 100).Iterator()
	for iter.Next(ctx) {
		count++
	}
	return count, iter.Err()
}

func (r *RedisStore) Ping(ctx context.Context) error {
	return r.client.Ping(ctx).Err()
}
