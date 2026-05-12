package main

import "testing"

func TestBuildMovieNumberProfileCensoredAliases(t *testing.T) {
	profile := BuildMovieNumberProfile("SSNI-00644", avbaseSourceName)
	if profile.Family != MovieNumberFamilyDMMPadded {
		t.Fatalf("family = %s, want %s", profile.Family, MovieNumberFamilyDMMPadded)
	}
	if profile.CanonicalNumber != "SSNI644" {
		t.Fatalf("canonical = %q, want SSNI644", profile.CanonicalNumber)
	}
	assertProfileAlias(t, profile, "SSNI644", NumberAliasStrengthCanonical)
	assertProfileAlias(t, profile, "SSNI00644", NumberAliasStrengthStrong)
}

func TestBuildMovieNumberProfileFANZACID(t *testing.T) {
	profile := BuildMovieNumberProfile("125umd1010", fanzaSourceName)
	if profile.CanonicalNumber != "UMD1010" {
		t.Fatalf("canonical = %q, want UMD1010", profile.CanonicalNumber)
	}
	if profile.DisplayNumber != "UMD-1010" {
		t.Fatalf("display = %q, want UMD-1010", profile.DisplayNumber)
	}
	assertProfileAlias(t, profile, "UMD01010", NumberAliasStrengthStrong)
}

func TestBuildMovieNumberProfileFC2(t *testing.T) {
	profile := BuildMovieNumberProfile("FC2-PPV-001234567", javbusSourceName)
	if profile.Family != MovieNumberFamilyFC2 {
		t.Fatalf("family = %s, want %s", profile.Family, MovieNumberFamilyFC2)
	}
	if profile.CanonicalNumber != "FC2PPV1234567" {
		t.Fatalf("canonical = %q, want FC2PPV1234567", profile.CanonicalNumber)
	}
	assertProfileAlias(t, profile, "FC21234567", NumberAliasStrengthStrong)
}

func TestBuildMovieNumberProfileMGStageAmateur(t *testing.T) {
	profile := BuildMovieNumberProfile("259LUXU-1456", mgstageSourceName)
	if profile.Family != MovieNumberFamilyAmateurSuren {
		t.Fatalf("family = %s, want %s", profile.Family, MovieNumberFamilyAmateurSuren)
	}
	if profile.CanonicalNumber != "259LUXU1456" {
		t.Fatalf("canonical = %q, want 259LUXU1456", profile.CanonicalNumber)
	}
	assertProfileAlias(t, profile, "259LUXU1456", NumberAliasStrengthCanonical)
	assertProviderScopedAlias(t, profile, "LUXU1456", mgstageSourceName)
}

func TestBuildMovieNumberProfileFamilies(t *testing.T) {
	tests := []struct {
		raw    string
		source string
		want   MovieNumberFamily
	}{
		{raw: "HEYZO-1234", source: javbusSourceName, want: MovieNumberFamilyUncensored},
		{raw: "Tokyo.Hot.21.02.01", source: javbusSourceName, want: MovieNumberFamilyWesternDate},
		{raw: "MD-0125", source: javbusSourceName, want: MovieNumberFamilyDomestic},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			profile := BuildMovieNumberProfile(tt.raw, tt.source)
			if profile.Family != tt.want {
				t.Fatalf("family = %s, want %s", profile.Family, tt.want)
			}
		})
	}
}

func assertProfileAlias(t *testing.T, profile MovieNumberProfile, normalized string, strength NumberAliasStrength) {
	t.Helper()
	normalized = normalizeMovieAliasValue(normalized)
	for _, alias := range profile.Aliases {
		if alias.Normalized == normalized && alias.Strength == strength {
			return
		}
	}
	t.Fatalf("alias %s with strength %s not found in %+v", normalized, strength, profile.Aliases)
}

func assertProviderScopedAlias(t *testing.T, profile MovieNumberProfile, normalized string, source string) {
	t.Helper()
	normalized = normalizeMovieAliasValue(normalized)
	for _, alias := range profile.Aliases {
		if alias.Normalized == normalized && alias.Scope == NumberAliasScopeProvider && alias.Source == source {
			return
		}
	}
	t.Fatalf("provider alias %s/%s not found in %+v", normalized, source, profile.Aliases)
}
