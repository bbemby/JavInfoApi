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

func TestDecideMovieMatchMultipleExactLikeMatchesStayCandidate(t *testing.T) {
	profile := BuildMovieNumberProfile("SIVR-397", avbaseSourceName)
	decision := DecideMovieMatch(profile, MovieMatchInput{Source: avbaseSourceName}, []r18MovieCandidate{
		{ContentID: "sivr00397", DvdID: "SIVR-397"},
		{ContentID: "sivr397", DvdID: "SIVR-397"},
	})
	if decision.MatchStatus != MatchStatusCandidate || decision.MatchedContentID != "" {
		t.Fatalf("decision = %+v, want candidate because exact-like matches tie", decision)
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
