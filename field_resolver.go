package main

import (
	"sort"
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
	fieldPriorities := r.priorities[fieldName]
	if fieldPriorities == nil {
		return 0
	}
	return fieldPriorities[source]
}
