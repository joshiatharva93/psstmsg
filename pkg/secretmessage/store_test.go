package secretmessage_test

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/joshiatharva93/psstmsg/pkg/secretmessage"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRedisStore_TakeSecretIsReadOnce(t *testing.T) {
	mr, store := newTestStore()
	defer mr.Close()
	ctx := context.Background()

	require.NoError(t, store.SaveSecret(ctx, &secretmessage.Secret{ID: "abc", Value: "cipher", ExpiresAt: time.Now().Add(time.Hour)}))

	var wins atomic.Int32
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if s, err := store.TakeSecret(ctx, "abc"); err == nil {
				assert.Equal(t, "cipher", s.Value)
				wins.Add(1)
			} else {
				assert.ErrorIs(t, err, secretmessage.ErrNotFound)
			}
		}()
	}
	wg.Wait()
	assert.EqualValues(t, 1, wins.Load(), "exactly one concurrent reader should get the secret")
}

func TestRedisStore_SaveSecretSetsTTL(t *testing.T) {
	mr, store := newTestStore()
	defer mr.Close()

	require.NoError(t, store.SaveSecret(context.Background(), &secretmessage.Secret{ID: "abc", Value: "cipher", ExpiresAt: time.Now().Add(2 * time.Hour)}))
	assert.InDelta(t, (2 * time.Hour).Seconds(), mr.TTL("psst:secret:abc").Seconds(), 5)
}

func TestRedisStore_SaveSecretRejectsPastExpiry(t *testing.T) {
	mr, store := newTestStore()
	defer mr.Close()

	err := store.SaveSecret(context.Background(), &secretmessage.Secret{ID: "abc", Value: "cipher", ExpiresAt: time.Now().Add(-time.Second)})
	assert.Error(t, err)
	assert.False(t, mr.Exists("psst:secret:abc"), "a non-positive TTL must never create a key that never expires")
}

func TestRedisStore_GetTeamNotFound(t *testing.T) {
	mr, store := newTestStore()
	defer mr.Close()

	_, err := store.GetTeam(context.Background(), "T404")
	assert.ErrorIs(t, err, secretmessage.ErrNotFound)
}

func TestRedisStore_TeamTokenEncryptedAtRest(t *testing.T) {
	mr, store := newTestStore()
	defer mr.Close()
	ctx := context.Background()

	require.NoError(t, store.SaveTeam(ctx, &secretmessage.Team{ID: "T1", AccessToken: "xoxb-secret-token", Scope: "commands", Name: "Acme"}))

	stored := mr.HGet("psst:team:T1", "access_token")
	assert.True(t, strings.HasPrefix(stored, "v1:"))
	assert.NotContains(t, stored, "xoxb-secret-token")

	team, err := store.GetTeam(ctx, "T1")
	require.NoError(t, err)
	assert.Equal(t, "xoxb-secret-token", team.AccessToken)
}

func TestRedisStore_LegacyPlaintextTokenIsReEncrypted(t *testing.T) {
	mr, store := newTestStore()
	defer mr.Close()
	ctx := context.Background()

	mr.HSet("psst:team:T1", "access_token", "xoxb-legacy", "name", "Acme")

	team, err := store.GetTeam(ctx, "T1")
	require.NoError(t, err)
	assert.Equal(t, "xoxb-legacy", team.AccessToken)

	stored := mr.HGet("psst:team:T1", "access_token")
	assert.True(t, strings.HasPrefix(stored, "v1:"), "legacy token should be encrypted on read")

	team, err = store.GetTeam(ctx, "T1")
	require.NoError(t, err)
	assert.Equal(t, "xoxb-legacy", team.AccessToken)
}

func TestRedisStore_TokenBoundToTeam(t *testing.T) {
	mr, store := newTestStore()
	defer mr.Close()
	ctx := context.Background()

	require.NoError(t, store.SaveTeam(ctx, &secretmessage.Team{ID: "T1", AccessToken: "xoxb-one"}))
	mr.HSet("psst:team:T2", "access_token", mr.HGet("psst:team:T1", "access_token"))

	_, err := store.GetTeam(ctx, "T2")
	assert.Error(t, err, "a token copied to another team must not decrypt")
}

func TestRedisStore_WrongKeyCannotDecrypt(t *testing.T) {
	mr, store := newTestStore()
	defer mr.Close()
	ctx := context.Background()
	require.NoError(t, store.SaveTeam(ctx, &secretmessage.Team{ID: "T1", AccessToken: "xoxb-one"}))

	other, err := secretmessage.NewRedisStore(redis.NewClient(&redis.Options{Addr: mr.Addr()}), []byte("ffffffffffffffffffffffffffffffff"))
	require.NoError(t, err)
	_, err = other.GetTeam(ctx, "T1")
	assert.Error(t, err)
}

func TestParseTokenKey(t *testing.T) {
	_, err := secretmessage.ParseTokenKey("not base64!")
	assert.Error(t, err)
	_, err = secretmessage.ParseTokenKey("c2hvcnQ=")
	assert.Error(t, err)
	key, err := secretmessage.ParseTokenKey("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	require.NoError(t, err)
	assert.Len(t, key, 32)
}
