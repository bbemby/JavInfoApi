# JavHub 补全管理 UI 对接说明

本文档描述 JavHub 需要实现的补全系统管理界面。JavInfoApi 已负责 source/supplement/resolved 数据层、补全任务控制 API、任务状态、补全影片列表和统计接口；JavHub 负责展示、触发和保护这些管理能力。

## 1. 集成目标

JavHub 不需要实现抓取逻辑，也不要直接写补全表。推荐只做一个后台管理 UI：

1. 在演员详情页显示该演员的补全状态。
2. 允许管理员触发 AVBase 作品列表补全任务。
3. 展示补全任务队列、运行状态、错误和重试入口。
4. 展示补全影片列表，尤其是 supplement-only 影片和已匹配 r18.dev 的影片。
5. 在演员作品列表中支持打开 `include_supplement=1` 的 resolved 结果。

## 2. 认证与调用方式

补全接口会写库，并可能触发外部抓取。JavHub 应只在服务端/API route 中调用 JavInfoApi，不建议浏览器直接暴露 JavInfoApi 地址和 token。

JavInfoApi 支持环境变量：

```bash
SUPPLEMENT_ADMIN_TOKEN=your-secret-token
```

设置后，JavHub 请求需要带其中一种 header：

```http
Authorization: Bearer your-secret-token
```

或：

```http
X-Supplement-Admin-Token: your-secret-token
```

推荐 JavHub 后端统一使用 `Authorization: Bearer ...`。

## 3. 页面建议

### 3.1 演员详情页补全卡片

位置：演员详情页的作品列表附近。

展示字段来自：

```http
GET /api/v1/supplement/actresses/{id}/status?source=avbase
```

建议展示：

- 最近任务状态：`last_job.status`
- 最近任务错误：`last_job.last_error`
- source 原始条目数：`source_items`
- supplement canonical 影片数：`supplement_movies`
- 已匹配 r18.dev：`matched_r18`
- 仅补全层存在：`supplement_only`
- resolved 可展示影片数：`resolved_videos`
- 最近抓取时间：`last_fetched_at`

建议按钮：

- “开始补全”：调用 `POST /api/v1/supplement/actresses/{id}/filmography/jobs?source=avbase`
- “刷新 resolved”：调用 `POST /api/v1/supplement/actresses/{id}/resolved/refresh`
- “查看补全影片”：跳转到补全影片列表并带 `actress_id={id}`
- “查看任务”：跳转任务列表并带 `actress_id={id}`

状态处理：

- `queued` / `running`：按钮禁用或显示“已有任务运行中”；每 3-5 秒轮询状态。
- `succeeded`：显示本次统计 counters。
- `failed`：显示错误，并提供重试按钮。

### 3.2 补全任务列表页

接口：

```http
GET /api/v1/supplement/jobs?page=1&page_size=20&source=avbase&status=failed&actress_id=12345
```

筛选器：

- source：MVP 固定 `avbase`
- status：`queued` / `running` / `succeeded` / `failed`
- actress_id

列表字段：

- `id`
- `source`
- `job_type`
- `local_actress_id`
- `source_actor_name`
- `status`
- `total_found`
- `inserted_count`
- `updated_count`
- `supplement_created`
- `matched_r18`
- `resolved_refreshed`
- `last_error`
- `started_at`
- `finished_at`
- `created_at`

操作：

- 查看详情：`GET /api/v1/supplement/jobs/{id}`
- 重试失败任务：`POST /api/v1/supplement/jobs/{id}/retry`
- 取消卡住的 active 任务：`POST /api/v1/supplement/jobs/{id}/cancel`
- 批量恢复过期 active 任务：`POST /api/v1/supplement/jobs/recover_stale?older_than_minutes=30`

注意：JavInfoApi 只允许重试 `failed` 状态的 `avbase actress_filmography` 任务。对 `queued/running/succeeded` 不要展示重试按钮。`cancel` 和 `recover_stale` 是运维恢复入口，只建议在任务长时间卡住或 JavInfoApi 进程重启后提供给管理员使用。

### 3.3 补全影片列表页

接口：

```http
GET /api/v1/supplement/movies?page=1&page_size=20&matched=false&source=avbase&actress_id=12345&q=ABP588
```

筛选器：

- matched：全部 / 已匹配 / 未匹配
- source：MVP 固定 `avbase`
- actress_id
- q：搜索番号、标题、r18 content_id、source_movie_id

列表字段：

- `canonical_number`
- `title`
- `release_date`
- `matched_content_id`
- `status`：常见值 `candidate` / `matched_r18`
- `confidence`
- `source`
- `source_movie_id`
- `source_url`
- `local_actress_id`
- `actress_name`
- `updated_at`

建议交互：

- `matched_content_id` 存在时，可跳转主库影片详情。
- `source_url` 存在时，可打开来源页面。
- `matched=false` 默认作为重点工作台，用于观察主库缺失影片。

MVP 暂不需要 JavHub 实现手动匹配/合并按钮，因为 JavInfoApi 目前只提供保守的自动番号匹配和列表查看。

### 3.4 补全管理首页

接口：

```http
GET /api/v1/supplement/stats
```

展示指标：

- `jobs_by_status`
- `total_source_items`
- `total_movies`
- `matched_r18`
- `supplement_only`
- `resolved_videos`
- `resolved_actress_links`

可做成后台首页卡片和简单趋势入口。

### 3.5 演员作品列表 include_supplement 开关

原演员作品接口仍然可用：

```http
GET /api/v1/actresses/{id}/videos?page=1&page_size=20
```

补全视图使用：

```http
GET /api/v1/actresses/{id}/videos?page=1&page_size=20&include_supplement=1
```

`include_supplement=1` 时，返回的 `Video` 可能包含：

- `resolved_id`
- `canonical_number`
- `data_origin`: `r18` 或 `supplement`

UI 建议：

- 增加“包含补全影片”开关。
- 对 `data_origin=supplement` 的影片加标签“补全”。
- supplement-only 影片可能缺少主库详情字段，展示时要允许标题、封面、厂商等字段为空。

MVP 限制：`include_supplement=1` 支持 `page`、`page_size`、`service_code`、`year`、`sort_by`。不要同时传 `maker_id`、`maker_name`、`category_id`、`category_name`，否则 JavInfoApi 会返回 400。

## 4. API 摘要

### 创建异步补全任务

```http
POST /api/v1/supplement/actresses/{id}/filmography/jobs?source=avbase
```

响应：

```json
{
  "job_id": 1001,
  "status": "queued",
  "existing": false
}
```

如果同一演员已有 `queued/running` 任务，返回已有任务：

```json
{
  "job_id": 1001,
  "status": "running",
  "existing": true
}
```

### 获取演员补全状态

```http
GET /api/v1/supplement/actresses/{id}/status?source=avbase
```

### 刷新演员 resolved

```http
POST /api/v1/supplement/actresses/{id}/resolved/refresh
```

响应：

```json
{
  "actress_id": 12345,
  "resolved_refreshed": 112
}
```

### 任务列表与详情

```http
GET /api/v1/supplement/jobs?page=1&page_size=20
GET /api/v1/supplement/jobs/{id}
POST /api/v1/supplement/jobs/{id}/retry
POST /api/v1/supplement/jobs/{id}/cancel
POST /api/v1/supplement/jobs/recover_stale?older_than_minutes=30
```

### 补全影片列表

```http
GET /api/v1/supplement/movies?page=1&page_size=20&matched=false
```

### 全局统计

```http
GET /api/v1/supplement/stats
```

## 5. 前端状态建议

任务状态：

| status | UI 展示 | 操作 |
|--------|---------|------|
| queued | 排队中 | 禁用重复开始 |
| running | 运行中 | 轮询状态 |
| succeeded | 成功 | 展示 counters |
| failed | 失败 | 展示 last_error，允许 retry |

错误处理：

- 401：JavHub 后端未配置或未传补全 token。
- 400：参数错误，如 id 非正整数、source 不支持、matched 非 bool、任务不可重试。
- 404：任务不存在。
- 500：JavInfoApi 或数据库错误，展示 `error` 字段即可。

## 6. JavHub 不需要做的事

MVP 不建议在 JavHub 里做：

- 直接连接 JavInfoApi PostgreSQL。
- 自己实现 AVBase 抓取。
- 修改 r18.dev derived 表。
- 手动合并 supplement 到 r18.dev 主表。
- 做复杂的人工匹配流程。

下一阶段如果要做人工匹配/忽略/确认，可以再让 JavInfoApi 增加专门的 mutation API，例如：

- 确认 supplement movie 匹配某个 `content_id`
- 标记 supplement movie 为 ignored
- 手动刷新单个 supplement movie 的 resolved 记录

当前先把“可看、可触发、可排障”做出来即可。
