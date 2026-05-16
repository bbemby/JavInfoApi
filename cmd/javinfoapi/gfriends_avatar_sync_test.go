package main

import (
	"strings"
	"testing"
)

func TestPlanGfriendsAvatarOverridesMatchesUniqueJapaneseName(t *testing.T) {
	filetree := strings.NewReader(`{
		"Information": {"Timestamp": 1770463399.6879015},
		"Content": {
			"2-Nanairo": {
				"宇流木さらら.jpg": "宇流木さらら.jpg?t=1685143248",
				"宇流木さらら-1.jpg": "宇流木さらら.jpg?t=1685143248"
			}
		}
	}`)
	actresses := []gfriendsActressSource{{
		ID:        1085922,
		NameKanji: "宇流木さらら",
		NameKana:  "うるきさらら",
		ImageURL:  "",
		LinkCount: 512,
	}}

	result, err := planGfriendsAvatarOverrides(filetree, actresses, gfriendsSyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Overrides) != 1 {
		t.Fatalf("override count = %d, want 1; rejections = %+v", len(result.Overrides), result.Rejections)
	}
	override := result.Overrides[0]
	if override.ActressID != 1085922 || override.MatchField != "name_kanji" || override.MatchName != "宇流木さらら" {
		t.Fatalf("override = %+v, want kanji match for actress 1085922", override)
	}
	wantURL := "https://cdn.jsdelivr.net/gh/Kongmei-ovo/gfriends@master/Content/2-Nanairo/%E5%AE%87%E6%B5%81%E6%9C%A8%E3%81%95%E3%82%89%E3%82%89.jpg?t=1685143248"
	if override.ImageURL != wantURL {
		t.Fatalf("image url = %q, want %q", override.ImageURL, wantURL)
	}
}

func TestPlanGfriendsAvatarOverridesRejectsAmbiguousTargets(t *testing.T) {
	filetree := strings.NewReader(`{
		"Content": {
			"a": {"あかり.jpg": "あかり.jpg?t=1"},
			"b": {"あかり.jpg": "別のあかり.jpg?t=2"}
		}
	}`)
	actresses := []gfriendsActressSource{{ID: 1, NameKanji: "あかり"}}

	result, err := planGfriendsAvatarOverrides(filetree, actresses, gfriendsSyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Overrides) != 0 {
		t.Fatalf("override count = %d, want 0", len(result.Overrides))
	}
	if result.Rejections["ambiguous_name"] != 1 {
		t.Fatalf("rejections = %+v, want one ambiguous_name", result.Rejections)
	}
}

func TestPlanGfriendsAvatarOverridesSkipsExistingImageAndRomajiByDefault(t *testing.T) {
	filetree := strings.NewReader(`{
		"Content": {
			"4-Kawaii": {
				"MINAMO.jpg": "MINAMO.jpg?t=1608131453",
				"既存.jpg": "既存.jpg?t=1"
			}
		}
	}`)
	actresses := []gfriendsActressSource{
		{ID: 1, NameKanji: "既存", ImageURL: "existing.jpg"},
		{ID: 2, NameRomaji: "MINAMO"},
	}

	result, err := planGfriendsAvatarOverrides(filetree, actresses, gfriendsSyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Overrides) != 0 {
		t.Fatalf("override count = %d, want 0", len(result.Overrides))
	}
	if result.Rejections["has_image"] != 1 || result.Rejections["no_match"] != 1 {
		t.Fatalf("rejections = %+v, want has_image and no_match", result.Rejections)
	}
}

func TestPlanGfriendsAvatarOverridesMatchesRomajiWhenEnabled(t *testing.T) {
	filetree := strings.NewReader(`{
		"Content": {
			"4-Kawaii": {"MINAMO.jpg": "MINAMO.jpg?t=1608131453"}
		}
	}`)
	actresses := []gfriendsActressSource{{ID: 2, NameRomaji: "MINAMO"}}

	result, err := planGfriendsAvatarOverrides(filetree, actresses, gfriendsSyncOptions{IncludeRomajiUnique: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Overrides) != 1 {
		t.Fatalf("override count = %d, want 1", len(result.Overrides))
	}
	if result.Overrides[0].MatchField != "name_romaji" {
		t.Fatalf("match field = %q, want name_romaji", result.Overrides[0].MatchField)
	}
}

func TestGfriendsAvatarURLPreservesTimestampAndEscapesPath(t *testing.T) {
	got := gfriendsAvatarURL("z-DMM(步)", "AI-Fix-阪田あずさ.jpg?t=1658331502")
	want := "https://cdn.jsdelivr.net/gh/Kongmei-ovo/gfriends@master/Content/z-DMM%28%E6%AD%A5%29/AI-Fix-%E9%98%AA%E7%94%B0%E3%81%82%E3%81%9A%E3%81%95.jpg?t=1658331502"
	if got != want {
		t.Fatalf("url = %q, want %q", got, want)
	}
}
