package main

import (
	"context"
	"testing"
)

func TestApplicationWaitForSupplementWorkersNilSafe(t *testing.T) {
	app := &application{}
	if !app.WaitForSupplementWorkers(context.Background()) {
		t.Fatal("nil worker group should be considered stopped")
	}
}

func TestApplicationServerAddressUsesConfig(t *testing.T) {
	cfg := Config{ServerHost: "127.0.0.1", ServerPort: "18080"}
	app := &application{cfg: cfg}
	app.server = newHTTPServer(cfg, nil)
	if app.server.Addr != "127.0.0.1:18080" {
		t.Fatalf("server addr = %q, want 127.0.0.1:18080", app.server.Addr)
	}
}
