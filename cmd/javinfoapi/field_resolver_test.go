package main

import (
	"strings"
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

func TestFieldResolverMapsStoredFieldNamesToPriorityKeys(t *testing.T) {
	resolver := NewFieldResolverFromRegistry(DefaultSourceRegistry())

	got := resolver.Resolve("cover_url", "", []FieldCandidate{
		{Value: "javbus cover", Source: javbusSourceName, Confidence: 0.85},
		{Value: "fanza cover", Source: fanzaSourceName, Confidence: 0.85},
	})

	if got.Value != "fanza cover" {
		t.Fatalf("resolved = %+v, want fanza cover", got)
	}
}

func TestSupplementFieldPriorityOrderSQLUsesStoredFieldAliases(t *testing.T) {
	got := supplementFieldPriorityOrderSQL("runtime_mins")
	if !strings.Contains(got, "WHEN 'fanza' THEN 95") || !strings.Contains(got, "WHEN 'mgstage' THEN 90") {
		t.Fatalf("priority SQL = %q, want runtime source priorities", got)
	}
	if !strings.Contains(got, "WHEN 'fc2' THEN 75") {
		t.Fatalf("priority SQL = %q, want fc2 runtime priority", got)
	}
}

func TestSupplementDynamicFieldPrioritySQLUsesFieldSpecificAliases(t *testing.T) {
	got := supplementDynamicFieldPrioritySQL()
	if !strings.Contains(got, "WHEN 'runtime_mins' THEN CASE source") {
		t.Fatalf("dynamic priority SQL = %q, want runtime field branch", got)
	}
	if !strings.Contains(got, "WHEN 'cover_thumb_url' THEN CASE source") {
		t.Fatalf("dynamic priority SQL = %q, want cover thumb field branch", got)
	}
	if !strings.Contains(got, "WHEN 'sample_image_urls' THEN CASE source") {
		t.Fatalf("dynamic priority SQL = %q, want sample image field branch", got)
	}
}

func TestSupplementOnlyResolvedActressSQLUsesResolvedFieldValues(t *testing.T) {
	got := supplementOnlyResolvedActressSQL()
	for _, want := range []string{
		"COALESCE(title_field.field_value, sm.title)",
		"NULLIF(substring(runtime_field.field_value from '^[[:space:]]*([0-9]+)'), '')::integer",
		"COALESCE(CASE WHEN release_field.field_value ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}' THEN substring(release_field.field_value from '^([0-9]{4}-[0-9]{2}-[0-9]{2})')::date ELSE NULL END, sm.release_date)",
		"COALESCE(cover_thumb_field.field_value, cover_field.field_value, sm.cover_url)",
		"field_name = 'cover_thumb_url'",
		"field_name = 'sample_movie_url'",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("resolved actress SQL missing %q:\n%s", want, got)
		}
	}
}

func TestMatchedR18ResolvedActressSQLUsesBaseFieldsBeforeSupplementFallback(t *testing.T) {
	got := matchedR18ResolvedActressSQL()
	for _, want := range []string{
		"COALESCE(v.runtime_mins, NULLIF(substring(runtime_field.field_value from '^[[:space:]]*([0-9]+)'), '')::integer)",
		"COALESCE(v.release_date, CASE WHEN release_field.field_value ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}' THEN substring(release_field.field_value from '^([0-9]{4}-[0-9]{2}-[0-9]{2})')::date ELSE NULL END, sm.release_date)",
		"COALESCE(v.jacket_thumb_url, cover_thumb_field.field_value, cover_field.field_value, sm.cover_url)",
		"COALESCE(v.jacket_full_url, cover_field.field_value, sm.cover_url)",
		"COALESCE(v.sample_url, sample_field.field_value)",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("matched r18 SQL missing %q:\n%s", want, got)
		}
	}
}

func TestRefreshResolvedMovieSQLHandlesMatchedAndSupplementOnlyMovies(t *testing.T) {
	got := refreshResolvedMovieSQL()
	for _, want := range []string{
		"CASE WHEN sm.matched_content_id IS NOT NULL THEN 'r18:' || v.content_id ELSE 'supp:' || sm.id::text END",
		"COALESCE(v.runtime_mins, NULLIF(substring(runtime_field.field_value from '^[[:space:]]*([0-9]+)'), '')::integer)",
		"COALESCE(v.release_date, CASE WHEN release_field.field_value ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}' THEN substring(release_field.field_value from '^([0-9]{4}-[0-9]{2}-[0-9]{2})')::date ELSE NULL END, sm.release_date)",
		"COALESCE(v.jacket_thumb_url, cover_thumb_field.field_value, cover_field.field_value, sm.cover_url)",
		"COALESCE(v.jacket_full_url, cover_field.field_value, sm.cover_url)",
		"COALESCE(v.sample_url, sample_field.field_value)",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("refresh resolved movie SQL missing %q:\n%s", want, got)
		}
	}
}

func TestSupplementDynamicFieldPrioritySQLIncludesEnhancementFields(t *testing.T) {
	got := supplementDynamicFieldPrioritySQL()
	if !strings.Contains(got, "WHEN 'summary' THEN CASE source") {
		t.Fatalf("dynamic priority SQL = %q, want summary field branch", got)
	}
	if !strings.Contains(got, "WHEN 'score' THEN CASE source") {
		t.Fatalf("dynamic priority SQL = %q, want score field branch", got)
	}
}
