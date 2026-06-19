package main

import (
	"testing"
	"time"
)

func TestDecideMovieMatchExactSingleAutoMatches(t *testing.T) {
	profile := BuildMovieNumberProfile("SIVR-397", avbaseSourceName)
	decision := DecideMovieMatch(profile, MovieMatchInput{Source: avbaseSourceName}, []r18MovieCandidate{
		{ContentID: "sivr00397", DvdID: "SIVR-397"},
	})
	if decision.MatchStatus != MatchStatusMatchedR18 || decision.MatchedContentID != "sivr00397" {
		t.Fatalf("decision = %+v, want auto match sivr00397", decision)
	}
}

func TestDecideMovieMatchDropsMetadataOnlyCandidate(t *testing.T) {
	releaseDate := time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC)
	profile := BuildMovieNumberProfile("BDST-10501", avbaseSourceName)
	// GAV-321 shares neither canonical number nor alias with BDST-10501; it only
	// overlaps on release date + actress. It must NOT become a match candidate.
	decision := DecideMovieMatch(profile, MovieMatchInput{
		Source:      avbaseSourceName,
		ReleaseDate: &releaseDate,
		ActorNames:  []string{"Lily"},
	}, []r18MovieCandidate{
		{ContentID: "gav00321", DvdID: "GAV-321", ReleaseDate: &releaseDate, ActressNames: []string{"Lily"}},
	})
	if len(decision.Candidates) != 0 {
		t.Fatalf("candidates = %+v, want none (metadata-only row must be dropped)", decision.Candidates)
	}
	if decision.MatchStatus != MatchStatusSupplementOnly {
		t.Fatalf("status = %s, want supplement_only", decision.MatchStatus)
	}
}

func TestDecideMovieMatchKeepsNumberLinkedCandidateAlongsideNoise(t *testing.T) {
	releaseDate := time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC)
	profile := BuildMovieNumberProfile("BDST-10501", avbaseSourceName)
	decision := DecideMovieMatch(profile, MovieMatchInput{
		Source:      avbaseSourceName,
		ReleaseDate: &releaseDate,
		ActorNames:  []string{"Lily"},
	}, []r18MovieCandidate{
		{ContentID: "gav00321", DvdID: "GAV-321", ReleaseDate: &releaseDate, ActressNames: []string{"Lily"}},
		{ContentID: "bdst10501", DvdID: "BDST-10501", ReleaseDate: &releaseDate, ActressNames: []string{"Lily"}},
	})
	if len(decision.Candidates) != 1 || decision.Candidates[0].ContentID != "bdst10501" {
		t.Fatalf("candidates = %+v, want only the number-linked bdst10501", decision.Candidates)
	}
}

func TestDecideMovieMatchMultipleRowsOfSameWorkAutoMatch(t *testing.T) {
	// The r18 dump lists one work several times (mono/digital/rental rows
	// sharing a dvd_id). That tie used to demote the decision to "candidate",
	// which in production left ~95% of exact-number filmography hits
	// unmatched (白石茉莉奈: 206/215 exact hits stuck as supplement_only).
	// Same-work ties must auto match the best row.
	profile := BuildMovieNumberProfile("SIVR-397", avbaseSourceName)
	decision := DecideMovieMatch(profile, MovieMatchInput{Source: avbaseSourceName}, []r18MovieCandidate{
		{ContentID: "sivr00397", DvdID: "SIVR-397"},
		{ContentID: "sivr397", DvdID: "SIVR-397"},
	})
	if decision.MatchStatus != MatchStatusMatchedR18 || decision.MatchedContentID == "" {
		t.Fatalf("decision = %+v, want auto match across same-work rows", decision)
	}
}

func TestTopCandidatesAreSameWork(t *testing.T) {
	// mono/digital rows of one work (padded vs plain content_id) → same work.
	same := topCandidatesAreSameWork([]MovieMatchCandidate{
		{ContentID: "juq00473", DvdID: "JUQ-473", Score: 95},
		{ContentID: "juq473", DvdID: "JUQ-473", Score: 90},
	}, 95)
	if !same {
		t.Fatalf("want same-work identity for mono/digital rows of JUQ-473")
	}

	// Close candidates from different works must NOT count as same work.
	diff := topCandidatesAreSameWork([]MovieMatchCandidate{
		{ContentID: "isd101", DvdID: "ISD-101", Score: 95},
		{ContentID: "isd00102", DvdID: "ISD-102", Score: 90},
	}, 95)
	if diff {
		t.Fatalf("want different-work identities for ISD-101 vs ISD-102")
	}

	// Candidates outside the 10-point ambiguity window are irrelevant.
	windowed := topCandidatesAreSameWork([]MovieMatchCandidate{
		{ContentID: "juq00473", DvdID: "JUQ-473", Score: 95},
		{ContentID: "isd00102", DvdID: "ISD-102", Score: 20},
	}, 95)
	if !windowed {
		t.Fatalf("low-score candidate outside window must not break same-work detection")
	}

	// Unparseable identity → conservative false.
	unknown := topCandidatesAreSameWork([]MovieMatchCandidate{
		{ContentID: "???", DvdID: "", Score: 95},
		{ContentID: "juq473", DvdID: "JUQ-473", Score: 90},
	}, 95)
	if unknown {
		t.Fatalf("unparseable candidate identity must disable same-work shortcut")
	}
}

func TestDecideMovieMatchWeakAliasRequiresSecondaryEvidence(t *testing.T) {
	releaseDate := time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)
	profile := BuildMovieNumberProfile("259LUXU-1456", mgstageSourceName)
	weakOnly := DecideMovieMatch(profile, MovieMatchInput{Source: mgstageSourceName}, []r18MovieCandidate{
		{ContentID: "luxu1456", DvdID: "LUXU-1456"},
	})
	if weakOnly.MatchStatus != MatchStatusCandidate {
		t.Fatalf("weakOnly = %+v, want candidate", weakOnly)
	}

	upgraded := DecideMovieMatch(profile, MovieMatchInput{
		Source:      mgstageSourceName,
		ReleaseDate: &releaseDate,
		ActorNames:  []string{"Alice"},
	}, []r18MovieCandidate{
		{ContentID: "luxu1456", DvdID: "LUXU-1456", ReleaseDate: &releaseDate, ActressNames: []string{"Alice"}},
	})
	if upgraded.MatchStatus != MatchStatusMatchedR18 || upgraded.MatchedContentID != "luxu1456" {
		t.Fatalf("upgraded = %+v, want auto match with date and actress evidence", upgraded)
	}
}

func TestDecideMovieMatchFamilyConflictBlocksAutoMatch(t *testing.T) {
	profile := BuildMovieNumberProfile("FC2-PPV-1234567", javbusSourceName)
	decision := DecideMovieMatch(profile, MovieMatchInput{Source: javbusSourceName}, []r18MovieCandidate{
		{ContentID: "fc2ppv1234567", DvdID: "SSNI-1234567"},
	})
	if decision.MatchStatus == MatchStatusMatchedR18 {
		t.Fatalf("decision = %+v, want conflict not auto match", decision)
	}
	if len(decision.Candidates) == 0 || decision.Candidates[0].Status != MovieMatchCandidateStatusRejected {
		t.Fatalf("candidates = %+v, want rejected conflict candidate", decision.Candidates)
	}
}

func TestDecideMovieMatchDetailEvidenceUpgradesCandidate(t *testing.T) {
	releaseDate := time.Date(2025, 5, 10, 0, 0, 0, 0, time.UTC)
	profile := BuildMovieNumberProfile("UMD-1010", fanzaSourceName)
	decision := DecideMovieMatch(profile, MovieMatchInput{
		Source:      fanzaSourceName,
		ReleaseDate: &releaseDate,
		ActorNames:  []string{"Ruka Itoi"},
		MakerName:   "Prestige",
	}, []r18MovieCandidate{
		{
			ContentID:    "umd01010",
			DvdID:        "UMD-1010",
			ReleaseDate:  &releaseDate,
			ActressNames: []string{"Ruka Itoi"},
			MakerName:    "Prestige",
		},
	})
	if decision.MatchStatus != MatchStatusMatchedR18 {
		t.Fatalf("decision = %+v, want detail evidence auto match", decision)
	}
}
