package secretmessage_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/joshiatharva93/psstmsg/pkg/secretmessage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testVerifier  = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQ" // 43 chars, base64url
	wrongVerifier = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
)

func notesRouter(t *testing.T) (http.Handler, func() []string) {
	t.Helper()
	mr, store := newTestStore()
	t.Cleanup(mr.Close)
	ctl := secretmessage.NewController(secretmessage.Config{SiteURL: "https://psstmsg.com"}, store, nil)
	return ctl.ConfigureRoutes(), mr.Keys
}

func jsonReq(r http.Handler, method, path, body string, headers ...string) (int, map[string]any, http.Header) {
	h := map[string]string{"Content-Type": "application/json"}
	for i := 0; i+1 < len(headers); i += 2 {
		h[headers[i]] = headers[i+1]
	}
	w := doHttpRequest(r, strings.NewReader(body), h, method, path)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out, w.Header()
}

func createNote(t *testing.T, r http.Handler, password bool, expires string) string {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"ciphertext": "c2VjcmV0LWNpcGhlcnRleHQ", "verifier": testVerifier, "password": password, "expires": expires})
	code, out, _ := jsonReq(r, "POST", "/api/notes", string(body))
	require.Equal(t, http.StatusCreated, code, out)
	return out["id"].(string)
}

func TestNotes_CreateInfoOpenOnce(t *testing.T) {
	r, _ := notesRouter(t)
	id := createNote(t, r, false, "1h")
	assert.Regexp(t, `^[a-z2-7]{26}$`, id)

	code, out, _ := jsonReq(r, "GET", "/api/notes/"+id, "")
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, false, out["password"])

	code, out, _ = jsonReq(r, "POST", "/api/notes/"+id+"/open", `{"verifier":"`+testVerifier+`"}`)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "c2VjcmV0LWNpcGhlcnRleHQ", out["ciphertext"])

	code, _, _ = jsonReq(r, "POST", "/api/notes/"+id+"/open", `{"verifier":"`+testVerifier+`"}`)
	assert.Equal(t, http.StatusNotFound, code)
	code, _, _ = jsonReq(r, "GET", "/api/notes/"+id, "")
	assert.Equal(t, http.StatusNotFound, code)
}

func TestNotes_WrongVerifierKeepsNoteUntilLimit(t *testing.T) {
	r, keys := notesRouter(t)
	id := createNote(t, r, true, "7d")

	code, out, _ := jsonReq(r, "GET", "/api/notes/"+id, "")
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, true, out["password"])

	for i := 1; i < secretmessage.NoteMaxFailures; i++ {
		code, out, _ = jsonReq(r, "POST", "/api/notes/"+id+"/open", `{"verifier":"`+wrongVerifier+`"}`)
		assert.Equal(t, http.StatusForbidden, code)
		assert.EqualValues(t, secretmessage.NoteMaxFailures-i, out["attempts_left"])
	}
	// The right password still works before the limit.
	code, _, _ = jsonReq(r, "POST", "/api/notes/"+id+"/open", `{"verifier":"`+testVerifier+`"}`)
	assert.Equal(t, http.StatusOK, code)

	// A fresh note is deleted after too many wrong guesses.
	id = createNote(t, r, true, "7d")
	for i := 0; i < secretmessage.NoteMaxFailures; i++ {
		jsonReq(r, "POST", "/api/notes/"+id+"/open", `{"verifier":"`+wrongVerifier+`"}`)
	}
	code, _, _ = jsonReq(r, "POST", "/api/notes/"+id+"/open", `{"verifier":"`+testVerifier+`"}`)
	assert.Equal(t, http.StatusNotFound, code)
	for _, k := range keys() {
		assert.False(t, strings.HasPrefix(k, "psst:note:"), "note should be gone: %s", k)
	}
}

func TestNotes_ExpiryIsSet(t *testing.T) {
	mr, store := newTestStore()
	defer mr.Close()
	r := secretmessage.NewController(secretmessage.Config{SiteURL: "https://psstmsg.com"}, store, nil).ConfigureRoutes()
	id := createNote(t, r, false, "1d")
	assert.InDelta(t, (24 * time.Hour).Seconds(), mr.TTL("psst:note:"+id).Seconds(), 5)
	mr.FastForward(25 * time.Hour)
	code, _, _ := jsonReq(r, "GET", "/api/notes/"+id, "")
	assert.Equal(t, http.StatusNotFound, code)
}

func TestNotes_RejectsBadInput(t *testing.T) {
	r, keys := notesRouter(t)
	for name, body := range map[string]string{
		"bad expiry":         `{"ciphertext":"abc","verifier":"` + testVerifier + `","expires":"30d"}`,
		"short verifier":     `{"ciphertext":"abc","verifier":"abc"}`,
		"empty ciphertext":   `{"ciphertext":"","verifier":"` + testVerifier + `"}`,
		"non-base64url text": `{"ciphertext":"plain text!","verifier":"` + testVerifier + `"}`,
		"too long":           `{"ciphertext":"` + strings.Repeat("a", 60001) + `","verifier":"` + testVerifier + `"}`,
		"not json":           `nope`,
		"bad id":             `{"id":"NOT-AN-ID","ciphertext":"abc","verifier":"` + testVerifier + `"}`,
	} {
		code, _, _ := jsonReq(r, "POST", "/api/notes", body)
		assert.Equal(t, http.StatusBadRequest, code, name)
	}
	code, _, _ := jsonReq(r, "GET", "/api/notes/NOT-AN-ID", "")
	assert.Equal(t, http.StatusNotFound, code)
	for _, k := range keys() {
		assert.False(t, strings.HasPrefix(k, "psst:note:"))
	}
}

func TestNotes_ClientIDIsUsedAndNeverOverwritten(t *testing.T) {
	r, _ := notesRouter(t)
	id := strings.Repeat("a", 26)
	body := `{"id":"` + id + `","ciphertext":"Zmlyc3Q","verifier":"` + testVerifier + `"}`
	code, out, _ := jsonReq(r, "POST", "/api/notes", body)
	require.Equal(t, http.StatusCreated, code, out)
	assert.Equal(t, id, out["id"])

	code, _, _ = jsonReq(r, "POST", "/api/notes", `{"id":"`+id+`","ciphertext":"c2Vjb25k","verifier":"`+wrongVerifier+`"}`)
	assert.Equal(t, http.StatusConflict, code)

	code, out, _ = jsonReq(r, "POST", "/api/notes/"+id+"/open", `{"verifier":"`+testVerifier+`"}`)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, "Zmlyc3Q", out["ciphertext"])
}

func TestNotes_CORSOnlyForSite(t *testing.T) {
	r, _ := notesRouter(t)
	code, _, h := jsonReq(r, "OPTIONS", "/api/notes", "", "Origin", "https://psstmsg.com", "Access-Control-Request-Method", "POST")
	assert.Equal(t, http.StatusNoContent, code)
	assert.Equal(t, "https://psstmsg.com", h.Get("Access-Control-Allow-Origin"))

	_, _, h = jsonReq(r, "OPTIONS", "/api/notes", "", "Origin", "https://evil.example")
	assert.Empty(t, h.Get("Access-Control-Allow-Origin"))
}

func TestNotes_RateLimitsCreatesPerIP(t *testing.T) {
	r, _ := notesRouter(t)
	body := `{"ciphertext":"abc","verifier":"` + testVerifier + `"}`
	for i := 0; i < 30; i++ {
		code, _, _ := jsonReq(r, "POST", "/api/notes", body, "Fly-Client-IP", "203.0.113.7")
		require.Equal(t, http.StatusCreated, code)
	}
	code, _, _ := jsonReq(r, "POST", "/api/notes", body, "Fly-Client-IP", "203.0.113.7")
	assert.Equal(t, http.StatusTooManyRequests, code)
	code, _, _ = jsonReq(r, "POST", "/api/notes", body, "Fly-Client-IP", "203.0.113.8")
	assert.Equal(t, http.StatusCreated, code, "other IPs are unaffected")
}

func TestRedisStore_OpenNoteIsReadOnce(t *testing.T) {
	mr, store := newTestStore()
	defer mr.Close()
	ctx := context.Background()
	require.NoError(t, store.SaveNote(ctx, &secretmessage.Note{ID: "n1", Ciphertext: "ct", Verifier: testVerifier, ExpiresAt: time.Now().Add(time.Hour)}))

	var wins atomic.Int32
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ct, _, err := store.OpenNote(ctx, "n1", testVerifier); err == nil {
				assert.Equal(t, "ct", ct)
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	assert.EqualValues(t, 1, wins.Load())
}

func TestNotes_UsageCountersHoldCountsOnly(t *testing.T) {
	mr, store := newTestStore()
	defer mr.Close()
	r := secretmessage.NewController(secretmessage.Config{SiteURL: "https://psstmsg.com"}, store, nil).ConfigureRoutes()
	id := createNote(t, r, false, "1h")
	code, _, _ := jsonReq(r, "POST", "/api/notes/"+id+"/open", `{"verifier":"`+testVerifier+`"}`)
	require.Equal(t, http.StatusOK, code)

	day := "psst:stats:" + time.Now().UTC().Format("2006-01-02")
	assert.Equal(t, "1", mr.HGet(day, "note_created"))
	assert.Equal(t, "1", mr.HGet(day, "note_opened"))
	fields, err := mr.HKeys(day)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"note_created", "note_opened"}, fields)
	assert.Greater(t, mr.TTL(day), 300*24*time.Hour)

	require.NoError(t, store.Count(context.Background(), "secret_sent", "T123"))
	assert.Equal(t, "1", mr.HGet("psst:usage:"+time.Now().UTC().Format("2006-01"), "T123"))
}
