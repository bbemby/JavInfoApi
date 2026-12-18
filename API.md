# JavInfoApi API Reference

> PostgreSQL-backed query API for structured catalog data.
> `stable` is the moving Docker release tag; every `main` build also publishes
> an immutable automatic beta tag such as `v1.2.0-beta.<github-run-number>`.

---

## 目录

- [基础信息](#基础信息)
- [数据库结构](#数据库结构)
- [通用说明](#通用说明)
- [接口列表](#接口列表)
  - [视频相关](#视频相关)
  - [演员相关](#演员相关)
  - [辅助数据](#辅助数据)
    - [导演列表](#15-导演列表)
    - [男演员列表](#16-男演员列表)
    - [作者列表](#17-作者列表)
  - [影库目录](#影库目录)
  - [系统](#系统)
- [调用流程](#调用流程)
- [响应示例](#响应示例)

---

## 基础信息

| 项目 | 值 |
|------|-----|
| 基础URL | `http://localhost:18080` |
| 数据格式 | JSON |
| 请求方法 | GET / POST |
| 字符编码 | UTF-8 |
| CORS | 支持（Access-Control-Allow-Origin: *，暴露 X-Request-ID、X-Query-Warning、X-Cache-Status） |
| Graceful Shutdown | 支持（SIGINT/SIGTERM 优雅关闭） |

### 数据库规模

| 表名 | 记录数 |
|------|--------|
| derived_video | 1,856,310 |
| derived_actress | 101,274 |
| derived_maker | 6,831 |
| derived_label | 13,032 |
| derived_series | 93,536 |
| derived_category | 984 |
| derived_director | 27,787 |
| derived_actor | 104,971 |
| derived_author | 8,098 |

---

## 数据库结构

### derived_video (视频主表)

| 字段名 | 类型 | 说明 | 示例 |
|--------|------|------|------|
| content_id | varchar | 内容唯一标识 | `100tv00031` |
| dvd_id | varchar | DVD编号（可含横杠） | `100TV-031` |
| title_en | varchar | 英文标题 | `This Is What Happened...` |
| title_ja | varchar | 日文标题 | `女子○生を靴下一丁に...` |
| comment_en | varchar | 英文描述 | |
| comment_ja | varchar | 日文描述 | |
| runtime_mins | integer | 时长（分钟） | `13` |
| release_date | date | 发售日期 | `2019-07-21` |
| sample_url | varchar | 预览视频URL | |
| maker_id | integer | 厂商ID | `6733` |
| label_id | integer | 品牌ID | `46007` |
| series_id | integer | 系列ID | `222184` |
| jacket_full_url | varchar | 封面大图URL | `digital/video/.../100tv00031pl` |
| jacket_thumb_url | varchar | 封面缩略图URL | `digital/video/.../100tv00031ps` |
| gallery_thumb_first | varchar | 画廊第一张缩略图 | |
| gallery_thumb_last | varchar | 画廊最后一张缩略图 | |
| site_id | integer | 站点ID | `1`=DMM.com, `2`=FANZA |
| service_code | varchar | 服务代码 | `digital`, `mono`, `rental` |

### derived_actress (演员表)

| 字段名 | 类型 | 说明 |
|--------|------|------|
| id | integer | 演员唯一ID |
| name_romaji | varchar | 罗马音名 | `Yui Hatano` |
| name_kanji | varchar | 汉字名 | `臀原有紗` |
| name_kana | varchar | 假名 | `はたの ゆい` |
| image_url | varchar | 头像图片URL | |

### derived_maker (厂商表)

| 字段名 | 类型 | 说明 |
|--------|------|------|
| id | integer | 厂商唯一ID |
| name_en | varchar | 英文名 | `SOD` |
| name_ja | varchar | 日文名 | `SOD創作` |

### derived_label (品牌表)

| 字段名 | 类型 | 说明 |
|--------|------|------|
| id | integer | 品牌唯一ID |
| name_en | varchar | 英文名 | `SOD Fresh Face` |
| name_ja | varchar | 日文名 | `SOD新人AVデビュー` |

### derived_series (系列表现)

| 字段名 | 类型 | 说明 |
|--------|------|------|
| id | integer | 系列唯一ID |
| name_en | varchar | 英文名 | `Married Women Fucked On The Casting Couch` |
| name_ja | varchar | 日文名 | `AV面接にavingsきた○○人妻` |

### derived_category (题材分类表)

| 字段名 | 类型 | 说明 |
|--------|------|------|
| id | integer | 分类唯一ID |
| name_en | varchar | 英文名 | `Amateur` |
| name_ja | varchar | 日文名 | `素人` |

### derived_video_actress (视频-演员关联表)

| 字段名 | 类型 | 说明 |
|--------|------|------|
| content_id | varchar | 视频ID |
| actress_id | integer | 演员ID |
| ordinality | integer | 演员排序顺序 |

### derived_video_category (视频-分类关联表)

| 字段名 | 类型 | 说明 |
|--------|------|------|
| content_id | varchar | 视频ID |
| category_id | integer | 分类ID |

### derived_director (导演表)

| 字段名 | 类型 | 说明 |
|--------|------|------|
| id | integer | 导演唯一ID |
| name_romaji | varchar | 罗马音名 |
| name_kanji | varchar | 汉字名 |
| name_kana | varchar | 假名 |

### derived_actor (男演员表)

| 字段名 | 类型 | 说明 |
|--------|------|------|
| id | integer | 男演员唯一ID |
| name_kanji | varchar | 汉字名 |
| name_kana | varchar | 假名 |

### derived_author (作者表)

| 字段名 | 类型 | 说明 |
|--------|------|------|
| id | integer | 作者唯一ID |
| name_kanji | varchar | 汉字名 |
| name_kana | varchar | 假名 |

### derived_video_director (视频-导演关联表)

| 字段名 | 类型 | 说明 |
|--------|------|------|
| content_id | varchar | 视频ID |
| director_id | integer | 导演ID |

### derived_video_actor (视频-男演员关联表)

| 字段名 | 类型 | 说明 |
|--------|------|------|
| content_id | varchar | 视频ID |
| actor_id | integer | 男演员ID |
| ordinality | integer | 排序顺序 |

### derived_video_author (视频-作者关联表)

| 字段名 | 类型 | 说明 |
|--------|------|------|
| content_id | varchar | 视频ID |
| author_id | integer | 作者ID |

### supplement / resolved tables

JavInfoApi can optionally use a multi-source supplement layer. r18.dev `derived_*` tables remain read-only. Supplement data flows through:

| Layer | Tables | Purpose |
|------|--------|---------|
| source | `source_fetch_jobs`, `source_filmography_items`, `source_movie_details` | Stores what each external source returned |
| supplement canonical | `supplement_movies`, `supplement_movie_identities`, `supplement_movie_actresses`, `supplement_movie_field_values` | Resolves whether source records refer to the same movie |
| resolved | `resolved_videos`, `resolved_video_actresses` | Materialized API query layer for stable sorting and pagination |

---

## 通用说明

### 分页参数

所有列表接口均支持分页（包括 makers、labels、series、categories）：

| 参数 | 类型 | 默认值 | 最大值 | 说明 |
|------|------|--------|--------|------|
| page | int | 1 | - | 页码，从1开始 |
| page_size | int | 20 | 100 | 每页数量 |
| include_total | bool | true | - | 设为 `0`/`false` 时跳过 `COUNT(*)`，`total_count` 和 `total_pages` 返回 `-1` |
| cursor | string | - | - | `/api/v1/videos` 和 `/api/v1/videos/search` 支持的游标翻页参数，仅默认排序可用 |

### 通用响应格式

```json
{
  "data": [...],
  "page": 1,
  "page_size": 20,
  "total_count": 12345,
  "total_pages": 618,
  "next_cursor": "eyJyZWxlYXNlX2RhdGUiOiIyMDIzLTAxLTAxIiwiY29udGVudF9pZCI6ImFiYzEyMyJ9"
}
```

`next_cursor` 在默认排序下仍有下一页时返回。未请求 `include_total=0` 时，旧客户端看到的分页字段保持不变。

当 `page/page_size` 对应 offset 超过 5000 且未使用 cursor 时，响应头会包含：

```http
X-Query-Warning: deep_pagination_use_cursor
```

当文本搜索 `q` 过短时，响应头会包含 `short_text_search`。这些 warning 不改变响应体和状态码，用于提示客户端逐步迁移到更稳定的查询方式。

### 错误响应

```json
{
  "error": "video not found"
}
```

### 请求追踪

服务会为每个请求返回 `X-Request-ID` 响应头。客户端也可以传入同名请求头，服务会原样透传，便于把 API 日志、代理日志和客户端请求串起来。默认只记录慢请求和 5xx 请求日志，阈值由 `REQUEST_SLOW_LOG_MS` 控制；日志里的 token、password、proxy_url 等 query 参数会被脱敏。

`/metrics` 会输出 Prometheus 文本格式指标，包含按 method、Gin 路由模板、status 聚合的请求次数/耗时，以及 PostgreSQL 连接池状态。指标标签使用路由模板（例如 `/api/v1/videos/:content_id`），避免把具体番号或 ID 写入高基数标签。

慢请求日志使用 query fingerprint，不记录真实搜索词、番号、女优名、cursor、token 或代理 URL。例如 `dvd_id=*`、`q=*`、`include_total=false`、`page=300`。

`/debug/pprof` 默认关闭。设置 `ENABLE_PPROF=true` 后才会注册，并复用 `SUPPLEMENT_ADMIN_TOKEN` 鉴权；如果未配置 token，只建议在本机或可信内网短时间开启。

### 低风险读缓存

以下接口默认使用短 TTL 响应缓存：

| 接口 | 默认 TTL |
|------|----------|
| `/api/v1/stats` | `CACHE_TTL_SECONDS` |
| `/api/v1/categories/stats` | `CACHE_TTL_SECONDS` |
| `/api/v1/makers`、`/api/v1/labels`、`/api/v1/series`、`/api/v1/categories` | `CACHE_TTL_SECONDS` |

响应头 `X-Cache-Status` 会返回 `hit`、`miss` 或 `bypass`。请求加 `cache=0` 可跳过缓存；错误响应不会写入缓存。默认 TTL 为 300 秒，设为 0 可关闭缓存。

HTTP状态码：
- `200` - 成功
- `400` - 请求参数错误
- `404` - 资源不存在
- `500` - 服务器内部错误

---

## 接口列表

### 视频相关

---

#### 1. 搜索视频

**接口**: `GET /api/v1/videos/search`

**描述**: 多条件组合搜索视频

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| q | string | 否 | 关键词搜索（匹配 title_en、title_ja、comment_en、comment_ja） | `q=tokyo` |
| content_id | string | 否 | 内容ID精确匹配 | `content_id=100tv00031` |
| dvd_id | string | 否 | DVD编号（自动处理横杠和大小写，如果 dvd_id 匹配不到会自动尝试用番号作为 content_id 匹配） | `dvd_id=100TV-031` 或 `dvd_id=100TV031` |
| maker_id | int | 否 | 厂商ID（精确匹配，优先于 maker_name） | `maker_id=1001` |
| maker_name | string | 否 | 厂商名称（模糊匹配 name_en/name_ja） | `maker_name=SOD` |
| series_id | int | 否 | 系列ID（精确匹配，优先于 series_name） | `series_id=211325` |
| series_name | string | 否 | 系列名称（模糊匹配 name_en/name_ja） | `series_name=Tokyo` |
| actress_id | int | 否 | 演员ID（精确匹配，优先于 actress_name） | `actress_id=12345` |
| actress_name | string | 否 | 演员名称（模糊匹配 name_romaji/name_kanji/name_kana） | `actress_name=Yui` |
| category_id | int | 否 | 分类ID（精确匹配，优先于 category_name） | `category_id=4024` |
| category_name | string | 否 | 分类名称（模糊匹配 name_en/name_ja） | `category_name=Amateur` |
| label_id | int | 否 | 品牌ID（精确匹配，优先于 label_name） | `label_id=46007` |
| label_name | string | 否 | 品牌名称（模糊匹配 name_en/name_ja） | `label_name=SOD` |
| site_id | int | 否 | 站点ID（1=DMM.com, 2=FANZA） | `site_id=2` |
| year | int | 否 | 发行年份（精确匹配，优先于 year_from/year_to） | `year=2023` |
| year_from | int | 否 | 发行年份起始（含） | `year_from=2020` |
| year_to | int | 否 | 发行年份结束（含） | `year_to=2023` |
| runtime_min | int | 否 | 最小时长（分钟） | `runtime_min=60` |
| runtime_max | int | 否 | 最大时长（分钟） | `runtime_max=120` |
| release_date_from | string | 否 | 发售日期起始（YYYY-MM-DD，含） | `release_date_from=2023-01-01` |
| release_date_to | string | 否 | 发售日期结束（YYYY-MM-DD，含） | `release_date_to=2023-12-31` |
| service_code | string | 否 | 服务代码筛选（digital/mono/rental/ebook），空值不过滤 | `service_code=digital` |
| page | int | 否 | 页码 | `page=1` |
| page_size | int | 否 | 每页数量 | `page_size=20` |
| include_total | bool | 否 | 是否返回总数；设为 `0` 可跳过 COUNT | `include_total=0` |
| cursor | string | 否 | 默认排序下的游标翻页令牌 | `cursor=...` |
| sort_by | string | 否 | 排序字段及方向，格式：field:dir，多字段用逗号分隔 | `sort_by=release_date:asc` 或 `sort_by=release_date:desc,title_en:asc` |
| random | string | 否 | 随机返回（random=1）；使用数据库行级随机排序 | `random=1` |

**说明**:
- `dvd_id` 搜索时会自动去除横杠和转换为小写，支持 `ABC-123`、`ABC123`、`abc123` 等格式
- `q` 参数使用 ILIKE 模糊匹配，会匹配 title_en、title_ja、comment_en、comment_ja
- `*_name` 参数使用 ILIKE 模糊匹配，支持名称模糊搜索
- `*_id` 和 `*_name` 同时存在时，优先使用 `*_id`
- `year` 与 `year_from`/`year_to` 同时存在时，优先使用 `year`
- `release_date_from`/`release_date_to` 必须为 `YYYY-MM-DD` 格式，否则返回 400
- 分页、年份、ID、时长、布尔参数非法时返回 400，不再静默使用默认值
- 多个条件同时使用时为 AND 关系
- `sort_by` 格式：`字段:方向`，多字段用逗号分隔，如 `release_date:asc,title_en:desc`
- 支持字段：release_date、content_id、dvd_id、title_en、title_ja、runtime_mins
- 方向默认 ASC（升序），可指定 `asc` 或 `desc`
- `cursor` 仅支持默认排序，不可与自定义 `sort_by` 或 `random` 同用
- `random` 不可与 `sort_by` 同用
- `include_total=0` 会让 `total_count` 和 `total_pages` 返回 `-1`，适合深分页或高频客户端
- `random=1` 使用行级随机排序；结果集很大时查询会比普通时间排序更重
- 默认按 release_date 降序排序

**示例**:
```bash
# 关键词搜索
curl "http://localhost:18080/api/v1/videos/search?q=tokyo"

# 精确查找（推荐，已建索引）
curl "http://localhost:18080/api/v1/videos/search?dvd_id=ABP-001"

# 按演员ID搜索
curl "http://localhost:18080/api/v1/videos/search?actress_id=12345"

# 按厂商名称搜索
curl "http://localhost:18080/api/v1/videos/search?maker_name=SOD"

# 按演员名称搜索
curl "http://localhost:18080/api/v1/videos/search?actress_name=Yui%20Hatano"

# 按分类名称搜索
curl "http://localhost:18080/api/v1/videos/search?category_name=Amateur"

# 按发行日期升序
curl "http://localhost:18080/api/v1/videos/search?sort_by=release_date:asc"

# 多字段排序（先按release_date降序，再按title_en升序）
curl "http://localhost:18080/api/v1/videos/search?sort_by=release_date:desc,title_en:asc"

# 随机返回
curl "http://localhost:18080/api/v1/videos/search?maker_id=1001&random=1&page_size=10"

# 跳过总数统计
curl "http://localhost:18080/api/v1/videos/search?actress_id=12345&include_total=0&page_size=50"

# 游标翻页（使用上一页返回的 next_cursor）
curl "http://localhost:18080/api/v1/videos/search?actress_id=12345&cursor=..."

# 组合搜索
curl "http://localhost:18080/api/v1/videos/search?maker_name=SOD&category_name=Amateur&page=1"

# 按品牌搜索
curl "http://localhost:18080/api/v1/videos/search?label_name=SOD&page=1"

# 按站点筛选
curl "http://localhost:18080/api/v1/videos/search?site_id=2&page_size=10"

# 按年份范围搜索
curl "http://localhost:18080/api/v1/videos/search?year_from=2020&year_to=2023&page_size=10"

# 按时长筛选
curl "http://localhost:18080/api/v1/videos/search?runtime_min=60&runtime_max=120"

# 按日期范围搜索
curl "http://localhost:18080/api/v1/videos/search?release_date_from=2023-01-01&release_date_to=2023-03-31"
```

---

#### 2. 视频列表

**接口**: `GET /api/v1/videos`

**描述**: 获取视频分页列表

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| page | int | 否 | 页码 | `page=2` |
| page_size | int | 否 | 每页数量 | `page_size=50` |
| include_total | bool | 否 | 是否返回总数；设为 `0` 可跳过 COUNT | `include_total=0` |
| cursor | string | 否 | 默认排序下的游标翻页令牌 | `cursor=...` |

**说明**:
- 结果按 `release_date DESC NULLS LAST, content_id DESC` 排序
- 默认排序下仍有下一页时会返回 `next_cursor`；下一页请求继续传入该值
- `include_total=0` 时跳过总数统计，`total_count` 和 `total_pages` 返回 `-1`
- 返回数据不包含关联数据（maker、actresses等）

**示例**:
```bash
curl "http://localhost:18080/api/v1/videos?page=1&page_size=20"
curl "http://localhost:18080/api/v1/videos?include_total=0&cursor=..."
```

---

#### 3. 视频详情

**接口**: `GET /api/v1/videos/:content_id`

**描述**: 获取单个视频的完整信息

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| content_id | string | 是 | 视频内容ID（路径参数） | |
| service_code | string | 否 | 服务代码筛选 | `service_code=FANZA` |

**说明**:
- `content_id` 不能为空，否则返回 400
- 返回完整视频信息，包括关联的演员、厂商、品牌、系列、题材分类
- 返回数据包含导演（directors）、男演员（actors）、作者（authors）信息
- 返回数据会优先保留 r18.dev 基础字段；缺失时按字段从补全层异步字段补 `summary`、`score`、`runtime_mins`、`release_date`、`jacket_*`、`sample_url`、`sample_image_urls` 等值字段
- 补全文本关系字段（如演员、厂商、题材）不会被硬映射成可点击对象；有本地 ID 的结构化实体仍以 r18.dev 数据为准
- 演员信息通过 `derived_video_actress` 关联表获取，按 ordinality 排序
- 题材分类通过 `derived_video_category` 关联表获取，按 name_en 排序
- 预览视频 sample_url 优先使用 derived_video 表数据，若为空则从 source_dmm_trailer 补全（覆盖率约91%）
- `jacket_full_url`、`jacket_thumb_url` 会根据 `service_code` 自动拼接成可访问的完整图片URL
- 如果视频没有 `dvd_id`，会从标题中自动提取番号

**示例**:
```bash
curl "http://localhost:18080/api/v1/videos/100tv00031"

# 指定服务代码（用于区分同一content_id在不同站点的版本）
curl "http://localhost:18080/api/v1/videos/100tv00031?service_code=digital"
```

---

#### 4. 批量获取视频详情

**接口**: `POST /api/v1/videos/batch`

**描述**: 根据 content_id 列表批量获取视频完整信息（含关联数据）

**请求体** (JSON):

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| ids | string[] | 是 | content_id 列表，最多100个 |

**说明**:
- 返回视频详情数组，包含 maker、label、series、actresses、categories 等关联数据
- 最多支持 100 个 id，超出返回 400 错误
- 不存在的 id 会被静默跳过

**示例**:
```bash
curl -X POST "http://localhost:18080/api/v1/videos/batch" \
  -H "Content-Type: application/json" \
  -d '{"ids": ["100tv00031", "118abc001", "ssis00001"]}'
```

---

#### 5. 批量番号查找视频

**接口**: `POST /api/v1/videos/lookup`

**描述**: 根据 dvd_id 列表批量查找视频（自动处理横杠和大小写）

**请求体** (JSON):

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| dvd_ids | string[] | 是 | dvd_id 列表，最多100个 |

**说明**:
- 返回 `{dvd_id: video}` 映射，key 为数据库中的原始 dvd_id
- 支持 `ABC-001`、`ABC001`、`abc-001` 等格式
- 最多支持 100 个 dvd_id
- 未找到的番号不会出现在返回结果中
- 对于 dvd_id 匹配不到的番号，会尝试提取前缀和数字作为 content_id 进行二次查找

**示例**:
```bash
curl -X POST "http://localhost:18080/api/v1/videos/lookup" \
  -H "Content-Type: application/json" \
  -d '{"dvd_ids": ["SSIS-001", "ABP-001", "IPX001"]}'
```

---

### 磁力相关（新增）

磁力为**按需抓取 + 内存缓存**（不落库）：按顺序取 `javdb-cli`（若配置 `JAVDB_CLI_BIN`）→ **JavBus** → sukebei RSS（`https://sukebei.nyaa.si`），按 hash 合并去重。排序：中字优先 → 做种数 → 体积（最多 50 条）。

**JavBus 说明**：javbus.com 对机房 IP 有「年龄确认 + 5 道驾考题」门（`/doc/driver-verify`），答对后下发 `dv=1` cookie（一年有效）。本服务内置 20 道题库自动答题，一次通过后 cookie 存内存（配置 `JAVBUS_COOKIE_FILE` 可落盘复用），随后调 `ajax/uncledatoolsbyajax.php?gid=&uc=&img=` 取磁力表。JavBus 磁力无中字/做种数字段，只有 `高清` 标记。

#### M1. 按番号取磁力

**接口**: `GET /api/v1/magnets`

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| code | string | 是 | 番号（也可用 `dvd_id` 参数） | `SSIS-001` |

**响应示例**:

```json
{
  "code": "SSIS-001",
  "count": 2,
  "magnets": [
    {
      "name": "SSIS-001 中文字幕 ...",
      "hash": "30291c52bb72d46affc1574ec01a4e16fc28a292",
      "magnet": "magnet:?xt=urn:btih:30291c52bb72d46affc1574ec01a4e16fc28a292&dn=...",
      "size": 2147483648,
      "size_text": "2.0 GiB",
      "seeders": 12,
      "leechers": 3,
      "date": "Tue, 28 Oct 2025 20:19:51 -0000",
      "cnsub": true,
      "hd": true,
      "source": "sukebei"
    }
  ]
}
```

#### M2. 按 content_id 取磁力

**接口**: `GET /api/v1/videos/:content_id/magnets`

先查 `derived_video.dvd_id`，查不到时用 content_id 推断番号（如 `ssis00001` → `SSIS-001`）。响应同 M1，额外带 `content_id`。

#### M3. 批量取磁力

**接口**: `POST /api/v1/magnets/batch`

**请求体**: `{"codes": ["SSIS-001", "ABP-002"]}`（最多 50 个，并发 4）

**响应**: `{"count": 2, "results": [{"code": "...", "count": 20, "magnets": [...]}]}`

#### M4. JavBus 解题状态

**接口**: `GET /api/v1/magnets/javbus/status`

返回 `{enabled, base_url, verified, cookie_file, cookie_file_exists, quiz_file, dv_cookie_from_env, unknown_questions, last_error}`。
`unknown_questions` 是答题时遇到的题库外题目（同时写日志），把它加进 `JAVBUS_QUIZ_FILE` 即可，无需重启/重编译。

#### M5. 视频详情附带磁力

`GET /api/v1/videos/:content_id?magnets=1`（或 `magnets=true`）时，详情响应多一个 `magnets` 字段（同 M1 的条目结构）。

#### 相关环境变量

| 变量 | 默认 | 说明 |
|------|------|------|
| `MAGNETS_ENABLED` | `true` | 关闭后磁力接口返回 503 |
| `SUKEBEI_BASE_URL` | `https://sukebei.nyaa.si` | sukebei RSS 地址 |
| `JAVDB_CLI_BIN` | 空 | javdb-cli 路径（可选，需已 `javdb auth login`） |
| `MAGNET_CACHE_TTL_SECONDS` | `600` | 磁力内存缓存 TTL |
| `JAVBUS_MAGNETS_ENABLED` | `true` | 是否启用 JavBus 磁力源 |
| `JAVBUS_BASE_URL` | `https://www.javbus.com` | JavBus 地址 |
| `JAVBUS_COOKIE_FILE` | `data/javbus_dv_cookie.txt` | `dv=1` cookie 持久化文件（设空关闭） |
| `JAVBUS_QUIZ_FILE` | 空 | 可选 JSON 文件 `{"题目关键词": "正确选项文本"}`，不改代码即可加题 |
| `JAVBUS_DV_COOKIE` | 空 | 直接给 `dv=1`，完全跳过答题（题库变了时的逃生口） |

---

### 演员相关

---

#### 6. 演员列表

**接口**: `GET /api/v1/actresses`

**描述**: 获取演员分页列表

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| q | string | 否 | 关键词搜索（匹配 name_romaji/name_kanji/name_kana） | `q=Yui` |
| page | int | 否 | 页码 | `page=1` |
| page_size | int | 否 | 每页数量（默认20，最大100） | `page_size=50` |

**说明**:
- 结果按 movie_count 降序排序（作品多的排前面）
- `q` 参数使用 ILIKE 模糊匹配
- 返回字段包含 `movie_count`（作品数量）

**示例**:
```bash
curl "http://localhost:18080/api/v1/actresses?page=1&page_size=50"

# 按名字搜索
curl "http://localhost:18080/api/v1/actresses?q=Yui"
```

---

#### 7. 演员详情

**接口**: `GET /api/v1/actresses/:id`

**描述**: 获取单个演员的信息

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| id | int | 是 | 演员ID（路径参数） | |

**说明**:
- `id` 必须为正整数，否则返回 400

**示例**:
```bash
curl "http://localhost:18080/api/v1/actresses/12345"
```

---

#### 8. 演员作品列表

**接口**: `GET /api/v1/actresses/:id/videos`

**描述**: 获取某演员出演的所有视频

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| id | int | 是 | 演员ID（路径参数） | |
| page | int | 否 | 页码 | `page=1` |
| page_size | int | 否 | 每页数量（默认20，最大100） | `page_size=20` |
| service_code | string | 否 | 服务代码筛选（空值不过滤） | `service_code=mono` |
| year | int | 否 | 发行年份筛选 | `year=2023` |
| maker_id | int | 否 | 厂商ID（精确匹配，优先于 maker_name） | `maker_id=1001` |
| maker_name | string | 否 | 厂商名称（模糊匹配） | `maker_name=SOD` |
| category_id | int | 否 | 分类ID（精确匹配，优先于 category_name） | `category_id=4024` |
| category_name | string | 否 | 分类名称（模糊匹配） | `category_name=Amateur` |
| sort_by | string | 否 | 排序字段及方向，格式：field:dir | `sort_by=release_date:asc` |
| include_supplement | string | 否 | 传 `1` 时查询 resolved 物化层，返回 r18.dev + supplement 影片 | `include_supplement=1` |

**说明**:
- 默认按 release_date 降序排序
- `sort_by` 支持字段：release_date、content_id、dvd_id、title_en、title_ja、runtime_mins
- 当 `include_supplement=1` 时，查询 resolved 物化层。响应中的影片可能包含：
  - `data_origin: "r18"` — r18.dev 主库影片；
  - `data_origin: "supplement"` — 仅存在于补充层的影片；
  - `resolved_id` — resolved 层唯一 ID；
  - `canonical_number` — 补充层归一化番号。
- MVP 阶段 `include_supplement=1` 支持 `page`、`page_size`、`service_code`、`year`、`sort_by`。`maker_id`、`maker_name`、`category_id`、`category_name` 会返回 `400`。

**示例**:
```bash
curl "http://localhost:18080/api/v1/actresses/12345/videos"

# 只返回数字版
curl "http://localhost:18080/api/v1/actresses/12345/videos?service_code=digital"

# 按年份筛选
curl "http://localhost:18080/api/v1/actresses/12345/videos?year=2023"

# 按厂商筛选
curl "http://localhost:18080/api/v1/actresses/12345/videos?maker_name=SOD"

# 按分类筛选
curl "http://localhost:18080/api/v1/actresses/12345/videos?category_name=Amateur"
```

---

#### 9. 补全控制接口

补全系统用于从 AVBase 等外部来源拉取演员作品列表，写入 source/supplement 表，并刷新 resolved 物化层。MVP 阶段 `source` 仅支持 `avbase`。

**管理权限**: 这些接口是管理/控制接口，会写数据库并可能触发外部抓取。建议只让 JavHub 后端或内网管理端调用。如果设置环境变量 `SUPPLEMENT_ADMIN_TOKEN`，请求必须带 `Authorization: Bearer <token>` 或 `X-Supplement-Admin-Token: <token>`。未设置该变量时保持兼容，不强制鉴权。

**异步任务限制**:
- 同一 `source + job_type + actress_id` 同时只允许一个 `queued/running` 任务；重复创建会返回已有任务，并带 `existing: true`。
- API 后台 worker 默认最多同时执行 2 个补全抓取任务；HTTP 接口只负责入队，worker 使用数据库 `FOR UPDATE SKIP LOCKED` 领取 queued 任务，避免并发满导致任务直接失败，也避免多进程重复领取。
- queued 任务带有 `next_run_at`。临时网络、超时、HTTP 状态码、Cloudflare 类错误会自动按退避时间重新排队，最多实际尝试 3 次；来源暂停/冷却导致的延后不会计入尝试次数。
- 详情抓取有进程内单源预算，默认同一具体来源同一时间只执行 1 个详情请求，避免大批量任务同时打到同一个站点。
- 详情补全源会记录运行健康状态，并持久化到 `supplement_source_health`。连续失败达到阈值后进入短暂冷却；`source=all` 会跳过冷却中的单源，单源强制调用会返回错误。
- `retry` 仅允许重试 `failed` 状态的 `avbase actress_filmography` 任务。

##### 9.1 同步补全演员作品列表

**接口**: `POST /api/v1/supplement/actresses/{id}/filmography`

**描述**: 同步执行一次演员作品补全。请求会等待外部来源抓取和 resolved 刷新完成，适合调试或少量手工操作。

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| id | int | 是 | 演员ID（路径参数） | |
| source | string | 否 | 补全来源，MVP 仅支持 `avbase` | `source=avbase` |

**响应示例**:

```json
{
  "actress_id": 12345,
  "actress_name": "糸井瑠花",
  "source": "avbase",
  "total_found": 112,
  "source_inserted": 112,
  "source_updated": 0,
  "supplement_created": 45,
  "matched_r18": 67,
  "resolved_refreshed": 112
}
```

##### 9.2 创建异步补全任务

**接口**: `POST /api/v1/supplement/actresses/{id}/filmography/jobs`

**描述**: 创建后台补全任务并立即返回任务 ID。JavHub UI 推荐使用该接口触发补全，然后轮询任务详情或演员补全状态。

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| id | int | 是 | 演员ID（路径参数） | |
| source | string | 否 | 补全来源，MVP 仅支持 `avbase` | `source=avbase` |

**响应状态**: `202 Accepted`

**响应示例**:

```json
{
  "job_id": 1001,
  "status": "queued",
  "existing": false
}
```

##### 9.3 获取演员补全状态

**接口**: `GET /api/v1/supplement/actresses/{id}/status`

**描述**: 获取某演员的最近补全任务、source 原始条目数、supplement 匹配情况和 resolved 物化结果数量。

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| id | int | 是 | 演员ID（路径参数） | |
| source | string | 否 | 补全来源，MVP 仅支持 `avbase` | `source=avbase` |

**响应示例**:

```json
{
  "actress_id": 12345,
  "source": "avbase",
  "last_job": {
    "id": 1001,
    "source": "avbase",
    "job_type": "actress_filmography",
    "local_actress_id": 12345,
    "source_actor_name": "糸井瑠花",
    "status": "succeeded",
    "started_at": "2026-05-07T10:00:00Z",
    "finished_at": "2026-05-07T10:01:30Z",
    "total_found": 112,
    "inserted_count": 20,
    "updated_count": 92,
    "supplement_created": 45,
    "matched_r18": 67,
    "resolved_refreshed": 112,
    "created_at": "2026-05-07T10:00:00Z"
  },
  "source_items": 112,
  "supplement_movies": 112,
  "matched_r18": 67,
  "supplement_only": 45,
  "resolved_videos": 112,
  "last_fetched_at": "2026-05-07T10:01:20Z"
}
```

##### 9.4 手动刷新演员 resolved 物化层

**接口**: `POST /api/v1/supplement/actresses/{id}/resolved/refresh`

**描述**: 只刷新指定演员的 resolved 物化结果，不重新抓取外部来源。适合修复匹配逻辑或数据导入后手动重建。

**响应示例**:

```json
{
  "actress_id": 12345,
  "resolved_refreshed": 112
}
```

##### 9.5 补全任务列表

**接口**: `GET /api/v1/supplement/jobs`

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| page | int | 否 | 页码（默认1） | `page=1` |
| page_size | int | 否 | 每页数量（默认20，最大100） | `page_size=50` |
| source | string | 否 | 来源筛选 | `source=avbase` |
| status | string | 否 | 状态筛选：`queued`/`running`/`succeeded`/`failed` | `status=failed` |
| actress_id | int | 否 | 演员ID筛选 | `actress_id=12345` |

**响应示例**:

```json
{
  "data": [
    {
      "id": 1001,
      "source": "avbase",
      "job_type": "actress_filmography",
      "local_actress_id": 12345,
      "source_actor_name": "糸井瑠花",
      "status": "succeeded",
      "total_found": 112,
      "inserted_count": 20,
      "updated_count": 92,
      "created_at": "2026-05-07T10:00:00Z"
    }
  ],
  "page": 1,
  "page_size": 20,
  "total_count": 1,
  "total_pages": 1
}
```

##### 9.6 补全任务详情

**接口**: `GET /api/v1/supplement/jobs/{id}`

**描述**: 获取单个补全任务详情。任务不存在时返回 `404`。

##### 9.7 重试补全任务

**接口**: `POST /api/v1/supplement/jobs/{id}/retry`

**描述**: 基于 `failed` 状态的旧任务创建一个新的异步补全任务。原任务不会被覆盖。

**响应状态**: `202 Accepted`

**响应示例**:

```json
{
  "job_id": 1002,
  "status": "queued",
  "existing": false
}
```

##### 9.8 取消运行中的补全任务

**接口**: `POST /api/v1/supplement/jobs/{id}/cancel`

**描述**: 将 `queued` / `running` 任务标记为 `failed`。对 running 任务，这不会中断已经发出的外部请求，但成功/失败回写只会更新仍处于 running 的任务，因此已取消任务不会被后台结果重新覆盖。

**响应示例**:

```json
{
  "job_id": 1001,
  "status": "failed"
}
```

##### 9.9 恢复过期 active 任务

**接口**: `POST /api/v1/supplement/jobs/recover_stale`

**描述**: 将超过阈值仍处于 `running` 的任务标记为 `failed`。`queued` 是合法排队状态，不会被该接口误恢复为失败。

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| older_than_minutes | int | 否 | 只恢复早于该分钟数的 active 任务，默认30，最大1440 | `older_than_minutes=60` |

**响应示例**:

```json
{
  "recovered": 2,
  "older_than_minutes": 60
}
```

##### 9.10 补全影片列表

**接口**: `GET /api/v1/supplement/movies`

**描述**: 查看 supplement canonical 层影片，用于 JavHub 管理页展示已匹配和仅补全影片。

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| page | int | 否 | 页码（默认1） | `page=1` |
| page_size | int | 否 | 每页数量（默认20，最大100） | `page_size=50` |
| matched | bool | 否 | 是否已匹配 r18.dev 影片 | `matched=false` |
| source | string | 否 | 来源筛选 | `source=avbase` |
| actress_id | int | 否 | 演员ID筛选 | `actress_id=12345` |
| q | string | 否 | 搜索番号、标题、r18 content_id 或 source_movie_id | `q=ABP588` |
| missing_cover | bool | 否 | 筛选缺少封面的影片 | `missing_cover=true` |
| missing_runtime | bool | 否 | 筛选缺少时长的影片 | `missing_runtime=true` |
| missing_maker | bool | 否 | 筛选缺少厂商的影片 | `missing_maker=true` |
| missing_categories | bool | 否 | 筛选缺少分类的影片 | `missing_categories=true` |
| max_completeness | int | 否 | 筛选 completeness_score 小于等于该值的影片 | `max_completeness=2` |

**响应示例**:

```json
{
  "data": [
    {
      "id": 501,
      "canonical_number": "ABP588",
      "title": "Example Title",
      "release_date": "2020-01-01",
      "matched_content_id": "abp00588",
      "status": "matched_r18",
      "confidence": 0.95,
      "source": "avbase",
      "source_movie_id": "prestige:ABP-588",
      "source_url": "https://www.avbase.net/works/prestige%3AABP-588",
      "local_actress_id": 12345,
      "actress_name": "糸井瑠花",
      "updated_at": "2026-05-07T10:01:20Z"
    }
  ],
  "page": 1,
  "page_size": 20,
  "total_count": 1,
  "total_pages": 1
}
```

##### 9.11 补全影片来源诊断

**接口**: `GET /api/v1/supplement/movies/{id}/sources`

**描述**: 查看单个补全影片的源身份、已抓取详情、字段候选、当前被 resolver 选中的字段，以及 r18 匹配候选。用于 JavHub 管理页诊断字段 provenance。

**响应示例**:

```json
{
  "movie": {
    "id": 501,
    "canonical_number": "SIVR397",
    "dvd_id": "SIVR-397",
    "matched_content_id": "sivr00397",
    "match_status": "matched_r18"
  },
  "identities": [
    {
      "source": "avbase",
      "source_movie_id": "SIVR-397",
      "source_url": "https://www.avbase.net/works/SIVR-397"
    }
  ],
  "details": [
    {
      "source": "fanza",
      "source_movie_id": "sivr00397",
      "runtime_mins": 120,
      "maker_name": "S1 NO.1 STYLE"
    }
  ],
  "field_values": [
    {
      "field_name": "runtime_mins",
      "field_value": "120",
      "source": "fanza",
      "confidence": 0.85
    }
  ],
  "chosen_fields": [
    {
      "field_name": "runtime_mins",
      "field_value": "120",
      "source": "fanza",
      "confidence": 0.85
    }
  ],
  "match_candidates": [
    {
      "candidate_content_id": "sivr00397",
      "score": 99,
      "status": "auto_matched"
    }
  ],
  "manual_actions": [
    {
      "action": "match",
      "content_id": "sivr00397",
      "previous_status": "candidate",
      "reason": "人工确认匹配",
      "created_at": "2026-05-11T08:20:00Z"
    }
  ]
}
```

##### 9.12 人工确认补全影片匹配

**接口**: `POST /api/v1/supplement/movies/{id}/match`

**描述**: 将补全影片人工确认到指定 r18.dev `content_id`。该操作会覆盖自动匹配结果，标记候选为 `manual_matched`，并刷新相关演员的 resolved 输出。

该操作会写入 `supplement_movie_manual_actions`，来源诊断接口会返回最近人工校正记录。

**请求体**:

```json
{
  "content_id": "umd1010",
  "reason": "人工确认匹配"
}
```

**响应示例**:

```json
{
  "supplement_movie_id": 501,
  "status": "matched_r18",
  "matched_content_id": "umd1010",
  "resolved_refreshed": 112
}
```

##### 9.12a 人工忽略补全影片

**接口**: `POST /api/v1/supplement/movies/{id}/ignore`

**描述**: 将补全影片标记为 `manual_ignored`，拒绝当前匹配候选，并刷新相关演员的 resolved 输出。用于确认某条补全数据不应展示或暂不处理。

**请求体**:

```json
{
  "reason": "人工忽略"
}
```

##### 9.12b 解除人工匹配

**接口**: `POST /api/v1/supplement/movies/{id}/unmatch`

**描述**: 清除补全影片上的 `matched_content_id`，让它回到 candidate/supplement_only 状态，并刷新相关演员的 resolved 输出。

**请求体**:

```json
{
  "reason": "人工解除匹配"
}
```

##### 9.13 补全来源能力列表

**接口**: `GET /api/v1/supplement/sources`

**描述**: 返回每个补全源的声明能力、当前 runtime 实现状态和字段优先级。用于区分“可作为影片目录源”和“可作为字段补全源”。

**响应示例**:

```json
[
  {
    "source": "avbase",
    "display_name": "AVBase",
    "supports_filmography": true,
    "supports_search": false,
    "supports_detail": true,
    "runtime_filmography": true,
    "runtime_search": false,
    "runtime_detail": true,
    "field_priority": {
      "title": 55,
      "release_date": 60
    }
  }
]
```

##### 9.14 补全来源健康状态

**接口**: `GET /api/v1/supplement/sources/health`

**描述**: 返回每个补全源的运行健康状态。状态会持久化到 `supplement_source_health`，服务重启后仍可恢复最近的成功/失败计数、错误类型和冷却时间；不会暴露给普通影片列表。`runtime_status` 可为 `unknown`、`healthy`、`degraded`、`cooling_down`、`paused`。

**响应示例**:

```json
[
  {
    "source": "fanza",
    "display_name": "FANZA/DMM",
    "runtime_status": "healthy",
    "success_count": 12,
    "failure_count": 1,
    "consecutive_failures": 0,
    "last_success_at": "2026-05-11T08:00:00Z"
  },
  {
    "source": "javlibrary",
    "display_name": "JavLibrary",
    "runtime_status": "cooling_down",
    "failure_count": 3,
    "consecutive_failures": 3,
    "last_error_type": "cloudflare",
    "cooldown_until": "2026-05-11T08:10:00Z"
  }
]
```

##### 9.15 暂停或恢复补全来源

**接口**:

- `POST /api/v1/supplement/sources/{source}/pause`
- `POST /api/v1/supplement/sources/{source}/resume`

**描述**: 手动暂停或恢复某个补全源。暂停期间该来源会被来源健康控制阻断，批量详情补全不会继续访问这个站点。默认暂停 24 小时，`duration_minutes` 允许范围是 5 到 10080。

**请求示例**:

```json
{
  "reason": "站点临时维护",
  "duration_minutes": 1440
}
```

**响应示例**:

```json
{
  "source": "javbus",
  "status": "paused",
  "health": {
    "source": "javbus",
    "display_name": "JavBus",
    "runtime_status": "paused",
    "last_error_type": "manual_pause",
    "last_error": "站点临时维护",
    "cooldown_until": "2026-05-12T08:00:00Z"
  }
}
```

##### 9.15.1 即时探活补全来源（单个 / 全局）

**接口**: `POST /api/v1/supplement/sources/{source}/check`

**描述**: 对来源发一次代表性请求（含 Cloudflare 过盾）即时探活，并把结果折叠进来源健康——可达则恢复（清除连续失败与冷却），真实故障则降级。会忽略当前冷却，因此暂停中的来源也能用它「复检并恢复」。

`{source}` 传具体来源名只检查那一个；传 `all` 则以受限并发（5 路）一次性探活全部来源（全局检查按钮），每个来源单独探活超时 45s、整体上限 4 分钟。

**响应示例（单个）**:

```json
{
  "source": "javbus",
  "status": "healthy",
  "reachable": true,
  "duration_ms": 1820
}
```

**响应示例（`all` 全局）**:

```json
{
  "source": "all",
  "checked": 31,
  "reachable": 28,
  "unreachable": 3,
  "results": [
    { "source": "avbase", "status": "healthy", "reachable": true, "duration_ms": 1610 },
    { "source": "mgstage", "status": "degraded", "reachable": false, "duration_ms": 4200, "error_type": "http_status", "error": "..." }
  ]
}
```

##### 9.16 补全来源预算状态

**接口**: `GET /api/v1/supplement/sources/budgets`

**描述**: 返回每个补全源的当前本进程详情抓取预算占用，以及是否启用 PostgreSQL advisory lock 全局锁。用于诊断批量补详情时某个 source 是否正在被限流。

**响应示例**:

```json
[
  {
    "source": "fanza",
    "display_name": "FANZA/DMM",
    "local_active": 1,
    "local_limit": 1,
    "global_lock_enabled": true
  }
]
```

##### 9.17 补全 Provider Smoke 诊断

**接口**: `POST /api/v1/supplement/providers/smoke`

**描述**: 运行补全来源的真实抓取诊断，只读取 provider 输出并计算字段质量，不写入 `source_movie_details` 或 resolved 层。请求体为空时运行默认样本；也可以指定单个 `source/source_movie_id`，或传入 `samples` 数组批量诊断。用于确认 provider 是否仍能解析真实网页，以及是否出现默认页、默认图、字段缺失等退化。

**请求示例**:

```json
{
  "timeout_seconds": 90,
  "samples": [
    {
      "name": "fc2 real sample",
      "source": "fc2",
      "source_movie_id": "FC2-PPV-4897640"
    },
    {
      "name": "fanza padded sample",
      "source": "fanza",
      "source_movie_id": "125umd1010"
    }
  ]
}
```

**响应示例**:

```json
{
  "generated_at": "2026-05-11T13:40:00Z",
  "total": 2,
  "ok": 2,
  "failed": 0,
  "reports": [
    {
      "name": "fc2 real sample",
      "source": "fc2",
      "source_movie_id": "FC2-PPV-4897640",
      "ok": true,
      "duration_ms": 1180,
      "quality": {
        "score": 7,
        "max_score": 8,
        "present": ["title", "number", "cover", "runtime", "maker", "categories", "samples"],
        "missing": ["release_date"],
        "warnings": []
      },
      "detail": {
        "title": "sample title",
        "display_number": "FC2-PPV-4897640",
        "runtime_mins": 62,
        "maker_name": "seller name",
        "cover_url": "https://...",
        "sample_image_count": 5
      }
    }
  ]
}
```

`quality.warnings` 目前会标记 `default_title`、`default_image` 等疑似默认页/默认资源问题。诊断接口不会返回 provider `raw_data`。

##### 9.17a 补全 Provider Smoke 诊断历史

**接口**: `GET /api/v1/supplement/providers/smoke/runs`

**描述**: 返回最近的 provider smoke 诊断运行记录。每次调用 smoke 诊断接口都会保存一条运行记录，便于管理页展示最近一次默认样本或自定义样本的结果。该历史只保存诊断请求和诊断报告 JSON，不写入影片详情补全层，并自动保留最近 200 条记录。

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| limit | int | 否 | 返回记录数，1-50，默认 10 | `limit=5` |
| source | string | 否 | 只返回包含该来源报告的运行记录 | `source=fc2` |

**响应示例**:

```json
[
  {
    "id": 12,
    "generated_at": "2026-05-12T00:10:00Z",
    "total": 1,
    "ok": 1,
    "failed": 0,
    "request": {
      "source": "fc2",
      "source_movie_id": "FC2-PPV-4899130"
    },
    "response": {
      "generated_at": "2026-05-12T00:10:00Z",
      "total": 1,
      "ok": 1,
      "failed": 0,
      "reports": []
    },
    "created_at": "2026-05-12T00:10:00Z"
  }
]
```

##### 9.18 补全影片详情抓取

**接口**: `POST /api/v1/supplement/movies/detail`

**描述**: 从指定补全源抓取单部影片详情，写入 `source_movie_details` 和字段补全层，并刷新该影片的 resolved 输出。当前支持 `source=avbase`、`source=fanza`、`source=mgstage`、`source=javbus`、`source=jav321`、`source=javlibrary`、`source=fc2`、`source=all`。`source=all` 会并行尝试 AVBase、FANZA、MGStage、JavBus、Jav321、JavLibrary 与 FC2；FANZA/MGStage/JavBus/Jav321/JavLibrary/FC2 会先搜索候选再抓取详情。

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| source | string | 否 | 来源（默认 `avbase`；支持 `avbase`、`fanza`、`mgstage`、`javbus`、`jav321`、`javlibrary`、`fc2`、`all`） | `source=all` |
| source_movie_id | string | 是 | 来源影片 ID | `source_movie_id=prestige:SIVR-438` |
| actress_id | int | 否 | 本地演员 ID，用于详情补全后刷新该演员的 resolved 输出 | `actress_id=1098399` |

**响应示例**:

```json
{
  "source": "all",
  "source_movie_id": "UMD-1010",
  "supplement_movie_id": 501,
  "resolved_refreshed": 1,
  "total_found": 1,
  "details": [
    {
      "source": "fanza",
      "source_movie_id": "125umd1010",
      "supplement_movie_id": 501,
      "resolved_refreshed": 1
    }
  ],
  "errors": {
    "avbase": "avbase request failed: 404 Not Found"
  },
  "provider_status": {
    "avbase": "failed",
    "fanza": "succeeded",
    "mgstage": "failed",
    "javbus": "failed",
    "jav321": "failed",
    "javlibrary": "failed"
  }
}
```

`provider_status` 仅在 `source=all` 时返回，用于说明每个规划源的运行状态：`succeeded`、`failed` 或 `unavailable`。

##### 9.19 异步补全影片详情任务

**接口**: `POST /api/v1/supplement/movies/detail/jobs`

**描述**: 创建后台单片详情补全任务。同一 `source + source_movie_id` 已有 queued/running 任务时返回已有任务并带 `existing: true`。`source=all` 会创建一个多源详情任务，后台同时尝试 AVBase、FANZA、MGStage、JavBus、Jav321、JavLibrary 与 FC2。

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| source | string | 否 | 来源（默认 `avbase`；支持 `avbase`、`fanza`、`mgstage`、`javbus`、`jav321`、`javlibrary`、`fc2`、`all`） | `source=all` |
| source_movie_id | string | 是 | 来源影片 ID | `source_movie_id=prestige:SIVR-438` |
| actress_id | int | 否 | 本地演员 ID，用于详情补全后刷新该演员的 resolved 输出 | `actress_id=1098399` |

**响应示例**:

```json
{
  "job_id": 123,
  "status": "queued",
  "existing": false
}
```

##### 9.20 批量异步补全影片详情任务

**接口**: `POST /api/v1/supplement/movies/detail/jobs/batch`

**描述**: 按补全影片筛选条件批量创建 `movie_detail` 任务，用于补齐缺封面、缺时长、低完整度等影片。

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| source | string | 否 | 来源（默认 `avbase`；支持 `avbase`、`fanza`、`mgstage`、`javbus`、`jav321`、`javlibrary`、`fc2`、`all`） | `source=all` |
| limit | int | 否 | 最多创建任务数，1-100（默认20） | `limit=20` |
| matched | bool | 否 | 是否已匹配 r18.dev 影片 | `matched=false` |
| actress_id | int | 否 | 演员ID筛选 | `actress_id=12345` |
| q | string | 否 | 搜索番号、标题、r18 content_id 或 source_movie_id | `q=SIVR438` |
| missing_cover | bool | 否 | 筛选缺少封面的影片 | `missing_cover=true` |
| missing_runtime | bool | 否 | 筛选缺少时长的影片 | `missing_runtime=true` |
| missing_maker | bool | 否 | 筛选缺少厂商的影片 | `missing_maker=true` |
| missing_categories | bool | 否 | 筛选缺少分类的影片 | `missing_categories=true` |
| max_completeness | int | 否 | 筛选 completeness_score 小于等于该值的影片 | `max_completeness=2` |

**响应示例**:

```json
{
  "queued": 18,
  "existing": 2,
  "skipped": 0,
  "job_ids": [101, 102, 103]
}
```

##### 9.20a 创建 gfriends 头像同步任务

**接口**: `POST /api/v1/supplement/avatars/gfriends/jobs`

**描述**: 创建后台作业：从 gfriends 源同步演员头像 override（apply + replace_existing），随后校验并写入演员头像健康状态。同一类型已有 queued/running 任务时返回 `existing=true` 的已有任务。

**参数**: 无

**响应状态**: `202 Accepted`

**响应示例**:

```json
{
  "job_id": 2048,
  "status": "queued",
  "existing": false
}
```

##### 9.21 补全系统统计

**接口**: `GET /api/v1/supplement/stats`

**描述**: 获取补全系统全局统计，供 JavHub 管理首页展示。

**响应示例**:

```json
{
  "jobs_by_status": {
    "queued": 0,
    "running": 1,
    "succeeded": 42,
    "failed": 3
  },
  "total_source_items": 12000,
  "total_movies": 9000,
  "matched_r18": 6500,
  "supplement_only": 2500,
  "resolved_videos": 8800,
  "resolved_actress_links": 9100
}
```

---

#### 10. 批量获取演员作品

**接口**: `POST /api/v1/actresses/batch_videos`

**描述**: 根据演员ID列表批量获取作品，最多20个演员

**请求体** (JSON):

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| ids | int[] | 是 | 演员ID列表，最多20个 |
| page | int | 否 | 页码（默认1） |
| page_size | int | 否 | 每页数量（默认20，最大100） |

**说明**:
- 返回 `{actress_id: {total_count, videos}}` 映射
- 每个演员的作品独立分页
- 最多支持 20 个演员 ID

**示例**:
```bash
curl -X POST "http://localhost:18080/api/v1/actresses/batch_videos" \
  -H "Content-Type: application/json" \
  -d '{"ids": [12345, 67890], "page": 1, "page_size": 10}'
```

---

### 辅助数据

---

#### 11. 厂商列表

**接口**: `GET /api/v1/makers`

**描述**: 获取制作厂商分页列表

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| q | string | 否 | 关键词搜索（匹配 name_en/name_ja） | `q=SOD` |
| page | int | 否 | 页码 | `page=1` |
| page_size | int | 否 | 每页数量（默认20，最大100） | `page_size=50` |

**说明**:
- 结果按 name_en 升序排序
- `q` 参数使用 ILIKE 模糊匹配

**示例**:
```bash
curl "http://localhost:18080/api/v1/makers"

# 搜索厂商
curl "http://localhost:18080/api/v1/makers?q=SOD"
```

**用途**: 下拉选择、搜索时展示厂商名称

---

#### 12. 品牌列表

**接口**: `GET /api/v1/labels`

**描述**: 获取品牌分页列表

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| q | string | 否 | 关键词搜索（匹配 name_en/name_ja） | `q=SOD` |
| page | int | 否 | 页码 | `page=1` |
| page_size | int | 否 | 每页数量（默认20，最大100） | `page_size=50` |

**说明**:
- 结果按 name_en 升序排序
- `q` 参数使用 ILIKE 模糊匹配

**示例**:
```bash
curl "http://localhost:18080/api/v1/labels"

# 搜索品牌
curl "http://localhost:18080/api/v1/labels?q=SOD"
```

---

#### 13. 系列列表

**接口**: `GET /api/v1/series`

**描述**: 获取影片系列分页列表

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| q | string | 否 | 关键词搜索（匹配 name_en/name_ja） | `q=Tokyo` |
| page | int | 否 | 页码 | `page=1` |
| page_size | int | 否 | 每页数量（默认20，最大100） | `page_size=50` |

**说明**:
- 结果按 name_en 升序排序
- `q` 参数使用 ILIKE 模糊匹配

**示例**:
```bash
curl "http://localhost:18080/api/v1/series"

# 搜索系列
curl "http://localhost:18080/api/v1/series?q=Tokyo"
```

---

#### 14. 题材分类列表

**接口**: `GET /api/v1/categories`

**描述**: 获取题材分类分页列表

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| q | string | 否 | 关键词搜索（匹配 name_en/name_ja） | `q=Amateur` |
| page | int | 否 | 页码 | `page=1` |
| page_size | int | 否 | 每页数量（默认20，最大100） | `page_size=50` |

**说明**:
- 结果按 name_en 升序排序
- `q` 参数使用 ILIKE 模糊匹配

**示例**:
```bash
curl "http://localhost:18080/api/v1/categories"

# 搜索分类
curl "http://localhost:18080/api/v1/categories?q=Amateur"
```

---

#### 15. 导演列表

**接口**: `GET /api/v1/directors`

**描述**: 获取导演分页列表

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| q | string | 否 | 关键词搜索（匹配 name_romaji/name_kanji/name_kana） | `q=松田` |
| page | int | 否 | 页码 | `page=1` |
| page_size | int | 否 | 每页数量（默认20，最大100） | `page_size=50` |

**说明**:
- 结果按 name_kanji 升序排序
- `q` 参数使用 ILIKE 模糊匹配

**示例**:
```bash
curl "http://localhost:18080/api/v1/directors"
curl "http://localhost:18080/api/v1/directors?q=松田"
```

---

#### 16. 男演员列表

**接口**: `GET /api/v1/actors`

**描述**: 获取男演员分页列表

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| q | string | 否 | 关键词搜索（匹配 name_kanji/name_kana） | `q=田中` |
| page | int | 否 | 页码 | `page=1` |
| page_size | int | 否 | 每页数量（默认20，最大100） | `page_size=50` |

**说明**:
- 结果按 name_kanji 升序排序
- `q` 参数使用 ILIKE 模糊匹配

**示例**:
```bash
curl "http://localhost:18080/api/v1/actors"
curl "http://localhost:18080/api/v1/actors?q=田中"
```

---

#### 17. 作者列表

**接口**: `GET /api/v1/authors`

**描述**: 获取作者分页列表

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| q | string | 否 | 关键词搜索（匹配 name_kanji/name_kana） | `q=西條` |
| page | int | 否 | 页码 | `page=1` |
| page_size | int | 否 | 每页数量（默认20，最大100） | `page_size=50` |

**说明**:
- 结果按 name_kanji 升序排序
- `q` 参数使用 ILIKE 模糊匹配

**示例**:
```bash
curl "http://localhost:18080/api/v1/authors"
curl "http://localhost:18080/api/v1/authors?q=西條"
```

---

#### 18. 题材分类统计

**接口**: `GET /api/v1/categories/stats`

**描述**: 获取所有题材分类及其在影片中的累计出现次数

**参数**: 无

**说明**:
- 返回所有分类及每个分类关联的视频数量
- 结果按 video_count 降序排序

**示例**:
```bash
curl "http://localhost:18080/api/v1/categories/stats"
```

**响应**:
```json
[
  {
    "id": 6102,
    "name_en": "",
    "name_ja": "サンプル動画",
    "video_count": 634204
  },
  {
    "id": 4025,
    "name_en": "Featured Actress",
    "name_ja": "単体作品",
    "video_count": 576000
  }
]
```

---

### 影库目录

> 把 r18.dev 正片（`derived_video`）与未匹配的补全私拍片（`supplement_movies`）合并成一个统一可浏览目录。正片自动排除写真（`service_code = 'ebook'`），补全片排除已匹配 / 手动忽略的条目；补全片 `content_id` 以 `supp:` 前缀标识，每条返回带 `data_origin`（`r18` 或 `supplement`）。

---

#### 19. 影库目录列表

**接口**: `GET /api/v1/catalog/videos`

**描述**: 获取统一影库目录的分页列表（r18 正片 + 私拍补全片）

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| page | int | 否 | 页码 | `page=2` |
| page_size | int | 否 | 每页数量（默认 20，最大 100） | `page_size=50` |
| include_total | bool | 否 | 是否返回总数；设为 `0` 跳过 COUNT，`total_count`/`total_pages` 返回 `-1` | `include_total=0` |
| q | string | 否 | 关键词，模糊匹配 content_id / dvd_id / title_en / title_ja | `q=SSIS` |
| sort_by | string | 否 | 排序字段，可逗号分隔多字段，每段 `field` 或 `field:asc\|desc` | `sort_by=release_date:desc` |
| random_seed | string | 否 | 配合 `sort_by=random`，相同 seed 得到稳定随机顺序 | `random_seed=seed-2026` |

**说明**:
- 默认排序为 `release_date DESC NULLS LAST, content_id DESC`
- `sort_by` 可选字段：`release_date`、`dvd_id`、`title_en`、`title_ja`、`runtime_mins`、`score`、`title`（标题回退 title_ja→title_en→dvd_id→content_id）、`content_id`、`random`；方向缺省 `asc`，非法字段或方向返回 400
- 返回项为 Video 结构，额外带 `data_origin`：`r18`（正片）或 `supplement`（私拍补全片）
- 补全片 `content_id` 形如 `supp:123`，`dvd_id` 由 canonical_number 规整（如 `FC2PPV123` → `FC2-PPV-123`）
- 列表为轻量 enrich，不含完整关联数据（演员、厂商等），需要详情请调用「影库目录详情」

**示例**:
```bash
curl "http://localhost:18080/api/v1/catalog/videos?page=1&page_size=20&sort_by=release_date:desc"
curl "http://localhost:18080/api/v1/catalog/videos?sort_by=random&random_seed=seed-2026&include_total=0"
curl "http://localhost:18080/api/v1/catalog/videos?q=SSIS"
```

---

#### 20. 影库目录详情

**接口**: `GET /api/v1/catalog/videos/:catalog_id`

**描述**: 按 content_id 获取统一目录中单条作品的完整信息

**参数**:

| 参数 | 类型 | 必填 | 说明 | 示例 |
|------|------|------|------|------|
| catalog_id | string | 是 | 目录条目 content_id（路径参数）；私拍片用 `supp:<id>` | `100tv00031` / `supp:123` |

**说明**:
- `catalog_id` 不能为空，否则返回 400；不存在返回 404
- 正片（`data_origin=r18`）返回完整关联数据（演员、厂商、品牌、系列、题材）并按字段补全 summary/score 等
- 私拍补全片（`data_origin=supplement`）从补全字段层解析出演员与题材（题材 ID 为负数占位），并填充 cover/sample/score 等
- 返回结构同视频详情，额外带 `data_origin`

**示例**:
```bash
curl "http://localhost:18080/api/v1/catalog/videos/100tv00031"
curl "http://localhost:18080/api/v1/catalog/videos/supp:123"
```

---

### 系统

---

#### 21. 统计数据

**接口**: `GET /api/v1/stats`

**描述**: 获取数据库统计信息

**参数**: 无

**示例**:
```bash
curl "http://localhost:18080/api/v1/stats"
```

**响应**:
```json
{
  "videos": 1856310,
  "actresses": 101274,
  "makers": 6831,
  "series": 93536,
  "labels": 13032
}
```

---

#### 22. API 状态

**接口**: `GET /api/v1/status`

**描述**: 获取 API 运行状态、数据库连接池快照、补全 worker 数量和补全来源摘要。该接口不需要管理 token，也不会返回数据库密码、代理地址或 admin token。

**参数**: 无

**示例**:
```bash
curl "http://localhost:18080/api/v1/status"
```

**响应**:
```json
{
  "status": "healthy",
  "version": "v1.2.0-beta.<github-run-number>",
  "generated_at": "2026-05-12T10:00:00Z",
  "db": {
    "status": "healthy",
    "ping_ms": 2,
    "pool": {
      "acquired_conns": 1,
      "idle_conns": 4,
      "total_conns": 5,
      "max_conns": 20,
      "constructing_conns": 0,
      "acquire_count": 128,
      "acquire_duration_ms": 35,
      "canceled_acquire_count": 0,
      "empty_acquire_count": 0,
      "new_conns_count": 5,
      "max_lifetime_destroy_count": 0,
      "max_idle_destroy_count": 0
    }
  },
  "supplement_workers": {
    "worker_count": 2
  },
  "sources": {
    "total": 5,
    "runtime_status_counts": {
      "healthy": 4,
      "unknown": 1
    },
    "budget_local_active": 0,
    "budget_local_limit": 5,
    "global_lock_enabled": true
  }
}
```

数据库不可用时返回 `503`，响应体 `status` 为 `unhealthy`；补全来源出现 `degraded`、`cooling_down` 或 `paused` 时整体状态为 `degraded`。

---

#### 23. 健康检查

**接口**: `GET /health`

**描述**: 检查服务状态和数据库连接

**参数**: 无

**示例**:
```bash
curl "http://localhost:18080/health"
```

**响应**:
```json
{
  "status": "healthy"
}
```

---

#### 24. Prometheus 指标

**接口**: `GET /metrics`

**描述**: 输出 Prometheus 文本格式指标，用于请求量、请求耗时和数据库连接池状态观测。

**参数**: 无

**示例**:
```bash
curl "http://localhost:18080/metrics"
```

**响应片段**:
```text
# HELP javinfoapi_http_requests_total Total HTTP requests by route, method, and status.
# TYPE javinfoapi_http_requests_total counter
javinfoapi_http_requests_total{method="GET",route="/api/v1/videos/:content_id",status="200"} 12

# HELP javinfoapi_query_warnings_total Total query budget warnings by warning type.
# TYPE javinfoapi_query_warnings_total counter
javinfoapi_query_warnings_total{warning="deep_pagination_use_cursor"} 3

# HELP javinfoapi_cache_hits_total Total API response cache hits.
# TYPE javinfoapi_cache_hits_total counter
javinfoapi_cache_hits_total 42

# HELP javinfoapi_db_pool_total_conns Total PostgreSQL connections currently in the pool.
# TYPE javinfoapi_db_pool_total_conns gauge
javinfoapi_db_pool_total_conns 5
```

---

#### 25. pprof 诊断

**接口**: `GET /debug/pprof/`

**描述**: Go pprof 诊断入口。默认不注册；设置 `ENABLE_PPROF=true` 后启用。若设置了 `SUPPLEMENT_ADMIN_TOKEN`，请求必须带 `Authorization: Bearer <token>` 或 `X-Supplement-Admin-Token: <token>`。

**示例**:
```bash
curl -H "X-Supplement-Admin-Token: $SUPPLEMENT_ADMIN_TOKEN" \
  "http://localhost:18080/debug/pprof/profile?seconds=30" > cpu.pprof
```

---

## 调用流程

### 标准搜索流程

```
1. 调用 /api/v1/stats 确认服务正常
   ↓
2. 调用 /api/v1/makers 或 /api/v1/categories 获取可选的筛选条件
   ↓
3. 调用 /api/v1/videos/search 进行搜索
   ↓
4. 根据返回的 content_id 调用 /api/v1/videos/:content_id 获取详情
```

### 场景1: 已知 DVD ID，查找视频

```bash
# Step 1: 使用 dvd_id 搜索（推荐，已建索引）
curl "http://localhost:18080/api/v1/videos/search?dvd_id=ABC-123"

# Step 2: 获取完整信息
curl "http://localhost:18080/api/v1/videos/{返回的content_id}"
```

### 场景2: 关键词搜索

```bash
# Step 1: 关键词搜索
curl "http://localhost:18080/api/v1/videos/search?q=Tokyo%20Hot&page=1&page_size=20"

# Step 2: 获取每个视频的详细信息
for content_id in $(curl -s "http://localhost:18080/api/v1/videos/search?q=Tokyo%20Hot" | jq -r '.data[].content_id'); do
  curl "http://localhost:18080/api/v1/videos/$content_id"
done
```

### 场景3: 按演员筛选

```bash
# Step 1: 找到演员ID（可通过演员列表页搜索）
curl "http://localhost:18080/api/v1/actresses?page=1&page_size=50" | jq '.data[] | select(.name_romaji | contains("Yui"))'

# Step 2: 获取该演员的所有作品
curl "http://localhost:18080/api/v1/actresses/{演员ID}/videos"
```

### 场景4: 批量下载元数据

```bash
# 获取所有厂商信息（用于后续匹配maker_id）
curl "http://localhost:18080/api/v1/makers" > makers.json

# 获取所有题材分类
curl "http://localhost:18080/api/v1/categories" > categories.json

# 搜索特定厂商的所有视频
curl "http://localhost:18080/api/v1/videos/search?maker_id=1001&page_size=100" > maker_videos.json
```

### 场景5: 下载工具集成

```
你的下载工具需要：
1. 调用 /api/v1/videos/search?dvd_id={用户输入} 获取 content_id
2. 调用 /api/v1/videos/{content_id} 获取：
   - jacket_thumb_url (封面)
   - sample_url (预览)
   - title_en / title_ja (标题)
   - release_date (日期)
   - actresses (演员列表)
3. 使用 content_id 和 service_code 组合去其他站点搜索下载链接
```

---

## 响应示例

### 搜索视频响应

```json
{
  "data": [
    {
      "content_id": "100tv00031",
      "dvd_id": "100TV-031",
      "title_en": "This Is What Happened When I Stripped A Sch**lgirl Down To One Pair Of Socks And Inserted My Cock Into Her... 2 Mio Chihana",
      "title_ja": "女子○生を靴下一丁にひん剥いて挿入してみたら…2 ちーちゃん",
      "runtime_mins": 13,
      "release_date": "2019-07-21",
      "jacket_thumb_url": "https://awsimgsrc.dmm.com/dig/digital/video/100tv00031/100tv00031ps.jpg",
      "site_id": 2,
      "service_code": "digital"
    }
  ],
  "page": 1,
  "page_size": 20,
  "total_count": 1,
  "total_pages": 1
}
```

### 视频详情响应

```json
{
  "content_id": "100tv00031",
  "dvd_id": "100TV-031",
  "title_en": "This Is What Happened When I Stripped A Sch**lgirl Down To One Pair Of Socks And Inserted My Cock Into Her... 2 Mio Chihana",
  "title_ja": "女子○生を靴下一丁にひん剥いて挿入してみたら…2 ちーちゃん",
  "comment_en": "...",
  "comment_ja": "...",
  "runtime_mins": 13,
  "release_date": "2019-07-21",
  "sample_url": "...",
  "maker_id": 6733,
  "label_id": 46007,
  "series_id": 222184,
  "jacket_full_url": "https://awsimgsrc.dmm.com/dig/digital/video/100tv00031/100tv00031pl.jpg",
  "jacket_thumb_url": "https://awsimgsrc.dmm.com/dig/digital/video/100tv00031/100tv00031ps.jpg",
  "gallery_thumb_first": "digital/video/100tv00031/100tv00031-1",
  "gallery_thumb_last": "digital/video/100tv00031/100tv00031-5",
  "site_id": 2,
  "service_code": "digital",
  "maker": {
    "id": 6733,
    "name_en": "Hyakkin TV",
    "name_ja": "HyakkinTV"
  },
  "label": {
    "id": 46007,
    "name_en": "Hyakkin TV",
    "name_ja": "HyakkinTV"
  },
  "series": {
    "id": 222184,
    "name_en": "I Stripped A Y********l Down To Her Socks And Fucked Her...",
    "name_ja": "女子○生を靴下一丁にひん剥いて挿入してみたら…"
  },
  "actresses": [
    {
      "id": 12345,
      "name_romaji": "Mio Chihana",
      "name_kanji": "千華ねむ",
      "name_kana": "ちーはな みお",
      "image_url": "...",
      "ordinality": 1
    }
  ],
  "categories": [
    {
      "id": 4024,
      "name_en": "Amateur",
      "name_ja": "素人"
    },
    {
      "id": 4025,
      "name_en": "Featured Actress",
      "name_ja": "単体作品"
    }
  ],
  "directors": [
    {
      "id": 2106,
      "name_romaji": "Koji Matsuda",
      "name_kanji": "松田コージ",
      "name_kana": "まつだこーじ"
    }
  ],
  "actors": [],
  "authors": [],
  "summary": "补全来源提供的简介文本",
  "score": 4.5,
  "meta_provider": "mgstage",
  "sample_image_urls": [
    "https://example.test/sample-1.jpg"
  ]
}
```

### 演员详情响应

```json
{
  "id": 12345,
  "name_romaji": "Yui Hatano",
  "name_kanji": "臀原有紗",
  "name_kana": "はたの ゆい",
  "image_url": "..."
}
```

### 厂商列表响应

```json
{
  "data": [
    {
      "id": 1001,
      "name_en": "(TQT)",
      "name_ja": "（TQT）"
    },
    {
      "id": 5439,
      "name_en": "*Shusei",
      "name_ja": "○修正"
    }
  ],
  "page": 1,
  "page_size": 20,
  "total_count": 6831,
  "total_pages": 342
}
```

---

## 字段说明

### 布尔字段处理

接口中所有可能为 NULL 的字段均使用指针类型或省略：
- 字符串字段：如果为 NULL，JSON 中会省略该字段
- 数字字段：如果为 NULL，JSON 中会省略该字段

### 图片URL处理

- `jacket_full_url`、`jacket_thumb_url` 已自动拼接为可访问的完整URL（根据 `service_code` 使用不同CDN域名）
- `gallery_thumb_first`、`gallery_thumb_last`、`sample_url` 等字段仍是相对路径，需要配合实际站点前缀使用

| service_code | CDN域名 | 示例 |
|-------------|---------|------|
| digital | `awsimgsrc.dmm.com/dig/` | `https://awsimgsrc.dmm.com/dig/digital/video/ssis00001/ssis00001pl.jpg` |
| mono | `awsimgsrc.dmm.com/dig/`（去掉路径中的 `adult/`） | `https://awsimgsrc.dmm.com/dig/mono/movie/.../xxxpl.jpg` |
| ebook | `ebook-assets.dmm.co.jp/` | `https://ebook-assets.dmm.co.jp/digital/e-book/b401btmep09106/b401btmep09106pl.jpg` |
| rental/其他 | `pics.dmm.co.jp/` | `https://pics.dmm.co.jp/mono/movie/.../xxxpl.jpg` |

### 文本处理

API 会自动对英文文本进行以下处理：
- **反审查还原**: title_en、comment_en 等英文字段中的审查打码词汇会被还原（如 `R***e` → `Rape`、`F****d` → `Forced`）
- **番号提取**: 没有 dvd_id 的视频会从标题中自动提取番号
- **图片URL拼接**: `jacket_full_url`、`jacket_thumb_url` 根据 service_code 自动拼接完整URL

---

## 错误码

| HTTP状态码 | error 消息 | 说明 |
|-----------|-----------|------|
| 200 | - | 成功 |
| 400 | invalid request body | 批量接口请求体格式错误 |
| 400 | ids is required and must not be empty | 批量接口缺少 ids 参数 |
| 400 | maximum 100 ids per request | 批量接口超过数量限制 |
| 400 | release_date_from must be YYYY-MM-DD format | 日期格式错误 |
| 400 | release_date_to must be YYYY-MM-DD format | 日期格式错误 |
| 400 | id must be a positive integer | 演员ID格式错误 |
| 400 | content_id is required | 视频ID为空 |
| 404 | video not found | 视频不存在 |
| 404 | actress not found | 演员不存在 |
| 500 | database error | 数据库错误 |

---

## 配置说明

通过环境变量或 `.env` 文件配置：

| 变量名 | 默认值 | 说明 |
|--------|--------|------|
| DB_HOST | localhost | 数据库地址 |
| DB_PORT | 5432 | 数据库端口 |
| DB_USER | kongmei | 数据库用户名 |
| DB_PASSWORD | (空) | 数据库密码 |
| DB_NAME | r18 | 数据库名 |
| DB_MAX_CONN | 20 | 最大连接数 |
| DB_MIN_CONN | 5 | 最小连接数 |
| APP_ENV | development | 运行环境；`production` 会启用更严格的启动校验 |
| SERVER_HOST | 0.0.0.0 | 服务监听地址 |
| SERVER_PORT | 18080 | 服务监听端口 |
| SUPPLEMENT_ADMIN_TOKEN | (空) | 补全管理接口和 pprof 诊断接口令牌；`APP_ENV=production` 时必填 |
| CORS_ALLOW_ORIGINS | (空) | 逗号分隔的允许来源；为空时保留通配 CORS 行为 |
| REQUEST_SLOW_LOG_MS | 500 | 慢请求日志阈值（毫秒）；设为 0 时记录所有请求 |
| ENABLE_PPROF | false | 是否注册 `/debug/pprof` 诊断接口；建议同时配置 `SUPPLEMENT_ADMIN_TOKEN` |
| CACHE_TTL_SECONDS | 300 | 低风险读接口响应缓存 TTL；设为 0 时关闭缓存 |

Docker images are published at `ghcr.io/kongmei-ovo/javinfoapi:<tag>`.
Default moving release tag:

```bash
ghcr.io/kongmei-ovo/javinfoapi:stable
```

The runtime image keeps `docs/sql`, so standalone deployments can run migrations
inside the container:

```bash
docker run --rm --env-file .env ghcr.io/kongmei-ovo/javinfoapi:stable migrate --dry-run
docker run --rm --env-file .env ghcr.io/kongmei-ovo/javinfoapi:stable migrate
```

When deployed through JavHub's compose example, JavHub triggers these migrations
after a successful UI database import.

The full single-host deployment example lives in JavHub's `docker-compose.yml`
and includes JavHub, JavInfoApi, and PostgreSQL. The default database name is
`r18`. If you use an external PostgreSQL instance, create the same database name
first and update `DB_HOST` / `DB_USER` / `DB_PASSWORD` / `DB_NAME`.

---

## 性能 Smoke 检查

本仓库提供轻量 curl smoke 脚本，用于本地服务启动后快速确认核心接口耗时和状态码：

```bash
BASE_URL=http://localhost:18080 ./scripts/perf_smoke.sh
```

默认覆盖 `/health`、`/api/v1/status`、视频列表、DVD 查询、女优过滤和分类过滤。可通过 `DVD_ID`、`ACTRESS_ID`、`CATEGORY_ID`、`PAGE_SIZE` 环境变量替换样本。

发布前可运行统一验证脚本：

```bash
./scripts/verify.sh
```

它会执行 `go test ./...`、校验 `openapi.json`、运行 `git diff --check`。如果本地服务已启动，可设置 `RUN_PERF_SMOKE=1` 同时执行 smoke 检查。

---
