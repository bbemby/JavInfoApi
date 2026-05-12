package main

import (
	"github.com/gin-gonic/gin"
	"net/http/pprof"
)

func registerPprofRoutes(r gin.IRouter, adminToken string) {
	group := r.Group("/debug/pprof")
	group.Use(supplementAdminMiddleware(adminToken))
	group.GET("/", gin.WrapF(pprof.Index))
	group.GET("/cmdline", gin.WrapF(pprof.Cmdline))
	group.GET("/profile", gin.WrapF(pprof.Profile))
	group.POST("/symbol", gin.WrapF(pprof.Symbol))
	group.GET("/symbol", gin.WrapF(pprof.Symbol))
	group.GET("/trace", gin.WrapF(pprof.Trace))
	group.GET("/:profile", gin.WrapF(pprof.Index))
}
