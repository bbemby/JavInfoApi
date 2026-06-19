package main

import (
	"encoding/json"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

const (
	MatchStatusMatchedR18     = "matched_r18"
	MatchStatusCandidate      = "candidate"
	MatchStatusSupplementOnly = "supplement_only"
	MatchStatusManualIgnored  = "manual_ignored"

	MovieMatchCandidateStatusAutoMatched = "auto_matched"
	MovieMatchCandidateStatusCandidate   = "candidate"
	MovieMatchCandidateStatusRejected    = "rejected"
)

type MatchEvidence struct {
	Kind    string  `json:"kind"`
	Message string  `json:"message"`
	Score   float64 `json:"score"`
}

type MovieMatchCandidate struct {
	ContentID    string
	DvdID        string
	Score        float64
	Status       string
	Reasons      []string
	NumberFamily MovieNumberFamily
	Evidence     []MatchEvidence
}

type MovieMatchDecision struct {
	MatchedContentID string
	MatchStatus      string
	Confidence       float64
	Reason           string
	Candidates       []MovieMatchCandidate
}

type MovieMatchInput struct {
	Source      string
	Title       string
	ReleaseDate *time.Time
	ActorNames  []string
	MakerName   string
	LabelName   string
}

type r18MovieCandidate struct {
	ContentID    string
	DvdID        string
	TitleEn      string
	TitleJa      string
	ReleaseDate  *time.Time
	MakerName    string
	LabelName    string
	ActressNames []string
}

func DecideMovieMatch(profile MovieNumberProfile, input MovieMatchInput, r18Candidates []r18MovieCandidate) MovieMatchDecision {
	scored := make([]MovieMatchCandidate, 0, len(r18Candidates))
	seen := map[string]struct{}{}
	for _, candidate := range r18Candidates {
		if strings.TrimSpace(candidate.ContentID) == "" {
			continue
		}
		if _, ok := seen[candidate.ContentID]; ok {
			continue
		}
		seen[candidate.ContentID] = struct{}{}
		scoredCandidate := ScoreMovieMatchCandidate(profile, input, candidate)
		// Admission gate: a candidate must be linked at the NUMBER level
		// (canonical / alias / weak alias). A row that only overlaps on metadata
		// — same release date, same actress, same studio — is not a match
		// candidate, it is an unrelated work by the same actress on the same day.
		// Without this gate, garbage like GAV-321 lands in a BDST-10501 work's
		// candidate list purely on release_date + actress_overlap. Number-linked
		// candidates are kept even at negative score so family conflicts still
		// surface as rejected rows for the operator.
		if !matchCandidateHasNumberLinkage(scoredCandidate) {
			continue
		}
		scored = append(scored, scoredCandidate)
	}
	addUniqueCanonicalBonus(scored)
	addUniqueSecondaryAliasBonus(scored)
	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].Score != scored[j].Score {
			return scored[i].Score > scored[j].Score
		}
		return scored[i].ContentID < scored[j].ContentID
	})

	decision := MovieMatchDecision{
		MatchStatus: MatchStatusSupplementOnly,
		Confidence:  0.500,
		Candidates:  scored,
	}
	if len(scored) == 0 {
		decision.Reason = "未找到可用候选"
		return decision
	}

	best := scored[0]
	secondScore := 0.0
	if len(scored) > 1 {
		secondScore = scored[1].Score
	}
	// The r18 dump routinely carries several rows per work (mono / digital /
	// rental storefronts share one dvd_id), so "multiple close candidates" is
	// usually a false ambiguity: every row in the window IS the work we're
	// matching. When all close candidates resolve to the same canonical work
	// identity, ambiguity must not block the auto match — pick the best row.
	unambiguous := len(scored) == 1 || best.Score-secondScore >= 10 || topCandidatesAreSameWork(scored, best.Score)
	autoMatch := best.Score >= 90 && unambiguous && !hasFamilyConflict(profile.Family, best.NumberFamily)
	if autoMatch {
		decision.MatchedContentID = best.ContentID
		decision.MatchStatus = MatchStatusMatchedR18
		decision.Confidence = scoreToConfidence(best.Score)
		decision.Reason = humanMatchReason(best)
		decision.Candidates[0].Status = MovieMatchCandidateStatusAutoMatched
		return decision
	}

	decision.MatchStatus = MatchStatusCandidate
	decision.Confidence = scoreToConfidence(best.Score)
	decision.Reason = humanCandidateReason(scored)
	for i := range decision.Candidates {
		decision.Candidates[i].Status = MovieMatchCandidateStatusCandidate
		if hasFamilyConflict(profile.Family, decision.Candidates[i].NumberFamily) {
			decision.Candidates[i].Status = MovieMatchCandidateStatusRejected
		}
	}
	return decision
}

func ScoreMovieMatchCandidate(profile MovieNumberProfile, input MovieMatchInput, candidate r18MovieCandidate) MovieMatchCandidate {
	result := MovieMatchCandidate{
		ContentID:    candidate.ContentID,
		DvdID:        candidate.DvdID,
		Status:       MovieMatchCandidateStatusCandidate,
		NumberFamily: candidateNumberFamily(candidate),
	}
	addEvidence := func(kind, message string, score float64) {
		if score <= 0 {
			return
		}
		result.Score += score
		result.Reasons = append(result.Reasons, message)
		result.Evidence = append(result.Evidence, MatchEvidence{Kind: kind, Message: message, Score: score})
	}

	candidateValues := candidateIdentityValues(candidate)
	if exactCanonicalMatch(profile, candidateValues) {
		addEvidence("canonical_number", "番号精确命中", 70)
	} else if alias, ok := bestAliasMatch(profile, input.Source, candidateValues); ok {
		switch alias.Strength {
		case NumberAliasStrengthWeak:
			addEvidence("weak_alias", "弱别名命中", 45)
		default:
			addEvidence("alias", "番号别名命中", 60)
		}
	}

	if profile.Family != MovieNumberFamilyUnknown && hasFamilyConflict(profile.Family, result.NumberFamily) {
		addEvidence("family_conflict", "番号类型冲突", -100)
		result.Status = MovieMatchCandidateStatusRejected
		return result
	}

	if input.ReleaseDate != nil && candidate.ReleaseDate != nil {
		days := math.Abs(input.ReleaseDate.Sub(*candidate.ReleaseDate).Hours() / 24)
		if days < 1 {
			addEvidence("release_date", "发行日一致", 15)
		} else if days <= 30 {
			addEvidence("release_date_near", "发行日接近", 8)
		}
	}
	if actorScore := actorOverlapScore(input.ActorNames, candidate.ActressNames); actorScore > 0 {
		addEvidence("actress_overlap", "演员重合", actorScore)
	}
	if makerLabelOverlap(input, candidate) {
		addEvidence("maker_label_overlap", "制作方/厂牌重合", 5)
	}
	if titleScore := titleSimilarityScore(input.Title, firstNonEmpty(candidate.TitleJa, candidate.TitleEn)); titleScore > 0 {
		addEvidence("title_similarity", "标题相似", titleScore)
	}
	if trustBonus := sourceTrustBonus(input.Source); trustBonus > 0 && result.Score > 0 {
		addEvidence("source_trust", "来源可信度加成", trustBonus)
	}
	return result
}

func candidateIdentityValues(candidate r18MovieCandidate) map[string]struct{} {
	values := map[string]struct{}{}
	for _, value := range []string{candidate.ContentID, candidate.DvdID} {
		if normalized := normalizeMovieAliasValue(value); normalized != "" {
			values[normalized] = struct{}{}
		}
		if normalized := normalizeMovieNumber(value); normalized != "" {
			values[normalized] = struct{}{}
		}
		for _, padded := range r18ContentIDCandidates(value) {
			if normalized := normalizeMovieAliasValue(padded); normalized != "" {
				values[normalized] = struct{}{}
			}
		}
	}
	return values
}

func exactCanonicalMatch(profile MovieNumberProfile, candidateValues map[string]struct{}) bool {
	canonical := normalizeMovieAliasValue(profile.CanonicalNumber)
	if canonical == "" {
		return false
	}
	_, ok := candidateValues[canonical]
	return ok
}

func bestAliasMatch(profile MovieNumberProfile, source string, candidateValues map[string]struct{}) (NumberAlias, bool) {
	source = normalizeSourceName(source)
	var best NumberAlias
	found := false
	for _, alias := range profile.Aliases {
		if alias.Normalized == "" {
			continue
		}
		if _, ok := candidateValues[alias.Normalized]; !ok {
			continue
		}
		if alias.Scope == NumberAliasScopeProvider && alias.Source != "" && alias.Source != source {
			continue
		}
		if !found || alias.Weight > best.Weight {
			best = alias
			found = true
		}
	}
	return best, found
}

// topCandidatesAreSameWork reports whether every candidate inside the
// ambiguity window (score within 10 of the best) is just another storefront
// listing of the same work. Identity is the canonical number derived from the
// candidate's dvd_id (falling back to content_id): mono `juq473`, digital
// `juq00473` and rental `4juq473` all canonicalise to `JUQ473`.
func topCandidatesAreSameWork(candidates []MovieMatchCandidate, bestScore float64) bool {
	identity := ""
	for i := range candidates {
		if bestScore-candidates[i].Score >= 10 {
			// Outside the ambiguity window: this candidate wouldn't block the
			// auto match in the first place.
			continue
		}
		key := candidateWorkIdentity(candidates[i])
		if key == "" {
			return false
		}
		if identity == "" {
			identity = key
			continue
		}
		if key != identity {
			return false
		}
	}
	return identity != ""
}

func candidateWorkIdentity(candidate MovieMatchCandidate) string {
	for _, value := range []string{candidate.DvdID, candidate.ContentID} {
		profile := BuildMovieNumberProfile(value, "")
		canonical := normalizeMovieAliasValue(profile.CanonicalNumber)
		if canonical != "" && profile.Family != MovieNumberFamilyUnknown {
			return canonical
		}
	}
	return ""
}

func candidateNumberFamily(candidate r18MovieCandidate) MovieNumberFamily {
	for _, value := range []string{candidate.DvdID, candidate.ContentID} {
		profile := BuildMovieNumberProfile(value, "")
		if profile.Family != MovieNumberFamilyUnknown {
			return profile.Family
		}
	}
	return MovieNumberFamilyUnknown
}

func hasFamilyConflict(left MovieNumberFamily, right MovieNumberFamily) bool {
	if left == MovieNumberFamilyUnknown || right == MovieNumberFamilyUnknown || left == right {
		return false
	}
	if (left == MovieNumberFamilyCensoredJP || left == MovieNumberFamilyDMMPadded) &&
		(right == MovieNumberFamilyCensoredJP || right == MovieNumberFamilyDMMPadded) {
		return false
	}
	return left == MovieNumberFamilyFC2 || right == MovieNumberFamilyFC2 ||
		left == MovieNumberFamilyDomestic || right == MovieNumberFamilyDomestic ||
		left == MovieNumberFamilyWesternDate || right == MovieNumberFamilyWesternDate
}

func actorOverlapScore(left []string, right []string) float64 {
	leftSet := normalizedNameSet(left)
	rightSet := normalizedNameSet(right)
	if len(leftSet) == 0 || len(rightSet) == 0 {
		return 0
	}
	for name := range leftSet {
		if _, ok := rightSet[name]; ok {
			return 10
		}
	}
	return 0
}

func makerLabelOverlap(input MovieMatchInput, candidate r18MovieCandidate) bool {
	left := normalizedNameSet([]string{input.MakerName, input.LabelName})
	right := normalizedNameSet([]string{candidate.MakerName, candidate.LabelName})
	if len(left) == 0 || len(right) == 0 {
		return false
	}
	for name := range left {
		if _, ok := right[name]; ok {
			return true
		}
	}
	return false
}

func titleSimilarityScore(left string, right string) float64 {
	leftTokens := titleTokens(left)
	rightTokens := titleTokens(right)
	if len(leftTokens) == 0 || len(rightTokens) == 0 {
		return 0
	}
	overlap := 0
	for token := range leftTokens {
		if _, ok := rightTokens[token]; ok {
			overlap++
		}
	}
	if overlap == 0 {
		return 0
	}
	ratio := float64(overlap) / float64(minInt(len(leftTokens), len(rightTokens)))
	score := ratio * 5
	if score > 5 {
		return 5
	}
	return score
}

func titleTokens(value string) map[string]struct{} {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return nil
	}
	parts := regexp.MustCompile(`[^\p{L}\p{N}]+`).Split(value, -1)
	tokens := map[string]struct{}{}
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if len([]rune(part)) < 2 {
			continue
		}
		tokens[part] = struct{}{}
	}
	return tokens
}

func normalizedNameSet(values []string) map[string]struct{} {
	set := map[string]struct{}{}
	for _, value := range values {
		normalized := normalizeHumanName(value)
		if normalized == "" {
			continue
		}
		set[normalized] = struct{}{}
	}
	return set
}

func normalizeHumanName(value string) string {
	value = strings.TrimSpace(strings.ToLower(value))
	if value == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range value {
		if unicodeIsHumanNameRune(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func unicodeIsHumanNameRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

func addUniqueCanonicalBonus(candidates []MovieMatchCandidate) {
	canonicalIndexes := make([]int, 0, len(candidates))
	workIdentity := ""
	for i := range candidates {
		if !matchCandidateHasEvidence(candidates[i], "canonical_number") {
			continue
		}
		identity := candidateWorkIdentity(candidates[i])
		if identity == "" {
			return
		}
		if workIdentity == "" {
			workIdentity = identity
		} else if identity != workIdentity {
			return
		}
		canonicalIndexes = append(canonicalIndexes, i)
	}
	if len(canonicalIndexes) == 0 {
		return
	}
	for _, index := range canonicalIndexes {
		candidates[index].Score += 20
		candidates[index].Reasons = append(candidates[index].Reasons, "唯一强作品")
		candidates[index].Evidence = append(candidates[index].Evidence, MatchEvidence{
			Kind:    "unique_canonical",
			Message: "唯一强作品",
			Score:   20,
		})
	}
}

func matchCandidateHasEvidence(candidate MovieMatchCandidate, kind string) bool {
	for _, evidence := range candidate.Evidence {
		if evidence.Kind == kind {
			return true
		}
	}
	return false
}

func addUniqueSecondaryAliasBonus(candidates []MovieMatchCandidate) {
	weakAliasIndex := -1
	for i := range candidates {
		if !matchCandidateHasEvidence(candidates[i], "weak_alias") {
			continue
		}
		if weakAliasIndex >= 0 {
			return
		}
		weakAliasIndex = i
	}
	if weakAliasIndex < 0 || !matchCandidateHasAnyEvidence(candidates[weakAliasIndex],
		"release_date", "release_date_near", "actress_overlap", "maker_label_overlap", "title_similarity") {
		return
	}
	candidates[weakAliasIndex].Score += 20
	candidates[weakAliasIndex].Reasons = append(candidates[weakAliasIndex].Reasons, "二级证据确认")
	candidates[weakAliasIndex].Evidence = append(candidates[weakAliasIndex].Evidence, MatchEvidence{
		Kind:    "secondary_confirmation",
		Message: "二级证据确认",
		Score:   20,
	})
}

// matchCandidateHasNumberLinkage reports whether the candidate matched the
// target work at the number level (canonical number, alias, or weak alias).
// Metadata-only signals (release date, actress, title, maker) never qualify a
// row as a candidate on their own.
func matchCandidateHasNumberLinkage(candidate MovieMatchCandidate) bool {
	return matchCandidateHasAnyEvidence(candidate, "canonical_number", "alias", "weak_alias")
}

func matchCandidateHasAnyEvidence(candidate MovieMatchCandidate, kinds ...string) bool {
	for _, kind := range kinds {
		if matchCandidateHasEvidence(candidate, kind) {
			return true
		}
	}
	return false
}

func sourceTrustBonus(source string) float64 {
	switch normalizeSourceName(source) {
	case fanzaSourceName:
		return 5
	case mgstageSourceName:
		return 4
	case avbaseSourceName:
		return 3
	case javbusSourceName:
		return 2
	default:
		return 1
	}
}

func scoreToConfidence(score float64) float64 {
	if score <= 0 {
		return 0.500
	}
	confidence := score / 100
	if confidence < 0.500 {
		return 0.500
	}
	if confidence > 0.990 {
		return 0.990
	}
	return confidence
}

func humanMatchReason(candidate MovieMatchCandidate) string {
	if len(candidate.Reasons) == 0 {
		return "自动匹配"
	}
	return strings.Join(candidate.Reasons, "；")
}

func humanCandidateReason(candidates []MovieMatchCandidate) string {
	if len(candidates) == 0 {
		return "未找到可用候选"
	}
	reasons := append([]string{}, candidates[0].Reasons...)
	if len(candidates) > 1 {
		reasons = append(reasons, "存在多个候选")
	}
	if len(reasons) == 0 {
		return "待确认"
	}
	return strings.Join(dedupeStrings(reasons), "；")
}

func matchCandidateReasonsJSON(candidate MovieMatchCandidate) ([]byte, error) {
	raw := struct {
		Reasons  []string        `json:"reasons"`
		Evidence []MatchEvidence `json:"evidence"`
	}{
		Reasons:  candidate.Reasons,
		Evidence: candidate.Evidence,
	}
	return json.Marshal(raw)
}

func dedupeStrings(values []string) []string {
	seen := map[string]struct{}{}
	out := []string{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func minInt(left, right int) int {
	if left < right {
		return left
	}
	return right
}
