package main

import "strings"

type SourceCapability string

const (
	SourceCapabilityFilmography  SourceCapability = "filmography"
	SourceCapabilityDetail       SourceCapability = "detail"
	SourceCapabilitySearch       SourceCapability = "search"
	SourceCapabilityActorResolve SourceCapability = "actor_resolve"
)

type SourceDescriptor struct {
	Source       string
	DisplayName  string
	Filmography  bool
	Detail       bool
	Search       bool
	ActorResolve bool
	Priority     map[string]int
}

type SourceRegistry struct {
	sources map[string]SourceDescriptor
}

func DefaultSourceRegistry() SourceRegistry {
	descriptors := []SourceDescriptor{
		{
			Source:      avbaseSourceName,
			DisplayName: "AVBase",
			Filmography: true,
			Detail:      true,
			Search:      false,
			Priority: map[string]int{
				"filmography":  90,
				"title":        55,
				"release_date": 60,
				"cover":        45,
				"actresses":    70,
				"samples":      60,
				"summary":      60,
				"score":        40,
			},
		},
		{
			Source:      "fanza",
			DisplayName: "FANZA/DMM",
			Detail:      true,
			Search:      true,
			Priority: map[string]int{
				"title":        95,
				"release_date": 95,
				"runtime":      95,
				"cover":        95,
				"maker":        95,
				"label":        95,
				"series":       95,
				"categories":   90,
				"actresses":    85,
				"samples":      95,
				"summary":      95,
				"score":        70,
			},
		},
		{
			Source:      "mgstage",
			DisplayName: "MGStage",
			Detail:      true,
			Search:      true,
			Priority: map[string]int{
				"title":        90,
				"release_date": 90,
				"runtime":      90,
				"cover":        90,
				"maker":        90,
				"label":        90,
				"series":       90,
				"categories":   85,
				"actresses":    80,
				"samples":      90,
				"summary":      90,
				"score":        65,
			},
		},
		{
			Source:      "javbus",
			DisplayName: "JavBus",
			Filmography: true,
			Detail:      true,
			Search:      true,
			Priority: map[string]int{
				"title":        65,
				"release_date": 65,
				"runtime":      60,
				"cover":        65,
				"maker":        65,
				"label":        65,
				"series":       65,
				"categories":   65,
				"actresses":    65,
				"samples":      75,
				"summary":      65,
				"score":        65,
			},
		},
		{
			Source:      "jav321",
			DisplayName: "Jav321",
			Detail:      true,
			Search:      true,
			Priority: map[string]int{
				"title":        60,
				"release_date": 55,
				"runtime":      55,
				"cover":        60,
				"maker":        55,
				"label":        55,
				"series":       55,
				"categories":   55,
				"actresses":    55,
				"samples":      65,
				"summary":      60,
				"score":        60,
			},
		},
		{
			Source:      "javlibrary",
			DisplayName: "JavLibrary",
			Detail:      true,
			Search:      true,
			Priority: map[string]int{
				"title":        60,
				"release_date": 55,
				"runtime":      50,
				"cover":        55,
				"maker":        50,
				"label":        50,
				"series":       50,
				"categories":   60,
				"actresses":    55,
				"samples":      55,
				"summary":      55,
				"score":        75,
			},
		},
		{
			Source:      fc2SourceName,
			DisplayName: "FC2",
			Detail:      true,
			Search:      true,
			Priority: map[string]int{
				"title":        88,
				"release_date": 80,
				"runtime":      75,
				"cover":        88,
				"maker":        70,
				"label":        70,
				"series":       70,
				"categories":   82,
				"actresses":    45,
				"samples":      80,
				"summary":      75,
				"score":        55,
			},
		},
	}
	descriptors = append(descriptors, metatubeSourceDescriptors()...)
	return NewSourceRegistry(descriptors)
}

func NewSourceRegistry(descriptors []SourceDescriptor) SourceRegistry {
	registry := SourceRegistry{sources: make(map[string]SourceDescriptor, len(descriptors))}
	for _, descriptor := range descriptors {
		source := strings.ToLower(strings.TrimSpace(descriptor.Source))
		if source == "" {
			continue
		}
		descriptor.Source = source
		registry.sources[source] = descriptor
	}
	return registry
}

func (r SourceRegistry) Get(source string) (SourceDescriptor, bool) {
	descriptor, ok := r.sources[strings.ToLower(strings.TrimSpace(source))]
	return descriptor, ok
}

func (r SourceRegistry) Supports(source string, capability SourceCapability) bool {
	descriptor, ok := r.Get(source)
	if !ok {
		return false
	}
	switch capability {
	case SourceCapabilityFilmography:
		return descriptor.Filmography
	case SourceCapabilityDetail:
		return descriptor.Detail
	case SourceCapabilitySearch:
		return descriptor.Search
	case SourceCapabilityActorResolve:
		return descriptor.ActorResolve
	default:
		return false
	}
}
