package main

import "testing"

func TestCatalogFieldValuesTagsJavInfoSourceAndSkipsEmpty(t *testing.T) {
	fields := javInfoCatalogFields{
		Title:         "片名",
		RuntimeMins:   "120",
		MakerName:     "厂商",
		CategoryNames: `["巨乳","中出"]`,
		// CoverURL / LabelName / SeriesName / ReleaseDate / SampleURL left empty.
	}
	values := catalogFieldValues(fields)

	byName := map[string]SupplementMovieFieldValue{}
	for _, v := range values {
		if v.Source != javInfoFieldSource {
			t.Fatalf("field %q source = %q, want %q", v.FieldName, v.Source, javInfoFieldSource)
		}
		byName[v.FieldName] = v
	}

	for _, name := range []string{"title", "runtime_mins", "maker_name", "category_names"} {
		if _, ok := byName[name]; !ok {
			t.Errorf("expected field %q to be present", name)
		}
	}
	for _, name := range []string{"cover_url", "label_name", "series_name", "release_date", "sample_movie_url"} {
		if _, ok := byName[name]; ok {
			t.Errorf("empty field %q should be omitted", name)
		}
	}
	if byName["category_names"].FieldValue != `["巨乳","中出"]` {
		t.Errorf("category_names value = %q, want JSON array", byName["category_names"].FieldValue)
	}
}

func TestFillSummaryFromCatalogOnlyFillsGaps(t *testing.T) {
	existingMaker := "鸡源厂商"
	movie := SupplementMovieSummary{MakerName: &existingMaker}
	fillSummaryFromCatalog(&movie, javInfoCatalogFields{
		MakerName:   "目录厂商",
		RuntimeMins: "98",
		LabelName:   "目录厂牌",
	})

	if movie.MakerName == nil || *movie.MakerName != existingMaker {
		t.Errorf("existing maker should be preserved, got %v", movie.MakerName)
	}
	if movie.RuntimeMins == nil || *movie.RuntimeMins != "98" {
		t.Errorf("empty runtime should be filled from catalog, got %v", movie.RuntimeMins)
	}
	if movie.LabelName == nil || *movie.LabelName != "目录厂牌" {
		t.Errorf("empty label should be filled from catalog, got %v", movie.LabelName)
	}
}

func TestMergeCatalogIntoChosenPreservesEggSourceAttribution(t *testing.T) {
	chosen := []SupplementMovieFieldValue{
		{FieldName: "maker_name", FieldValue: "蛋源厂商", Source: "avbase"},
		{FieldName: "series_name", FieldValue: "", Source: "avbase"}, // empty -> catalog may fill
	}
	jav := []SupplementMovieFieldValue{
		{FieldName: "maker_name", FieldValue: "目录厂商", Source: javInfoFieldSource},
		{FieldName: "series_name", FieldValue: "目录系列", Source: javInfoFieldSource},
		{FieldName: "runtime_mins", FieldValue: "120", Source: javInfoFieldSource},
	}
	merged := mergeCatalogIntoChosen(chosen, jav)

	bySource := map[string]SupplementMovieFieldValue{}
	for _, f := range merged {
		bySource[f.FieldName] = f
	}
	if got := bySource["maker_name"]; got.Source != "avbase" || got.FieldValue != "蛋源厂商" {
		t.Errorf("maker should keep 蛋源 attribution, got source=%q value=%q", got.Source, got.FieldValue)
	}
	if got := bySource["series_name"]; got.Source != javInfoFieldSource || got.FieldValue != "目录系列" {
		t.Errorf("empty 蛋源 field should be filled by JavInfo, got source=%q value=%q", got.Source, got.FieldValue)
	}
	if got := bySource["runtime_mins"]; got.Source != javInfoFieldSource {
		t.Errorf("catalog-only field should be JavInfo, got source=%q", got.Source)
	}
}

func TestUniqueNonEmptyStrings(t *testing.T) {
	got := uniqueNonEmptyStrings([]string{" a ", "a", "", "  ", "b"})
	want := []string{"a", "b"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}
