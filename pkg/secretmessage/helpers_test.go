package secretmessage_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/alicebob/miniredis/v2"
	"github.com/joshiatharva93/psstmsg/pkg/secretmessage"
	"github.com/redis/go-redis/v9"
	"github.com/slack-go/slack"
)

func doHttpRequest(r http.Handler, body io.Reader, headers map[string]string, method, path string) *httptest.ResponseRecorder {
	req, _ := http.NewRequest(method, path, body)
	for h, v := range headers {
		req.Header.Add(h, v)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// newTestStore starts an in-memory Redis and returns it with a store backed by it.
// Close the miniredis to simulate the store being unavailable.
func newTestStore() (*miniredis.Miniredis, *secretmessage.RedisStore) {
	mr, err := miniredis.Run()
	if err != nil {
		panic(err)
	}
	client := redis.NewClient(&redis.Options{Addr: mr.Addr(), MaxRetries: -1})
	store, err := secretmessage.NewRedisStore(client, testTokenKey)
	if err != nil {
		panic(err)
	}
	return mr, store
}

// testTokenKey is a fixed 32-byte key for encrypting team tokens in tests.
var testTokenKey = []byte("0123456789abcdef0123456789abcdef")

type OauthToken struct {
	AccessToken string `json:"access_token"`
	Scope       string `json:"scope"`
	Team        struct {
		Name string `json:"name"`
		ID   string `json:"id"`
	} `json:"team"`
}

// secretKeys lists stored Slack secrets, ignoring usage counters and other keys.
func secretKeys(mr *miniredis.Miniredis) []string {
	var out []string
	for _, k := range mr.Keys() {
		if strings.HasPrefix(k, "psst:secret:") {
			out = append(out, k)
		}
	}
	return out
}

// messageText returns everything a Slack message shows (attachments and blocks) as
// JSON, for substring checks that don't depend on the exact block layout.
func messageText(msg slack.Message) string {
	b, _ := json.Marshal(msg)
	return string(b)
}
