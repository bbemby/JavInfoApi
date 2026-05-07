package main

import "testing"

func TestNormalizeMovieNumber(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "hyphenated", raw: "ABP-588", want: "ABP588"},
		{name: "lowercase", raw: "abp588", want: "ABP588"},
		{name: "avbase prefix", raw: "prestige:ABP-588", want: "ABP588"},
		{name: "underscore", raw: "SSIS_00123", want: "SSIS00123"},
		{name: "spaces", raw: "  midv 001  ", want: "MIDV001"},
		{name: "empty", raw: "", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := normalizeMovieNumber(tt.raw)
			if got != tt.want {
				t.Fatalf("normalizeMovieNumber(%q) = %q, want %q", tt.raw, got, tt.want)
			}
		})
	}
}

func TestAVBaseSourceMovieID(t *testing.T) {
	sourceMovieID, rawNumber, normalized := avbaseMovieIdentity("prestige", "ABP-588")
	if sourceMovieID != "prestige:ABP-588" {
		t.Fatalf("sourceMovieID = %q", sourceMovieID)
	}
	if rawNumber != "ABP-588" {
		t.Fatalf("rawNumber = %q", rawNumber)
	}
	if normalized != "ABP588" {
		t.Fatalf("normalized = %q", normalized)
	}

	sourceMovieID, rawNumber, normalized = avbaseMovieIdentity("", "SSIS-123")
	if sourceMovieID != "SSIS-123" || rawNumber != "SSIS-123" || normalized != "SSIS123" {
		t.Fatalf("identity without prefix = (%q, %q, %q)", sourceMovieID, rawNumber, normalized)
	}
}
