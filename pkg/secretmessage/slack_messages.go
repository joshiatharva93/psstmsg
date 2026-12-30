package secretmessage

import (
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/joshiatharva93/psstmsg/pkg/secretmessage/actions"
	"github.com/joshiatharva93/psstmsg/pkg/secretslack"
	"github.com/slack-go/slack"
)

// Slack messages use Block Kit laid out inside one colored attachment, which keeps the
// brand-colored bar that plain top-level blocks can't have.

// maxSectionText is Slack's limit for the text of one section block.
const maxSectionText = 3000

func coloredBlocks(fallback, color string, blocks ...slack.Block) []slack.Attachment {
	return []slack.Attachment{{
		Fallback: fallback,
		Color:    color,
		Blocks:   slack.Blocks{BlockSet: blocks},
	}}
}

func plainText(s string) *slack.TextBlockObject {
	return slack.NewTextBlockObject(slack.PlainTextType, s, false, false)
}

// envelopeMessage is what the channel sees: who sent a secret, a Read button carrying
// the secret ID (the decryption key, never stored), and the expiry.
func envelopeMessage(userName, secretID string, expiresAt time.Time, siteURL, notice string) slack.Message {
	title := fmt.Sprintf("%s sent a secret message", userName)
	footer := fmt.Sprintf("One read only · Expires <!date^%d^{date_pretty}|%s> · <%s/slack|Psst>",
		expiresAt.Unix(), expiresAt.Format("2006-01-02 15:04 MST"), siteURL)
	if notice != "" {
		footer += "\n" + notice
	}
	read := slack.NewButtonBlockElement(actions.ReadSecretAction, secretID,
		slack.NewTextBlockObject(slack.PlainTextType, ":envelope: Read message", true, false))
	return slack.Message{Msg: slack.Msg{
		ResponseType: slack.ResponseTypeInChannel,
		Attachments: coloredBlocks(title, secretslack.ColorBrand,
			slack.NewSectionBlock(slack.NewTextBlockObject(slack.MarkdownType, "*"+escapeMrkdwn(title)+"*", false, true), nil, nil),
			slack.NewActionBlock("psst_envelope_actions", read),
			slack.NewContextBlock("", slack.NewTextBlockObject(slack.MarkdownType, footer, false, false)),
		),
	}}
}

// revealedMessage is shown only to the reader. DeleteOriginal removes the envelope.
// The secret is plain text, so Slack formatting in it is shown as typed, and it is
// split across sections to stay under Slack's per-section limit.
func revealedMessage(secretText, notice string) slack.Message {
	footer := "Only you can see this. It disappears when Slack reloads, or delete it now."
	if notice != "" {
		footer += "\n" + notice
	}
	blocks := []slack.Block{slack.NewSectionBlock(slack.NewTextBlockObject(slack.MarkdownType, "*Secret message*", false, true), nil, nil)}
	for _, chunk := range splitText(secretText, maxSectionText) {
		blocks = append(blocks, slack.NewSectionBlock(plainText(chunk), nil, nil))
	}
	del := slack.NewButtonBlockElement(actions.DeleteSecretAction, "delete",
		slack.NewTextBlockObject(slack.PlainTextType, ":x: Delete message", true, false))
	del.Style = slack.StyleDanger
	blocks = append(blocks,
		slack.NewContextBlock("", slack.NewTextBlockObject(slack.MarkdownType, footer, false, false)),
		slack.NewActionBlock("psst_secret_actions", del),
	)
	return slack.Message{Msg: slack.Msg{
		DeleteOriginal: true,
		ResponseType:   slack.ResponseTypeEphemeral,
		Attachments:    coloredBlocks("Secret message", secretslack.ColorSuccess, blocks...),
	}}
}

// splitText cuts s into pieces of at most max characters, never inside a character.
func splitText(s string, max int) []string {
	var out []string
	for utf8.RuneCountInString(s) > max {
		i, n := 0, 0
		for n < max {
			_, size := utf8.DecodeRuneInString(s[i:])
			i += size
			n++
		}
		out = append(out, s[:i])
		s = s[i:]
	}
	if s != "" {
		out = append(out, s)
	}
	return out
}
