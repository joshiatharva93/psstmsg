package secretslack

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/slack-go/slack"
	"go.uber.org/zap"
)

type SlackService struct {
	apiClients sync.Map // safe for concurrent use
	httpClient *http.Client
	logger     *zap.Logger
}

func NewSlackService() *SlackService {
	return &SlackService{
		logger: zap.Must(zap.NewProduction()),
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

func (srv *SlackService) WithHTTPClient(hc *http.Client) *SlackService {
	srv.httpClient = hc
	return srv
}

func (srv *SlackService) WithLogger(logger *zap.Logger) *SlackService {
	if logger == nil {
		logger = zap.Must(zap.NewProduction())
		srv.logger.Warn("Logger is nil, using default production logger")
	}
	srv.logger = logger
	return srv
}

func (srv *SlackService) GetSlackClient(token string) *slack.Client {
	if client, exists := srv.apiClients.Load(token); exists {
		return client.(*slack.Client)
	}

	client := slack.New(token)
	actual, _ := srv.apiClients.LoadOrStore(token, client)
	return actual.(*slack.Client)
}

// SendResponseUrlMessage sends a slack message via a response_url - It does not require a token
func (srv *SlackService) SendResponseUrlMessage(ctx context.Context, uri string, msg slack.Message) error {

	msgBytes, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, uri, bytes.NewBuffer(msgBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := srv.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		e := fmt.Sprintf("error: received status code from slack %v", resp.StatusCode)
		return errors.New(e)
	}
	return err
}

// Attachment bar colors. ColorBrand is a deeper lime than the site's #c5f04a so the
// bar stays visible on Slack's light theme as well as the dark one. Lime marks an
// unread envelope, emerald a secret that was just revealed to its reader, grey a
// secret that was already read or expired, red an error.
const (
	ColorBrand   = "#74A00F"
	ColorSuccess = "#1F9D6B"
	ColorInfo    = "#9097A3"
	ColorError   = "#E5484D"
)

// NewSlackErrorResponse Constructs a json response for an ephemeral message back to a user
func (srv *SlackService) NewSlackErrorResponse(title string, text string, deleteOriginal bool, callbackID string) ([]byte, int) {
	return srv.newEphemeralResponse(title, text, deleteOriginal, callbackID, ColorError)
}

// NewSlackInfoResponse is NewSlackErrorResponse for outcomes that aren't errors, such as
// a secret that was already read or has expired.
func (srv *SlackService) NewSlackInfoResponse(title string, text string, deleteOriginal bool, callbackID string) ([]byte, int) {
	return srv.newEphemeralResponse(title, text, deleteOriginal, callbackID, ColorInfo)
}

// NoticeMessage is a short ephemeral message (an error or an outcome) with a colored
// bar: Block Kit inside one attachment. deleteOriginal also removes the message whose
// button was clicked.
func NoticeMessage(title, text string, deleteOriginal bool, color string) slack.Message {
	body := slack.NewTextBlockObject(slack.MarkdownType, "*"+title+"*\n"+text, false, false)
	return slack.Message{
		Msg: slack.Msg{
			DeleteOriginal: deleteOriginal,
			ResponseType:   slack.ResponseTypeEphemeral,
			Attachments: []slack.Attachment{{
				Fallback: title,
				Color:    color,
				Blocks:   slack.Blocks{BlockSet: []slack.Block{slack.NewSectionBlock(body, nil, nil)}},
			}},
		},
	}
}

// ErrorMessage and InfoMessage are NoticeMessage in the error and neutral colors.
func ErrorMessage(title, text string, deleteOriginal bool) slack.Message {
	return NoticeMessage(title, text, deleteOriginal, ColorError)
}

func InfoMessage(title, text string, deleteOriginal bool) slack.Message {
	return NoticeMessage(title, text, deleteOriginal, ColorInfo)
}

// DeliverViaResponseURL sends msg the way Block Kit interactions need: to the
// response_url, not in the HTTP reply. A message that also deletes the original goes
// out as two posts, the new ephemeral message first and then the deletion, so the
// reader sees the new message before the one they clicked disappears.
func (srv *SlackService) DeliverViaResponseURL(ctx context.Context, responseURL string, msg slack.Message) error {
	deleteOriginal := msg.DeleteOriginal
	msg.DeleteOriginal = false
	msg.ReplaceOriginal = false
	if len(msg.Attachments) > 0 || len(msg.Blocks.BlockSet) > 0 || msg.Text != "" {
		if err := srv.SendResponseUrlMessage(ctx, responseURL, msg); err != nil {
			return err
		}
	}
	if deleteOriginal {
		return srv.SendResponseUrlMessage(ctx, responseURL, slack.Message{Msg: slack.Msg{DeleteOriginal: true}})
	}
	return nil
}

func (srv *SlackService) newEphemeralResponse(title string, text string, deleteOriginal bool, callbackID string, color string) ([]byte, int) {
	responseCode := http.StatusOK
	response := NoticeMessage(title, text, deleteOriginal, color)
	responseBytes, err := json.Marshal(response)
	if err != nil {
		srv.logger.Error("error marshalling json for slack error response", zap.Error(err), zap.String("callbackID", callbackID))
		responseCode = http.StatusInternalServerError
	}
	return responseBytes, responseCode
}
