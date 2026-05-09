# avbase 影片补全集成方案

## 背景

JavHub 的演员影片数据来自 r18.dev 数据库，但部分演员在 r18.dev 中数据不完整。avbase.net 拥有更全面的演员影片列表（filmography），可以通过 API 获取并补全数据。

## 核心发现

### avbase Next.js Data API

avbase 基于 Next.js 构建，数据通过 `_next/data/{buildID}/` 路径暴露：

| 用途 | 端点 | 返回 |
|------|------|------|
| 演员影片列表 | `/talents/{name}.json` | 完整 filmography，分页 |
| 作品搜索 | `/works.json?q={keyword}` | 模糊搜索结果 |
| 作品详情 | `/works/{id}.json?id={id}` | 单部作品详情 |
| buildID 获取 | 首页 HTML `#__NEXT_DATA__` | `buildId` 字段 |

**关键验证（糸井瑠花为例）：**
- 请求: `https://www.avbase.net/_next/data/{buildID}/talents/糸井瑠花.json`
- 返回: `total: 112` 部作品，每页 30 条，含完整演员信息（ID、生日、三围、身高、SNS）

### Go SDK 已有实现

项目: https://github.com/metatube-community/metatube-sdk-go

已有模块: `provider/avbase/`
- `avbase.go` — 主逻辑，`GetBuildID()`、`SearchMovie()`、`GetMovieInfoByID()`
- `responses.go` — JSON 响应结构体
- 使用 colly scraper 绕过 Cloudflare

**缺失**: 没有 `GetTalentFilmography` 方法，avbase provider 未实现 `ActorProvider` 接口。

---

## 架构设计

### 整体流程

```
用户订阅演员 → 触发补全 → avbase API 拉取 → 写入补充表 → 查询时合并返回
```

### 组件分工

| 组件 | 职责 | 技术栈 |
|------|------|--------|
| JavHub（业务层） | UI 展示、订阅管理、触发补全请求 | Vue 3 |
| JavInfoApi（API 层） | 补全逻辑、数据合并查询 | Go |
| PostgreSQL | 存储补充数据 | r18.dev 数据库或独立库 |
| avbase.net | 数据来源 | 外部 API |

### 为什么在 JavInfoApi 实现

1. JavInfoApi 是 Go 项目，可以直接复用 metatube-sdk-go 的 avbase client
2. 数据库操作在 API 层完成，业务层不需要感知数据来源
3. 补全逻辑和查询合并逻辑内聚，对 JavHub 透明

---

## 补充表设计

```sql
CREATE TABLE video_supplement (
    id            SERIAL PRIMARY KEY,
    source        VARCHAR(50) NOT NULL DEFAULT 'avbase',
    video_number  VARCHAR(100) NOT NULL,       -- 番号，如 "prestige:ABP-588"
    actress_name  VARCHAR(255) NOT NULL,       -- 演员名（日文）
    title         TEXT,
    release_date  DATE,
    cover_url     TEXT,
    raw_data      JSONB,                       -- avbase 原始响应
    fetched_at    TIMESTAMP DEFAULT NOW(),
    UNIQUE(source, video_number, actress_name)
);

CREATE INDEX idx_supplement_actress ON video_supplement(actress_name);
CREATE INDEX idx_supplement_number ON video_supplement(video_number);
```

---

## avbase Client 实现

### 新增文件: `provider/avbase/talent.go`

```go
package avbase

import (
    "encoding/json"
    "fmt"
    "net/url"

    "github.com/gocolly/colly/v2"
)

const talentAPIURL = "https://www.avbase.net/_next/data/%s/talents/%s.json"

type TalentResponse struct {
    Talent struct {
        ID        int    `json:"id"`
        Name      string `json:"name"`
        Birthday  string `json:"birthday"`
        Height    string `json:"height"`
        Cup       string `json:"cup"`
        Bust      string `json:"bust"`
        Waist     string `json:"waist"`
        Hip       string `json:"hip"`
        Prefecture string `json:"prefecture"`
        Hobby     string `json:"hobby"`
        ImageURL  string `json:"image_url"`
        SNS       []struct {
            Type string `json:"type"`
            URL  string `json:"url"`
        } `json:"sns"`
    } `json:"talent"`
    Works []struct {
        ID      int    `json:"id"`
        Prefix  string `json:"prefix"`
        WorkID  string `json:"work_id"`
        Title   string `json:"title"`
        MinDate string `json:"min_date"`
        Actors  []struct {
            Name string `json:"name"`
        } `json:"actors"`
    } `json:"works"`
    Total int `json:"total"`
    Page  int `json:"page"`
}

func (ab *AVBase) GetTalentFilmography(name string, page int) (*TalentResponse, error) {
    buildID, err := ab.GetBuildID()
    if err != nil {
        return nil, err
    }

    var result TalentResponse
    c := ab.ClonedCollector()
    c.OnResponse(func(r *colly.Response) {
        json.Unmarshal(r.Body, &result)
    })

    apiURL := fmt.Sprintf(talentAPIURL, buildID, url.QueryEscape(name))
    if page > 1 {
        apiURL += fmt.Sprintf("?page=%d", page)
    }
    if err := c.Visit(apiURL); err != nil {
        return nil, err
    }
    return &result, nil
}

// GetAllTalentFilmography 拉取全部页
func (ab *AVBase) GetAllTalentFilmography(name string) (*TalentResponse, []WorkItem, error) {
    first, err := ab.GetTalentFilmography(name, 1)
    if err != nil {
        return nil, nil, err
    }

    allWorks := first.Works
    totalPages := (first.Total + 29) / 30  // 每页30条

    for page := 2; page <= totalPages; page++ {
        resp, err := ab.GetTalentFilmography(name, page)
        if err != nil {
            break  // 部分成功也返回
        }
        allWorks = append(allWorks, resp.Works...)
    }

    return first, allWorks, nil
}
```

---

## 补全 API 设计

### 端点

```
POST /api/supplement/actress/{name}
```

### 响应

```json
{
  "actress": "糸井瑠花",
  "avbase_id": 67596,
  "total_found": 112,
  "new_inserted": 45,
  "already_existed": 67
}
```

### 实现逻辑

```go
func (s *Service) SupplementActress(name string) (*SupplementResult, error) {
    client := avbase.New()
    _, allWorks, err := client.GetAllTalentFilmography(name)
    if err != nil {
        return nil, err
    }

    inserted := 0
    existed := 0
    for _, work := range allWorks {
        videoNumber := work.Prefix + ":" + work.WorkID
        // INSERT ... ON CONFLICT DO NOTHING
        ok, err := s.db.InsertSupplement(videoNumber, name, work.Title, work.MinDate)
        if err != nil {
            continue
        }
        if ok {
            inserted++
        } else {
            existed++
        }
    }

    return &SupplementResult{
        Actress:      name,
        TotalFound:   len(allWorks),
        NewInserted:  inserted,
        AlreadyExisted: existed,
    }, nil
}
```

---

## 查询合并逻辑

查询某演员影片时，合并主表和补充表：

```go
func (s *Service) GetActressVideos(name string, page, pageSize int) (*VideoList, error) {
    // 1. 主数据（r18.dev）
    mainVideos, mainTotal, err := s.infoClient.SearchActress(name, page, pageSize)
    if err != nil {
        return nil, err
    }

    // 2. 补充数据（排除已存在番号）
    existingNumbers := extractNumbers(mainVideos)
    supplementVideos, suppTotal, err := s.db.GetSupplements(name, existingNumbers, page, pageSize)
    if err != nil {
        // 补充失败不影响主数据
        supplementVideos = nil
    }

    // 3. 合并
    allVideos := append(mainVideos, supplementVideos...)
    return &VideoList{
        Data:      allVideos,
        Total:     mainTotal + suppTotal,
        Page:      page,
        PageSize:  pageSize,
    }, nil
}
```

---

## 实现阶段

### Phase 1: 最小可用

- [ ] PostgreSQL 建 `video_supplement` 表
- [ ] JavInfoApi 新增 `provider/avbase/talent.go`
- [ ] 新增 `POST /api/supplement/actress/{name}` 手动补全
- [ ] 查询接口合并 supplemental 数据

### Phase 2: 自动化

- [ ] 订阅演员时异步触发补全
- [ ] 定时刷新已订阅演员数据
- [ ] 补全状态管理（last_fetched_at）

### Phase 3: 优化

- [ ] 番号标准化映射（`prefix:work_id` ↔ r18.dev 格式）
- [ ] 错误重试机制
- [ ] 补全进度查询 API

---

## 依赖

| 项目 | 地址 | 用途 |
|------|------|------|
| metatube-sdk-go | https://github.com/metatube-community/metatube-sdk-go | avbase client 基础 |
| JavInfoApi | https://github.com/Kongmei-ovo/JavInfoApi | 实现补全逻辑（Go, Gin, pgx） |
| JavHub | https://github.com/Kongmei-ovo/JavHub | 业务层，触发补全请求 |
| avbase.net | https://www.avbase.net | 数据来源 |

## 风险

1. **avbase API 变更**: Next.js data API 依赖 buildID，可能随部署变化（已用 singledo 缓存 2h）
2. **Cloudflare**: avbase 有 Cloudflare 保护，Go colly 可绕过，需监控
3. **番号格式差异**: avbase 的 `prefix:work_id` 和 r18.dev 番号可能不完全一致，需要映射表
4. **频率限制**: 大量演员补全时需控制请求频率，避免被封
