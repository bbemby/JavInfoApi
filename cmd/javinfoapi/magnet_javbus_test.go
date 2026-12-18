package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func gbToBytes(gb float64) int64 {
	return int64(gb * 1024 * 1024 * 1024)
}

const sampleQuizHTML = `<form method="POST" action="driver-verify.php?referer=https://www.javbus.com/">
<ul>
<li>
<label for="answer">
隐瞒有关情况或提供虚假材料申请机动车驾驶证，申请人在多少年内不得再次申领机动车驾驶证？<br>
<input type="radio" name="userAnswers[3]" value="A"> A. 3年<br>
<input type="radio" name="userAnswers[3]" value="B"> B. 1年<br>
<input type="radio" name="userAnswers[3]" value="C"> C. 4年<br>
<input type="radio" name="userAnswers[3]" value="D"> D. 2年<br>
</label>
</li>
<li>
<label for="answer">
申请轻型牵引挂车准驾车型的，年龄不得超过多少岁？<br>
<input type="radio" name="userAnswers[4]" value="A"> A. 70周岁<br>
<input type="radio" name="userAnswers[4]" value="B"> B. 65周岁<br>
<input type="radio" name="userAnswers[4]" value="C"> C. 60周岁<br>
<input type="radio" name="userAnswers[4]" value="D"> D. 55周岁<br>
</label>
</li>
</ul>
<button class="submit btn btn-success" type="submit" name="submit" value="question">送出答案</button>
</form>`

const sampleMagnetRowsHTML = `
<tr onmouseover="this.style.backgroundColor='#F4F9FD';this.style.cursor='pointer';" onmouseout="this.style.backgroundColor='#FFFFFF'" height="35px" style=" border-top:#DDDDDD solid 1px">
    <td width="70%" onclick="window.open('magnet:?xt=urn:btih:30291C52BB72D46AFFC1574EC01A4E16FC28A292&amp;dn=SSIS-001','_self')">
        <a style="color:#333" rel="nofollow" title="x" href="magnet:?xt=urn:btih:30291C52BB72D46AFFC1574EC01A4E16FC28A292&amp;dn=SSIS-001">
        SSIS-001                 	</a>
    </td>
    <td style="text-align:center;white-space:nowrap">
        <a href="magnet:?xt=urn:btih:30291C52BB72D46AFFC1574EC01A4E16FC28A292&amp;dn=SSIS-001">
        2.02GB                	</a>
    </td>
    <td style="text-align:center;white-space:nowrap">
        <a href="magnet:?xt=urn:btih:30291C52BB72D46AFFC1574EC01A4E16FC28A292&amp;dn=SSIS-001">
        2025-10-28                	</a>
    </td>
</tr>
<tr onmouseover="this.style.backgroundColor='#F4F9FD';this.style.cursor='pointer';" onmouseout="this.style.backgroundColor='#FFFFFF'" height="35px">
    <td width="70%" onclick="window.open('magnet:?xt=urn:btih:F399918EAD22B97B049712A0DFEC7E236C28D6F2&amp;dn=SSIS-001','_self')">
        <a href="magnet:?xt=urn:btih:F399918EAD22B97B049712A0DFEC7E236C28D6F2&amp;dn=SSIS-001">
        SSIS-001 <a class="btn btn-mini-new btn-primary disabled" title="包含高清HD的磁力連結">高清</a> </a>
    </td>
    <td>
        <a href="magnet:?xt=urn:btih:F399918EAD22B97B049712A0DFEC7E236C28D6F2&amp;dn=SSIS-001">6.53GB</a>
    </td>
    <td>
        <a href="magnet:?xt=urn:btih:F399918EAD22B97B049712A0DFEC7E236C28D6F2&amp;dn=SSIS-001">2024-05-01</a>
    </td>
</tr>`

func TestParseJavbusQuiz(t *testing.T) {
	qs := parseJavbusQuiz(sampleQuizHTML)
	if len(qs) != 2 {
		t.Fatalf("len = %d, want 2", len(qs))
	}
	if qs[0].Index != "3" || qs[0].Options["B"] != "1年" {
		t.Fatalf("q0 = %+v", qs[0])
	}
	if !strings.Contains(qs[0].Text, "隐瞒有关情况") {
		t.Fatalf("q0 text = %q", qs[0].Text)
	}
	if qs[1].Index != "4" || qs[1].Options["C"] != "60周岁" {
		t.Fatalf("q1 = %+v", qs[1])
	}
}

func TestJavbusAnswerForQuestion(t *testing.T) {
	qs := parseJavbusQuiz(sampleQuizHTML)
	if got := javbusAnswerForQuestion(qs[0]); got != "B" {
		t.Fatalf("q0 answer = %q, want B", got)
	}
	if got := javbusAnswerForQuestion(qs[1]); got != "C" {
		t.Fatalf("q1 answer = %q, want C", got)
	}
	// unknown wording -> fallback by index
	q := javbusQuestion{Index: "5", Text: "totally unknown question",
		Options: map[string]string{"A": "x", "B": "y", "C": "z", "D": "w"}}
	if got := javbusAnswerForQuestion(q); got != "A" {
		t.Fatalf("fallback answer = %q, want A", got)
	}
	q2 := javbusQuestion{Index: "999", Text: "unknown", Options: map[string]string{"A": "x"}}
	if got := javbusAnswerForQuestion(q2); got != "" {
		t.Fatalf("unknown index answer = %q, want empty", got)
	}
}

func TestParseJavbusSizeBytes(t *testing.T) {
	cases := map[string]int64{
		"2.02GB": gbToBytes(2.02),
		"6.53GB": gbToBytes(6.53),
		"800MB":  800 * 1024 * 1024,
		"":       0,
		"bad":    0,
	}
	for in, want := range cases {
		if got := parseJavbusSizeBytes(in); got != want {
			t.Errorf("parseJavbusSizeBytes(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestParseJavbusMagnetRows(t *testing.T) {
	items := parseJavbusMagnetRows(sampleMagnetRowsHTML)
	if len(items) != 2 {
		t.Fatalf("len = %d, want 2", len(items))
	}
	a := items[0]
	if a.Hash != "30291c52bb72d46affc1574ec01a4e16fc28a292" {
		t.Fatalf("hash = %q", a.Hash)
	}
	if a.Size != gbToBytes(2.02) || a.SizeText != "2.02GB" {
		t.Fatalf("size = %d / %q", a.Size, a.SizeText)
	}
	if a.Date != "2025-10-28" {
		t.Fatalf("date = %q", a.Date)
	}
	if a.HD {
		t.Fatalf("first row should not be HD")
	}
	if a.Source != "javbus" || !strings.HasPrefix(a.Magnet, "magnet:?xt=urn:btih:30291c52") {
		t.Fatalf("source/magnet = %q / %q", a.Source, a.Magnet)
	}
	if !items[1].HD {
		t.Fatalf("second row should be HD: %+v", items[1])
	}
	if items[1].Date != "2024-05-01" {
		t.Fatalf("second date = %q", items[1].Date)
	}
}

func TestJavbusDetailRegexes(t *testing.T) {
	detail := `<script>
	var gid = 45622855391;
	var uc = 0;
	var img = '/pics/cover/83ie_b.jpg';
</script>`
	if m := javbusGidRe.FindStringSubmatch(detail); len(m) != 2 || m[1] != "45622855391" {
		t.Fatalf("gid match = %v", m)
	}
	if m := javbusUcRe.FindStringSubmatch(detail); len(m) != 2 || m[1] != "0" {
		t.Fatalf("uc match = %v", m)
	}
	if m := javbusImgRe.FindStringSubmatch(detail); len(m) != 2 || m[1] != "/pics/cover/83ie_b.jpg" {
		t.Fatalf("img match = %v", m)
	}
	if m := javbusMovieBoxRe.FindStringSubmatch(`<a class="movie-box" href="https://www.javbus.com/SSIS-001">`); len(m) != 2 {
		t.Fatalf("movie-box match = %v", m)
	}
}

// TestLiveJavbusMagnets hits the real javbus.com (solves the quiz once).
// Enable with MAGNET_LIVE_TEST=1.
func TestLiveJavbusMagnets(t *testing.T) {
	if os.Getenv("MAGNET_LIVE_TEST") != "1" {
		t.Skip("set MAGNET_LIVE_TEST=1 to run live javbus test")
	}
	cookieFile := filepath.Join(t.TempDir(), "javbus_cookie.txt")
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	items, err := searchJavbusMagnets(ctx, "https://www.javbus.com", cookieFile, "", "", "SSIS-001")
	if err != nil {
		t.Fatalf("searchJavbusMagnets error: %v", err)
	}
	if len(items) == 0 {
		t.Fatalf("expected javbus magnets for SSIS-001, got 0")
	}
	t.Logf("got %d javbus magnets; first: %s %s %s", len(items), items[0].Hash, items[0].SizeText, items[0].Date)
	if _, err := os.Stat(cookieFile); err != nil {
		t.Fatalf("expected dv cookie file to be written: %v", err)
	}
}


func TestLoadJavbusQuizOverridesAndMatch(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "quiz.json")
	if err := os.WriteFile(file, []byte(`{"全新的未知题目":"正确选项文本"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	extra := loadJavbusQuizOverrides(file)
	if len(extra) != 1 {
		t.Fatalf("overrides = %d, want 1", len(extra))
	}
	q := javbusQuestion{Index: "999", Text: "全新的未知题目是什么？",
		Options: map[string]string{"A": "错误", "B": "正确选项文本"}}
	if got := javbusAnswerForQuestionWith(q, extra); got != "B" {
		t.Fatalf("answer = %q, want B", got)
	}
	// bad json -> nil, no panic
	bad := filepath.Join(dir, "bad.json")
	_ = os.WriteFile(bad, []byte(`{not json`), 0o600)
	if got := loadJavbusQuizOverrides(bad); got != nil {
		t.Fatalf("bad json should return nil, got %v", got)
	}
}

func TestGetJavbusStatusHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/api/v1/magnets/javbus/status", getJavbusStatus)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/magnets/javbus/status", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"unknown_questions"`) {
		t.Fatalf("body = %s", w.Body.String())
	}
}
