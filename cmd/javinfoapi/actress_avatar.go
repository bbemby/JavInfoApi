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
		"LEFT JOIN actress_avatar_health %s ON %s.actress_id = %s.id AND %s.image_url = %s",
		healthAlias,
		healthAlias,
		actressAlias,
		healthAlias,
		effectiveActressImageSQL(actressAlias, overrideAlias),
	)
}

// actressValidAvatarWhereSQL keeps actresses that actually have an avatar image
// and, when that image has been health-probed, only those whose probe passed.
// Actresses that have an image but no probe record yet (the common case before
// the avatar health job runs) are kept — otherwise the filter would drop the
// entire roster whenever the health table is empty.
func actressValidAvatarWhereSQL(actressAlias string, overrideAlias string, healthAlias string) string {
	return fmt.Sprintf(
		"NULLIF(BTRIM(%s), '') IS NOT NULL AND (%s.actress_id IS NULL OR %s.status = 'valid')",
		effectiveActressImageSQL(actressAlias, overrideAlias),
		healthAlias,
		healthAlias,
	)
}
