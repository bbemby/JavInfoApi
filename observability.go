package main

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"log"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

const requestIDHeader = "X-Request-ID"

const queryWarningHeader = "X-Query-Warning"

var requestIDCounter uint64

func requestObservabilityMiddleware(slowLogThreshold time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		requestID := strings.TrimSpace(c.GetHeader(requestIDHeader))
		if requestID == "" {
			requestID = newRequestID()
		}
		c.Header(requestIDHeader, requestID)
		c.Set("request_id", requestID)

		start := time.Now()
		c.Next()
		latency := time.Since(start)
		status := c.Writer.Status()
		warnings := queryWarnings(c)
		apiMetrics.Record(c.Request.Method, c.FullPath(), status, latency, warnings)

		if !shouldLogRequest(status, latency, slowLogThreshold) {
			return
		}

		log.Printf(
			"request method=%s path=%s fingerprint=%q warnings=%q status=%d latency_ms=%d client_ip=%s request_id=%s",
			c.Request.Method,
			c.Request.URL.Path,
			buildQueryFingerprint(c.Request.URL.Query()),
			strings.Join(warnings, ","),
			status,
			latency.Milliseconds(),
			c.ClientIP(),
			requestID,
		)
	}
}

func addQueryWarning(c *gin.Context, warning string) {
	warning = strings.TrimSpace(warning)
	if warning == "" {
		return
	}
	existing := queryWarnings(c)
	for _, item := range existing {
		if item == warning {
			return
		}
	}
	warnings := append(existing, warning)
	c.Set("query_warnings", warnings)
	c.Header(queryWarningHeader, strings.Join(warnings, ", "))
}

func queryWarnings(c *gin.Context) []string {
	if c == nil {
		return nil
	}
	raw, ok := c.Get("query_warnings")
	if !ok {
		return nil
	}
	warnings, _ := raw.([]string)
	return warnings
}

func shouldLogRequest(status int, latency, slowLogThreshold time.Duration) bool {
	if status >= http.StatusInternalServerError {
		return true
	}
	if slowLogThreshold <= 0 {
		return true
	}
	return latency >= slowLogThreshold
}

func newRequestID() string {
	counter := atomic.AddUint64(&requestIDCounter, 1)
	return fmt.Sprintf("%d-%06d", time.Now().UTC().UnixNano(), counter%1000000)
}
