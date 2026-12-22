package main

import (
	"context"
	"fmt"

	"strconv"
	"strings"
	"time"

	"os"

	"github.com/gin-gonic/gin"
	"github.com/joshiatharva93/psstmsg/pkg/secretmessage"

	"go.uber.org/zap"

	"golang.org/x/oauth2"
)

var (
	defaultPort                 int64 = 8080
	defaultSiteURL                    = "https://psstmsg.com"
	slackSigningSecretConfigKey       = "slackSigningSecret"
	slackClientIDConfigKey            = "slackClientID"
	slackClientSecretConfigKey        = "slackClientSecret"
	slackCallbackURLConfigKey         = "slackCallbackURL"
	appURLConfigKey                   = "appURL"
	redisURLConfigKey                 = "redisURL"
	tokenEncryptionKeyConfigKey       = "tokenEncryptionKey"

	configMap = map[string]string{
		slackSigningSecretConfigKey: os.Getenv("SLACK_SIGNING_SECRET"),
		slackClientIDConfigKey:      os.Getenv("SLACK_CLIENT_ID"),
		slackClientSecretConfigKey:  os.Getenv("SLACK_CLIENT_SECRET"),
		slackCallbackURLConfigKey:   os.Getenv("SLACK_CALLBACK_URL"),
		appURLConfigKey:             os.Getenv("APP_URL"),
		redisURLConfigKey:           os.Getenv("REDIS_URL"),
		tokenEncryptionKeyConfigKey: os.Getenv("TOKEN_ENCRYPTION_KEY"),
	}
)

func resolvePort() int64 {

	portString := os.Getenv("PORT")
	if portString == "" {
		return defaultPort
	}
	port64, err := strconv.ParseInt(portString, 10, 64)
	if err != nil {
		return defaultPort
	}
	return port64
}

func resolveSiteURL() string {
	if u := strings.TrimRight(os.Getenv("SITE_URL"), "/"); u != "" {
		return u
	}
	return defaultSiteURL
}

func main() {

	var logger *zap.Logger
	switch {
	case os.Getenv("APP_ENV") == "development":
		logger = zap.Must(zap.NewDevelopment())
		gin.SetMode(gin.DebugMode)
	default:
		gin.SetMode(gin.ReleaseMode)
		logger = zap.Must(zap.NewProduction())
	}

	tp, err := secretmessage.InitTracer(secretmessage.ServiceName)
	if err != nil {
		logger.Fatal(err.Error())
	}
	defer func() {
		logger.Sync()
		if err := tp.Shutdown(context.Background()); err != nil {
			logger.Error("error shutting down trace provider", zap.Error(err))
		}
	}()

	for k, v := range configMap {
		if v == "" {
			logger.Fatal("error initializing config", zap.String("key", k), zap.String("value", v))
		}
	}

	conf := secretmessage.Config{
		Port:            resolvePort(),
		SlackToken:      "",
		SigningSecret:   configMap[slackSigningSecretConfigKey],
		AppURL:          configMap[appURLConfigKey],
		RedisURL:        configMap[redisURLConfigKey],
		SiteURL:         resolveSiteURL(),
		ShutdownNotice:  os.Getenv("SHUTDOWN_NOTICE"),
		SurveyLink:      os.Getenv("SURVEY_LINK"),
		NotifyTeamID:    os.Getenv("NOTIFY_TEAM_ID"),
		NotifyChannelID: os.Getenv("NOTIFY_CHANNEL_ID"),
		OauthConfig: &oauth2.Config{
			ClientID:     configMap[slackClientIDConfigKey],
			ClientSecret: configMap[slackClientSecretConfigKey],
			RedirectURL:  configMap[slackCallbackURLConfigKey],
			Scopes:       []string{"chat:write", "commands"},
			Endpoint: oauth2.Endpoint{
				AuthURL:  "https://slack.com/oauth/v2/authorize",
				TokenURL: "https://slack.com/api/oauth.v2.access",
			},
		},
	}

	redisClient, err := secretmessage.NewRedisClient(conf.RedisURL)
	if err != nil {
		logger.Fatal("error configuring redis", zap.Error(err))
	}
	defer redisClient.Close()
	tokenKey, err := secretmessage.ParseTokenKey(configMap[tokenEncryptionKeyConfigKey])
	if err != nil {
		logger.Fatal("invalid TOKEN_ENCRYPTION_KEY", zap.Error(err))
	}
	store, err := secretmessage.NewRedisStore(redisClient, tokenKey)
	if err != nil {
		logger.Fatal("error configuring store", zap.Error(err))
	}

	pingCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := store.Ping(pingCtx); err != nil {
		logger.Fatal("error connecting to redis", zap.Error(err))
	}

	controller := secretmessage.NewController(
		conf,
		store,
		logger,
	)

	r := controller.ConfigureRoutes()
	logger.Sugar().Infof("Booted and listening on port %v", conf.Port)

	r.Run(fmt.Sprintf("0.0.0.0:%v", conf.Port))
}
