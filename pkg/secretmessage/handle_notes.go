package secretmessage

import (
	"crypto/rand"
	"encoding/base32"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

const (
	// A note holds at most ~10,000 characters of text; this bounds its base64url ciphertext.
	maxNoteCiphertextLen = 60000
	notesBodyLimit       = 64 << 10

	noteCreateLimit = 30 // per IP per hour
	noteOpenLimit   = 120
)

var (
	noteTTLs = map[string]time.Duration{
		"1h": time.Hour,
		"1d": 24 * time.Hour,
		"7d": 7 * 24 * time.Hour,
	}
	defaultNoteTTL = "7d"

	// base64url without padding: a 32-byte verifier is 43 characters.
	verifierRE   = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	ciphertextRE = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	noteIDRE     = regexp.MustCompile(`^[a-z2-7]{26}$`)
)

type createNoteRequest struct {
	// ID is derived in the browser from the link's key (HKDF), so the link carries the
	// key alone. Pages from before that change send no ID and get a random one.
	ID         string `json:"id"`
	Ciphertext string `json:"ciphertext"`
	Verifier   string `json:"verifier"`
	Password   bool   `json:"password"`
	Expires    string `json:"expires"`
}

type openNoteRequest struct {
	Verifier string `json:"verifier"`
}

func newNoteID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
}

// clientIP prefers Fly's proxy header, which Fly sets itself, over X-Forwarded-For.
func clientIP(c *gin.Context) string {
	if ip := c.GetHeader("Fly-Client-IP"); ip != "" {
		return ip
	}
	return c.ClientIP()
}

// rateLimited answers 429 and returns true when the caller is over limit. If the store
// can't be reached it lets the request through; the request itself will then fail.
func (ctl *PublicController) rateLimited(c *gin.Context, action string, limit int) bool {
	ok, err := ctl.store.Allow(c.Request.Context(), action+":"+clientIP(c), limit, time.Hour)
	if err != nil {
		ctl.logger.Warn("rate limit check failed", zap.Error(err))
		return false
	}
	if !ok {
		c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "Too many requests. Try again later."})
		return true
	}
	return false
}

// NotesCORS lets the static site (SITE_URL) call the notes API from the browser.
func (ctl *PublicController) NotesCORS() gin.HandlerFunc {
	return func(c *gin.Context) {
		if origin := c.GetHeader("Origin"); origin != "" && origin == ctl.config.SiteURL {
			h := c.Writer.Header()
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Content-Type")
			h.Set("Access-Control-Max-Age", "86400")
			h.Add("Vary", "Origin")
		}
		c.Header("Cache-Control", "no-store")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, notesBodyLimit)
		c.Next()
	}
}

func (ctl *PublicController) HandleCreateNote(c *gin.Context) {
	if ctl.rateLimited(c, "note-create", noteCreateLimit) {
		return
	}
	var req createNoteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request."})
		return
	}
	if req.Expires == "" {
		req.Expires = defaultNoteTTL
	}
	ttl, ok := noteTTLs[req.Expires]
	if !ok || !verifierRE.MatchString(req.Verifier) || len(req.Ciphertext) > maxNoteCiphertextLen || !ciphertextRE.MatchString(req.Ciphertext) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request."})
		return
	}
	if req.ID == "" {
		req.ID = newNoteID()
	} else if !noteIDRE.MatchString(req.ID) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request."})
		return
	}
	n := &Note{ID: req.ID, Ciphertext: req.Ciphertext, Verifier: req.Verifier, Password: req.Password, ExpiresAt: time.Now().Add(ttl)}
	if err := ctl.store.SaveNote(c.Request.Context(), n); errors.Is(err, ErrNoteExists) {
		c.JSON(http.StatusConflict, gin.H{"error": "Couldn't save the note. Please try again."})
		return
	} else if err != nil {
		ctl.logger.Error("error saving note", zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Couldn't save the note. Please try again."})
		return
	}
	ctl.count(EventNoteCreated, "")
	c.JSON(http.StatusCreated, gin.H{"id": n.ID, "expires_at": n.ExpiresAt.UTC().Format(time.RFC3339)})
}

func (ctl *PublicController) HandleNoteInfo(c *gin.Context) {
	id := c.Param("id")
	if !noteIDRE.MatchString(id) {
		c.JSON(http.StatusNotFound, gin.H{"error": "not_found"})
		return
	}
	pw, err := ctl.store.NoteNeedsPassword(c.Request.Context(), id)
	if errors.Is(err, ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "not_found"})
		return
	}
	if err != nil {
		ctl.logger.Error("error reading note info", zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Something went wrong. Please try again."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"password": pw})
}

func (ctl *PublicController) HandleOpenNote(c *gin.Context) {
	if ctl.rateLimited(c, "note-open", noteOpenLimit) {
		return
	}
	id := c.Param("id")
	var req openNoteRequest
	if !noteIDRE.MatchString(id) {
		c.JSON(http.StatusNotFound, gin.H{"error": "not_found"})
		return
	}
	if err := c.ShouldBindJSON(&req); err != nil || !verifierRE.MatchString(req.Verifier) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request."})
		return
	}
	ct, failures, err := ctl.store.OpenNote(c.Request.Context(), id, req.Verifier)
	switch {
	case errors.Is(err, ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "not_found"})
	case errors.Is(err, ErrWrongVerifier):
		left := NoteMaxFailures - failures
		if left < 0 {
			left = 0
		}
		c.JSON(http.StatusForbidden, gin.H{"error": "wrong_password", "attempts_left": left})
	case err != nil:
		ctl.logger.Error("error opening note", zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Something went wrong. Please try again."})
	default:
		ctl.count(EventNoteOpened, "")
		c.JSON(http.StatusOK, gin.H{"ciphertext": ct})
	}
}
