package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-gonic/gin"
)

func registerAlipayRoutes(apiRouter *gin.RouterGroup, anonymousRequestBodyLimit gin.HandlerFunc) {
	// Public Alipay callbacks (no auth)
	apiRouter.POST("/alipay/notify", anonymousRequestBodyLimit, controller.AlipayNotify)
	apiRouter.GET("/alipay/return", controller.AlipayReturn)

	// User wallet top-up routes
	apiRouter.POST("/user/alipay/amount", middleware.DisableCache(), middleware.UserAuth(), controller.RequestAlipayAmount)
	apiRouter.POST("/user/alipay/pay", middleware.DisableCache(), middleware.UserAuth(), middleware.CriticalRateLimit(), controller.RequestAlipayPay)

	// Subscription payment route
	apiRouter.POST("/subscription/alipay/pay", middleware.UserAuth(), middleware.CriticalRateLimit(), controller.SubscriptionRequestAlipayPay)
}
