package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// JavBus magnet provider.
//
// javbus.com puts datacenter visitors behind /doc/driver-verify: an age
// confirmation followed by 5 random Chinese driving-test questions. Passing the
// quiz sets a `dv=1` cookie (valid 1 year) that unlocks normal pages and the
// magnet AJAX endpoint:
//
//	/ajax/uncledatoolsbyajax.php?gid=<gid>&lang=zh&img=<img>&uc=<uc>&floor=<rand>
//
// This client solves the quiz automatically (fixed 20-question bank), caches the
// dv cookie (memory + optional file), and fetches magnets on demand.

const javbusUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Safari/537.36"

type javbusQuestion struct {
	Index   string
	Text    string
	Options map[string]string // letter -> option text
}

var (
	javbusQuizBlockRe  = regexp.MustCompile(`(?s)<li>\s*<label for="answer">\s*(.*?)</label>\s*</li>`)
	javbusQuizOptionRe = regexp.MustCompile(`name="userAnswers\[(\d+)\]" value="([A-D])">\s*[A-D]\.\s*([^<]+)`)
	javbusQuizBrRe     = regexp.MustCompile(`(?s)^(.*?)<br\s*/?>`)
	javbusMovieBoxRe   = regexp.MustCompile(`<a class="movie-box" href="([^"]+)"`)
	javbusGidRe        = regexp.MustCompile(`var gid\s*=\s*(\d+)`)
	javbusUcRe         = regexp.MustCompile(`var uc\s*=\s*(\d+)`)
	javbusImgRe        = regexp.MustCompile(`var img\s*=\s*'([^']+)'`)
	javbusTdRe         = regexp.MustCompile(`(?s)<td[^>]*>(.*?)</td>`)
	javbusTagRe        = regexp.MustCompile(`(?s)<[^>]+>`)
	javbusHashRe       = regexp.MustCompile(`(?i)magnet:\?xt=urn:btih:([0-9a-f]{32,40})`)
	javbusSizeRe       = regexp.MustCompile(`(?i)^\s*([0-9.]+)\s*([KMGT]?)B\s*$`)
)

// Answer key: question keyword -> correct option text (substring match).
var javbusQuizAnswers = []struct{ Key, Answer string }{
	{"造成致人轻伤以上或者死亡的交通事故后逃逸", "12分"},
	{"机动车驾驶人逾期不参加审验仍然驾驶机动车的", "200元以上500元以下"},
	{"隐瞒有关情况或提供虚假材料申请机动车驾驶证", "1年"},
	{"申请轻型牵引挂车准驾车型的", "60周岁"},
	{"机动车购买后尚未注册登记", "临时行驶车号牌"},
	{"在考试过程中有贿赂", "1年"},
	{"初次申领机动车驾驶证的", "普通三轮摩托车"},
	{"驾驶机动车行经人行横道", "3分"},
	{"机动车驾驶人户籍迁出原车辆管理所", "迁入地"},
	{"机动车驾驶人在驾驶证有效期满前多长时间申请换证", "90日内"},
	{"机动车驾驶证记载的驾驶人信息发生变化", "30日"},
	{"当事人有以下哪种行为，要承担交通事故全部责任", "故意损坏、伪造现场、毁灭证据"},
	{"驾驶机动车发生交通事故后当事人故意破坏", "全部责任"},
	{"申请人存在以下哪种行为，在一年内不得再次申领", "舞弊"},
	{"超过机动车驾驶证有效期一年以上未换证被注销", "道路交通安全法律、法规和相关知识考试"},
	{"驾驶机动车在高速公路或城市快速路上不按规定车道行驶", "3分"},
	{"机动车驾驶人请他人代为接受交通违法行为处罚和记分", "三，五"},
	{"年龄在70周岁以上的驾驶人", "每1年"},
	{"实习期内驾驶人驾驶机动车上高速公路行驶", "三年以上"},
	{"驾驶机动车在高速公路上倒车", "12分"},
}

// Fallback by fixed question index (in case question wording changes slightly).
var javbusQuizAnswerByIndex = map[string]string{
	"1": "B", "2": "A", "3": "B", "4": "C", "5": "A",
	"6": "A", "7": "A", "8": "C", "9": "D", "10": "C",
	"11": "C", "12": "C", "13": "A", "14": "B", "15": "B",
	"16": "D", "17": "D", "18": "B", "19": "C", "20": "B",
}

func stripJavbusTags(s string) string {
	s = javbusTagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	return strings.Join(strings.Fields(s), " ")
}

func normalizeQuizText(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(s), " ", ""), "\u3000", "")
}

func parseJavbusQuiz(body string) []javbusQuestion {
	var out []javbusQuestion
	for _, m := range javbusQuizBlockRe.FindAllStringSubmatch(body, -1) {
		block := m[1]
		text := block
		if qm := javbusQuizBrRe.FindStringSubmatch(block); len(qm) == 2 {
			text = qm[1]
		}
		text = stripJavbusTags(text)
		opts := map[string]string{}
		index := ""
		for _, om := range javbusQuizOptionRe.FindAllStringSubmatch(block, -1) {
			index = om[1]
			opts[om[2]] = strings.TrimSpace(om[3])
		}
		if index == "" || len(opts) == 0 || text == "" {
			continue
		}
		out = append(out, javbusQuestion{Index: index, Text: text, Options: opts})
	}
	return out
}

type javbusQuizEntry struct{ Key, Answer string }

// loadJavbusQuizOverrides reads an optional JSON file of {"question keyword": "answer text"}
// so new questions can be added without rebuilding the binary (JAVBUS_QUIZ_FILE).
func loadJavbusQuizOverrides(path string) []javbusQuizEntry {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var m map[string]string
	if err := json.Unmarshal(data, &m); err != nil {
		log.Printf("javbus quiz file %s: invalid JSON: %v", path, err)
		return nil
	}
	out := make([]javbusQuizEntry, 0, len(m))
	for k, v := range m {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
			out = append(out, javbusQuizEntry{Key: k, Answer: v})
		}
	}
	return out
}

func javbusAnswerForQuestion(q javbusQuestion) string {
	return javbusAnswerForQuestionWith(q, nil)
}

func javbusAnswerForQuestionWith(q javbusQuestion, extra []javbusQuizEntry) string {
	normText := normalizeQuizText(q.Text)
	entries := make([]javbusQuizEntry, 0, len(extra)+len(javbusQuizAnswers))
	entries = append(entries, extra...)
	for _, e := range javbusQuizAnswers {
		entries = append(entries, javbusQuizEntry{Key: e.Key, Answer: e.Answer})
	}
	for _, entry := range entries {
		if !strings.Contains(normText, normalizeQuizText(entry.Key)) {
			continue
		}
		want := normalizeQuizText(entry.Answer)
		for letter, text := range q.Options {
			if strings.Contains(normalizeQuizText(text), want) {
				return letter
			}
		}
	}
	if letter, ok := javbusQuizAnswerByIndex[q.Index]; ok {
		if _, exists := q.Options[letter]; exists {
			return letter
		}
	}
	return ""
}

// ---- solver state (for /api/v1/magnets/javbus/status) ----------------------

type javbusSolverState struct {
	mu        sync.Mutex
	unknown   []string
	lastError string
}

var javbusSolver = &javbusSolverState{}

func (s *javbusSolverState) noteUnknown(question string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, q := range s.unknown {
		if q == question {
			return
		}
	}
	if len(s.unknown) >= 50 {
		s.unknown = s.unknown[1:]
	}
	s.unknown = append(s.unknown, question)
}

func (s *javbusSolverState) setError(msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastError = msg
}

func (s *javbusSolverState) snapshot() (unknown []string, lastError string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.unknown))
	copy(out, s.unknown)
	return out, s.lastError
}

func parseJavbusSizeBytes(text string) int64 {
	m := javbusSizeRe.FindStringSubmatch(strings.TrimSpace(text))
	if len(m) != 3 {
		return 0
	}
	value, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0
	}
	mult := float64(1)
	switch strings.ToUpper(m[2]) {
	case "K":
		mult = 1024
	case "M":
		mult = 1024 * 1024
	case "G":
		mult = 1024 * 1024 * 1024
	case "T":
		mult = 1024 * 1024 * 1024 * 1024
	}
	return int64(value * mult)
}

// parseJavbusMagnetRows parses the HTML table returned by
// /ajax/uncledatoolsbyajax.php. Each <tr> holds: name | size | date.
func parseJavbusMagnetRows(body string) []Magnet {
	var out []Magnet
	seen := map[string]struct{}{}
	for _, chunk := range strings.Split(body, "<tr") {
		if !strings.Contains(chunk, "magnet:?xt=urn:btih:") {
			continue
		}
		hm := javbusHashRe.FindStringSubmatch(chunk)
		if len(hm) != 2 {
			continue
		}
		hash := strings.ToLower(hm[1])
		if _, dup := seen[hash]; dup {
			continue
		}
		seen[hash] = struct{}{}
		tds := javbusTdRe.FindAllStringSubmatch(chunk, -1)
		name, sizeText, date := "", "", ""
		if len(tds) >= 1 {
			name = stripJavbusTags(tds[0][1])
		}
		if len(tds) >= 2 {
			sizeText = stripJavbusTags(tds[1][1])
		}
		if len(tds) >= 3 {
			date = stripJavbusTags(tds[2][1])
		}
		size := parseJavbusSizeBytes(sizeText)
		out = append(out, Magnet{
			Name:     name,
			Hash:     hash,
			Magnet:   buildMagnetURI(hash, name),
			Size:     size,
			SizeText: sizeText,
			Date:     date,
			HD:       strings.Contains(chunk, "高清"),
			Source:   "javbus",
		})
	}
	return out
}

// ---- HTTP client with cookie jar -------------------------------------------

type javbusMagnetClient struct {
	mu         sync.Mutex
	jar        http.CookieJar
	client     *http.Client
	verified   bool
	lastVerify time.Time
}

var javbusMagnets = newJavbusMagnetClient()

func newJavbusMagnetClient() *javbusMagnetClient {
	jar, _ := cookiejar.New(nil)
	return &javbusMagnetClient{
		jar:    jar,
		client: &http.Client{Timeout: 25 * time.Second, Jar: jar},
	}
}

func (c *javbusMagnetClient) do(ctx context.Context, method, target string, form url.Values, referer string) (int, string, error) {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("User-Agent", javbusUserAgent)
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return resp.StatusCode, "", err
	}
	return resp.StatusCode, string(data), nil
}

func (c *javbusMagnetClient) hasDVCookie(baseURL string) bool {
	u, err := url.Parse(baseURL)
	if err != nil {
		return false
	}
	for _, ck := range c.jar.Cookies(u) {
		if ck.Name == "dv" && ck.Value == "1" {
			return true
		}
	}
	return false
}

func (c *javbusMagnetClient) loadDVCookieFile(baseURL, path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	if strings.TrimSpace(string(data)) != "1" {
		return false
	}
	u, err := url.Parse(baseURL)
	if err != nil {
		return false
	}
	c.jar.SetCookies(u, []*http.Cookie{{Name: "dv", Value: "1", Path: "/"}})
	return true
}

func (c *javbusMagnetClient) saveDVCookieFile(path string) {
	if strings.TrimSpace(path) == "" {
		return
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0o755)
	}
	if err := os.WriteFile(path, []byte("1\n"), 0o600); err != nil {
		log.Printf("javbus: save cookie file %s: %v", path, err)
	}
}

// setDVCookieFromEnv applies an operator-supplied dv cookie (JAVBUS_DV_COOKIE=1)
// so the quiz does not need to be solved at all.
func (c *javbusMagnetClient) setDVCookieFromEnv(baseURL, value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	u, err := url.Parse(baseURL)
	if err != nil {
		return false
	}
	c.jar.SetCookies(u, []*http.Cookie{{Name: "dv", Value: value, Path: "/"}})
	return true
}

// ensureVerified solves the driver-verify quiz if we don't have a dv cookie.
func (c *javbusMagnetClient) ensureVerified(ctx context.Context, baseURL, cookieFile, quizFile, dvCookie string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	baseURL = strings.TrimRight(baseURL, "/")
	if c.verified || c.hasDVCookie(baseURL) {
		c.verified = true
		return nil
	}
	if c.setDVCookieFromEnv(baseURL, dvCookie) {
		c.verified = true
		c.lastVerify = time.Now()
		return nil
	}
	if c.loadDVCookieFile(baseURL, cookieFile) {
		c.verified = true
		return nil
	}

	verifyURL := baseURL + "/doc/driver-verify?referer=" + url.QueryEscape(baseURL+"/")
	if _, _, err := c.do(ctx, http.MethodGet, verifyURL, nil, ""); err != nil {
		javbusSolver.setError(err.Error())
		return fmt.Errorf("javbus verify page: %w", err)
	}
	// Step 1: age confirmation.
	if _, _, err := c.do(ctx, http.MethodPost, verifyURL, url.Values{"Submit": {"確認"}}, ""); err != nil {
		javbusSolver.setError(err.Error())
		return fmt.Errorf("javbus age confirm: %w", err)
	}
	// Step 2: quiz (retry with fresh questions if any answer is unknown).
	extraEntries := loadJavbusQuizOverrides(quizFile)
	quizURL := baseURL + "/doc/driver-verify.php?referer=" + url.QueryEscape(baseURL+"/")
	for attempt := 0; attempt < 4; attempt++ {
		_, body, err := c.do(ctx, http.MethodGet, verifyURL, nil, "")
		if err != nil {
			javbusSolver.setError(err.Error())
			return fmt.Errorf("javbus quiz page: %w", err)
		}
		questions := parseJavbusQuiz(body)
		if len(questions) == 0 {
			javbusSolver.setError("no quiz questions found")
			return errors.New("javbus: no quiz questions found")
		}
		form := url.Values{"submit": {"question"}}
		ok := true
		for _, q := range questions {
			letter := javbusAnswerForQuestionWith(q, extraEntries)
			if letter == "" {
				ok = false
				javbusSolver.noteUnknown(q.Text)
				log.Printf("javbus: unknown quiz question (add it to JAVBUS_QUIZ_FILE): %s", q.Text)
				break
			}
			form.Set(fmt.Sprintf("userAnswers[%s]", q.Index), letter)
		}
		if !ok {
			continue // refresh page and get another random set
		}
		if _, _, err := c.do(ctx, http.MethodPost, quizURL, form, verifyURL); err != nil {
			javbusSolver.setError(err.Error())
			return fmt.Errorf("javbus quiz submit: %w", err)
		}
		if c.hasDVCookie(baseURL) {
			c.verified = true
			c.lastVerify = time.Now()
			c.saveDVCookieFile(cookieFile)
			javbusSolver.setError("")
			return nil
		}
	}
	javbusSolver.setError("failed to pass driver verification")
	return errors.New("javbus: failed to pass driver verification")
}

// isVerified reports whether we currently hold a dv=1 cookie.
func (c *javbusMagnetClient) isVerified(baseURL string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.verified || c.hasDVCookie(strings.TrimRight(baseURL, "/"))
}

// getJavbusStatus exposes solver/cookie state for monitoring.
func getJavbusStatus(c *gin.Context) {
	enabled, baseURL, cookieFile, quizFile, dvCookie := javbusSettingsSnapshot()
	unknown, lastError := javbusSolver.snapshot()
	verified := javbusMagnets.isVerified(baseURL)
	cookieFileExists := false
	if strings.TrimSpace(cookieFile) != "" {
		if _, err := os.Stat(cookieFile); err == nil {
			cookieFileExists = true
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"enabled":             enabled,
		"base_url":            baseURL,
		"verified":            verified,
		"cookie_file":         cookieFile,
		"cookie_file_exists":  cookieFileExists,
		"quiz_file":           quizFile,
		"dv_cookie_from_env":  strings.TrimSpace(dvCookie) != "",
		"unknown_questions":   unknown,
		"last_error":          lastError,
	})
}

// searchJavbusMagnets searches a code, loads the detail page and fetches the
// magnet table via the AJAX endpoint.
func searchJavbusMagnets(ctx context.Context, baseURL, cookieFile, quizFile, dvCookie, code string) ([]Magnet, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, errors.New("javbus: empty base url")
	}
	if err := javbusMagnets.ensureVerified(ctx, baseURL, cookieFile, quizFile, dvCookie); err != nil {
		return nil, err
	}

	searchURL := baseURL + "/search/" + url.PathEscape(code)
	status, body, err := javbusMagnets.do(ctx, http.MethodGet, searchURL, nil, baseURL+"/")
	if err != nil {
		return nil, fmt.Errorf("javbus search: %w", err)
	}
	if status == http.StatusTooManyRequests {
		return nil, errors.New("javbus: HTTP 429 rate limited")
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("javbus search HTTP %d", status)
	}

	detailURL := ""
	target := normalizeMagnetKey(code)
	for _, m := range javbusMovieBoxRe.FindAllStringSubmatch(body, -1) {
		href := html.UnescapeString(m[1])
		if !strings.HasPrefix(href, "http") {
			href = baseURL + "/" + strings.TrimLeft(href, "/")
		}
		if detailURL == "" {
			detailURL = href
		}
		slug := strings.TrimRight(href, "/")
		if idx := strings.LastIndex(slug, "/"); idx >= 0 {
			slug = slug[idx+1:]
		}
		if normalizeMagnetKey(slug) == target {
			detailURL = href
			break
		}
	}
	if detailURL == "" {
		return nil, nil // not found on javbus
	}

	status, detail, err := javbusMagnets.do(ctx, http.MethodGet, detailURL, nil, baseURL+"/")
	if err != nil {
		return nil, fmt.Errorf("javbus detail: %w", err)
	}
	if status == http.StatusTooManyRequests {
		return nil, errors.New("javbus: HTTP 429 rate limited")
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("javbus detail HTTP %d", status)
	}
	gidM := javbusGidRe.FindStringSubmatch(detail)
	ucM := javbusUcRe.FindStringSubmatch(detail)
	if len(gidM) != 2 {
		return nil, errors.New("javbus: gid not found in detail page")
	}
	gid := gidM[1]
	uc := "0"
	if len(ucM) == 2 {
		uc = ucM[1]
	}
	img := ""
	if imgM := javbusImgRe.FindStringSubmatch(detail); len(imgM) == 2 {
		img = imgM[1]
	}

	ajaxURL := fmt.Sprintf("%s/ajax/uncledatoolsbyajax.php?gid=%s&lang=zh&img=%s&uc=%s&floor=%d",
		baseURL, gid, img, uc, 100+time.Now().UnixNano()%900)
	status, magBody, err := javbusMagnets.do(ctx, http.MethodGet, ajaxURL, nil, detailURL)
	if err != nil {
		return nil, fmt.Errorf("javbus magnets ajax: %w", err)
	}
	if status == http.StatusTooManyRequests {
		return nil, errors.New("javbus: HTTP 429 rate limited")
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("javbus magnets HTTP %d", status)
	}
	items := parseJavbusMagnetRows(magBody)
	sortMagnets(items)
	return items, nil
}
