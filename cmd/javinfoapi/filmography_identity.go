package main

import "strings"

// Cross-source actress identity alignment.
//
// AVBase is the anchor 鸡源: its filmography defines who the actress is. Other
// 鸡源 (javbus, minnano) are searched by the same name, but a same-name homonym
// on another site would pull an unrelated actress's works. Before merging a
// non-anchor source's works we require their canonical numbers to overlap the
// anchor set enough — otherwise we keep the raw rows for provenance but do NOT
// resolve them into supplement_movies.
//
// First version only verifies against an existing anchor; an actress with no
// anchor filmography (AVBase found nothing) is left unverified rather than
// seeding from a non-anchor source.

const (
	anchorFilmographySource          = avbaseSourceName
	filmographyOverlapMinRatio       = 0.30
	filmographyOverlapMinSharedWorks = 3
)

func isAnchorFilmographySource(source string) bool {
	return normalizeSourceName(source) == anchorFilmographySource
}

// numberSet builds a set of non-empty normalized numbers.
func numberSet(numbers []string) map[string]struct{} {
	set := make(map[string]struct{}, len(numbers))
	for _, n := range numbers {
		n = strings.TrimSpace(strings.ToUpper(n))
		if n == "" {
			continue
		}
		set[n] = struct{}{}
	}
	return set
}

// filmographyNumberOverlap returns how many candidate numbers also appear in the
// anchor set, and that count over the smaller set's size (so a candidate that is
// a strict subset/superset of the anchor still scores 1.0).
func filmographyNumberOverlap(anchor, candidate map[string]struct{}) (shared int, ratio float64) {
	if len(anchor) == 0 || len(candidate) == 0 {
		return 0, 0
	}
	smaller, larger := anchor, candidate
	if len(candidate) < len(anchor) {
		smaller, larger = candidate, anchor
	}
	for n := range smaller {
		if _, ok := larger[n]; ok {
			shared++
		}
	}
	return shared, float64(shared) / float64(len(smaller))
}

// filmographyIdentityVerified decides whether a non-anchor source's works belong
// to the same actress as the anchor. Requires a non-empty anchor, a minimum
// number of shared works, and a minimum overlap ratio.
func filmographyIdentityVerified(anchorCount, shared int, ratio float64) bool {
	if anchorCount == 0 {
		return false
	}
	return shared >= filmographyOverlapMinSharedWorks && ratio >= filmographyOverlapMinRatio
}
