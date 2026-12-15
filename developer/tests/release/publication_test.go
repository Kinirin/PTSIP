package release_test

import (
	"strings"
	"testing"
)

func TestPublicationConsumesOnlyVerifiedBuildArtifactWithTrustedPublishing(t *testing.T) {
	text := releaseWorkflowText(t)
	for _, required := range []string{
		"actions/upload-artifact@v7",
		"actions/download-artifact@v8",
		"needs: [prepare, build]",
		"environment: pypi",
		"id-token: write",
		"packages-dir: pypi-dist/",
		"release-tool-any",
		"pypa/gh-action-pypi-publish@release/v1",
	} {
		if !strings.Contains(text, required) {
			t.Fatalf("publication handoff missing %q", required)
		}
	}
}
