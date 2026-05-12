package main

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

func normalizeDVDIDForLookup(id string) string {
	id = strings.TrimSpace(id)
	id = strings.ReplaceAll(id, "-", "")
	id = strings.ReplaceAll(id, "_", "")
	id = strings.ReplaceAll(id, " ", "")
	return strings.ToLower(id)
}

func contentIDFallbackFromDVDID(id string) string {
	normalized := normalizeDVDIDForLookup(id)
	matches := dvdLookupContentIDRegex.FindStringSubmatch(normalized)
	if len(matches) == 3 {
		return matches[1] + matches[2]
	}
	return ""
}

var dvdLookupContentIDRegex = regexp.MustCompile(`^([a-z]+)([0-9]+)$`)

// resolveIDs looks up entity IDs by name using ILIKE on the given columns.
// Returns the matched IDs. Caller should use buildInClause to construct SQL.

// resolveIDs looks up entity IDs by name using ILIKE on the given columns.
// Returns the matched IDs. Caller should use buildInClause to construct SQL.
func resolveIDs(ctx context.Context, table string, name string, columns ...string) ([]int, error) {
	if name == "" {
		return nil, nil
	}
	var conditions []string
	for _, col := range columns {
		conditions = append(conditions, col+" ILIKE $1")
	}
	query := fmt.Sprintf("SELECT id FROM %s WHERE %s LIMIT 1000", table, strings.Join(conditions, " OR "))

	rows, err := pool.Query(ctx, query, "%"+name+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []int
	for rows.Next() {
		var id int
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// buildInClause builds an IN (...) clause fragment and appends args.
// Returns the clause fragment (e.g. " AND maker_id IN ($2,$3)") and the updated argIndex.

// buildInClause builds an IN (...) clause fragment and appends args.
// Returns the clause fragment (e.g. " AND maker_id IN ($2,$3)") and the updated argIndex.
func buildInClause(prefix string, ids []int, args *[]interface{}, argIndex *int) string {
	if len(ids) == 0 {
		return ""
	}
	placeholders := make([]string, len(ids))
	for i, id := range ids {
		*args = append(*args, id)
		placeholders[i] = fmt.Sprintf("$%d", *argIndex)
		*argIndex++
	}
	return fmt.Sprintf(" %s IN (%s)", prefix, strings.Join(placeholders, ","))
}
