package secretmessage

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/slack-go/slack"
	"go.uber.org/zap"
)

// marketplaceMinInstalls is how many active workspaces the Slack Marketplace asks for.
const marketplaceMinInstalls = 10

// notifyInstall posts to the owner's channel (NOTIFY_TEAM_ID / NOTIFY_CHANNEL_ID) that a
// workspace installed psst, using psst's own bot token in the owner's workspace. It runs
// after the OAuth redirect has been sent, and failures are only logged.
func (ctl *PublicController) notifyInstall(teamID, teamName string, reinstall bool) {
	if ctl.config.NotifyTeamID == "" || ctl.config.NotifyChannelID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	owner, err := ctl.store.GetTeam(ctx, ctl.config.NotifyTeamID)
	if err != nil {
		ctl.logger.Warn("install notification: can't load the notify workspace", zap.Error(err))
		return
	}

	var text string
	if reinstall {
		text = fmt.Sprintf(":arrows_counterclockwise: *%s* reinstalled Psst (`%s`).", escapeMrkdwn(teamName), teamID)
	} else {
		text = fmt.Sprintf(":tada: New workspace: *%s* installed Psst (`%s`).", escapeMrkdwn(teamName), teamID)
		if total, err := ctl.store.CountTeams(ctx); err == nil {
			text += fmt.Sprintf(" That makes *%d* in total", total)
			if total < marketplaceMinInstalls {
				text += fmt.Sprintf(", %d to go for the Slack Marketplace.", marketplaceMinInstalls-total)
			} else {
				text += "."
			}
		}
	}

	api := ctl.slackService.GetSlackClient(owner.AccessToken)
	if _, _, err := api.PostMessageContext(ctx, ctl.config.NotifyChannelID, slack.MsgOptionText(text, false)); err != nil {
		ctl.logger.Warn("install notification: posting failed", zap.Error(err))
	}
}

// escapeMrkdwn escapes the characters Slack treats as control characters in message text,
// since workspace names come from whoever installs.
func escapeMrkdwn(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}
