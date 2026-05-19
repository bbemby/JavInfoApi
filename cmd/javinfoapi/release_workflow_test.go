package main

import (
	"os"
	"strings"
	"testing"
)

func TestDockerReleaseWorkflowPublishesStableAndAutomaticVersionTags(t *testing.T) {
	workflow, err := os.ReadFile("../../.github/workflows/docker-build.yml")
	if err != nil {
		t.Fatal(err)
	}
	text := string(workflow)
	for _, want := range []string{
		"RELEASE_VERSION: v1.2.0-beta.${{ github.run_number }}",
		"type=raw,value=stable,enable={{is_default_branch}}",
		"type=raw,value=${{ env.RELEASE_VERSION }},enable={{is_default_branch}}",
		"BUILD_VERSION=${{ env.RELEASE_VERSION }}",
		"org.opencontainers.image.version=${{ env.RELEASE_VERSION }}",
		"platforms: linux/amd64,linux/arm64",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("docker workflow missing %q:\n%s", want, text)
		}
	}
}

func TestDockerfileAcceptsBuildVersionArgument(t *testing.T) {
	dockerfile, err := os.ReadFile("../../Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	text := string(dockerfile)
	for _, want := range []string{
		"ARG BUILD_VERSION=dev",
		"-X main.buildVersion=${BUILD_VERSION}",
		"org.opencontainers.image.version=${BUILD_VERSION}",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("Dockerfile missing %q:\n%s", want, text)
		}
	}
}
