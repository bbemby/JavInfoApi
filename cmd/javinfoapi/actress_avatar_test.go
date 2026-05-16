package main

import (
	"strings"
	"testing"
)

func TestEffectiveActressImageSQLUsesOverrideOnlyWhenOriginalMissing(t *testing.T) {
	got := effectiveActressImageSQL("a", "override")
	want := "COALESCE(NULLIF(BTRIM(a.image_url), ''), override.image_url)"
	if got != want {
		t.Fatalf("sql = %q, want %q", got, want)
	}
}

func TestActressAvatarOverrideJoinSQLOnlyUsesEnabledRows(t *testing.T) {
	got := actressAvatarOverrideJoinSQL("a", "override")
	for _, want := range []string{
		"LEFT JOIN actress_avatar_overrides override",
		"override.actress_id = a.id",
		"override.enabled",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("join sql = %q, want to contain %q", got, want)
		}
	}
}
