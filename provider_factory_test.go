package main

import "testing"

func TestNewDetailProviderSupportsAVBaseAndFANZA(t *testing.T) {
	avbase, ok := newDetailProvider("avbase")
	if !ok || avbase == nil || avbase.Source() != "avbase" {
		t.Fatalf("avbase detail provider = (%T, %v)", avbase, ok)
	}
	fanza, ok := newDetailProvider("fanza")
	if !ok || fanza == nil || fanza.Source() != fanzaSourceName {
		t.Fatalf("fanza detail provider = (%T, %v)", fanza, ok)
	}
}

func TestNewSearchProviderSupportsFANZA(t *testing.T) {
	provider, ok := newSearchProvider("fanza")
	if !ok || provider == nil || provider.Source() != fanzaSourceName {
		t.Fatalf("fanza search provider = (%T, %v)", provider, ok)
	}
	if provider, ok := newSearchProvider("avbase"); ok || provider != nil {
		t.Fatalf("avbase search provider = (%T, %v), want unsupported", provider, ok)
	}
}

func TestNewProvidersSupportFC2(t *testing.T) {
	detail, ok := newDetailProvider("fc2")
	if !ok || detail == nil || detail.Source() != fc2SourceName {
		t.Fatalf("fc2 detail provider = (%T, %v)", detail, ok)
	}
	search, ok := newSearchProvider("fc2")
	if !ok || search == nil || search.Source() != fc2SourceName {
		t.Fatalf("fc2 search provider = (%T, %v)", search, ok)
	}
}

func TestSupportsDetailJobSourceAllowsAll(t *testing.T) {
	if !supportsDetailJobSource("all") {
		t.Fatal("source=all should be accepted for detail jobs")
	}
	if supportsDetailJobSource("missing") {
		t.Fatal("missing source should not be accepted for detail jobs")
	}
}
