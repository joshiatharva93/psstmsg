package secretmessage

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/joshiatharva93/psstmsg/pkg/secretmessage/actions"
	"github.com/slack-go/slack"
	"go.uber.org/zap"
)

func CallbackReadSecret(ctl *PublicController, c *gin.Context, i slack.InteractionCallback) {
	hc := c.Request.Context()
	secretID := strings.ReplaceAll(i.CallbackID, fmt.Sprintf("%s:", actions.ReadMessage), "")
	// Fetch and delete in one step, so a secret can only ever be read once.
	// Expired secrets are removed by Redis TTL and look the same as already-read ones.
	secret, getSecretErr := ctl.store.TakeSecret(hc, hash(secretID))
	if getSecretErr != nil {
		ctl.logger.Error("error retrieving secret from store", zap.Error(getSecretErr), zap.String("secretID", secretID))
		var res []byte
		var code int
		if errors.Is(getSecretErr, ErrNotFound) {
			res, code = ctl.slackService.NewSlackErrorResponse(
				":question: Secret not found",
				"This Secret has already been retrieved or has expired",
				true,
				"secret_not_found")
		} else {
			res, code = ctl.slackService.NewSlackErrorResponse(
				":x: Sorry, an error occurred",
				"An error occurred attempting to retrieve secret",
				false,
				"secret_get_error")
		}
		c.Data(code, gin.MIMEJSON, res)
		return
	}

	// Decrypt the secret
	var secretDecrypted string
	var decryptionErr error
	secretDecrypted, decryptionErr = decrypt(secret.Value, secretID)
	if decryptionErr != nil {
		ctl.logger.Error("error decrypting secret", zap.Error(decryptionErr), zap.String("secretID", secretID))
		res, code := ctl.slackService.NewSlackErrorResponse(
			":x: Sorry, an error occurred",
			"An error occurred attempting to retrieve secret",
			false,
			"decrypt_error")
		c.Data(code, gin.MIMEJSON, res)
		return
	}

	response := slack.Message{
		Msg: slack.Msg{
			DeleteOriginal: true,
			ResponseType:   slack.ResponseTypeEphemeral,
			Attachments: []slack.Attachment{{
				Title:      "Secret message",
				Fallback:   "Secret message",
				Text:       secretDecrypted,
				CallbackID: fmt.Sprintf("%s:%v", actions.DeleteMessage, secretID),
				Color:      "#6D5692",
				Footer: func() string {
					footerText := "The above message is only visible to you and will disappear when your Slack client reloads. To remove it immediately, press the delete button"
					if notice := ctl.GetShutdownNotice(); notice != "" {
						return fmt.Sprintf("%s\n%s", footerText, notice)
					}
					return footerText
				}(),
				Actions: []slack.AttachmentAction{{
					Name:  "removeMessage",
					Text:  ":x: Delete message",
					Type:  "button",
					Style: "danger",
					Value: "removeMessage",
				}},
			}},
		},
	}
	responseBytes, err := json.Marshal(response)
	if err != nil {
		ctl.logger.Error("error marshalling response", zap.Error(err), zap.String("secretID", secretID))
		res, code := ctl.slackService.NewSlackErrorResponse(
			":x: Sorry, an error occurred",
			"An error occurred attempting to retrieve secret",
			false,
			"json_marshal_error")
		c.Data(code, gin.MIMEJSON, res)
		return
	}
	c.Data(http.StatusOK, gin.MIMEJSON, responseBytes)
}

func CallbackDeleteSecret(ctl *PublicController, c *gin.Context, i slack.InteractionCallback) {
	secretID := strings.ReplaceAll(i.CallbackID, fmt.Sprintf("%s:", actions.DeleteMessage), "")

	response := slack.Message{
		Msg: slack.Msg{
			DeleteOriginal: true,
		},
	}
	responseBytes, err := json.Marshal(response)
	if err != nil {
		ctl.logger.Error("error marshalling response for delete secret", zap.Error(err), zap.String("secretID", secretID))
		res, code := ctl.slackService.NewSlackErrorResponse(
			":x: Sorry, an error occurred",
			"An error occurred attempting to delete secret",
			false,
			"json_marshal_error")
		c.Data(code, gin.MIMEJSON, res)
		return
	}
	c.Data(http.StatusOK, gin.MIMEJSON, responseBytes)
}

func CallbackViewSubmission(ctl *PublicController, c *gin.Context, i slack.InteractionCallback) {

	secretTextVal := i.View.State.Values["secret_text_input"]["secret_text_input"].Value
	datePickerVal := i.View.State.Values["expiry_date_input"]["expiry_date_input"].SelectedDate

	var opts []SecretOption
	dateParsed, err := time.Parse("2006-01-02", datePickerVal)
	if err != nil {
		ctl.logger.Error("error parsing date from view submission", zap.Error(err), zap.String("datePickerVal", datePickerVal))
	} else {
		// The picked date is inclusive: the secret lives until the end of that day (UTC).
		// Without this, picking today would expire the secret immediately.
		opts = append(opts, WithExpiryDate(dateParsed.Add(24*time.Hour-time.Second)))
	}

	err = PrepareAndSendSecretEnvelope(ctl, c, secretTextVal, i.User.Name, i.View.PrivateMetadata, opts...)
	if err != nil {
		ctl.logger.Error("error preparing and sending secret envelope", zap.Error(err), zap.String("secretTextVal", secretTextVal), zap.String("teamID", i.Team.ID), zap.String("userName", i.User.Name), zap.String("privateMetadata", i.View.PrivateMetadata))
		c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"status": "Error with the stuffs"})

		return
	}
	c.Data(http.StatusOK, gin.MIMEPlain, nil)
}
