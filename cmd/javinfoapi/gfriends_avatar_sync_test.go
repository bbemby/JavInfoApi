package main

import (
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLoadGfriendsFiletreeUsesSourceHTTPClientAndDecodesGzip(t *testing.T) {
	restore := setSourceProxyURLForTest("")
	defer restore()

	const payload = `{"Information":{"Timestamp":1},"Content":{"test":{"name.jpg":"name.jpg?t=1"}}}`
	requestSeen := make(chan *http.Request, 1)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestSeen <- r.Clone(r.Context())
		w.Header().Set("Content-Encoding", "gzip")
		writer := gzip.NewWriter(w)
		_, _ = writer.Write([]byte(payload))
		_ = writer.Close()
	}))
	defer proxy.Close()
	setSourceProxyURL(proxy.URL)

	body, err := loadGfriendsFiletree(context.Background(), gfriendsSyncOptions{FiletreeURL: "http://gfriends.test/Filetree.json"})
	if err != nil {
		t.Fatalf("loadGfriendsFiletree returned error: %v", err)
	}
	defer body.Close()
	got, err := io.ReadAll(body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if string(got) != payload {
		t.Fatalf("response body = %q, want decoded JSON", got)
	}

	select {
	case req := <-requestSeen:
		if req.URL.String() != "http://gfriends.test/Filetree.json" {
			t.Fatalf("proxy saw URL %q", req.URL.String())
		}
	case <-context.Background().Done():
		t.Fatal("source proxy was not used")
	default:
		t.Fatal("source proxy was not used")
	}
}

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
	wantURL := "https://cdn.jsdelivr.net/gh/gfriends/gfriends@master/Content/2-Nanairo/%E5%AE%87%E6%B5%81%E6%9C%A8%E3%81%95%E3%82%89%E3%82%89.jpg?t=1685143248"
	if override.ImageURL != wantURL {
		t.Fatalf("image url = %q, want %q", override.ImageURL, wantURL)
	}
}

func TestPlanGfriendsAvatarOverridesSelectsLastFiletreeTargetByDefault(t *testing.T) {
	filetree := strings.NewReader(`{
		"Content": {
			"z-DMM(骑)": {"田中ねね.jpg": "AI-Fix-田中ねね.jpg?t=1608131537"},
			"7-Madonna": {"田中ねね.jpg": "田中ねね.jpg?t=1613619905"},
			"0-Hand-Storage": {"田中ねね.jpg": "田中ねね.jpg?t=1634108406"}
		}
	}`)
	actresses := []gfriendsActressSource{{ID: 1060480, NameKanji: "田中ねね", ImageURL: "tanaka_nene.jpg"}}

	result, err := planGfriendsAvatarOverrides(filetree, actresses, gfriendsSyncOptions{ReplaceExisting: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Overrides) != 1 {
		t.Fatalf("override count = %d, want 1; rejections = %+v", len(result.Overrides), result.Rejections)
	}
	override := result.Overrides[0]
	if override.GfriendsCompany != "0-Hand-Storage" || override.GfriendsTarget != "田中ねね.jpg?t=1634108406" {
		t.Fatalf("override = %+v, want inputer-style last Filetree target", override)
	}
}

func TestPlanGfriendsAvatarOverridesRejectsAmbiguousTargetsWithUniquePolicy(t *testing.T) {
	filetree := strings.NewReader(`{
		"Content": {
			"a": {"あかり.jpg": "あかり.jpg?t=1"},
			"b": {"あかり.jpg": "別のあかり.jpg?t=2"}
		}
	}`)
	actresses := []gfriendsActressSource{{ID: 1, NameKanji: "あかり"}}

	result, err := planGfriendsAvatarOverrides(filetree, actresses, gfriendsSyncOptions{ConflictPolicy: gfriendsConflictPolicyUnique})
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

func TestPlanGfriendsAvatarOverridesMatchesWithoutParentheticalAlias(t *testing.T) {
	filetree := strings.NewReader(`{
		"Content": {
			"7-Madonna": {"川上ゆう.jpg": "川上ゆう.jpg?t=1613619905"}
		}
	}`)
	actresses := []gfriendsActressSource{{ID: 23130, NameKanji: "川上ゆう（森野雫）"}}

	result, err := planGfriendsAvatarOverrides(filetree, actresses, gfriendsSyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Overrides) != 1 {
		t.Fatalf("override count = %d, want 1; rejections = %+v", len(result.Overrides), result.Rejections)
	}
	if result.Overrides[0].MatchName != "川上ゆう" || result.Overrides[0].MatchField != "name_kanji" {
		t.Fatalf("override = %+v, want stripped parenthetical kanji match", result.Overrides[0])
	}
}

func TestPlanGfriendsAvatarOverridesMatchesLargeMultiAvatarActors(t *testing.T) {
	filetree := strings.NewReader(`{
		"Content": {
			"z-Derekhsu": {"白石茉莉奈.jpg": "白石茉莉奈.jpg?t=1610423770"},
			"z-DMM(骑)": {
				"白石茉莉奈.jpg": "AI-Fix-白石茉莉奈.jpg?t=1607433746",
				"田中ねね.jpg": "AI-Fix-田中ねね.jpg?t=1608131537",
				"弥生みづき.jpg": "AI-Fix-弥生みづき.jpg?t=1607433686"
			},
			"7-Madonna": {
				"白石茉莉奈.jpg": "白石茉莉奈.jpg?t=1613619905",
				"田中ねね.jpg": "田中ねね.jpg?t=1613619905"
			},
			"2-Nanairo": {"弥生みづき.jpg": "弥生みづき.jpg?t=1610528630"},
			"0-Hand-Storage": {"田中ねね.jpg": "田中ねね.jpg?t=1634108406"}
		}
	}`)
	actresses := []gfriendsActressSource{
		{ID: 1020504, NameKanji: "白石茉莉奈", ImageURL: "siraisi_marina.jpg"},
		{ID: 1060480, NameKanji: "田中ねね", ImageURL: "tanaka_nene.jpg"},
		{ID: 1054168, NameKanji: "弥生みづき", ImageURL: "yayoi_miduki.jpg"},
	}

	result, err := planGfriendsAvatarOverrides(filetree, actresses, gfriendsSyncOptions{ReplaceExisting: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Overrides) != 3 {
		t.Fatalf("override count = %d, want 3; rejections = %+v", len(result.Overrides), result.Rejections)
	}
	got := map[int]gfriendsAvatarOverride{}
	for _, override := range result.Overrides {
		got[override.ActressID] = override
	}
	want := map[int]struct {
		company string
		target  string
	}{
		1020504: {company: "7-Madonna", target: "白石茉莉奈.jpg?t=1613619905"},
		1060480: {company: "0-Hand-Storage", target: "田中ねね.jpg?t=1634108406"},
		1054168: {company: "2-Nanairo", target: "弥生みづき.jpg?t=1610528630"},
	}
	for id, expected := range want {
		override, ok := got[id]
		if !ok {
			t.Fatalf("missing override for actress %d", id)
		}
		if override.GfriendsCompany != expected.company || override.GfriendsTarget != expected.target {
			t.Fatalf("override[%d] = %+v, want %s/%s", id, override, expected.company, expected.target)
		}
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

func TestPlanGfriendsAvatarOverridesReplacesExistingImageWhenEnabled(t *testing.T) {
	filetree := strings.NewReader(`{
		"Content": {
			"4-Kawaii": {"既存.jpg": "既存.jpg?t=1"}
		}
	}`)
	actresses := []gfriendsActressSource{{ID: 1, NameKanji: "既存", ImageURL: "existing.jpg"}}

	result, err := planGfriendsAvatarOverrides(filetree, actresses, gfriendsSyncOptions{ReplaceExisting: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Overrides) != 1 {
		t.Fatalf("override count = %d, want 1; rejections = %+v", len(result.Overrides), result.Rejections)
	}
	if result.Rejections["has_image"] != 0 {
		t.Fatalf("rejections = %+v, want no has_image rejection", result.Rejections)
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
	want := "https://cdn.jsdelivr.net/gh/gfriends/gfriends@master/Content/z-DMM%28%E6%AD%A5%29/AI-Fix-%E9%98%AA%E7%94%B0%E3%81%82%E3%81%9A%E3%81%95.jpg?t=1658331502"
	if got != want {
		t.Fatalf("url = %q, want %q", got, want)
	}
}
