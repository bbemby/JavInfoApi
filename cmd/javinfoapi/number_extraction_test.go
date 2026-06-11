package main

import "testing"

func TestExtractMovieNumberFromFilenameStripsNoiseAndKeepsVariantTags(t *testing.T) {
	extraction := ExtractMovieNumberFromFilename("/downloads/xxx.com@ABP-588-1080p-C.mp4")
	if extraction.Extracted != "ABP-588" {
		t.Fatalf("extracted = %q, want ABP-588", extraction.Extracted)
	}
	if extraction.FamilyHint != MovieNumberFamilyCensoredJP {
		t.Fatalf("family hint = %s, want %s", extraction.FamilyHint, MovieNumberFamilyCensoredJP)
	}
	if !hasStringItem(extraction.VariantTags, MovieVariantTagChineseSubtitles) {
		t.Fatalf("variant tags = %#v, want chinese subtitles", extraction.VariantTags)
	}
	if extraction.PartNumber != 0 {
		t.Fatalf("part number = %d, want 0", extraction.PartNumber)
	}

	profile := BuildMovieNumberProfile(extraction.Extracted, localFileSourceName)
	if profile.CanonicalNumber != "ABP588" {
		t.Fatalf("canonical = %q, want ABP588", profile.CanonicalNumber)
	}
}

func TestExtractMovieNumberFromFilenameKeepsFC2PartOutOfIdentity(t *testing.T) {
	extraction := ExtractMovieNumberFromFilename("/media/FC2PPV-1123457-2.mp4")
	if extraction.Extracted != "FC2-PPV-1123457" {
		t.Fatalf("extracted = %q, want FC2-PPV-1123457", extraction.Extracted)
	}
	if extraction.FamilyHint != MovieNumberFamilyFC2 {
		t.Fatalf("family hint = %s, want %s", extraction.FamilyHint, MovieNumberFamilyFC2)
	}
	if extraction.PartNumber != 2 {
		t.Fatalf("part number = %d, want 2", extraction.PartNumber)
	}

	profile := BuildMovieNumberProfile(extraction.Extracted, localFileSourceName)
	if profile.CanonicalNumber != "FC2PPV1123457" {
		t.Fatalf("canonical = %q, want FC2PPV1123457", profile.CanonicalNumber)
	}
}

func TestExtractMovieNumberFromFilenameUsesParentFolderWhenFilenameIsOpaque(t *testing.T) {
	extraction := ExtractMovieNumberFromFilename("/media/SIRO-1234-C/main.mp4")
	if extraction.Extracted != "SIRO-1234" {
		t.Fatalf("extracted = %q, want SIRO-1234", extraction.Extracted)
	}
	if extraction.FamilyHint != MovieNumberFamilyAmateurSuren {
		t.Fatalf("family hint = %s, want %s", extraction.FamilyHint, MovieNumberFamilyAmateurSuren)
	}
	if !hasStringItem(extraction.VariantTags, MovieVariantTagChineseSubtitles) {
		t.Fatalf("variant tags = %#v, want chinese subtitles", extraction.VariantTags)
	}
}

func hasStringItem(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}
