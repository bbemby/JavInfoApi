package main

import "testing"

func TestProviderContractsKeepRegistryAndCapabilityListInSync(t *testing.T) {
	registry := DefaultSourceRegistry()
	capabilities := providerCapabilityList()
	if len(capabilities) != len(allKnownSupplementSources()) {
		t.Fatalf("capability count = %d, known source count = %d", len(capabilities), len(allKnownSupplementSources()))
	}

	seen := map[string]bool{}
	for _, capability := range capabilities {
		source := normalizeSourceName(capability.Source)
		if seen[source] {
			t.Fatalf("duplicate provider capability for %s", source)
		}
		seen[source] = true
		descriptor, ok := registry.Get(source)
		if !ok {
			t.Fatalf("capability source %s missing from registry", source)
		}
		if capability.SupportsFilmography != descriptor.Filmography {
			t.Fatalf("%s filmography capability mismatch: list=%v registry=%v", source, capability.SupportsFilmography, descriptor.Filmography)
		}
		if capability.SupportsSearch != descriptor.Search {
			t.Fatalf("%s search capability mismatch: list=%v registry=%v", source, capability.SupportsSearch, descriptor.Search)
		}
		if capability.SupportsDetail != descriptor.Detail {
			t.Fatalf("%s detail capability mismatch: list=%v registry=%v", source, capability.SupportsDetail, descriptor.Detail)
		}
	}
	for _, source := range allKnownSupplementSources() {
		if !seen[source] {
			t.Fatalf("known source %s missing from providerCapabilityList", source)
		}
	}
}

func TestProviderContractsMatchDeclaredCapabilities(t *testing.T) {
	registry := DefaultSourceRegistry()
	for _, source := range allKnownSupplementSources() {
		descriptor, ok := registry.Get(source)
		if !ok {
			t.Fatalf("source %q missing from registry", source)
		}
		if descriptor.Detail {
			provider, ok := newDetailProvider(source)
			if !ok || provider == nil {
				t.Fatalf("%s declares detail support without runtime provider", source)
			}
			if got := normalizeSourceName(provider.Source()); got != source {
				t.Fatalf("%s detail provider Source() = %q", source, got)
			}
		}
		if descriptor.Search {
			provider, ok := newSearchProvider(source)
			if !ok || provider == nil {
				t.Fatalf("%s declares search support without runtime provider", source)
			}
			if got := normalizeSourceName(provider.Source()); got != source {
				t.Fatalf("%s search provider Source() = %q", source, got)
			}
		}
		if descriptor.Filmography {
			provider, ok := newFilmographyProvider(source)
			if !ok || provider == nil {
				t.Fatalf("%s declares filmography support without runtime provider", source)
			}
			if got := normalizeSourceName(provider.Source()); got != source {
				t.Fatalf("%s filmography provider Source() = %q", source, got)
			}
		}
	}
}

func TestProviderContractsHaveFieldPrioritiesForDetailSources(t *testing.T) {
	registry := DefaultSourceRegistry()
	requiredFields := []string{"title", "release_date", "cover", "actresses", "samples"}
	for _, source := range allDetailProviderSources() {
		descriptor, ok := registry.Get(source)
		if !ok {
			t.Fatalf("detail source %q missing from registry", source)
		}
		for _, field := range requiredFields {
			if descriptor.Priority[field] <= 0 {
				t.Fatalf("%s priority for %s = %d, want positive", source, field, descriptor.Priority[field])
			}
		}
	}
}
