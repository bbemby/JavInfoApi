package main

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

type FieldCandidate struct {
	Value      string
	Source     string
	Confidence float64
	FetchedAt  time.Time
}

type ResolvedField struct {
	Value      string
	Source     string
	Confidence float64
	FetchedAt  time.Time
}

type FieldResolver struct {
	priorities map[string]map[string]int
}

func NewFieldResolver(priorities map[string]map[string]int) FieldResolver {
	return FieldResolver{priorities: priorities}
}

func NewFieldResolverFromRegistry(registry SourceRegistry) FieldResolver {
	priorities := map[string]map[string]int{}
	for source, descriptor := range registry.sources {
		for fieldName, priority := range descriptor.Priority {
			if priorities[fieldName] == nil {
				priorities[fieldName] = map[string]int{}
			}
			priorities[fieldName][source] = priority
		}
	}
	return NewFieldResolver(priorities)
}

func (r FieldResolver) Resolve(fieldName string, existingValue string, candidates []FieldCandidate) ResolvedField {
	usable := make([]FieldCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if strings.TrimSpace(candidate.Value) == "" {
			continue
		}
		usable = append(usable, candidate)
	}
	if len(usable) == 0 {
		return ResolvedField{Value: existingValue}
	}

	sort.SliceStable(usable, func(i, j int) bool {
		left := usable[i]
		right := usable[j]
		leftPriority := r.priority(fieldName, left.Source)
		rightPriority := r.priority(fieldName, right.Source)
		if leftPriority != rightPriority {
			return leftPriority > rightPriority
		}
		if left.Confidence != right.Confidence {
			return left.Confidence > right.Confidence
		}
		if !left.FetchedAt.Equal(right.FetchedAt) {
			return left.FetchedAt.After(right.FetchedAt)
		}
		if existingValue != "" {
			if left.Value == existingValue && right.Value != existingValue {
				return true
			}
			if right.Value == existingValue && left.Value != existingValue {
				return false
			}
		}
		return false
	})

	best := usable[0]
	return ResolvedField{
		Value:      best.Value,
		Source:     best.Source,
		Confidence: best.Confidence,
		FetchedAt:  best.FetchedAt,
	}
}

func (r FieldResolver) priority(fieldName string, source string) int {
	if r.priorities == nil {
		return 0
	}
	fieldPriorities := r.priorities[resolverPriorityFieldName(fieldName)]
	if fieldPriorities == nil {
		return 0
	}
	return fieldPriorities[source]
}

func resolverPriorityFieldName(fieldName string) string {
	switch fieldName {
	case "cover_url", "cover_thumb_url":
		return "cover"
	case "runtime_mins":
		return "runtime"
	case "maker_name":
		return "maker"
	case "label_name":
		return "label"
	case "series_name":
		return "series"
	case "category_names":
		return "categories"
	case "actor_names":
		return "actresses"
	case "sample_image_urls", "sample_movie_url":
		return "samples"
	case "score":
		return "score"
	case "summary":
		return "summary"
	default:
		return fieldName
	}
}

func supplementFieldPriorityOrderSQL(fieldName string) string {
	fieldName = resolverPriorityFieldName(fieldName)
	registry := DefaultSourceRegistry()
	parts := []string{"CASE source"}
	for _, source := range allKnownSupplementSources() {
		descriptor, ok := registry.Get(source)
		if !ok {
			continue
		}
		priority := descriptor.Priority[fieldName]
		parts = append(parts, "WHEN '"+source+"' THEN "+strconv.Itoa(priority))
	}
	parts = append(parts, "ELSE 0 END")
	return strings.Join(parts, " ")
}

func supplementDynamicFieldPrioritySQL() string {
	fields := []string{
		"title",
		"release_date",
		"runtime_mins",
		"cover_url",
		"cover_thumb_url",
		"maker_name",
		"label_name",
		"series_name",
		"category_names",
		"actor_names",
		"sample_image_urls",
		"sample_movie_url",
		"summary",
		"score",
	}
	parts := []string{"CASE field_name"}
	for _, field := range fields {
		parts = append(parts, "WHEN '"+field+"' THEN "+supplementFieldPriorityOrderSQL(field))
	}
	parts = append(parts, "ELSE 0 END")
	return strings.Join(parts, " ")
}
