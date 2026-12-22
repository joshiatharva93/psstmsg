package secretmessage

import (
	"bytes"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/slack-go/slack"
	"go.uber.org/zap"
)

// Slack payloads are small; anything larger than this isn't from Slack.
const maxRequestBodyBytes = 1 << 20

func (ctl *PublicController) ValidateSignature() gin.HandlerFunc {
	return func(c *gin.Context) {
		if ctl.config.SkipSignatureValidation {
			ctl.logger.Warn("Signature validation is disabled. This is not recommended.")
			return
		}
		verifier, err := slack.NewSecretsVerifier(c.Request.Header, ctl.config.SigningSecret)
		if err != nil {
			// Missing or malformed signature headers, or a stale timestamp: not a valid Slack request.
			ctl.logger.Warn("rejecting request without a valid Slack signature", zap.Error(err))
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"status": "Signature not valid"})
			return
		}

		body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, maxRequestBodyBytes))
		if err != nil {
			ctl.logger.Warn("error reading request body during validateSignature", zap.Error(err))
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"status": "Error verifying secret"})
			return
		}

		c.Request.Body = io.NopCloser(bytes.NewReader(body))
		_, err = verifier.Write(body)
		if err != nil {
			ctl.logger.Error("error writing to verifier", zap.Error(err))
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"status": "Error verifying secret"})
			return
		}

		if err = verifier.Ensure(); err != nil {
			ctl.logger.Warn("signature validation failed", zap.Error(err))
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"status": "Signature not valid"})
			return
		}
		c.Next()
	}
}
