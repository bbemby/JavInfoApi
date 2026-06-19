# JavBus 鸡源(FilmographyProvider)Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 给补全系统加上第二个鸡源——JavBus FilmographyProvider,按演员名拿到她在 JavBus 的完整作品列表,经现有 canonical 番号机制与 AVBase 名录合并。

**Architecture:** 实现极小的 `FilmographyProvider` 接口(`Source()` + `GetAllTalentFilmography(ctx, name)`)。复用现有 `JavBusClient` 传输层(`newSourceHTTPClient`、`c.get`、age-gate 检测)与 `.movie-box` 网格解析逻辑(`convertSearchResults` 同款)。新增两段:演员名→starId 解析、star 页分页抓取。下游番号归一/去重/resolved 物化沿用现状(`supplement_movies` 已按 `canonical_number` ON CONFLICT 合并),本计划不碰。

**Tech Stack:** Go,正则解析 HTML(沿用该仓库 provider 既有风格),pgx,go test + 文件 fixture。

---

## 这个计划的边界(YAGNI)

- **只做** JavBus 一个鸡源,端到端可跑:`runSupplementFilmographyJob(actressID, "javbus")` 能拉到作品并合并。
- **不做**(后续独立计划):多鸡源并行编排、跨站身份重叠校验、source_count/coverage、MinNano。本计划里 JavBus 作业仍走现有单源作业路径(用户手动/按源触发),合并靠现有 canonical 机制。
- 身份风险提示:本计划用"搜索页命中的 star 链接"定位演员,**仅当搜索结果唯一且名字精确匹配时**才采用,避免认错人;不确定就返回空(宁缺毋滥)。完整的重叠校验留给后续编排计划。

## File Structure

- `cmd/javinfoapi/provider_javbus_filmography.go` (Create) — JavBus 的 FilmographyProvider 实现:`GetAllTalentFilmography`、`resolveStarID`、`fetchStarFilmography`、grid→FilmographyItem 映射。挂在现有 `*JavBusClient` 上。
- `cmd/javinfoapi/provider_javbus_filmography_test.go` (Create) — fixture 驱动的解析测试。
- `cmd/javinfoapi/testdata/javbus_star_search.html` (Create) — 真实搜索页 fixture(含 star 链接)。
- `cmd/javinfoapi/testdata/javbus_star_page.html` (Create) — 真实 star 作品页 fixture(含 `.movie-box` 网格 + 分页)。
- `cmd/javinfoapi/provider_factory.go` (Modify) — `newFilmographyProvider` 增 javbus 分支;`provider_factory.go:33` 的 capability 表给 javbus 标 `SupportsFilmography: true`。

---

## Task 1: 捕获真实 fixture(spike,先拿到真 HTML 再写解析)

**Files:**
- Create: `cmd/javinfoapi/testdata/javbus_star_search.html`
- Create: `cmd/javinfoapi/testdata/javbus_star_page.html`

> 解析器必须对着真实 HTML 写,不能猜选择器。本任务在**能访问 JavBus 的环境**(配好 `JAVINFO_SOURCE_PROXY_URL` / FlareSolverr 的部署机或本机代理)执行。

- [ ] **Step 1: 选一个已知演员,抓搜索页**

Run(替换 `<NAME>` 为真实日文演员名,`<PROXY>` 为代理):
```bash
curl -s --proxy "<PROXY>" -A "Mozilla/5.0" \
  -H "Accept-Language: ja" \
  "https://www.javbus.com/ja/search/<NAME>" -o cmd/javinfoapi/testdata/javbus_star_search.html
grep -o 'href="[^"]*\/star\/[^"]*"' cmd/javinfoapi/testdata/javbus_star_search.html | head
```
Expected: 至少打印出一个 `/star/{id}` 链接(确认搜索页确实带 star 入口)。若没有,改用 `https://www.javbus.com/ja/searchbyactress/<NAME>` 或记录实际可行的 star 定位路径(写进本文件备注),fixture 也相应另存。

- [ ] **Step 2: 用上一步拿到的 starId 抓作品页**

Run(替换 `<STAR_ID>`):
```bash
curl -s --proxy "<PROXY>" -A "Mozilla/5.0" -H "Accept-Language: ja" \
  "https://www.javbus.com/ja/star/<STAR_ID>" -o cmd/javinfoapi/testdata/javbus_star_page.html
grep -c 'class="[^"]*movie-box' cmd/javinfoapi/testdata/javbus_star_page.html
grep -o 'id="next"\|class="[^"]*pagination' cmd/javinfoapi/testdata/javbus_star_page.html | head
```
Expected: movie-box 计数 > 0;记录分页元素形态(JavBus 通常是底部 `<ul class="pagination">` 里 `<a>` 带页码,“下一页”链接形如 `/star/{id}/2`)。

- [ ] **Step 3: 提交 fixture**

```bash
git add cmd/javinfoapi/testdata/javbus_star_search.html cmd/javinfoapi/testdata/javbus_star_page.html
git commit -m "test(javbus): capture real star search + filmography fixtures"
```

---

## Task 2: 演员名→starId 解析

**Files:**
- Create: `cmd/javinfoapi/provider_javbus_filmography.go`
- Test: `cmd/javinfoapi/provider_javbus_filmography_test.go`

- [ ] **Step 1: 写失败测试(对着 Task 1 的搜索页 fixture)**

```go
package main

import (
	"os"
	"testing"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return data
}

func TestJavBusParseStarID(t *testing.T) {
	body := readFixture(t, "javbus_star_search.html")
	// 把 <EXPECTED_STAR_ID> 换成 Task 1 grep 出来的真实 id
	got := parseJavBusStarID(body)
	if got != "<EXPECTED_STAR_ID>" {
		t.Fatalf("parseJavBusStarID = %q, want <EXPECTED_STAR_ID>", got)
	}
}
```

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./cmd/javinfoapi/ -run TestJavBusParseStarID -v`
Expected: FAIL(`parseJavBusStarID` undefined)。

- [ ] **Step 3: 实现 parseJavBusStarID**

```go
package main

import (
	"regexp"
	"strings"
)

var javbusStarLinkRegex = regexp.MustCompile(`(?i)href=["'][^"']*/star/([0-9a-z]+)["']`)

// parseJavBusStarID 从搜索页提取唯一 star id。JavBus 搜索结果里若该演员有专页,
// 页面会出现指向 /star/{id} 的链接。只有在所有 star 链接都指向同一个 id 时才返回,
// 多个不同 id(同名歧义)返回空——宁缺毋滥,避免认错人。
func parseJavBusStarID(body []byte) string {
	matches := javbusStarLinkRegex.FindAllStringSubmatch(string(body), -1)
	id := ""
	for _, m := range matches {
		candidate := strings.ToLower(strings.TrimSpace(m[1]))
		if candidate == "" {
			continue
		}
		if id == "" {
			id = candidate
		} else if id != candidate {
			return "" // 歧义
		}
	}
	return id
}
```

- [ ] **Step 4: 跑测试确认通过**

Run: `go test ./cmd/javinfoapi/ -run TestJavBusParseStarID -v`
Expected: PASS。若 fixture 里 star 链接形态与正则不符,按真实 HTML 调正则后再过。

- [ ] **Step 5: 提交**

```bash
git add cmd/javinfoapi/provider_javbus_filmography.go cmd/javinfoapi/provider_javbus_filmography_test.go
git commit -m "feat(javbus): resolve actress name to star id (unambiguous only)"
```

---

## Task 3: 解析 star 作品页(复用 movie-box 网格)

**Files:**
- Modify: `cmd/javinfoapi/provider_javbus_filmography.go`
- Test: `cmd/javinfoapi/provider_javbus_filmography_test.go`

- [ ] **Step 1: 写失败测试(对着 star 页 fixture)**

```go
func TestJavBusParseStarFilmography(t *testing.T) {
	body := readFixture(t, "javbus_star_page.html")
	c := NewJavBusClient()
	items := c.parseStarFilmographyPage("https://www.javbus.com/ja/star/x", body)
	if len(items) == 0 {
		t.Fatal("parseStarFilmographyPage returned no items")
	}
	for _, it := range items {
		if it.Source != javbusSourceName || strings.TrimSpace(it.SourceMovieID) == "" || strings.TrimSpace(it.RawNumber) == "" {
			t.Fatalf("invalid item: %+v", it)
		}
		if strings.TrimSpace(it.NormalizedNumber) == "" {
			t.Fatalf("item missing normalized number: %+v", it)
		}
	}
}
```

(测试头若还没 import `strings`,补上。)

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./cmd/javinfoapi/ -run TestJavBusParseStarFilmography -v`
Expected: FAIL(`parseStarFilmographyPage` undefined)。

- [ ] **Step 3: 实现 parseStarFilmographyPage(复用现有 movie-box 解析助手)**

```go
// parseStarFilmographyPage 解析一页 star 作品网格。JavBus star 页与搜索页用同一套
// .movie-box 网格,所以直接复用搜索页的字段助手(javbusSearchNumber / javbusSearchTitle
// / javbusSearchDate / javbusFirstImage),把结果映射成 FilmographyItem。
func (c *JavBusClient) parseStarFilmographyPage(pageURL string, raw []byte) []FilmographyItem {
	text := string(raw)
	linkRegex := regexp.MustCompile(`(?is)<a[^>]+class=["'][^"']*\bmovie-box\b[^"']*["'][^>]+href=["']([^"']+)["'][^>]*>(.*?)</a>`)
	items := []FilmographyItem{}
	for _, match := range linkRegex.FindAllStringSubmatch(text, -1) {
		if len(match) != 3 {
			continue
		}
		sourceURL := c.absoluteURL(html.UnescapeString(strings.TrimSpace(match[1])))
		sourceMovieID := c.normalizeMovieID(sourceURL)
		if sourceMovieID == "" {
			continue
		}
		block := match[2]
		rawNumber := firstNonEmpty(javbusSearchNumber(block), sourceMovieID)
		profile := BuildMovieNumberProfile(rawNumber, javbusSourceName)
		raw, _ := json.Marshal(map[string]any{"page_url": pageURL, "source_url": sourceURL})
		items = append(items, FilmographyItem{
			Source:           javbusSourceName,
			SourceMovieID:    sourceMovieID,
			SourceURL:        sourceURL,
			RawNumber:        rawNumber,
			NormalizedNumber: firstNonEmpty(profile.CanonicalNumber, normalizeMovieNumber(rawNumber)),
			Title:            javbusSearchTitle(block),
			ReleaseDate:      fanzaParseDate(javbusSearchDate(block, 2)),
			RawData:          raw,
		})
	}
	return items
}
```

(`provider_javbus_filmography.go` 需 import:`encoding/json`、`html`、`regexp`、`strings`。)

- [ ] **Step 4: 跑测试确认通过**

Run: `go test ./cmd/javinfoapi/ -run TestJavBusParseStarFilmography -v`
Expected: PASS。

- [ ] **Step 5: 提交**

```bash
git add -A && git commit -m "feat(javbus): parse star filmography page grid into FilmographyItem"
```

---

## Task 4: GetAllTalentFilmography(串起来 + 分页)

**Files:**
- Modify: `cmd/javinfoapi/provider_javbus_filmography.go`
- Test: `cmd/javinfoapi/provider_javbus_filmography_test.go`

- [ ] **Step 1: 写失败测试(用本地 httptest 服务两页 fixture)**

```go
import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestJavBusGetAllTalentFilmographyPaginates(t *testing.T) {
	search := readFixture(t, "javbus_star_search.html")
	page := readFixture(t, "javbus_star_page.html")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/search/"):
			w.Write(search)
		default: // /star/{id} 及其分页
			w.Write(page)
		}
	}))
	defer srv.Close()

	c := NewJavBusClientWithBaseURL(srv.URL + "/")
	items, err := c.GetAllTalentFilmography(context.Background(), "テスト名")
	if err != nil {
		t.Fatalf("GetAllTalentFilmography error: %v", err)
	}
	if len(items) == 0 {
		t.Fatal("expected items")
	}
}
```

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./cmd/javinfoapi/ -run TestJavBusGetAllTalentFilmographyPaginates -v`
Expected: FAIL(`GetAllTalentFilmography` undefined)。

- [ ] **Step 3: 实现 GetAllTalentFilmography**

```go
const javbusFilmographyMaxPages = 30

func (c *JavBusClient) GetAllTalentFilmography(ctx context.Context, name string) ([]FilmographyItem, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("actress name is required")
	}
	searchURL := c.baseURL + "ja/search/" + url.PathEscape(name)
	searchBody, err := c.get(ctx, searchURL)
	if err != nil {
		return nil, err
	}
	if javbusIsAgeVerificationPage(string(searchBody)) {
		return nil, fmt.Errorf("javbus age verification page returned")
	}
	starID := parseJavBusStarID(searchBody)
	if starID == "" {
		return nil, nil // 找不到唯一专页:返回空,不猜
	}

	seen := map[string]struct{}{}
	items := []FilmographyItem{}
	for page := 1; page <= javbusFilmographyMaxPages; page++ {
		pageURL := c.baseURL + "ja/star/" + url.PathEscape(starID)
		if page > 1 {
			pageURL = fmt.Sprintf("%sja/star/%s/%d", c.baseURL, url.PathEscape(starID), page)
		}
		body, err := c.get(ctx, pageURL)
		if err != nil {
			break // 翻到不存在的页:停
		}
		pageItems := c.parseStarFilmographyPage(pageURL, body)
		added := 0
		for _, it := range pageItems {
			if _, ok := seen[it.SourceMovieID]; ok {
				continue
			}
			seen[it.SourceMovieID] = struct{}{}
			items = append(items, it)
			added++
		}
		if added == 0 {
			break // 本页无新作品:到底了
		}
	}
	return items, nil
}
```

- [ ] **Step 4: 跑测试确认通过**

Run: `go test ./cmd/javinfoapi/ -run TestJavBusGetAllTalentFilmography -v`
Expected: PASS。

- [ ] **Step 5: 提交**

```bash
git add -A && git commit -m "feat(javbus): GetAllTalentFilmography with pagination + dedupe"
```

---

## Task 5: 注册为鸡源

**Files:**
- Modify: `cmd/javinfoapi/provider_factory.go:104` (`newFilmographyProvider`)
- Modify: `cmd/javinfoapi/provider_factory.go:33` (capability 表)

- [ ] **Step 1: 写失败测试**

```go
func TestNewFilmographyProviderSupportsJavBus(t *testing.T) {
	provider, ok := newFilmographyProvider("javbus")
	if !ok || provider == nil {
		t.Fatal("javbus should be a filmography provider")
	}
	if provider.Source() != javbusSourceName {
		t.Fatalf("source = %q, want javbus", provider.Source())
	}
}
```

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./cmd/javinfoapi/ -run TestNewFilmographyProviderSupportsJavBus -v`
Expected: FAIL(返回 ok=false)。

- [ ] **Step 3: 加 javbus 分支**

在 `newFilmographyProvider` 的 switch 里,`case avbaseSourceName` 之后加:
```go
	case javbusSourceName:
		return NewJavBusClient(), true
```

在 `provider_factory.go:33` 那张 capability 表里,把 javbus 那行的 `SupportsFilmography` 改成 `true`(若 javbus 不在表中则新增一行 `{Source: javbusSourceName, SupportsFilmography: true, SupportsDetail: true, ...}`,字段对齐表中既有写法)。

- [ ] **Step 4: 跑测试确认通过**

Run: `go test ./cmd/javinfoapi/ -run TestNewFilmographyProviderSupportsJavBus -v`
Expected: PASS。

- [ ] **Step 5: 全包回归 + 提交**

Run: `go test ./cmd/javinfoapi/`
Expected: 仅 `TestListActressesCanFilterByValidAvatarHealth` 这类**清树即红、依赖 DB** 的用例红(按用例名 diff,不看红绿计数);本计划新增用例全绿。
```bash
git add -A && git commit -m "feat(javbus): register as filmography 鸡源"
```

---

## Task 6: 真机冒烟(可选但建议)

- [ ] **Step 1: 在配好代理的环境跑一次真实演员**

对一个已订阅、AVBase 已有名录的演员,触发 `source=javbus` 的 filmography 作业(走现有作业入队 API),确认:作品数 > 0、写入 `source_filmography_items`、经 canonical 合并进 `supplement_movies`(被多源见过的作品 confidence 提升)。记录实际 star 定位路径是否与 Task 1 一致。

- [ ] **Step 2: 若 star 定位路径与计划不符,回填 Task 1/2 的备注并修正正则,补/换 fixture 后重跑 Task 2-4。**

---

## Self-Review 注记

- **Spec 覆盖**:本计划只覆盖 spec 的"新增 JavBus FilmographyProvider"一节;多源编排、身份重叠校验、source_count/coverage、MinNano 是 spec 里其余各节,留作后续独立计划(已在边界声明)。
- **活体依赖**:Task 1 是 fixture spike,Task 2/3 的正则需对真实 fixture 校准——这是有意的 TDD 顺序,不是占位。
- **身份安全**:本计划用"唯一 star 链接"做最保守的认人,歧义即返回空;真正的番号重叠校验在编排计划里补。
