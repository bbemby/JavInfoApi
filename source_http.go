package main

import (
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

var sourceProxyState = struct {
	sync.RWMutex
	proxyURL string
}{}

func setSourceProxyURL(proxyURL string) {
	sourceProxyState.Lock()
	defer sourceProxyState.Unlock()
	sourceProxyState.proxyURL = strings.TrimSpace(proxyURL)
}

func getSourceProxyURL() string {
	sourceProxyState.RLock()
	defer sourceProxyState.RUnlock()
	return sourceProxyState.proxyURL
}

func setSourceProxyURLForTest(proxyURL string) func() {
	previous := getSourceProxyURL()
	setSourceProxyURL(proxyURL)
	return func() {
		setSourceProxyURL(previous)
	}
}

func newSourceHTTPClient(timeout time.Duration) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if proxyURL := getSourceProxyURL(); proxyURL != "" {
		parsed, err := url.Parse(proxyURL)
		if err == nil {
			transport.Proxy = http.ProxyURL(parsed)
		}
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
	}
}
