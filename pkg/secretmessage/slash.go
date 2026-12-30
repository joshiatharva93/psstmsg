package secretmessage

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"crypto/rand"

	"github.com/gin-gonic/gin"
	"github.com/joshiatharva93/psstmsg/pkg/secretmessage/actions"
	"github.com/joshiatharva93/psstmsg/pkg/secretslack"
	"github.com/slack-go/slack"
	"go.uber.org/zap"
)

// PrepareAndSendSecretEnvelope encrypts the secret, stores in db, and sends the 'envelope' back to slack
func PrepareAndSendSecretEnvelope(ctl *PublicController, c *gin.Context, teamID string, secretText string, UserName string, ResponseUrl string, options ...SecretOption) error {
	hc := c.Request.Context()

	secretID := rand.Text()

	secretEncrypted, encryptErr := encrypt(secretText, secretID)

	if encryptErr != nil {

		ctl.logger.Error("error encrypting secret", zap.Error(encryptErr))
		return encryptErr
	}
	sec := NewSecret(hash(secretID), secretEncrypted, options...)
	if storeErr := ctl.store.SaveSecret(hc, sec); storeErr != nil {
		ctl.logger.Error("error storing secret", zap.Error(storeErr))
		return storeErr
	}
	ctl.count(EventSecretSent, teamID)

	footerMsg := fmt.Sprintf("One read only · Expires <!date^%d^{date_pretty}|%s> · <%s/slack|Psst>", sec.ExpiresAt.Unix(), sec.ExpiresAt.Format("2006-01-02 15:04 MST"), ctl.config.SiteURL)
	if notice := ctl.GetShutdownNotice(); notice != "" {
		footerMsg = fmt.Sprintf("%s\n%s", footerMsg, notice)
	}

	secretResponse := slack.Message{
		Msg: slack.Msg{
			ResponseType: slack.ResponseTypeInChannel,
			Attachments: []slack.Attachment{{
				Title:      fmt.Sprintf("%v sent a secret message", UserName),
				Fallback:   fmt.Sprintf("%v sent a secret message", UserName),
				CallbackID: fmt.Sprintf("%s:%v", actions.ReadMessage, secretID),
				Color:      secretslack.ColorBrand,
				Footer:     footerMsg,
				Actions: []slack.AttachmentAction{{
					Name:  "readMessage",
					Text:  ":envelope: Read message",
					Type:  "button",
					Value: "readMessage",
				}},
			}},
		},
	}

	sendMessageErr := ctl.slackService.SendResponseUrlMessage(hc, ResponseUrl, secretResponse)
	if sendMessageErr != nil {
		ctl.logger.Error("error sending secret to slack", zap.Error(sendMessageErr))
		return sendMessageErr
	}

	return nil

}

// PromptCreateSecretModal encrypts the secret, stores in db, and sends the 'envelope' back to slack
func PromptCreateSecretModal(ctl *PublicController, c *gin.Context, s slack.SlashCommand) error {

	datePicker := slack.NewDatePickerBlockElement("expiry_date_input")
	datePicker.InitialDate = time.Now().AddDate(0, 0, 7).Format("2006-01-02")

	textInput := slack.NewPlainTextInputBlockElement(slack.NewTextBlockObject("plain_text", "Enter your secret...", false, false), "secret_text_input")
	textInput.Multiline = true
	modalRequest := slack.ModalViewRequest{
		Type:            slack.VTModal,
		Title:           slack.NewTextBlockObject("plain_text", "Send a Secret", false, false),
		Close:           slack.NewTextBlockObject("plain_text", "Cancel", false, false),
		Submit:          slack.NewTextBlockObject("plain_text", "Send", false, false),
		PrivateMetadata: s.ResponseURL,
		Blocks: func() slack.Blocks {
			var blocks []slack.Block
			if notice := ctl.GetShutdownNotice(); notice != "" {
				blocks = append(blocks, slack.NewContextBlock(
					"shutdown_notice",
					slack.NewTextBlockObject("mrkdwn", notice, false, false),
				))
			}
			blocks = append(blocks,
				slack.NewInputBlock(
					"secret_text_input",
					slack.NewTextBlockObject("plain_text", "Secret Text", false, false),
					slack.NewTextBlockObject("plain_text", "Max 10,000 characters", false, false),
					textInput,
				),
				slack.NewInputBlock(
					"expiry_date_input",
					slack.NewTextBlockObject("plain_text", "Secret Expiry", false, false),
					slack.NewTextBlockObject("plain_text", "Expiry date is limited to a maximum of 30 days from today", false, false),
					datePicker,
				),
			)
			return slack.Blocks{BlockSet: blocks}
		}(),
	}

	team, getTeamErr := ctl.store.GetTeam(c.Request.Context(), s.TeamID)
	if getTeamErr != nil {
		ctl.logger.Error("error getting team for slash command", zap.Error(getTeamErr), zap.String("teamID", s.TeamID))
		return getTeamErr
	}

	api := ctl.slackService.GetSlackClient(team.AccessToken)

	_, err := api.OpenView(s.TriggerID, modalRequest)

	if err != nil {
		ctl.logger.Error("error opening modal for slash command", zap.Error(err), zap.String("teamID", s.TeamID), zap.String("triggerID", s.TriggerID))
		return err
	}

	return nil
}

// SlashSecret is the main entrypoint for the slash command /secret
func SlashSecret(ctl *PublicController, c *gin.Context, s slack.SlashCommand) {
	var err error
	switch {
	case strings.TrimSpace(s.Text) == "":
		// If user provided no text, prompt them with modal
		err = PromptCreateSecretModal(ctl, c, s)
	default:
		// If user provided text inline, do the old behaviour
		err = PrepareAndSendSecretEnvelope(ctl, c, s.TeamID, s.Text, s.UserName, s.ResponseURL)
	}
	if errors.Is(err, ErrNotFound) {
		// The form needs the workspace's token; without an install, ask them to (re)install.
		c.Data(http.StatusOK, gin.MIMEPlain, nil)
		SendReinstallMessage(ctl, c, s)
		return
	}
	if err != nil {
		ctl.logger.Error("error processing slash command", zap.Error(err))
		res, code := ctl.slackService.NewSlackErrorResponse(
			":x: Sorry, an error occurred",
			"An error occurred",
			false,
			"create_secret_error")
		c.Data(code, gin.MIMEJSON, res)
		c.Abort()
		return
	}
	// Send empty Ack to Slack if we got here without errors
	c.Data(http.StatusOK, gin.MIMEPlain, nil)

	if AppReinstallNeeded(ctl, c, s) {
		SendReinstallMessage(ctl, c, s)
	}
}

func AppReinstallNeeded(ctl *PublicController, c *gin.Context, s slack.SlashCommand) bool {
	team, err := ctl.store.GetTeam(c.Request.Context(), s.TeamID)
	if err != nil || team.AccessToken == "" {
		ctl.logger.Warn("App reinstall needed", zap.String("teamID", s.TeamID), zap.Error(err))
		return true
	}
	return false
}

func SendReinstallMessage(ctl *PublicController, c *gin.Context, s slack.SlashCommand) {
	responseEphemeral := slack.Message{
		Msg: slack.Msg{
			ResponseType: slack.ResponseTypeEphemeral,
			Text:         fmt.Sprintf(":wave: Hey, Psst needs to be (re)installed in this workspace to keep working. <%v/auth/slack|Please click here to install it>", ctl.config.AppURL),
		},
	}
	sendMessageEphemeralErr := ctl.slackService.SendResponseUrlMessage(c.Request.Context(), s.ResponseURL, responseEphemeral)
	if sendMessageEphemeralErr != nil {
		ctl.logger.Error("error sending ephemeral reinstall message", zap.Error(sendMessageEphemeralErr), zap.String("teamID", s.TeamID))
	}
}
