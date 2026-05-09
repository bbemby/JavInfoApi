# 多源影片补全与 resolved 物化层设计

## 背景与目标

JavInfoApi 当前主要依赖 r18.dev 派生表提供影片、演员、厂牌、分类等数据。r18.dev 对部分演员的 filmography 覆盖不足，导致 JavHub 演员页影片数量明显少于实际作品数量。

目标不是用 avbase 替代 r18.dev，而是建设一个多源补全系统：多个来源先按各自结构采集数据，再经过身份归一、字段优选和物化，形成稳定的 resolved 查询层给 API/JavHub 使用。

核心原则：

1. r18.dev 是高优先级输入源，不是唯一真相。
2. 不直接写入 r18.dev 原始/派生表。
3. source 层保留来源事实和原始 payload。
4. supplement canonical 层解决“这些来源说的是不是同一部影片”。
5. resolved materialized 层解决 API 查询、分页、排序、展示一致性。

---

## 概念模型

### 鸡源 / Filmography Provider

鸡源负责回答：某个演员有哪些影片。

它不要求提供完整详情，只要能稳定产出影片候选列表即可。avbase 是第一阶段的鸡源，因为它的演员 filmography 覆盖较好。

### 蛋源 / Detail Provider

蛋源负责回答：某部影片的详情字段是什么。

例如标题、封面、厂牌、分类、演员、样图、简介、时长等。FANZA、JavBus、MGStage 等更适合做蛋源。

### resolved 结果层

resolved 层是 API 查询专用的物化结果。它不是某个单一来源的原样数据，而是多源字段优选后的最终展示结果。

---

## metatube-sdk-go 能力结论

metatube-sdk-go 当前是 movie-centric 设计，主要接口是：

| 接口 | 能力 |
|------|------|
| `MovieSearcher` | 按番号/关键词搜索影片 |
| `MovieProvider` | 按 provider movie ID 或 URL 获取影片详情 |
| `ActorSearcher` | 搜索演员 |
| `ActorProvider` | 获取演员资料 |

关键结论：**SDK 没有 actor filmography 接口**。也就是说，不能指望现有 provider 直接统一实现“按演员拿全部作品”。avbase 的 Next.js data endpoint 需要在 JavInfoApi 侧扩展成新的 FilmographyProvider 能力。

第一阶段推荐组合：

| 用途 | 来源 | 理由 |
|------|------|------|
| 鸡源 | AVBASE | 演员 filmography 覆盖好，可拿作品列表 |
| 蛋源 | FANZA | 官方详情、封面、样图、厂牌等质量高 |
| 蛋源 | JavBus | 覆盖广，适合作为 fallback |

---

## 总体架构

```text
r18.dev derived_* ─────────────┐
                               │
avbase source_* ───────────────┤
                               │
fanza source_* ────────────────┤
                               ├── supplement canonical ── resolved materialized ── JavInfoApi ── JavHub
javbus source_* ───────────────┤
                               │
future sources ────────────────┘
```

数据流：

```text
演员补全任务
  ↓
FilmographyProvider 拉作品列表
  ↓
写入 source_filmography_items
  ↓
identity resolver 标准化番号并匹配 r18.dev / supplement
  ↓
写入 supplement_movies / supplement_movie_identities / supplement_movie_actresses
  ↓
DetailProvider 补字段，写入 source_movie_details / supplement_movie_field_values
  ↓
refresh resolved_videos / resolved_video_actresses
  ↓
演员影片接口读取 resolved 层
```

---

## 数据库分层设计

### 1. source 原始层

source 层保存“某个来源说了什么”。它偏向来源事实和可追溯性，不强制变成 r18.dev 的结构。

#### `source_fetch_jobs`

记录抓取任务状态，保证幂等、可重试、可观察。

```sql
CREATE TABLE IF NOT EXISTS source_fetch_jobs (
    id BIGSERIAL PRIMARY KEY,
    source TEXT NOT NULL,
    job_type TEXT NOT NULL,
    local_actress_id INTEGER,
    source_actor_id TEXT,
    source_actor_name TEXT,
    status TEXT NOT NULL DEFAULT 'pending',
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ,
    last_error TEXT,
    total_found INTEGER NOT NULL DEFAULT 0,
    inserted_count INTEGER NOT NULL DEFAULT 0,
    updated_count INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
```

#### `source_filmography_items`

保存鸡源发现的影片候选。

```sql
CREATE TABLE IF NOT EXISTS source_filmography_items (
    id BIGSERIAL PRIMARY KEY,
    source TEXT NOT NULL,
    local_actress_id INTEGER,
    source_actor_id TEXT,
    source_actor_name TEXT,
    source_movie_id TEXT NOT NULL,
    source_url TEXT,
    raw_number TEXT,
    normalized_number TEXT,
    title TEXT,
    release_date DATE,
    actor_names TEXT[] NOT NULL DEFAULT '{}',
    raw_data JSONB,
    fetched_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (source, source_actor_id, source_movie_id)
);

CREATE INDEX IF NOT EXISTS idx_source_filmography_local_actress
    ON source_filmography_items(local_actress_id);
CREATE INDEX IF NOT EXISTS idx_source_filmography_normalized_number
    ON source_filmography_items(normalized_number);
```

#### `source_movie_details`

保存蛋源详情候选。

```sql
CREATE TABLE IF NOT EXISTS source_movie_details (
    id BIGSERIAL PRIMARY KEY,
    source TEXT NOT NULL,
    source_movie_id TEXT NOT NULL,
    source_url TEXT,
    raw_number TEXT,
    normalized_number TEXT,
    title TEXT,
    release_date DATE,
    runtime_mins INTEGER,
    cover_url TEXT,
    maker_name TEXT,
    label_name TEXT,
    series_name TEXT,
    genres TEXT[] NOT NULL DEFAULT '{}',
    actor_names TEXT[] NOT NULL DEFAULT '{}',
    sample_image_urls TEXT[] NOT NULL DEFAULT '{}',
    raw_data JSONB,
    fetched_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (source, source_movie_id)
);

CREATE INDEX IF NOT EXISTS idx_source_movie_details_normalized_number
    ON source_movie_details(normalized_number);
```

### 2. supplement canonical 层

canonical 层保存“系统认为这是哪部补充影片”。它跨来源归并身份，不直接暴露给前端。

#### `supplement_movies`

```sql
CREATE TABLE IF NOT EXISTS supplement_movies (
    id BIGSERIAL PRIMARY KEY,
    canonical_number TEXT,
    title TEXT,
    release_date DATE,
    cover_url TEXT,
    matched_content_id TEXT,
    status TEXT NOT NULL DEFAULT 'candidate',
    confidence NUMERIC(4, 3) NOT NULL DEFAULT 0.500,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_supplement_movies_canonical_number
    ON supplement_movies(canonical_number)
    WHERE canonical_number IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_supplement_movies_matched_content_id
    ON supplement_movies(matched_content_id);
```

`matched_content_id` 表示该补充影片已经确认和 r18.dev 的某个 `derived_video.content_id` 是同一部。未匹配时为空。

#### `supplement_movie_identities`

```sql
CREATE TABLE IF NOT EXISTS supplement_movie_identities (
    id BIGSERIAL PRIMARY KEY,
    supplement_movie_id BIGINT NOT NULL REFERENCES supplement_movies(id) ON DELETE CASCADE,
    source TEXT NOT NULL,
    source_movie_id TEXT NOT NULL,
    source_product_id TEXT,
    source_url TEXT,
    raw_number TEXT,
    normalized_number TEXT,
    confidence NUMERIC(4, 3) NOT NULL DEFAULT 0.500,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (source, source_movie_id)
);

CREATE INDEX IF NOT EXISTS idx_supplement_identities_number
    ON supplement_movie_identities(normalized_number);
```

#### `supplement_movie_actresses`

```sql
CREATE TABLE IF NOT EXISTS supplement_movie_actresses (
    id BIGSERIAL PRIMARY KEY,
    supplement_movie_id BIGINT NOT NULL REFERENCES supplement_movies(id) ON DELETE CASCADE,
    local_actress_id INTEGER,
    source TEXT NOT NULL,
    source_actor_id TEXT,
    actress_name TEXT NOT NULL,
    ordinality INTEGER,
    actor_identity_key TEXT GENERATED ALWAYS AS (COALESCE(source_actor_id, actress_name)) STORED,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (supplement_movie_id, source, actor_identity_key)
);

CREATE INDEX IF NOT EXISTS idx_supplement_actresses_local_actress
    ON supplement_movie_actresses(local_actress_id);
```

#### `supplement_movie_field_values`

保存字段级候选值，支持多源冲突和优选。

```sql
CREATE TABLE IF NOT EXISTS supplement_movie_field_values (
    id BIGSERIAL PRIMARY KEY,
    supplement_movie_id BIGINT NOT NULL REFERENCES supplement_movies(id) ON DELETE CASCADE,
    field_name TEXT NOT NULL,
    field_value TEXT NOT NULL,
    source TEXT NOT NULL,
    confidence NUMERIC(4, 3) NOT NULL DEFAULT 0.500,
    fetched_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (supplement_movie_id, field_name, source)
);

CREATE INDEX IF NOT EXISTS idx_supplement_field_values_movie_field
    ON supplement_movie_field_values(supplement_movie_id, field_name);
```

### 3. resolved 物化层

resolved 层给 API 查询使用。第一阶段重点服务演员影片页，后续可扩展到搜索、详情、筛选。

#### `resolved_videos`

```sql
CREATE TABLE IF NOT EXISTS resolved_videos (
    resolved_id TEXT PRIMARY KEY,
    primary_content_id TEXT,
    supplement_movie_id BIGINT,
    canonical_number TEXT,
    dvd_id TEXT,
    title_en TEXT,
    title_ja TEXT,
    runtime_mins INTEGER,
    release_date DATE,
    jacket_thumb_url TEXT,
    jacket_full_url TEXT,
    sample_url TEXT,
    maker_name TEXT,
    label_name TEXT,
    series_name TEXT,
    service_code TEXT,
    data_origin TEXT NOT NULL,
    completeness_score INTEGER NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_resolved_videos_content_id
    ON resolved_videos(primary_content_id);
CREATE INDEX IF NOT EXISTS idx_resolved_videos_supplement_movie
    ON resolved_videos(supplement_movie_id);
CREATE INDEX IF NOT EXISTS idx_resolved_videos_release_date
    ON resolved_videos(release_date DESC NULLS LAST, resolved_id DESC);
CREATE INDEX IF NOT EXISTS idx_resolved_videos_canonical_number
    ON resolved_videos(canonical_number);
```

`resolved_id` 规则：

```text
r18:<content_id>       -- r18.dev 主库影片
supp:<id>              -- supplement-only 影片
```

#### `resolved_video_actresses`

```sql
CREATE TABLE IF NOT EXISTS resolved_video_actresses (
    resolved_id TEXT NOT NULL REFERENCES resolved_videos(resolved_id) ON DELETE CASCADE,
    local_actress_id INTEGER,
    actress_name TEXT NOT NULL,
    ordinality INTEGER,
    source TEXT NOT NULL,
    PRIMARY KEY (resolved_id, source, actress_name)
);

CREATE INDEX IF NOT EXISTS idx_resolved_video_actresses_local_actress
    ON resolved_video_actresses(local_actress_id, resolved_id);
```

---

## 身份归一策略

第一阶段只做保守匹配，避免误合并。

### 番号标准化

MVP 标准化规则：

1. 去掉首尾空格。
2. 转大写。
3. 去掉空格、横杠、下划线。
4. 保留原始番号 `raw_number`。
5. avbase 的 `prefix:work_id` 拆成 `source_movie_id`，标准化时只用 `work_id` 作为番号候选。

示例：

```text
ABP-588          → ABP588
abp588           → ABP588
prestige:ABP-588 → source_movie_id=prestige:ABP-588, normalized_number=ABP588
SSIS_123         → SSIS123
```

### 匹配顺序

对于一个 filmography item：

1. 用 `normalized_number` 匹配 r18.dev：
   - `derived_video.dvd_id` 标准化后相等；或
   - `derived_video.content_id` 大写后相等。
2. 如果匹配到 r18.dev，创建/更新 `supplement_movies.matched_content_id`，并记录 source identity。
3. 如果没匹配 r18.dev，用 `supplement_movie_identities.normalized_number` 查已有 supplement。
4. 如果仍未命中，创建新的 `supplement_movies`。

第一阶段不使用标题相似度自动合并，只作为后续人工/半自动 resolver 的信号。

---

## 字段优选策略

字段级优先级按字段类型配置。

第一阶段默认规则：

| 字段 | 优先级 |
|------|--------|
| 已存在 r18.dev 基础字段 | r18.dev > FANZA > JavBus > AVBASE |
| supplement-only 标题 | FANZA > JavBus > AVBASE |
| 发售日 | r18.dev > FANZA > AVBASE > JavBus |
| 封面 | FANZA > JavBus > AVBASE |
| 演员列表 | AVBASE filmography > FANZA > JavBus > r18.dev 补缺 |
| maker/label/series | r18.dev > FANZA > JavBus |
| category/genres | r18.dev > FANZA > JavBus |

MVP 可以先实现固定优先级函数，不需要配置表。后续来源增多后再配置化。

---

## API 设计

### 触发演员 filmography 补全

```http
POST /api/v1/supplement/actresses/:id/filmography?source=avbase
```

行为：

1. 查 `derived_actress` 获取演员名。
2. 用优先名称调用 avbase filmography：`name_kanji` > `name_kana` > `name_romaji`。
3. 写入 source 层。
4. 执行 identity resolver。
5. 刷新该演员相关 resolved 数据。
6. 返回抓取和入库统计。

响应示例：

```json
{
  "actress_id": 12345,
  "actress_name": "糸井瑠花",
  "source": "avbase",
  "total_found": 112,
  "source_inserted": 112,
  "supplement_created": 45,
  "matched_r18": 67,
  "resolved_refreshed": 112
}
```

### 查询 resolved 演员影片

第一阶段为了降低风险，保留现有接口行为，并增加显式开关：

```http
GET /api/v1/actresses/:id/videos?include_supplement=1
```

当 `include_supplement=1` 时，查询 `resolved_videos + resolved_video_actresses`。否则保持当前只查 r18.dev 的行为。

后续当 resolved 全量回填稳定后，可以把 resolved 查询变成默认行为。

---

## 刷新策略

MVP 采用演员级刷新：每次补全某个演员后，只刷新该演员相关 resolved 行。

刷新步骤：

1. upsert 该演员 r18.dev 影片到 `resolved_videos`，`resolved_id='r18:' || content_id`。
2. upsert 该演员 r18.dev 关系到 `resolved_video_actresses`。
3. upsert supplement-only 影片到 `resolved_videos`，`resolved_id='supp:' || supplement_movie_id`。
4. upsert supplement 演员关系到 `resolved_video_actresses`。
5. 如果 supplement movie 已匹配 r18.dev，resolved 只保留 r18 row，不额外展示 supplement duplicate。

---

## 第一阶段范围

包含：

1. avbase filmography client。
2. 番号标准化。
3. source filmography 入库。
4. supplement movie identity resolver。
5. resolved actor-video 物化刷新。
6. `POST /api/v1/supplement/actresses/:id/filmography`。
7. `GET /api/v1/actresses/:id/videos?include_supplement=1`。

不包含：

1. FANZA/JavBus 详情补全实现。
2. 字段级复杂冲突 UI。
3. 全量 resolved 回填。
4. 自动定时任务。
5. 人工审核后台。
6. 直接写回 r18.dev 表。

---

## 风险与应对

| 风险 | 应对 |
|------|------|
| avbase Next.js build ID 变化 | 复用 metatube avbase 的 build ID 获取和缓存逻辑 |
| avbase 页面结构变化 | source raw payload 保留，解析逻辑可重跑 |
| 番号误合并 | MVP 只做 normalized_number 保守匹配，不做标题相似度自动合并 |
| 多演员重复发现同一影片 | `supplement_movie_identities` 和 `supplement_movie_actresses` 使用 upsert 保证幂等 |
| resolved 查询分页错乱 | API 查询 resolved 层统一排序分页，不做 r18 + supplement append |
| 补充数据质量不完整 | response 暴露 `data_origin`，前端可识别 supplement-only/mixed |
| schema 与代码漂移 | 第一阶段把 schema 放入明确 SQL 文件，后续再引入 migration 工具 |

---

## 后续演进

1. 加入 FANZA/JavBus detail provider，填充 `source_movie_details` 和 `supplement_movie_field_values`。
2. 增加字段优先级配置。
3. 全量回填 r18.dev 到 resolved 层，把 resolved 查询变成默认。
4. 增加定时刷新已订阅演员。
5. 增加人工审核/冲突查看工具。
6. 支持 FC2、无码、素人等非标准番号体系的独立 identity resolver。
