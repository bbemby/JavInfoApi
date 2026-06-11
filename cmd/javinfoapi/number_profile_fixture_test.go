package main

import "testing"

func TestMovieNumberProfileCurrentFixtureMatrix(t *testing.T) {
	tests := []struct {
		name        string
		raw         string
		source      string
		family      MovieNumberFamily
		canonical   string
		display     string
		alias       string
		aliasSource string
		aliasScoped bool
	}{
		{
			name:      "plain censored dvd",
			raw:       "ABP-588",
			source:    avbaseSourceName,
			family:    MovieNumberFamilyCensoredJP,
			canonical: "ABP588",
			display:   "ABP-588",
		},
		{
			name:      "padded dmm style number",
			raw:       "SSNI-00644",
			source:    avbaseSourceName,
			family:    MovieNumberFamilyDMMPadded,
			canonical: "SSNI644",
			display:   "SSNI-644",
			alias:     "SSNI00644",
		},
		{
			name:      "fanza cid parses to dvd number",
			raw:       "125umd1010",
			source:    fanzaSourceName,
			family:    MovieNumberFamilyDMMPadded,
			canonical: "UMD1010",
			display:   "UMD-1010",
			alias:     "UMD01010",
		},
		{
			name:        "mgstage amateur keeps site prefix globally",
			raw:         "259LUXU-1456",
			source:      mgstageSourceName,
			family:      MovieNumberFamilyAmateurSuren,
			canonical:   "259LUXU1456",
			display:     "259LUXU-1456",
			alias:       "LUXU1456",
			aliasSource: mgstageSourceName,
			aliasScoped: true,
		},
		{
			name:      "fc2 article identity",
			raw:       "FC2-PPV-001234567",
			source:    fc2SourceName,
			family:    MovieNumberFamilyFC2,
			canonical: "FC2PPV1234567",
			display:   "FC2-PPV-1234567",
			alias:     "FC21234567",
		},
		{
			name:      "heyzo is uncensored family",
			raw:       "HEYZO-1234",
			source:    javbusSourceName,
			family:    MovieNumberFamilyUncensored,
			canonical: "HEYZO1234",
			display:   "HEYZO-1234",
		},
		{
			name:      "domestic family",
			raw:       "MD-0125",
			source:    javbusSourceName,
			family:    MovieNumberFamilyDomestic,
			canonical: "MD0125",
			display:   "MD-0125",
		},
		{
			name:      "western date family",
			raw:       "x-art.22.01.01",
			source:    javbusSourceName,
			family:    MovieNumberFamilyWesternDate,
			canonical: "XART220101",
			display:   "X-ART.22.01.01",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			profile := BuildMovieNumberProfile(tt.raw, tt.source)
			if profile.Family != tt.family {
				t.Fatalf("family = %s, want %s", profile.Family, tt.family)
			}
			if profile.CanonicalNumber != tt.canonical {
				t.Fatalf("canonical = %q, want %q", profile.CanonicalNumber, tt.canonical)
			}
			if profile.DisplayNumber != tt.display {
				t.Fatalf("display = %q, want %q", profile.DisplayNumber, tt.display)
			}
			if tt.alias == "" {
				return
			}
			if tt.aliasScoped {
				assertProviderScopedAlias(t, profile, tt.alias, tt.aliasSource)
				return
			}
			assertProfileAlias(t, profile, tt.alias, NumberAliasStrengthStrong)
		})
	}
}

func TestMovieNumberProfileKeepsUncensoredSiteNumbersOutOfDVDFormatting(t *testing.T) {
	tests := []struct {
		name      string
		raw       string
		canonical string
		display   string
	}{
		{name: "caribbeancom date serial", raw: "carib-123456-123", canonical: "CARIB123456123", display: "CARIB-123456-123"},
		{name: "1pondo date serial", raw: "1pon-123456-123", canonical: "1PON123456123", display: "1PON-123456-123"},
		{name: "heydouga date serial", raw: "heydouga-1234-567", canonical: "HEYDOUGA1234567", display: "HEYDOUGA-1234-567"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			profile := BuildMovieNumberProfile(tt.raw, javbusSourceName)
			if profile.Family != MovieNumberFamilyUncensored {
				t.Fatalf("family = %s, want %s", profile.Family, MovieNumberFamilyUncensored)
			}
			if profile.CanonicalNumber != tt.canonical {
				t.Fatalf("canonical = %q, want %q", profile.CanonicalNumber, tt.canonical)
			}
			if profile.DisplayNumber != tt.display {
				t.Fatalf("display = %q, want %q", profile.DisplayNumber, tt.display)
			}
		})
	}
}
