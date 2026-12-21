package secretmessage_test

import (
	"io"
	"net/http"
	"net/http/httptest"

	"github.com/alicebob/miniredis/v2"
	"github.com/joshiatharva93/psstmsg/pkg/secretmessage"
	"github.com/redis/go-redis/v9"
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
	return mr, secretmessage.NewRedisStore(client)
}

type OauthToken struct {
	AccessToken string `json:"access_token"`
	Scope       string `json:"scope"`
	Team        struct {
		Name string `json:"name"`
		ID   string `json:"id"`
	} `json:"team"`
}
