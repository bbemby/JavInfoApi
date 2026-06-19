package main

import "strings"

const allSourceName = "all"

const (
	mgstageSourceName    = "mgstage"
	javbusSourceName     = "javbus"
	jav321SourceName     = "jav321"
	javlibrarySourceName = "javlibrary"
	fc2SourceName        = "fc2"
)

func normalizeSourceName(source string) string {
	return strings.ToLower(strings.TrimSpace(source))
}

func isAllSource(source string) bool {
	return normalizeSourceName(source) == allSourceName
}

func supportsDetailJobSource(source string) bool {
	if isAllSource(source) {
		return true
	}
	_, ok := newDetailProvider(source)
	return ok
}

func providerCapabilityList() []ProviderCapability {
	builtin := []ProviderCapability{
		{Source: avbaseSourceName, SupportsFilmography: true, SupportsDetail: true, FieldPriority: 80},
		{Source: fanzaSourceName, SupportsSearch: true, SupportsDetail: true, FieldPriority: 95},
		{Source: mgstageSourceName, SupportsSearch: true, SupportsDetail: true, FieldPriority: 90},
		{Source: javbusSourceName, SupportsFilmography: true, SupportsSearch: true, SupportsDetail: true, FieldPriority: 70},
		{Source: jav321SourceName, SupportsSearch: true, SupportsDetail: true, FieldPriority: 65},
		{Source: javlibrarySourceName, SupportsSearch: true, SupportsDetail: true, FieldPriority: 60},
		{Source: fc2SourceName, SupportsSearch: true, SupportsDetail: true, FieldPriority: 88},
	}
	return append(builtin, metatubeProviderCapabilities()...)
}

func providerCapabilities() map[string]ProviderCapability {
	capabilities := map[string]ProviderCapability{}
	for _, capability := range providerCapabilityList() {
		capabilities[capability.Source] = capability
	}
	return capabilities
}

func supplementSourceCapabilities() []SupplementSourceCapability {
	registry := DefaultSourceRegistry()
	sources := []SupplementSourceCapability{}
	for _, source := range allKnownSupplementSources() {
		descriptor, ok := registry.Get(source)
		if !ok {
			continue
		}
		_, runtimeFilmography := newFilmographyProvider(source)
		_, runtimeSearch := newSearchProvider(source)
		_, runtimeDetail := newDetailProvider(source)
		sources = append(sources, SupplementSourceCapability{
			Source:               descriptor.Source,
			DisplayName:          descriptor.DisplayName,
			SupportsFilmography:  descriptor.Filmography,
			SupportsSearch:       descriptor.Search,
			SupportsDetail:       descriptor.Detail,
			SupportsActorResolve: descriptor.ActorResolve,
			RuntimeFilmography:   runtimeFilmography,
			RuntimeSearch:        runtimeSearch,
			RuntimeDetail:        runtimeDetail,
			FieldPriority:        descriptor.Priority,
		})
	}
	return sources
}

func allKnownSupplementSources() []string {
	builtin := []string{avbaseSourceName, fanzaSourceName, mgstageSourceName, javbusSourceName, jav321SourceName, javlibrarySourceName, fc2SourceName}
	return append(builtin, metatubeSourceNames()...)
}

func allDetailProviderSources() []string {
	sources := []string{}
	for _, capability := range providerCapabilityList() {
		if capability.SupportsDetail {
			sources = append(sources, capability.Source)
		}
	}
	return sources
}

func allSearchProviderSources() []string {
	sources := []string{}
	for _, capability := range providerCapabilityList() {
		if capability.SupportsSearch {
			sources = append(sources, capability.Source)
		}
	}
	return sources
}

// allFilmographyProviderSources returns the 鸡源 that both advertise filmography
// capability AND have a working implementation (newFilmographyProvider). AVBase
// is listed first so it seeds the anchor set before other sources merge in.
func allFilmographyProviderSources() []string {
	sources := []string{}
	for _, capability := range providerCapabilityList() {
		if !capability.SupportsFilmography {
			continue
		}
		if _, ok := newFilmographyProvider(capability.Source); !ok {
			continue
		}
		sources = append(sources, capability.Source)
	}
	return sources
}

// filmographyJobSourcesFor resolves the requested source into the concrete list
// of 鸡源 to enqueue. "all" (or empty) fans out across every implemented 鸡源;
// a concrete source enqueues just that one. The second return is false when the
// requested source is neither "all" nor an implemented 鸡源.
func filmographyJobSourcesFor(source string) ([]string, bool) {
	source = strings.TrimSpace(strings.ToLower(source))
	if source == "" || source == allSourceName {
		all := allFilmographyProviderSources()
		return all, len(all) > 0
	}
	source = normalizeSourceName(source)
	for _, candidate := range allFilmographyProviderSources() {
		if candidate == source {
			return []string{source}, true
		}
	}
	return nil, false
}

func newFilmographyProvider(source string) (FilmographyProvider, bool) {
	switch normalizeSourceName(source) {
	case avbaseSourceName:
		return NewAVBaseClient(), true
	case javbusSourceName:
		return NewJavBusClient(), true
	default:
		return nil, false
	}
}

func newDetailProvider(source string) (DetailProvider, bool) {
	switch normalizeSourceName(source) {
	case avbaseSourceName:
		return NewAVBaseClient(), true
	case fanzaSourceName:
		return NewFANZAClient(), true
	case mgstageSourceName:
		return NewMGStageClient(), true
	case javbusSourceName:
		return NewJavBusClient(), true
	case jav321SourceName:
		return NewJav321Client(), true
	case javlibrarySourceName:
		return NewJavLibraryClient(), true
	case fc2SourceName:
		return NewFC2Client(), true
	default:
		// New supplement sources are served via the metatube adapter.
		if p, ok := newMetatubeProvider(source); ok {
			return p, true
		}
		return nil, false
	}
}

func newSearchProvider(source string) (SearchProvider, bool) {
	switch normalizeSourceName(source) {
	case fanzaSourceName:
		return NewFANZAClient(), true
	case mgstageSourceName:
		return NewMGStageClient(), true
	case javbusSourceName:
		return NewJavBusClient(), true
	case jav321SourceName:
		return NewJav321Client(), true
	case javlibrarySourceName:
		return NewJavLibraryClient(), true
	case fc2SourceName:
		return NewFC2Client(), true
	default:
		return nil, false
	}
}
