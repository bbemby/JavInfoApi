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

func TestDisplayDVDID(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "canonical letters numbers", raw: "SIVR438", want: "SIVR-438"},
		{name: "numeric studio prefix", raw: "300MAAN778", want: "300MAAN-778"},
		{name: "already hyphenated", raw: "sivr-438", want: "SIVR-438"},
		{name: "prefix with leading zeros", raw: "SSIS00123", want: "SSIS-00123"},
		{name: "avbase source movie id", raw: "prestige:SIVR-438", want: "SIVR-438"},
		{name: "fc2 keeps site style", raw: "FC2PPV1234567", want: "FC2-PPV-1234567"},
		{name: "unknown without digits", raw: "UNKNOWN", want: "UNKNOWN"},
		{name: "empty", raw: "", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := displayDVDID(tt.raw)
			if got != tt.want {
				t.Fatalf("displayDVDID(%q) = %q, want %q", tt.raw, got, tt.want)
			}
		})
	}
}

func TestR18ContentIDCandidates(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want []string
	}{
		{name: "keeps canonical untouched", raw: "SIVR-397", want: []string{"sivr397", "sivr0397", "sivr00397"}},
		{name: "content id with padding", raw: "sivr00397", want: []string{"sivr00397", "sivr397", "sivr0397"}},
		{name: "three digit number has no duplicate candidates", raw: "ABP-588", want: []string{"abp588", "abp0588", "abp00588"}},
		{name: "already five digits", raw: "SSIS-00123", want: []string{"ssis00123", "ssis123", "ssis0123"}},
		{name: "non letter prefix is conservative", raw: "3DSVR-1949", want: []string{"3dsvr1949"}},
		{name: "fc2 is conservative", raw: "FC2-PPV-1234567", want: []string{"fc2ppv1234567"}},
		{name: "empty", raw: "", want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := r18ContentIDCandidates(tt.raw)
			if len(got) != len(tt.want) {
				t.Fatalf("r18ContentIDCandidates(%q) = %#v, want %#v", tt.raw, got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("r18ContentIDCandidates(%q) = %#v, want %#v", tt.raw, got, tt.want)
				}
			}
			if normalized := normalizeMovieNumber(tt.raw); normalized == "" && len(got) != 0 {
				t.Fatalf("empty normalized number produced candidates: %#v", got)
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
