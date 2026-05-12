package main

import "testing"

func TestBuildImageURLKeepsAbsoluteURL(t *testing.T) {
	raw := "https://pics.dmm.co.jp/mono/movie/adult/125umd1010/125umd1010ps.jpg"
	got := buildImageURL(&raw, "supplement")
	if got == nil || *got != raw {
		t.Fatalf("buildImageURL absolute = %v, want %q", got, raw)
	}
}
