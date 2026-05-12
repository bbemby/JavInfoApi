package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type runtimeConfigPatch struct {
	ProxyURL string `json:"proxy_url"`
}

func updateRuntimeConfig(c *gin.Context) {
	var patch runtimeConfigPatch
	if err := c.ShouldBindJSON(&patch); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	setSourceProxyURL(patch.ProxyURL)
	c.JSON(http.StatusOK, gin.H{
		"success":   true,
		"proxy_url": getSourceProxyURL(),
	})
}
