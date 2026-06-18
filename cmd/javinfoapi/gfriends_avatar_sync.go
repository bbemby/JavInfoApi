package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5/pgxpool"
)

const defaultGfriendsFiletreeURL = "https://raw.githubusercontent.com/gfriends/gfriends/master/Filetree.json"
const gfriendsAvatarBaseURL = "https://cdn.jsdelivr.net/gh/gfriends/gfriends@master/Content"

const (
	gfriendsConflictPolicyInputer = "inputer"
	gfriendsConflictPolicyUnique  = "unique"
)

type gfriendsSyncOptions struct {
	Apply               bool
	IncludeRomajiUnique bool
	ReplaceExisting     bool
	ConflictPolicy      string
	FilePath            string
	FiletreeURL         string
	Output              io.Writer
	// PreviousTimestamp, when set, lets the sync short-circuit: if the gfriends
	// Filetree publishes the same timestamp we already synced, there is nothing
	// new to map and the whole (network-heavy) job is skipped.
	PreviousTimestamp *float64
}

type gfriendsActressSource struct {
	ID                 int
	NameKanji          string
	NameKana           string
	NameRomaji         string
	ImageURL           string
	LinkCount          int64
	DistinctVideoCount int64
}

type gfriendsAvatarOverride struct {
	ActressID         int
	ImageURL          string
	Source            string
	MatchField        string
	MatchName         string
	GfriendsCompany   string
	GfriendsAlias     string
	GfriendsTarget    string
	GfriendsTimestamp *float64
	LinkCount         int64
}

type gfriendsSyncResult struct {
	Overrides  []gfriendsAvatarOverride
	Rejections map[string]int
	Timestamp  *float64
	Skipped    bool
}

type gfriendsFiletree struct {
	Information struct {
		Timestamp *float64 `json:"Timestamp"`
	} `json:"Information"`
	Entries []gfriendsEntry
}

type gfriendsEntry struct {
	Company string
	Alias   string
	Target  string
}

type gfriendsMatchIndex map[string][]gfriendsEntry

func planGfriendsAvatarOverrides(reader io.Reader, actresses []gfriendsActressSource, opts gfriendsSyncOptions) (gfriendsSyncResult, error) {
	tree, err := parseGfriendsFiletree(reader)
	if err != nil {
		return gfriendsSyncResult{}, err
	}
	return planGfriendsAvatarOverridesFromTree(tree, actresses, opts)
}

func planGfriendsAvatarOverridesFromTree(tree gfriendsFiletree, actresses []gfriendsActressSource, opts gfriendsSyncOptions) (gfriendsSyncResult, error) {
	conflictPolicy, err := normalizeGfriendsConflictPolicy(opts.ConflictPolicy)
	if err != nil {
		return gfriendsSyncResult{}, err
	}
	exactIndex, compactIndex := buildGfriendsMatchIndexes(tree)
	result := gfriendsSyncResult{
		Rejections: map[string]int{},
		Timestamp:  tree.Information.Timestamp,
	}

	for _, actress := range actresses {
		if strings.TrimSpace(actress.ImageURL) != "" && !opts.ReplaceExisting {
			result.Rejections["has_image"]++
			continue
		}
		match, reason := matchGfriendsActress(actress, exactIndex, compactIndex, opts.IncludeRomajiUnique, conflictPolicy)
		if reason != "" {
			result.Rejections[reason]++
			continue
		}
		override := gfriendsAvatarOverride{
			ActressID:         actress.ID,
			ImageURL:          gfriendsAvatarURL(match.entry.Company, match.entry.Target),
			Source:            "gfriends",
			MatchField:        match.field,
			MatchName:         match.name,
			GfriendsCompany:   match.entry.Company,
			GfriendsAlias:     match.entry.Alias,
			GfriendsTarget:    match.entry.Target,
			GfriendsTimestamp: tree.Information.Timestamp,
			LinkCount:         actress.LinkCount,
		}
		result.Overrides = append(result.Overrides, override)
	}

	sort.Slice(result.Overrides, func(i, j int) bool {
		if result.Overrides[i].LinkCount == result.Overrides[j].LinkCount {
			return result.Overrides[i].ActressID < result.Overrides[j].ActressID
		}
		return result.Overrides[i].LinkCount > result.Overrides[j].LinkCount
	})

	return result, nil
}

func normalizeGfriendsConflictPolicy(policy string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(policy)) {
	case "", gfriendsConflictPolicyInputer:
		return gfriendsConflictPolicyInputer, nil
	case gfriendsConflictPolicyUnique:
		return gfriendsConflictPolicyUnique, nil
	default:
		return "", fmt.Errorf("unsupported gfriends conflict policy: %s", policy)
	}
}

func parseGfriendsFiletree(reader io.Reader) (gfriendsFiletree, error) {
	decoder := json.NewDecoder(reader)
	var raw struct {
		Information struct {
			Timestamp *float64 `json:"Timestamp"`
		} `json:"Information"`
		Content json.RawMessage `json:"Content"`
	}
	if err := decoder.Decode(&raw); err != nil {
		return gfriendsFiletree{}, fmt.Errorf("parse gfriends filetree: %w", err)
	}
	entries, err := parseOrderedGfriendsContent(raw.Content)
	if err != nil {
		return gfriendsFiletree{}, err
	}
	tree := gfriendsFiletree{Information: raw.Information, Entries: entries}
	if len(tree.Entries) == 0 {
		return tree, fmt.Errorf("parse gfriends filetree: empty Content")
	}
	return tree, nil
}

func parseOrderedGfriendsContent(raw json.RawMessage) ([]gfriendsEntry, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("parse gfriends filetree: empty Content")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	token, err := decoder.Token()
	if err != nil {
		return nil, fmt.Errorf("parse gfriends filetree Content: %w", err)
	}
	if delim, ok := token.(json.Delim); !ok || delim != '{' {
		return nil, fmt.Errorf("parse gfriends filetree Content: expected object")
	}

	entries := []gfriendsEntry{}
	for decoder.More() {
		companyToken, err := decoder.Token()
		if err != nil {
			return nil, fmt.Errorf("parse gfriends filetree company: %w", err)
		}
		company, ok := companyToken.(string)
		if !ok {
			return nil, fmt.Errorf("parse gfriends filetree company: expected string")
		}
		token, err = decoder.Token()
		if err != nil {
			return nil, fmt.Errorf("parse gfriends filetree company files: %w", err)
		}
		if delim, ok := token.(json.Delim); !ok || delim != '{' {
			return nil, fmt.Errorf("parse gfriends filetree company files: expected object")
		}
		for decoder.More() {
			aliasToken, err := decoder.Token()
			if err != nil {
				return nil, fmt.Errorf("parse gfriends filetree alias: %w", err)
			}
			alias, ok := aliasToken.(string)
			if !ok {
				return nil, fmt.Errorf("parse gfriends filetree alias: expected string")
			}
			var target string
			if err := decoder.Decode(&target); err != nil {
				return nil, fmt.Errorf("parse gfriends filetree target: %w", err)
			}
			entries = append(entries, gfriendsEntry{Company: company, Alias: alias, Target: target})
		}
		token, err = decoder.Token()
		if err != nil {
			return nil, fmt.Errorf("parse gfriends filetree company close: %w", err)
		}
		if delim, ok := token.(json.Delim); !ok || delim != '}' {
			return nil, fmt.Errorf("parse gfriends filetree company close: expected object end")
		}
	}
	token, err = decoder.Token()
	if err != nil {
		return nil, fmt.Errorf("parse gfriends filetree Content close: %w", err)
	}
	if delim, ok := token.(json.Delim); !ok || delim != '}' {
		return nil, fmt.Errorf("parse gfriends filetree Content close: expected object end")
	}
	return entries, nil
}

func buildGfriendsMatchIndexes(tree gfriendsFiletree) (gfriendsMatchIndex, gfriendsMatchIndex) {
	exactIndex := gfriendsMatchIndex{}
	compactIndex := gfriendsMatchIndex{}
	for _, entry := range tree.Entries {
		aliasName := stripJPGExtension(entry.Alias)
		names := []string{aliasName, stripImageNumberSuffix(aliasName)}
		seen := map[string]bool{}
		for _, name := range names {
			exactKey := normalizeGfriendsName(name)
			if exactKey != "" && !seen["e:"+exactKey] {
				exactIndex[exactKey] = append(exactIndex[exactKey], entry)
				seen["e:"+exactKey] = true
			}
			compactKey := compactGfriendsName(name)
			if compactKey != "" && !seen["c:"+compactKey] {
				compactIndex[compactKey] = append(compactIndex[compactKey], entry)
				seen["c:"+compactKey] = true
			}
		}
	}
	return exactIndex, compactIndex
}

type gfriendsActressMatch struct {
	field string
	name  string
	entry gfriendsEntry
}

func matchGfriendsActress(actress gfriendsActressSource, exactIndex gfriendsMatchIndex, compactIndex gfriendsMatchIndex, includeRomaji bool, conflictPolicy string) (gfriendsActressMatch, string) {
	fields := []struct {
		name  string
		value string
	}{
		{name: "name_kanji", value: actress.NameKanji},
		{name: "name_kana", value: actress.NameKana},
	}
	if includeRomaji {
		fields = append(fields, struct {
			name  string
			value string
		}{name: "name_romaji", value: actress.NameRomaji})
	}

	for _, field := range fields {
		for _, value := range gfriendsNameCandidates(field.value) {
			if entry, ok, ambiguous := selectGfriendsEntry(exactIndex[normalizeGfriendsName(value)], conflictPolicy); ok || ambiguous {
				if ambiguous {
					return gfriendsActressMatch{}, "ambiguous_name"
				}
				return gfriendsActressMatch{field: field.name, name: value, entry: entry}, ""
			}
			if entry, ok, ambiguous := selectGfriendsEntry(compactIndex[compactGfriendsName(value)], conflictPolicy); ok || ambiguous {
				if ambiguous {
					return gfriendsActressMatch{}, "ambiguous_name"
				}
				return gfriendsActressMatch{field: field.name, name: value, entry: entry}, ""
			}
		}
	}
	return gfriendsActressMatch{}, "no_match"
}

func gfriendsNameCandidates(value string) []string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}
	candidates := []string{trimmed}
	withoutParenthetical := stripGfriendsParentheticalAlias(trimmed)
	if withoutParenthetical != "" && withoutParenthetical != trimmed {
		candidates = append(candidates, withoutParenthetical)
	}
	return candidates
}

var (
	gfriendsFullWidthParentheticalPattern = regexp.MustCompile(`（.*?）`)
	gfriendsASCIIParentheticalPattern     = regexp.MustCompile(`\(.*?\)`)
)

func stripGfriendsParentheticalAlias(value string) string {
	value = gfriendsFullWidthParentheticalPattern.ReplaceAllString(value, "")
	value = gfriendsASCIIParentheticalPattern.ReplaceAllString(value, "")
	return strings.TrimSpace(value)
}

func selectGfriendsEntry(entries []gfriendsEntry, conflictPolicy string) (gfriendsEntry, bool, bool) {
	if conflictPolicy == gfriendsConflictPolicyInputer {
		if len(entries) == 0 {
			return gfriendsEntry{}, false, false
		}
		return entries[len(entries)-1], true, false
	}
	return uniqueGfriendsEntry(entries)
}

func uniqueGfriendsEntry(entries []gfriendsEntry) (gfriendsEntry, bool, bool) {
	if len(entries) == 0 {
		return gfriendsEntry{}, false, false
	}
	targets := map[string]bool{}
	var chosen gfriendsEntry
	for _, entry := range entries {
		targetKey := strings.SplitN(entry.Target, "?", 2)[0]
		targets[targetKey] = true
		chosen = entry
	}
	if len(targets) != 1 {
		return gfriendsEntry{}, false, true
	}
	return chosen, true, false
}

func stripJPGExtension(name string) string {
	if strings.HasSuffix(strings.ToLower(name), ".jpg") {
		return name[:len(name)-4]
	}
	return name
}

var imageNumberSuffixPattern = regexp.MustCompile(`[-_ ]+[0-9]+$`)

func stripImageNumberSuffix(name string) string {
	return imageNumberSuffixPattern.ReplaceAllString(name, "")
}

func normalizeGfriendsName(value string) string {
	return strings.ToLower(strings.TrimSpace(widthFold(value)))
}

func compactGfriendsName(value string) string {
	normalized := normalizeGfriendsName(value)
	var builder strings.Builder
	for _, r := range normalized {
		if unicode.IsSpace(r) {
			continue
		}
		switch r {
		case '.', '_', '・', '·', ',', '，', '。', '(', ')', '（', '）', '[', ']', '【', '】', '-':
			continue
		default:
			builder.WriteRune(r)
		}
	}
	return builder.String()
}

func widthFold(value string) string {
	var builder strings.Builder
	for _, r := range value {
		switch {
		case r >= 'Ａ' && r <= 'Ｚ':
			builder.WriteRune(r - 'Ａ' + 'A')
		case r >= 'ａ' && r <= 'ｚ':
			builder.WriteRune(r - 'ａ' + 'a')
		case r >= '０' && r <= '９':
			builder.WriteRune(r - '０' + '0')
		default:
			builder.WriteRune(r)
		}
	}
	return builder.String()
}

func gfriendsAvatarURL(company string, target string) string {
	path, query, hasQuery := strings.Cut(target, "?")
	escapedPath := url.PathEscape(path)
	escapedCompany := url.PathEscape(company)
	imageURL := gfriendsAvatarBaseURL + "/" + escapedCompany + "/" + escapedPath
	if hasQuery {
		imageURL += "?" + query
	}
	return imageURL
}

func loadGfriendsFiletree(ctx context.Context, opts gfriendsSyncOptions) (io.ReadCloser, error) {
	if opts.FilePath != "" {
		return os.Open(opts.FilePath)
	}
	filetreeURL := opts.FiletreeURL
	if filetreeURL == "" {
		filetreeURL = defaultGfriendsFiletreeURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, filetreeURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept-Encoding", "gzip")
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		resp.Body.Close()
		return nil, fmt.Errorf("download gfriends filetree: status %d", resp.StatusCode)
	}
	return resp.Body, nil
}

func runGfriendsAvatarSync(ctx context.Context, cfg Config, opts gfriendsSyncOptions) error {
	output := opts.Output
	if output == nil {
		output = os.Stdout
	}

	dbPool, err := initDB(cfg)
	if err != nil {
		return err
	}
	defer dbPool.Close()

	result, written, err := syncGfriendsAvatarOverrides(ctx, dbPool, opts)
	if err != nil {
		return err
	}
	if opts.Apply {
		fmt.Fprintf(output, "applied gfriends avatar overrides: %d\n", written)
	} else {
		fmt.Fprintln(output, "dry-run: no database changes were written")
	}
	printGfriendsSyncSummary(output, result, opts)
	return nil
}

func syncGfriendsAvatarOverrides(ctx context.Context, dbPool *pgxpool.Pool, opts gfriendsSyncOptions) (gfriendsSyncResult, int, error) {
	reader, err := loadGfriendsFiletree(ctx, opts)
	if err != nil {
		return gfriendsSyncResult{}, 0, err
	}
	defer reader.Close()

	tree, err := parseGfriendsFiletree(reader)
	if err != nil {
		return gfriendsSyncResult{}, 0, err
	}

	// Idempotency guard: if the gfriends Filetree timestamp matches what we last
	// synced, the source is unchanged and re-mapping/avatar verification would be
	// pure waste (the common case on a plain redeploy). After a catalog re-import
	// the overrides table is empty, so PreviousTimestamp is nil and we proceed.
	if opts.PreviousTimestamp != nil && tree.Information.Timestamp != nil &&
		*opts.PreviousTimestamp == *tree.Information.Timestamp {
		return gfriendsSyncResult{Timestamp: tree.Information.Timestamp, Skipped: true}, 0, nil
	}

	actresses, err := fetchGfriendsActresses(ctx, dbPool)
	if err != nil {
		return gfriendsSyncResult{}, 0, err
	}
	result, err := planGfriendsAvatarOverridesFromTree(tree, actresses, opts)
	if err != nil {
		return gfriendsSyncResult{}, 0, err
	}

	written := 0
	if opts.Apply {
		written, err = writeGfriendsAvatarOverrides(ctx, dbPool, result.Overrides)
		if err != nil {
			return gfriendsSyncResult{}, written, err
		}
	}
	return result, written, nil
}

func printGfriendsSyncSummary(output io.Writer, result gfriendsSyncResult, opts gfriendsSyncOptions) {
	totalLinks := int64(0)
	for _, override := range result.Overrides {
		totalLinks += override.LinkCount
	}
	fmt.Fprintf(output, "planned_overrides=%d\n", len(result.Overrides))
	fmt.Fprintf(output, "planned_actor_video_links=%d\n", totalLinks)
	fmt.Fprintf(output, "include_romaji_unique=%t\n", opts.IncludeRomajiUnique)
	fmt.Fprintf(output, "replace_existing=%t\n", opts.ReplaceExisting)
	conflictPolicy, err := normalizeGfriendsConflictPolicy(opts.ConflictPolicy)
	if err == nil {
		fmt.Fprintf(output, "conflict_policy=%s\n", conflictPolicy)
	}
	if result.Timestamp != nil {
		fmt.Fprintf(output, "gfriends_timestamp=%f\n", *result.Timestamp)
	}
	if len(result.Rejections) > 0 {
		keys := make([]string, 0, len(result.Rejections))
		for key := range result.Rejections {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			fmt.Fprintf(output, "rejected_%s=%d\n", key, result.Rejections[key])
		}
	}
	limit := minGfriendsInt(20, len(result.Overrides))
	for i := 0; i < limit; i++ {
		override := result.Overrides[i]
		fmt.Fprintf(
			output,
			"top_match\t%d\t%s\t%s\t%d\t%s\n",
			override.ActressID,
			override.MatchName,
			override.MatchField,
			override.LinkCount,
			override.ImageURL,
		)
	}
}

func minGfriendsInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// lastSyncedGfriendsTimestamp returns the newest gfriends Filetree timestamp
// already recorded in the overrides table, or nil when none exist (e.g. right
// after a catalog re-import, which recreates auxiliary tables empty).
func lastSyncedGfriendsTimestamp(ctx context.Context, pool *pgxpool.Pool) (*float64, error) {
	var ts *float64
	err := pool.QueryRow(ctx, `
		SELECT MAX(gfriends_timestamp)
		FROM actress_avatar_overrides
		WHERE source = 'gfriends'
	`).Scan(&ts)
	if err != nil {
		return nil, err
	}
	return ts, nil
}

func fetchGfriendsActresses(ctx context.Context, pool *pgxpool.Pool) ([]gfriendsActressSource, error) {
	rows, err := pool.Query(ctx, `
		SELECT
			a.id,
			COALESCE(a.name_kanji, ''),
			COALESCE(a.name_kana, ''),
			COALESCE(a.name_romaji, ''),
			COALESCE(NULLIF(BTRIM(a.image_url), ''), ''),
			COUNT(va.content_id) AS link_count,
			COUNT(DISTINCT va.content_id) AS distinct_video_count
		FROM derived_actress a
		LEFT JOIN derived_video_actress va ON va.actress_id = a.id
		GROUP BY a.id, a.name_kanji, a.name_kana, a.name_romaji, a.image_url
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	actresses := []gfriendsActressSource{}
	for rows.Next() {
		var actress gfriendsActressSource
		if err := rows.Scan(
			&actress.ID,
			&actress.NameKanji,
			&actress.NameKana,
			&actress.NameRomaji,
			&actress.ImageURL,
			&actress.LinkCount,
			&actress.DistinctVideoCount,
		); err != nil {
			return nil, err
		}
		actresses = append(actresses, actress)
	}
	return actresses, rows.Err()
}

func writeGfriendsAvatarOverrides(ctx context.Context, pool *pgxpool.Pool, overrides []gfriendsAvatarOverride) (int, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	written := 0
	for _, override := range overrides {
		_, err := tx.Exec(ctx, `
			INSERT INTO actress_avatar_overrides (
				actress_id, image_url, source, match_field, match_name,
				gfriends_company, gfriends_alias, gfriends_target, gfriends_timestamp,
				enabled, created_at, updated_at
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, TRUE, NOW(), NOW())
			ON CONFLICT (actress_id) DO UPDATE SET
				image_url = EXCLUDED.image_url,
				source = EXCLUDED.source,
				match_field = EXCLUDED.match_field,
				match_name = EXCLUDED.match_name,
				gfriends_company = EXCLUDED.gfriends_company,
				gfriends_alias = EXCLUDED.gfriends_alias,
				gfriends_target = EXCLUDED.gfriends_target,
				gfriends_timestamp = EXCLUDED.gfriends_timestamp,
				enabled = TRUE,
				updated_at = NOW()
		`,
			override.ActressID,
			override.ImageURL,
			override.Source,
			override.MatchField,
			override.MatchName,
			override.GfriendsCompany,
			override.GfriendsAlias,
			override.GfriendsTarget,
			override.GfriendsTimestamp,
		)
		if err != nil {
			return written, err
		}
		written++
	}
	return written, tx.Commit(ctx)
}
