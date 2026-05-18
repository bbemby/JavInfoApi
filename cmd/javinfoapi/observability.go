package main

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"log"
	"net/http"
	"strconv"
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
			"request method=%q path=%q fingerprint=%q warnings=%q status=%d latency_ms=%d client_ip=%q request_id=%q",
			sanitizeLogField(c.Request.Method),
			sanitizeLogField(c.Request.URL.EscapedPath()),
			buildQueryFingerprint(c.Request.URL.Query()),
			strings.Join(warnings, ","),
			status,
			latency.Milliseconds(),
			sanitizeLogField(c.ClientIP()),
			sanitizeLogField(requestID),
		)
	}
}

func sanitizeLogField(value string) string {
	return strings.Trim(strconv.QuoteToASCII(value), `"`)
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
