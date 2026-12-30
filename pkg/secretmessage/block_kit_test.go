package secretmessage_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/jarcoal/httpmock"
	"github.com/joshiatharva93/psstmsg/pkg/secretmessage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	bkSlashURL = "https://hooks.slack.test/slash"
	bkClickURL = "https://hooks.slack.test/click"
)

// posts records the JSON bodies sent to one response_url, in order.
type posts struct {
	mu   sync.Mutex
	list []map[string]any
}

func (p *posts) responder() httpmock.Responder {
	return func(req *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(req.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		p.mu.Lock()
		p.list = append(p.list, m)
		p.mu.Unlock()
		return httpmock.NewStringResponse(200, "ok"), nil
	}
}

func (p *posts) all() []map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]map[string]any(nil), p.list...)
}

func asJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

// findButtonValue digs the value of the button with actionID out of a posted message.
func findButtonValue(t *testing.T, msg map[string]any, actionID string) string {
	t.Helper()
	atts, _ := msg["attachments"].([]any)
	for _, a := range atts {
		blocks, _ := a.(map[string]any)["blocks"].([]any)
		for _, b := range blocks {
			elems, _ := b.(map[string]any)["elements"].([]any)
			for _, e := range elems {
				em := e.(map[string]any)
				if em["action_id"] == actionID {
					return em["value"].(string)
				}
			}
		}
	}
	t.Fatalf("no %s button in %s", actionID, asJSON(msg))
	return ""
}

func blockActionPayload(actionID, value string) url.Values {
	p := `{"type":"block_actions","response_url":"` + bkClickURL + `","team":{"id":"T1"},"user":{"id":"U1","name":"reader"},` +
		`"actions":[{"type":"button","block_id":"b1","action_id":"` + actionID + `","value":"` + value + `"}]}`
	return url.Values{"payload": {p}}
}

func TestBlockKit_SendReadAndReadAgain(t *testing.T) {
	httpmock.Activate()
	defer httpmock.DeactivateAndReset()
	mr, store := newTestStore()
	defer mr.Close()
	require.NoError(t, store.SaveTeam(context.Background(), &secretmessage.Team{ID: "T1", AccessToken: "xoxb-1"}))
	r := secretmessage.NewController(secretmessage.Config{SkipSignatureValidation: true, SiteURL: "https://psstmsg.com"}, store, nil).ConfigureRoutes()
	form := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}

	var slashPosts, clickPosts posts
	httpmock.RegisterResponder("POST", bkSlashURL, slashPosts.responder())
	httpmock.RegisterResponder("POST", bkClickURL, clickPosts.responder())

	// 1. /psst posts a Block Kit envelope in a lime attachment.
	body := url.Values{"command": {"/psst"}, "text": {"line one\nline *two*"}, "team_id": {"T1"}, "user_name": {"alex"}, "response_url": {bkSlashURL}}
	w := doHttpRequest(r, strings.NewReader(body.Encode()), form, "POST", "/slash")
	require.Equal(t, http.StatusOK, w.Code)
	require.Len(t, slashPosts.all(), 1)
	env := slashPosts.all()[0]
	assert.Equal(t, "in_channel", env["response_type"])
	att := env["attachments"].([]any)[0].(map[string]any)
	assert.Equal(t, "#74A00F", att["color"])
	assert.Contains(t, asJSON(env), "alex sent a secret message")
	assert.Contains(t, asJSON(env), "One read only")
	secretID := findButtonValue(t, env, "psst_read_secret")
	assert.NotContains(t, asJSON(env), "line one", "the envelope must not contain the secret")

	// 2. The first click shows the secret (emerald) to the reader, then deletes the envelope.
	w = doHttpRequest(r, strings.NewReader(blockActionPayload("psst_read_secret", secretID).Encode()), form, "POST", "/interactive")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Empty(t, w.Body.String(), "block actions are acked with an empty 200")
	got := clickPosts.all()
	require.Len(t, got, 2)
	assert.Equal(t, "ephemeral", got[0]["response_type"])
	assert.Equal(t, false, got[0]["delete_original"])
	assert.Equal(t, false, got[0]["replace_original"])
	assert.Contains(t, asJSON(got[0]), `line one\nline *two*`, "secret shown as plain text, newlines kept")
	assert.Equal(t, "#1F9D6B", got[0]["attachments"].([]any)[0].(map[string]any)["color"], "a revealed secret is emerald")
	findButtonValue(t, got[0], "psst_delete_secret")
	assert.Equal(t, true, got[1]["delete_original"])
	assert.Empty(t, secretKeys(mr), "the secret is gone after one read")

	// 3. A second click gets the grey not-found notice and removes the stale envelope.
	w = doHttpRequest(r, strings.NewReader(blockActionPayload("psst_read_secret", secretID).Encode()), form, "POST", "/interactive")
	require.Equal(t, http.StatusOK, w.Code)
	got = clickPosts.all()[2:]
	require.Len(t, got, 2)
	assert.Contains(t, asJSON(got[0]), "already been read or has expired")
	assert.Equal(t, "#9097A3", got[0]["attachments"].([]any)[0].(map[string]any)["color"])
	assert.Equal(t, true, got[1]["delete_original"])
}

func TestBlockKit_DeleteButton(t *testing.T) {
	httpmock.Activate()
	defer httpmock.DeactivateAndReset()
	mr, store := newTestStore()
	defer mr.Close()
	r := secretmessage.NewController(secretmessage.Config{SkipSignatureValidation: true}, store, nil).ConfigureRoutes()
	var clickPosts posts
	httpmock.RegisterResponder("POST", bkClickURL, clickPosts.responder())

	w := doHttpRequest(r, strings.NewReader(blockActionPayload("psst_delete_secret", "delete").Encode()),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, "POST", "/interactive")
	require.Equal(t, http.StatusOK, w.Code)
	got := clickPosts.all()
	require.Len(t, got, 1)
	assert.Equal(t, true, got[0]["delete_original"])
	assert.Nil(t, got[0]["attachments"])
}
