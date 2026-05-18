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

func TestRunCLICommandRecognizesGfriendsAvatarSync(t *testing.T) {
	if !isKnownCLICommand("sync-gfriends-avatars") {
		t.Fatal("sync-gfriends-avatars should be a known CLI command")
	}
}

func TestRunCLICommandRecognizesAvatarHealthVerification(t *testing.T) {
	if !isKnownCLICommand("verify-actress-avatars") {
		t.Fatal("verify-actress-avatars should be a known CLI command")
	}
}
