package secretmessage

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/joshiatharva93/psstmsg/pkg/secretmessage/actions"
	"github.com/joshiatharva93/psstmsg/pkg/secretslack"
	"github.com/slack-go/slack"
	"go.uber.org/zap"
)

// readSecret takes the secret out of the store (read-once) and returns the message to
// show the reader: the secret itself, or a notice saying why it can't be shown.
func readSecret(ctl *PublicController, ctx context.Context, secretID string) slack.Message {
	// Fetch and delete in one step, so a secret can only ever be read once.
	// Expired secrets are removed by Redis TTL and look the same as already-read ones.
	secret, err := ctl.store.TakeSecret(ctx, hash(secretID))
	if errors.Is(err, ErrNotFound) {
		return secretslack.InfoMessage(":question: Secret not found", "This secret has already been read or has expired.", true)
	}
	if err != nil {
		ctl.logger.Error("error retrieving secret from store", zap.Error(err))
		return secretslack.ErrorMessage(":x: Sorry, an error occurred", "Couldn't retrieve the secret. Please try again.", false)
	}
	ctl.count(EventSecretRead, "")
	plaintext, err := decrypt(secret.Value, secretID)
	if err != nil {
		ctl.logger.Error("error decrypting secret", zap.Error(err))
		return secretslack.ErrorMessage(":x: Sorry, an error occurred", "Couldn't decrypt the secret.", false)
	}
	return revealedMessage(plaintext, ctl.GetShutdownNotice())
}

// CallbackReadSecret handles the Read button on envelopes posted in the legacy
// attachment format (before Block Kit): the secret ID is in the callback ID, and the
// reply goes in the HTTP response.
func CallbackReadSecret(ctl *PublicController, c *gin.Context, i slack.InteractionCallback) {
	secretID := strings.TrimPrefix(i.CallbackID, actions.ReadMessage+":")
	c.JSON(http.StatusOK, readSecret(ctl, c.Request.Context(), secretID))
}

// CallbackDeleteSecret handles the legacy Delete button on a revealed secret.
func CallbackDeleteSecret(ctl *PublicController, c *gin.Context, i slack.InteractionCallback) {
	c.JSON(http.StatusOK, slack.Message{Msg: slack.Msg{DeleteOriginal: true}})
}

// HandleBlockActions handles Block Kit buttons. Slack ignores a message in the HTTP
// reply to these, so replies go to the response_url and the request is acked with 200.
func HandleBlockActions(ctl *PublicController, c *gin.Context, i slack.InteractionCallback) {
	if len(i.ActionCallback.BlockActions) == 0 {
		c.Status(http.StatusOK)
		return
	}
	ctx := c.Request.Context()
	a := i.ActionCallback.BlockActions[0]
	var msg slack.Message
	switch a.ActionID {
	case actions.ReadSecretAction:
		msg = readSecret(ctl, ctx, a.Value)
	case actions.DeleteSecretAction:
		msg = slack.Message{Msg: slack.Msg{DeleteOriginal: true}}
	default:
		ctl.logger.Warn("unknown block action", zap.String("actionID", a.ActionID))
		c.Status(http.StatusOK)
		return
	}
	if err := ctl.slackService.DeliverViaResponseURL(ctx, i.ResponseURL, msg); err != nil {
		ctl.logger.Error("error replying to block action", zap.String("actionID", a.ActionID), zap.Error(err))
	}
	c.Status(http.StatusOK)
}

func CallbackViewSubmission(ctl *PublicController, c *gin.Context, i slack.InteractionCallback) {

	secretTextVal := i.View.State.Values["secret_text_input"]["secret_text_input"].Value
	datePickerVal := i.View.State.Values["expiry_date_input"]["expiry_date_input"].SelectedDate

	var opts []SecretOption
	if datePickerVal != "" {
		dateParsed, err := time.Parse("2006-01-02", datePickerVal)
		if err != nil {
			respondWithViewErrors(c, map[string]string{"expiry_date_input": "That date isn't valid. Pick a date from the calendar."})
			return
		}
		// The picked date is inclusive: the secret lives until the end of that day (UTC).
		// Without this, picking today would expire the secret immediately.
		expiry := dateParsed.Add(24*time.Hour - time.Second)
		if !expiry.After(time.Now()) {
			respondWithViewErrors(c, map[string]string{"expiry_date_input": "Pick today or a later date."})
			return
		}
		opts = append(opts, WithExpiryDate(expiry))
	}

	err := PrepareAndSendSecretEnvelope(ctl, c, i.Team.ID, secretTextVal, i.User.Name, i.View.PrivateMetadata, opts...)
	if err != nil {
		ctl.logger.Error("error preparing and sending secret envelope", zap.Error(err), zap.String("teamID", i.Team.ID), zap.String("userName", i.User.Name))
		respondWithViewErrors(c, map[string]string{"secret_text_input": "Sorry, something went wrong sending your secret. Please try again."})
		return
	}
	c.Data(http.StatusOK, gin.MIMEPlain, nil)
}

// respondWithViewErrors keeps the modal open and shows each message under its input block.
func respondWithViewErrors(c *gin.Context, errs map[string]string) {
	c.JSON(http.StatusOK, slack.NewErrorsViewSubmissionResponse(errs))
}
