package secretmessage

import (
	"golang.org/x/oauth2"
)

type Config struct {
	SkipSignatureValidation bool
	Port                    int64
	SlackToken              string
	SigningSecret           string
	AppURL                  string
	OauthConfig             *oauth2.Config
	RedisURL                string
	SiteURL                 string
	ShutdownNotice          string
	SurveyLink              string
	// NotifyTeamID and NotifyChannelID, when both set, name a workspace where psst is
	// installed and a channel there; psst posts to it whenever a workspace installs.
	NotifyTeamID    string
	NotifyChannelID string
}
