package secretmessage

import (
	"context"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

// Web notes (psstmsg.com) are encrypted in the browser. The server stores only the
// ciphertext and a verifier, a value derived from the same key as the encryption key. The
// key itself (and any password) never reaches the server: it lives in the link's
// #fragment. A note is opened, and deleted, only by someone who presents the verifier,
// so knowing a note's ID alone can neither read nor destroy it.
const noteKeyPrefix = "psst:note:"

// NoteMaxFailures is how many wrong verifiers (wrong passwords) a note tolerates before
// it is deleted, to stop online password guessing.
const NoteMaxFailures = 5

var (
	// ErrWrongVerifier means the note exists but the key or password was wrong.
	ErrWrongVerifier = errors.New("wrong key or password")
	// ErrNoteExists means a note with that ID is already stored; SaveNote never overwrites.
	ErrNoteExists = errors.New("note already exists")
)

type Note struct {
	ID         string
	Ciphertext string
	Verifier   string
	Password   bool
	ExpiresAt  time.Time
}

// openNoteScript returns {0} if the note is missing, {1, failures} on a wrong verifier
// (deleting the note once failures reach ARGV[2]), or {2, ciphertext} after deleting it.
var openNoteScript = redis.NewScript(`
local v = redis.call('HGET', KEYS[1], 'v')
if not v then return {0} end
if v ~= ARGV[1] then
  local f = redis.call('HINCRBY', KEYS[1], 'f', 1)
  if f >= tonumber(ARGV[2]) then redis.call('DEL', KEYS[1]) end
  return {1, f}
end
local c = redis.call('HGET', KEYS[1], 'c')
redis.call('DEL', KEYS[1])
return {2, c}
`)

func (r *RedisStore) SaveNote(ctx context.Context, n *Note) error {
	ttl := time.Until(n.ExpiresAt)
	if ttl <= 0 {
		return errors.New("note expiry must be in the future")
	}
	pw := "0"
	if n.Password {
		pw = "1"
	}
	ok, err := saveNoteScript.Run(ctx, r.client, []string{noteKeyPrefix + n.ID},
		n.Ciphertext, n.Verifier, pw, int64(ttl/time.Millisecond)).Int64()
	if err != nil {
		return err
	}
	if ok == 0 {
		return ErrNoteExists
	}
	return nil
}

// saveNoteScript stores a note only if its ID is free, with a TTL in milliseconds.
// Browsers derive the ID from the link's key, so an existing ID is never replaced.
var saveNoteScript = redis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 1 then return 0 end
redis.call('HSET', KEYS[1], 'c', ARGV[1], 'v', ARGV[2], 'p', ARGV[3])
redis.call('PEXPIRE', KEYS[1], ARGV[4])
return 1
`)

// NoteNeedsPassword reports whether a note exists and whether it was sealed with a password.
func (r *RedisStore) NoteNeedsPassword(ctx context.Context, id string) (bool, error) {
	v, err := r.client.HGet(ctx, noteKeyPrefix+id, "p").Result()
	if errors.Is(err, redis.Nil) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, err
	}
	return v == "1", nil
}

// OpenNote atomically checks the verifier and returns and deletes the ciphertext.
// On a wrong verifier it returns ErrWrongVerifier and the failures so far.
func (r *RedisStore) OpenNote(ctx context.Context, id, verifier string) (ciphertext string, failures int, err error) {
	res, err := openNoteScript.Run(ctx, r.client, []string{noteKeyPrefix + id}, verifier, NoteMaxFailures).Slice()
	if err != nil {
		return "", 0, err
	}
	switch res[0].(int64) {
	case 0:
		return "", 0, ErrNotFound
	case 1:
		return "", int(res[1].(int64)), ErrWrongVerifier
	default:
		s, _ := res[1].(string)
		return s, 0, nil
	}
}

// Allow counts one hit against key in a fixed window and reports whether it is within limit.
func (r *RedisStore) Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, error) {
	n, err := allowScript.Run(ctx, r.client, []string{"psst:rl:" + key}, int(window.Seconds())).Int64()
	if err != nil {
		return false, err
	}
	return n <= int64(limit), nil
}

// allowScript increments a counter and starts its window on the first hit.
var allowScript = redis.NewScript(`
local n = redis.call('INCR', KEYS[1])
if n == 1 then redis.call('EXPIRE', KEYS[1], ARGV[1]) end
return n
`)
