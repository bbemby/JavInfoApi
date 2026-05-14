package main

import "testing"

func TestRunCLICommandIgnoresUnknownCommand(t *testing.T) {
	if runCLICommand([]string{"javinfoapi"}) {
		t.Fatal("runCLICommand handled empty command")
	}
	if runCLICommand([]string{"javinfoapi", "serve"}) {
		t.Fatal("runCLICommand handled unknown command")
	}
}
