package main

import "testing"

func TestApplicationServerAddressUsesConfig(t *testing.T) {
	cfg := Config{ServerHost: "127.0.0.1", ServerPort: "8080"}
	app := &application{cfg: cfg}
	app.server = newHTTPServer(cfg, nil)
	if app.server.Addr != "127.0.0.1:8080" {
		t.Fatalf("server addr = %q, want 127.0.0.1:8080", app.server.Addr)
	}
}
