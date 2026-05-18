package main

import "fmt"

const actressAvatarOverrideAlias = "avatar_override"
const actressAvatarHealthAlias = "avatar_health"

func effectiveActressImageSQL(actressAlias string, overrideAlias string) string {
	return fmt.Sprintf("COALESCE(%s.image_url, NULLIF(BTRIM(%s.image_url), ''))", overrideAlias, actressAlias)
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

func actressAvatarHealthJoinSQL(actressAlias string, overrideAlias string, healthAlias string) string {
	return fmt.Sprintf(
		"JOIN actress_avatar_health %s ON %s.actress_id = %s.id AND %s.status = 'valid' AND %s.image_url = %s",
		healthAlias,
		healthAlias,
		actressAlias,
		healthAlias,
		healthAlias,
		effectiveActressImageSQL(actressAlias, overrideAlias),
	)
}
