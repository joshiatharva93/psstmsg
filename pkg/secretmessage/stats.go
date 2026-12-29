package secretmessage

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

// Usage counters. They hold counts only: never note or secret contents, their IDs,
// user names or IP addresses. Daily totals live in psst:stats:<YYYY-MM-DD> (a hash of
// event -> count); Slack secrets sent per workspace per month live in
// psst:usage:<YYYY-MM> (a hash of team ID -> count). Both are kept for statsTTL.
const (
	statsKeyPrefix = "psst:stats:"
	usageKeyPrefix = "psst:usage:"
	statsTTL       = 400 * 24 * time.Hour

	EventNoteCreated = "note_created"
	EventNoteOpened  = "note_opened"
	EventSecretSent  = "secret_sent"
	EventSecretRead  = "secret_read"
	EventInstall     = "install"
	EventReinstall   = "reinstall"
)

// Count adds one to today's total for event and, when teamID is set, to that
// workspace's count for this month.
func (r *RedisStore) Count(ctx context.Context, event, teamID string) error {
	now := time.Now().UTC()
	day := statsKeyPrefix + now.Format("2006-01-02")
	_, err := r.client.Pipelined(ctx, func(p redis.Pipeliner) error {
		p.HIncrBy(ctx, day, event, 1)
		p.Expire(ctx, day, statsTTL)
		if teamID != "" {
			month := usageKeyPrefix + now.Format("2006-01")
			p.HIncrBy(ctx, month, teamID, 1)
			p.Expire(ctx, month, statsTTL)
		}
		return nil
	})
	return err
}

// count records an event without ever failing the request it belongs to.
func (ctl *PublicController) count(event, teamID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if err := ctl.store.Count(ctx, event, teamID); err != nil {
		ctl.logger.Warn("usage counter failed", zap.String("event", event), zap.Error(err))
	}
}
