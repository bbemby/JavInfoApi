package main

import (
	"reflect"
	"testing"
)

func TestAllFilmographyProviderSourcesAreImplemented(t *testing.T) {
	sources := allFilmographyProviderSources()
	if len(sources) == 0 {
		t.Fatal("expected at least one 鸡源")
	}
	if sources[0] != avbaseSourceName {
		t.Fatalf("avbase must lead so it seeds the anchor; got %v", sources)
	}
	for _, s := range sources {
		if _, ok := newFilmographyProvider(s); !ok {
			t.Fatalf("source %q advertised filmography but has no provider", s)
		}
	}
	// JavBus is now an implemented 鸡源 and must be in the set.
	found := false
	for _, s := range sources {
		if s == javbusSourceName {
			found = true
		}
	}
	if !found {
		t.Fatalf("javbus should be an implemented 鸡源; got %v", sources)
	}
}

func TestFilmographyJobSourcesFor(t *testing.T) {
	all := allFilmographyProviderSources()

	if got, ok := filmographyJobSourcesFor("all"); !ok || !reflect.DeepEqual(got, all) {
		t.Fatalf(`"all" = %v ok=%v, want %v`, got, ok, all)
	}
	if got, ok := filmographyJobSourcesFor(""); !ok || !reflect.DeepEqual(got, all) {
		t.Fatalf(`"" = %v ok=%v, want all sources`, got, ok)
	}
	if got, ok := filmographyJobSourcesFor("javbus"); !ok || !reflect.DeepEqual(got, []string{javbusSourceName}) {
		t.Fatalf(`"javbus" = %v ok=%v, want [javbus]`, got, ok)
	}
	if got, ok := filmographyJobSourcesFor("fanza"); ok {
		t.Fatalf(`"fanza" is a 蛋源 not 鸡源; want ok=false, got %v`, got)
	}
	if _, ok := filmographyJobSourcesFor("nonsense"); ok {
		t.Fatal(`"nonsense" should not resolve`)
	}
}
