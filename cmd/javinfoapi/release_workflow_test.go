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
		"${IMAGE_NAME}:stable",
		"${IMAGE_NAME}:${RELEASE_VERSION}",
		"BUILD_VERSION=${{ env.RELEASE_VERSION }}",
		"org.opencontainers.image.version=${{ env.RELEASE_VERSION }}",
		"runner: ubuntu-24.04-arm",
		"platform: linux/arm64",
		"docker buildx imagetools create",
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
