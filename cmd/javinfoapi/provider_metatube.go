package main

// Adapter that exposes metatube-sdk-go movie providers through our own
// DetailProvider interface. metatube only does per-site scraping
// (id -> model.MovieInfo); everything above it — source health, budget,
// matching, MovieDetail, the supplement pipeline — stays ours.
//
// We register the NEW sources metatube implements (uncensored / amateur / FC2 /
// extra censored makers). The existing 7 (avbase/fanza/mgstage/javbus/jav321/
// javlibrary/fc2) keep our own implementations, which carry the FlareSolverr CF
// bypass + Accept-Language fixes.
//
// metatube-sdk-go is Apache-2.0.

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/metatube-community/metatube-sdk-go/common/number"
	mtmodel "github.com/metatube-community/metatube-sdk-go/model"
	mt "github.com/metatube-community/metatube-sdk-go/provider"

	tenmusume "github.com/metatube-community/metatube-sdk-go/provider/10musume"
	onepondo "github.com/metatube-community/metatube-sdk-go/provider/1pondo"
	"github.com/metatube-community/metatube-sdk-go/provider/aventertainments"
	"github.com/metatube-community/metatube-sdk-go/provider/c0930"
	"github.com/metatube-community/metatube-sdk-go/provider/caribbeancom"
	"github.com/metatube-community/metatube-sdk-go/provider/caribbeancompr"
	"github.com/metatube-community/metatube-sdk-go/provider/dahlia"
	"github.com/metatube-community/metatube-sdk-go/provider/duga"
	"github.com/metatube-community/metatube-sdk-go/provider/faleno"
	"github.com/metatube-community/metatube-sdk-go/provider/fc2hub"
	"github.com/metatube-community/metatube-sdk-go/provider/fc2ppvdb"
	"github.com/metatube-community/metatube-sdk-go/provider/getchu"
	"github.com/metatube-community/metatube-sdk-go/provider/h0930"
	"github.com/metatube-community/metatube-sdk-go/provider/h4610"
	"github.com/metatube-community/metatube-sdk-go/provider/heydouga"
	"github.com/metatube-community/metatube-sdk-go/provider/heyzo"
	"github.com/metatube-community/metatube-sdk-go/provider/javfree"
	"github.com/metatube-community/metatube-sdk-go/provider/kin8tengoku"
	"github.com/metatube-community/metatube-sdk-go/provider/madouqu"
	"github.com/metatube-community/metatube-sdk-go/provider/muramura"
	"github.com/metatube-community/metatube-sdk-go/provider/mywife"
	"github.com/metatube-community/metatube-sdk-go/provider/pacopacomama"
	"github.com/metatube-community/metatube-sdk-go/provider/sod"
	tokyohot "github.com/metatube-community/metatube-sdk-go/provider/tokyo-hot"
)

// sourceKind drives number-family routing: a censored number shouldn't be sent
// to an uncensored maker site (it will never be there), and vice versa.
type sourceKind string

const (
	kindCensored   sourceKind = "censored"
	kindUncensored sourceKind = "uncensored"
	kindFC2        sourceKind = "fc2"
	kindAny        sourceKind = "any" // aggregators that index everything
)

type metatubeSourceSpec struct {
	display  string
	kind     sourceKind
	priority int // baseline field priority for our merge
	factory  func() mt.MovieProvider
}

// metatubeSources are the NEW supplement sources exposed via metatube. Keys are
// our source names. The existing 7 are intentionally absent (handled by our own
// providers with CF/age-gate fixes).
var metatubeSources = map[string]metatubeSourceSpec{
	// ── uncensored makers ──
	"1pondo":         {"一本道", kindUncensored, 85, func() mt.MovieProvider { return onepondo.New() }},
	"10musume":       {"天然むすめ", kindUncensored, 85, func() mt.MovieProvider { return tenmusume.New() }},
	"caribbeancom":   {"カリビアンコム", kindUncensored, 85, func() mt.MovieProvider { return caribbeancom.New() }},
	"caribbeancompr": {"カリビアンコムプレミアム", kindUncensored, 85, func() mt.MovieProvider { return caribbeancompr.New() }},
	"pacopacomama":   {"パコパコママ", kindUncensored, 85, func() mt.MovieProvider { return pacopacomama.New() }},
	"muramura":       {"ムラムラってくる", kindUncensored, 82, func() mt.MovieProvider { return muramura.New() }},
	"heyzo":          {"HEYZO", kindUncensored, 85, func() mt.MovieProvider { return heyzo.New() }},
	"tokyo-hot":      {"Tokyo-Hot", kindUncensored, 85, func() mt.MovieProvider { return tokyohot.New() }},
	"heydouga":       {"Hey動画", kindUncensored, 80, func() mt.MovieProvider { return heydouga.New() }},
	"kin8tengoku":    {"金髪天國", kindUncensored, 82, func() mt.MovieProvider { return kin8tengoku.New() }},
	// ── amateur (uncensored) ──
	"h0930": {"H0930", kindUncensored, 80, func() mt.MovieProvider { return h0930.New() }},
	"h4610": {"H4610", kindUncensored, 80, func() mt.MovieProvider { return h4610.New() }},
	"c0930": {"C0930", kindUncensored, 80, func() mt.MovieProvider { return c0930.New() }},
	// ── FC2 ecosystem (supplements our own fc2) ──
	"fc2ppvdb": {"FC2-PPV-DB", kindFC2, 82, func() mt.MovieProvider { return fc2ppvdb.New() }},
	"fc2hub":   {"FC2HUB", kindFC2, 78, func() mt.MovieProvider { return fc2hub.New() }},
	"javfree":  {"JAVFREE", kindFC2, 70, func() mt.MovieProvider { return javfree.New() }},
	// ── extra censored / makers ──
	"sod":              {"SOD", kindCensored, 75, func() mt.MovieProvider { return sod.New() }},
	"duga":             {"DUGA", kindAny, 70, func() mt.MovieProvider { return duga.New() }},
	"getchu":           {"Getchu", kindCensored, 65, func() mt.MovieProvider { return getchu.New() }},
	"aventertainments": {"AV Entertainments", kindCensored, 65, func() mt.MovieProvider { return aventertainments.New() }},
	"faleno":           {"FALENO", kindCensored, 72, func() mt.MovieProvider { return faleno.New() }},
	"dahlia":           {"DAHLIA", kindCensored, 72, func() mt.MovieProvider { return dahlia.New() }},
	"madouqu":          {"麻豆区", kindCensored, 60, func() mt.MovieProvider { return madouqu.New() }},
	"mywife":           {"舞ワイフ", kindUncensored, 78, func() mt.MovieProvider { return mywife.New() }},
}

// kinds of the existing (non-metatube) sources, for routing.
var builtinSourceKinds = map[string]sourceKind{
	avbaseSourceName:     kindAny,
	fanzaSourceName:      kindCensored,
	mgstageSourceName:    kindCensored,
	javbusSourceName:     kindAny,
	jav321SourceName:     kindCensored,
	javlibrarySourceName: kindAny,
	fc2SourceName:        kindFC2,
}

func sourceKindOf(source string) sourceKind {
	source = normalizeSourceName(source)
	if spec, ok := metatubeSources[source]; ok {
		return spec.kind
	}
	if k, ok := builtinSourceKinds[source]; ok {
		return k
	}
	return kindAny
}

// numberFamilyOf classifies a movie number using metatube's classifier.
func numberFamilyOf(sourceMovieID string) sourceKind {
	n := strings.TrimSpace(sourceMovieID)
	switch {
	case number.IsFC2(n):
		return kindFC2
	case number.IsUncensored(n):
		return kindUncensored
	default:
		return kindCensored
	}
}

// sourceAppliesToNumber decides whether a source is worth querying for a number.
// "any" sources (aggregators) are always queried; otherwise the source kind must
// match the number family. Unknown/ambiguous → query (safe default).
func sourceAppliesToNumber(source, sourceMovieID string) bool {
	kind := sourceKindOf(source)
	if kind == kindAny {
		return true
	}
	return kind == numberFamilyOf(sourceMovieID)
}

func metatubeSourceNames() []string {
	names := make([]string, 0, len(metatubeSources))
	for name := range metatubeSources {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func metatubePriorityMap(baseline int) map[string]int {
	fields := []string{
		"title", "release_date", "runtime", "cover", "maker", "label",
		"series", "categories", "actresses", "samples", "summary", "score",
	}
	m := make(map[string]int, len(fields))
	for _, f := range fields {
		m[f] = baseline
	}
	return m
}

// metatubeSourceDescriptors / metatubeProviderCapabilities feed the same
// registry + capability tables our built-in sources use, so metatube sources
// participate in source health, budgets, the "all" fan-out and the UI.
func metatubeSourceDescriptors() []SourceDescriptor {
	out := make([]SourceDescriptor, 0, len(metatubeSources))
	for _, name := range metatubeSourceNames() {
		spec := metatubeSources[name]
		out = append(out, SourceDescriptor{
			Source:      name,
			DisplayName: spec.display,
			Detail:      true,
			Priority:    metatubePriorityMap(spec.priority),
		})
	}
	return out
}

func metatubeProviderCapabilities() []ProviderCapability {
	out := make([]ProviderCapability, 0, len(metatubeSources))
	for _, name := range metatubeSourceNames() {
		spec := metatubeSources[name]
		out = append(out, ProviderCapability{
			Source:         name,
			SupportsDetail: true,
			FieldPriority:  spec.priority,
		})
	}
	return out
}

type metatubeDetailProvider struct {
	source   string
	delegate mt.MovieProvider
}

func newMetatubeProvider(source string) (*metatubeDetailProvider, bool) {
	spec, ok := metatubeSources[normalizeSourceName(source)]
	if !ok {
		return nil, false
	}
	p := spec.factory()
	if proxy := getSourceProxyURL(); proxy != "" {
		if ps, ok := p.(mt.ProxySetter); ok {
			_ = ps.SetProxy(proxy)
		}
	}
	if ts, ok := p.(mt.RequestTimeoutSetter); ok {
		ts.SetRequestTimeout(30 * time.Second)
	}
	return &metatubeDetailProvider{source: normalizeSourceName(source), delegate: p}, true
}

func (p *metatubeDetailProvider) Source() string { return p.source }

func (p *metatubeDetailProvider) FetchMovieDetail(_ context.Context, sourceMovieID string) (MovieDetail, error) {
	id := p.delegate.NormalizeMovieID(strings.TrimSpace(sourceMovieID))
	if id == "" {
		return MovieDetail{}, fmt.Errorf("%s: unsupported source_movie_id %q", p.source, sourceMovieID)
	}
	info, err := p.delegate.GetMovieInfoByID(id)
	if err != nil {
		return MovieDetail{}, err
	}
	if info == nil || !info.IsValid() {
		return MovieDetail{}, fmt.Errorf("no candidate: %s detail not found for %s", p.source, sourceMovieID)
	}
	return movieInfoToDetail(p.source, sourceMovieID, info), nil
}

func movieInfoToDetail(source, requestID string, info *mtmodel.MovieInfo) MovieDetail {
	detail := MovieDetail{
		Source:           source,
		SourceMovieID:    firstNonEmpty(strings.TrimSpace(requestID), info.ID),
		SourceURL:        info.Homepage,
		RawNumber:        info.Number,
		NormalizedNumber: normalizeMovieNumber(info.Number),
		DisplayNumber:    displayDVDID(info.Number),
		Title:            info.Title,
		MakerName:        info.Maker,
		LabelName:        info.Label,
		SeriesName:       info.Series,
		CategoryNames:    []string(info.Genres),
		ActorNames:       []string(info.Actors),
		Summary:          info.Summary,
		CoverURL:         firstNonEmpty(info.BigCoverURL, info.CoverURL),
		CoverThumbURL:    firstNonEmpty(info.BigThumbURL, info.ThumbURL),
		SampleImageURLs:  []string(info.PreviewImages),
		SampleMovieURL:   firstNonEmpty(info.PreviewVideoURL, info.PreviewVideoHLSURL),
		FetchedAt:        time.Now().UTC(),
	}
	if info.Runtime > 0 {
		runtime := info.Runtime
		detail.RuntimeMins = &runtime
	}
	if info.Score > 0 {
		score := info.Score
		detail.Score = &score
	}
	if released := time.Time(info.ReleaseDate); !released.IsZero() {
		detail.ReleaseDate = &released
	}
	if raw, err := json.Marshal(info); err == nil {
		detail.RawData = raw
	}
	return detail
}
