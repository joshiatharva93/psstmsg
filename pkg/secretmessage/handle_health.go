package secretmessage

import (
	"net/http"
	"os"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func (ctl *PublicController) HandleHealth(c *gin.Context) {
	version, ok := os.LookupEnv("NF_DEPLOYMENT_SHA")
	if !ok {
		version = "dev"
	}
	if err := ctl.store.Ping(c.Request.Context()); err != nil {
		ctl.logger.Error("error pinging store", zap.Error(err))
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"status": "DOWN", "sha": version})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "UP", "sha": version})
}
