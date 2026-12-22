package secretmessage

import (
	"net/http"
	"os"
	"time"

	ginzap "github.com/gin-contrib/zap"
	"github.com/gin-gonic/gin"
	"github.com/joshiatharva93/psstmsg/pkg/secretslack"
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"
	"go.uber.org/zap"
)

type PublicController struct {
	store        Store
	config       Config
	logger       *zap.Logger
	slackService *secretslack.SlackService
}

func NewController(config Config, store Store, logger *zap.Logger) *PublicController {
	if logger == nil {
		logger = zap.Must(zap.NewProduction())
	}

	slackService := secretslack.NewSlackService().
		WithHTTPClient(
			&http.Client{
				Timeout: 5 * time.Second},
		).
		WithLogger(logger)

	return &PublicController{
		store:        store,
		config:       config,
		logger:       logger,
		slackService: slackService,
	}
}

func (ctl *PublicController) ConfigureRoutes() *gin.Engine {

	r := gin.New()
	r.Use(ginzap.Ginzap(ctl.logger, time.RFC3339, true))
	r.Use(ginzap.RecoveryWithZap(ctl.logger, true))

	r.Use(otelgin.Middleware(os.Getenv("HOSTNAME")))

	r.GET("/health", ctl.HandleHealth)

	r.GET("/auth/slack", ctl.HandleOauthBegin)
	r.GET("/auth/slack/callback", ctl.HandleOauthCallback)

	// Signature validation required
	r.POST("/slash", ctl.ValidateSignature(), ctl.HandleSlash)
	r.POST("/interactive", ctl.ValidateSignature(), ctl.HandleInteractive)

	// Web notes API for psstmsg.com (browser-encrypted; see notes_store.go)
	notes := r.Group("/api/notes", ctl.NotesCORS())
	notes.OPTIONS("", func(*gin.Context) {})
	notes.OPTIONS("/:id", func(*gin.Context) {})
	notes.OPTIONS("/:id/open", func(*gin.Context) {})
	notes.POST("", ctl.HandleCreateNote)
	notes.GET("/:id", ctl.HandleNoteInfo)
	notes.POST("/:id/open", ctl.HandleOpenNote)

	return r
}
