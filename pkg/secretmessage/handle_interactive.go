package secretmessage

import (
	"encoding/json"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/slack-go/slack"
	"go.uber.org/zap"
)

func (ctl *PublicController) HandleInteractive(c *gin.Context) {

	var err error
	var i slack.InteractionCallback
	payload := c.PostForm("payload")
	err = json.Unmarshal([]byte(payload), &i)
	if err != nil {
		// Never log the payload: a button click carries the secret's decryption key.
		ctl.logger.Error("error parsing interaction payload", zap.Error(err))
		c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"status": "Error with the stuffs"})

		return
	}

	switch i.Type {
	case slack.InteractionTypeViewSubmission:
		CallbackViewSubmission(ctl, c, i)
	case slack.InteractionTypeBlockActions:
		HandleBlockActions(ctl, c, i)
	default:
		ctl.logger.Warn("unknown interaction type", zap.String("type", string(i.Type)))
		c.Data(http.StatusInternalServerError, gin.MIMEPlain, nil)
	}
}
