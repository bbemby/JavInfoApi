package main

import "fmt"

const actressAvatarOverrideAlias = "avatar_override"

func effectiveActressImageSQL(actressAlias string, overrideAlias string) string {
	return fmt.Sprintf("COALESCE(NULLIF(BTRIM(%s.image_url), ''), %s.image_url)", actressAlias, overrideAlias)
}

func actressAvatarOverrideJoinSQL(actressAlias string, overrideAlias string) string {
	return fmt.Sprintf(
		"LEFT JOIN actress_avatar_overrides %s ON %s.actress_id = %s.id AND %s.enabled",
		overrideAlias,
		overrideAlias,
		actressAlias,
		overrideAlias,
	)
}
