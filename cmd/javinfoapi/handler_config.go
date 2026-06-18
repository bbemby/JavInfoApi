package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type runtimeConfigPatch struct {
	ProxyURL    string  `json:"proxy_url"`
	CFSolverURL *string `json:"cf_solver_url"`
}

func updateRuntimeConfig(c *gin.Context) {
	var patch runtimeConfigPatch
	if err := c.ShouldBindJSON(&patch); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	setSourceProxyURL(patch.ProxyURL)
	if patch.CFSolverURL != nil {
		setSourceCFSolverURL(*patch.CFSolverURL)
	}
	// The solver's browser binds proxy + solver URL at session-create time, so any
	// runtime change to either must rebuild the session.
	cfSolverSession.reset()
	c.JSON(http.StatusOK, gin.H{
		"success":       true,
		"proxy_url":     getSourceProxyURL(),
		"cf_solver_url": getSourceCFSolverURL(),
	})
}
