package main

import (
	"testing"
	"time"
)

func TestResolveFieldPrefersSourcePriority(t *testing.T) {
	now := time.Date(2026, 5, 9, 12, 0, 0, 0, time.UTC)
	resolver := NewFieldResolver(map[string]map[string]int{
		"title": {
			"avbase": 55,
			"fanza":  95,
		},
	})

	got := resolver.Resolve("title", "", []FieldCandidate{
		{Value: "avbase title", Source: "avbase", Confidence: 0.99, FetchedAt: now},
		{Value: "fanza title", Source: "fanza", Confidence: 0.80, FetchedAt: now.Add(-time.Hour)},
	})

	if got.Value != "fanza title" || got.Source != "fanza" {
		t.Fatalf("resolved = %+v, want fanza title", got)
	}
}

func TestResolveFieldUsesConfidenceWithinSamePriority(t *testing.T) {
	now := time.Date(2026, 5, 9, 12, 0, 0, 0, time.UTC)
	resolver := NewFieldResolver(map[string]map[string]int{
		"cover": {
			"source_a": 80,
			"source_b": 80,
		},
	})

	got := resolver.Resolve("cover", "", []FieldCandidate{
		{Value: "low", Source: "source_a", Confidence: 0.50, FetchedAt: now},
		{Value: "high", Source: "source_b", Confidence: 0.90, FetchedAt: now.Add(-time.Hour)},
	})

	if got.Value != "high" {
		t.Fatalf("resolved = %+v, want high confidence value", got)
	}
}

func TestResolveFieldUsesFetchedAtWithinSamePriorityAndConfidence(t *testing.T) {
	now := time.Date(2026, 5, 9, 12, 0, 0, 0, time.UTC)
	resolver := NewFieldResolver(nil)

	got := resolver.Resolve("runtime_mins", "", []FieldCandidate{
		{Value: "100", Source: "source_a", Confidence: 0.80, FetchedAt: now.Add(-time.Hour)},
		{Value: "120", Source: "source_b", Confidence: 0.80, FetchedAt: now},
	})

	if got.Value != "120" {
		t.Fatalf("resolved = %+v, want newest value", got)
	}
}

func TestResolveFieldKeepsExistingOnExactTie(t *testing.T) {
	now := time.Date(2026, 5, 9, 12, 0, 0, 0, time.UTC)
	resolver := NewFieldResolver(nil)

	got := resolver.Resolve("label", "stable", []FieldCandidate{
		{Value: "candidate", Source: "source_a", Confidence: 0.80, FetchedAt: now},
		{Value: "stable", Source: "source_b", Confidence: 0.80, FetchedAt: now},
	})

	if got.Value != "stable" {
		t.Fatalf("resolved = %+v, want stable existing value", got)
	}
}

func TestFieldResolverFromRegistry(t *testing.T) {
	registry := NewSourceRegistry([]SourceDescriptor{
		{Source: "weak", Priority: map[string]int{"title": 10}},
		{Source: "strong", Priority: map[string]int{"title": 90}},
	})
	resolver := NewFieldResolverFromRegistry(registry)

	got := resolver.Resolve("title", "", []FieldCandidate{
		{Value: "weak title", Source: "weak", Confidence: 0.99},
		{Value: "strong title", Source: "strong", Confidence: 0.50},
	})

	if got.Value != "strong title" {
		t.Fatalf("resolved = %+v, want registry priority to win", got)
	}
}
