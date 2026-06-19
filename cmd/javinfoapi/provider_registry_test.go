package main

import "testing"

func TestDefaultSourceRegistry(t *testing.T) {
	registry := DefaultSourceRegistry()

	avbase, ok := registry.Get("avbase")
	if !ok {
		t.Fatal("expected avbase descriptor")
	}
	if !avbase.Filmography || !avbase.Detail {
		t.Fatalf("avbase capabilities = filmography:%v detail:%v, want both true", avbase.Filmography, avbase.Detail)
	}
	if avbase.Priority["filmography"] <= avbase.Priority["title"] {
		t.Fatalf("avbase should be stronger for filmography than title: %+v", avbase.Priority)
	}

	fanza, ok := registry.Get("fanza")
	if !ok {
		t.Fatal("expected fanza descriptor")
	}
	if fanza.Filmography {
		t.Fatal("fanza should not be enabled as an initial filmography source")
	}
	if !fanza.Search || !fanza.Detail {
		t.Fatalf("fanza capabilities = search:%v detail:%v, want both true", fanza.Search, fanza.Detail)
	}
	if fanza.Priority["cover"] < 90 {
		t.Fatalf("fanza cover priority = %d, want official-source priority", fanza.Priority["cover"])
	}

	if registry.Supports("missing", SourceCapabilityDetail) {
		t.Fatal("missing source should not support detail")
	}
	if !registry.Supports("mgstage", SourceCapabilityDetail) {
		t.Fatal("mgstage should support detail")
	}
	if registry.Supports("mgstage", SourceCapabilityFilmography) {
		t.Fatal("mgstage has no filmography implementation and must not advertise it")
	}
	if !registry.Supports("javbus", SourceCapabilityFilmography) {
		t.Fatal("javbus is an implemented 鸡源 and should support filmography")
	}
	if !registry.Supports("javlibrary", SourceCapabilityDetail) || !registry.Supports("javlibrary", SourceCapabilitySearch) {
		t.Fatal("javlibrary should support detail and search")
	}
	if !registry.Supports("fc2", SourceCapabilityDetail) || !registry.Supports("fc2", SourceCapabilitySearch) {
		t.Fatal("fc2 should support detail and search")
	}
	if registry.Supports("fc2", SourceCapabilityFilmography) {
		t.Fatal("fc2 should not support filmography")
	}
}
