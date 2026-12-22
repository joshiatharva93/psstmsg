package secretmessage_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/joshiatharva93/psstmsg/pkg/secretmessage"
	"github.com/stretchr/testify/assert"
)

const testSigningSecret = "test-signing-secret"

func signedRouter(t *testing.T) http.Handler {
	t.Helper()
	mr, store := newTestStore()
	t.Cleanup(mr.Close)
	ctl := secretmessage.NewController(secretmessage.Config{SigningSecret: testSigningSecret}, store, nil)
	return ctl.ConfigureRoutes()
}

func slackSignature(secret, ts, body string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "v0:%s:%s", ts, body)
	return "v0=" + hex.EncodeToString(mac.Sum(nil))
}

func TestValidateSignature_MissingHeadersIs401(t *testing.T) {
	w := doHttpRequest(signedRouter(t), strings.NewReader("command=/psst"), map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, "POST", "/slash")
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestValidateSignature_WrongSignatureIs401(t *testing.T) {
	body := "command=/psst"
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	w := doHttpRequest(signedRouter(t), strings.NewReader(body), map[string]string{
		"Content-Type":              "application/x-www-form-urlencoded",
		"X-Slack-Request-Timestamp": ts,
		"X-Slack-Signature":         slackSignature("some-other-secret", ts, body),
	}, "POST", "/interactive")
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestValidateSignature_StaleTimestampIs401(t *testing.T) {
	body := "command=/psst"
	ts := strconv.FormatInt(time.Now().Add(-10*time.Minute).Unix(), 10)
	w := doHttpRequest(signedRouter(t), strings.NewReader(body), map[string]string{
		"Content-Type":              "application/x-www-form-urlencoded",
		"X-Slack-Request-Timestamp": ts,
		"X-Slack-Signature":         slackSignature(testSigningSecret, ts, body),
	}, "POST", "/slash")
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestValidateSignature_ValidSignaturePassesThrough(t *testing.T) {
	body := "command=/unknown"
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	w := doHttpRequest(signedRouter(t), strings.NewReader(body), map[string]string{
		"Content-Type":              "application/x-www-form-urlencoded",
		"X-Slack-Request-Timestamp": ts,
		"X-Slack-Signature":         slackSignature(testSigningSecret, ts, body),
	}, "POST", "/slash")
	assert.NotEqual(t, http.StatusUnauthorized, w.Code)
}
