package secretmessage

import (
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"golang.org/x/net/context"
)

func (ctl *PublicController) HandleOauthCallback(c *gin.Context) {
	hc := c.Request.Context()

	stateQuery := c.Query("state")
	stateCookie, err := c.Cookie("state")
	if err != nil {
		ctl.logger.Error("error retrieving state cookie from request", zap.Error(err), zap.String("stateQuery", stateQuery))
		c.Redirect(302, ctl.config.SiteURL+"/error")
		return
	}
	if stateCookie != stateQuery {
		ctl.logger.Error("error validating state cookie with state query param", zap.String("stateCookie", stateCookie), zap.String("stateQuery", stateQuery))
		c.Redirect(302, ctl.config.SiteURL+"/error")
		return
	}
	token, err := ctl.config.OauthConfig.Exchange(context.Background(), c.Query("code"))
	if err != nil {
		ctl.logger.Error("error retrieving initial oauth token", zap.Error(err))
		c.Redirect(302, ctl.config.SiteURL+"/error")
		return
	}
	teamMap, ok := token.Extra("team").(map[string]interface{})
	if !ok {
		ctl.logger.Error("oauth response missing team")
		c.Redirect(302, ctl.config.SiteURL+"/error")
		return
	}

	teamID, ok := teamMap["id"].(string)
	if !ok || teamID == "" {
		ctl.logger.Error("oauth response missing teamID")
		c.Redirect(302, ctl.config.SiteURL+"/error")
		return
	}

	teamName, ok := teamMap["name"].(string)
	if !ok || teamName == "" {
		ctl.logger.Error("oauth response missing teamName")
		c.Redirect(302, ctl.config.SiteURL+"/error")
		return
	}

	scope, ok := token.Extra("scope").(string)
	if !ok || scope == "" {
		ctl.logger.Error("oauth response missing scope")
		c.Redirect(302, ctl.config.SiteURL+"/error")
		return
	}

	existed, existsErr := ctl.store.TeamExists(hc, teamID)
	if existsErr != nil {
		ctl.logger.Warn("error checking whether team existed", zap.Error(existsErr), zap.String("teamID", teamID))
	}

	updateTeamErr := ctl.store.SaveTeam(hc, &Team{ID: teamID, AccessToken: token.AccessToken, Scope: scope, Name: teamName})
	if updateTeamErr != nil {
		ctl.logger.Error("error saving team", zap.Error(updateTeamErr), zap.String("teamID", teamID))
		c.Redirect(302, ctl.config.SiteURL+"/error")
		return
	}

	if existed {
		ctl.count(EventReinstall, "")
	} else {
		ctl.count(EventInstall, "")
	}
	ctl.logger.Info("workspace installed", zap.String("teamID", teamID), zap.Bool("reinstall", existed))
	go ctl.notifyInstall(teamID, teamName, existed)
	c.Redirect(302, ctl.config.SiteURL+"/success")
}
