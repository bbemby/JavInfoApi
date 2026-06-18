package main

import "testing"

func TestProviderCapabilitiesDeclareCatalogueAndDetailRoles(t *testing.T) {
	caps := providerCapabilities()

	if !caps[avbaseSourceName].SupportsFilmography || !caps[avbaseSourceName].SupportsDetail {
		t.Fatalf("avbase capabilities = %+v, want filmography and detail", caps[avbaseSourceName])
	}
	if !caps[fanzaSourceName].SupportsSearch || !caps[fanzaSourceName].SupportsDetail || caps[fanzaSourceName].SupportsFilmography {
		t.Fatalf("fanza capabilities = %+v, want search/detail only", caps[fanzaSourceName])
	}
}

func TestAllDetailProviderSourcesUseCapabilityOrder(t *testing.T) {
	got := allDetailProviderSources()
	// The built-in 7 must remain the ordered prefix; metatube-backed sources
	// follow (order matters for source ranking in the fan-out).
	builtin := []string{avbaseSourceName, fanzaSourceName, mgstageSourceName, javbusSourceName, jav321SourceName, javlibrarySourceName, fc2SourceName}
	if len(got) < len(builtin) {
		t.Fatalf("sources = %+v, want at least builtin %+v", got, builtin)
	}
	for i := range builtin {
		if got[i] != builtin[i] {
			t.Fatalf("sources[%d] = %q, want %q; all = %+v", i, got[i], builtin[i], got)
		}
	}
	seen := map[string]bool{}
	for _, s := range got {
		seen[s] = true
	}
	for _, s := range metatubeSourceNames() {
		if !seen[s] {
			t.Fatalf("metatube source %q missing from detail provider sources %+v", s, got)
		}
	}
}

func TestSupplementSourceCapabilitiesExposeRegistryAndRuntimeStatus(t *testing.T) {
	sources := supplementSourceCapabilities()
	bySource := map[string]SupplementSourceCapability{}
	for _, source := range sources {
		bySource[source.Source] = source
	}

	avbase := bySource[avbaseSourceName]
	if !avbase.SupportsFilmography || !avbase.SupportsDetail || !avbase.RuntimeFilmography || !avbase.RuntimeDetail {
		t.Fatalf("avbase capability = %+v, want implemented filmography/detail", avbase)
	}
	fanza := bySource[fanzaSourceName]
	if fanza.SupportsFilmography || !fanza.SupportsSearch || !fanza.RuntimeSearch || !fanza.RuntimeDetail {
		t.Fatalf("fanza capability = %+v, want search/detail runtime only", fanza)
	}
	javlibrary := bySource[javlibrarySourceName]
	if !javlibrary.SupportsSearch || !javlibrary.SupportsDetail || !javlibrary.RuntimeSearch || !javlibrary.RuntimeDetail {
		t.Fatalf("javlibrary capability = %+v, want registered and implemented search/detail", javlibrary)
	}
	fc2 := bySource[fc2SourceName]
	if fc2.SupportsFilmography || !fc2.SupportsSearch || !fc2.SupportsDetail || !fc2.RuntimeSearch || !fc2.RuntimeDetail {
		t.Fatalf("fc2 capability = %+v, want search/detail runtime only", fc2)
	}
}
