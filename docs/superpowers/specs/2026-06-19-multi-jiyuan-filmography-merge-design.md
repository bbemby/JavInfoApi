# 多鸡源演员名录合并设计（P3）

日期：2026-06-19

## 背景

补全模块当前只有 **AVBase 一个鸡源**（FilmographyProvider）。AVBase 是众包目录，覆盖好但有缺口；单源无法保证"演员名录够全"。目标：把鸡源扩到多家，按 canonical 番号求并集，在系统内物化出一份**尽可能完整、规范的演员影片名录（"字典"）**，供订阅/下载完整度追踪使用。

源角色定义（沿用 `2026-05-06-multi-source-supplement-design.md`）：
- **鸡源 / FilmographyProvider**：回答"某演员有哪些片"，给番号 + 作品列表。
- **蛋源 / DetailProvider**：回答"某番号的字段是什么"。

## 目标与非目标

**目标**
- 鸡源从 1 家（AVBase）扩到 3 家（+ JavBus + MinNano），可配置启用。
- 多鸡源作品按 canonical 番号求并集，去重合并进 `supplement_movies`。
- 记录每部作品的**来源出处**与**"被几个鸡源见过"置信度**。
- 提供**覆盖率 diff**：相对单一 AVBase，多发现了哪些作品。
- 用**番号重叠校验**解决"跨站是否认对了同一个演员"，杜绝混片。

**非目标（本 spec 不含）**
- 私拍/素人/无码作品的补全——它们在任何站都不挂演员名下（DMM 底库无、JavBus 可能零星有则顺带收），结构上无法靠"演员目录合并"获取，继续走番号级发现路径。
- 诊断抽屉的操作模型重做（P1，单独 spec）。
- 番号规范化加固（P2，BDST 前缀 / GAV 误命中，单独 spec）；本 spec 依赖现有 `BuildMovieNumberProfile` 的 canonical 能力。

## 现状（关键事实，决定本设计的形状）

1. **鸡源契约极小**：`FilmographyProvider` 仅 `Source()` + `GetAllTalentFilmography(ctx, name) ([]FilmographyItem, error)`（`models_supplement.go`）。
2. **合并已是 canonical 番号驱动**：`ResolveFilmographyItem` 把作品 upsert 进 `supplement_movies`，`ON CONFLICT (canonical_number) DO UPDATE`（`repository_supplement_filmography.go`）。**多个鸡源各自跑完，会自动汇聚到同一行。**
3. **每源出处已留底**：`source_filmography_items` 按 `(source, source_movie_id)` 存原始事实。
4. **SDK 帮不上鸡源**：metatube `model.ActorInfo` 无作品列表字段；JavBus 在 SDK 里只有 MovieProvider，无 ActorSearcher。→ 每个鸡源的"演员页抓取 + 作品解析"都得自写；但 JavBus 已有蛋源 client（`NewJavBusClient`），HTTP/过盾/限流可复用。
5. **当前编排是单源**：`runSupplementFilmographyJob(actressID, source)` 一作业一源；`newFilmographyProvider` 只认 avbase。

## 核心设计

### A. 新增两个 FilmographyProvider

均实现 `GetAllTalentFilmography(ctx, name)`，内部两步：**①名字→站内演员定位** ②**拉取并解析作品列表**。复用现有 `source_http` / FlareSolverr 过盾、按源限流、source-health。

- **JavBus**：演员搜索 → star id → `/star/{id}` 分页解析作品行（封面 + 番号 + 日期）。番号原生 DVD，直接喂 `BuildMovieNumberProfile`。复用 `NewJavBusClient` 的传输层。
- **MinNano**（minnano-av.com）：`/actress{id}.html`，名字搜 actress id → 解析作品。强项是老片/冷门 DVD（AVBase 最易漏）。新建独立 client（带反爬重试）。

`newFilmographyProvider` 扩成支持 avbase / javbus / minnano。

### B. 跨站演员身份对齐（本设计的真正难点）

各站演员名不一致（AVBase 日文名、JavBus 罗马音/艺名、MinNano 日文）。"在站 X 找到的演员页"是否就是目标演员，必须可判定，否则会混片/漏片。

**机制：番号重叠校验（self-validating）**
1. 以 AVBase + r18 既有作品集合作为该演员的**锚定集**（canonical 番号集合）。
2. 在站 X 按名字/别名搜到候选演员页，取其作品的 canonical 番号集合。
3. 算重叠率 `overlap = |X ∩ 锚定| / min(|X|, |锚定|)`。
   - `overlap ≥ 阈值（默认 0.30，且至少命中 ≥3 部）` → 认定同一人，接受并并集。
   - 低于阈值 → **不合并**，标 `unverified`，留给人工确认，绝不静默混入。
4. 把判定结果缓存到 `actress_source_identities`（演员 × 源 × 站内 id × 状态 verified/unverified/rejected），下次直接复用，operator 可改。

锚定集为空的新演员（AVBase 也没拿到）：首版**不支持**——只对已有锚定集（AVBase/r18 有底）的演员做多鸡源合并，避免无锚校验导致混片。"种子锚定 + 源可信度排序（AVBase > JavBus > MinNano）"列为后续增强。

别名来源复用现有演员 `aliases` + gfriends 别名映射。

### C. 多鸡源编排

- 演员补全从"一源一作业"改为：对**启用的鸡源集合**各 enqueue 一个 filmography 作业（保持每作业单源，复用现有队列/重试/限流/health，互不阻塞）。
- 各作业独立写 `source_filmography_items` + `ResolveFilmographyItem`；合并由 `canonical_number` ON CONFLICT 自动完成。
- 全部完成后刷新一次 `resolved`（去抖，避免每源刷一遍）。
- 身份未通过校验（unverified）的源作品**只落 `source_filmography_items`，不并入 `supplement_movies`**，等人工确认后再 resolve。

### D. 出处与置信度

- `supplement_movies` 增/复用字段：`source_count`（被几个鸡源见过）、`seen_sources`（来源列表）。从 `source_filmography_items` 聚合，resolve 时回填。
- 置信度语义：被多个独立鸡源见过的作品 = 高可信；仅单源 = 待观察（尤其单 MinNano 的老片可能是同名误并的信号）。

### E. 覆盖率 diff

新增只读端点 `GET /api/v1/supplement/actresses/{id}/coverage`：返回锚定集大小、并集大小、各源独有贡献数、相对 AVBase 的净增作品列表。供 JavHub 演员补全页展示"AVBase 300 → 合并 360"。

## 数据模型改动

- 新表 `actress_source_identities(local_actress_id, source, source_actor_id, source_actor_name, status, overlap, resolved_at)`，主键 `(local_actress_id, source)`。
- `supplement_movies` 增物化列 `source_count INT`、`seen_sources TEXT[]`，resolve 时从 `source_filmography_items` 聚合回填（用物化列而非视图，便于排序/分页/展示）。
- `source_filmography_items` 复用现状，无结构改动。

## 错误处理与边界

- 某鸡源挂/冷却：跳过该源，其余照常并集；coverage 标注"该源未参与"。
- 名字搜不到/多候选：取重叠率最高者；都低于阈值则 unverified，不合并。
- 同名不同人：番号重叠校验拦截（核心防线）。
- 站点改版导致解析失败：provider smoke + 番号家族 warning（沿用现有质量门）尽早暴露。
- 私拍混入：若某鸡源把无名私拍挂在演员名下，照单收下（用户已确认接受），但其 canonical 番号家族异常会在 P2 加固后被识别标注。

## 测试策略

- 每个新 provider：HTML/JSON 解析夹具测试（锁定字段提取），仿照 `provider_avbase_test.go`、`provider_contract_test.go`。
- 身份对齐：重叠率校验单测（同人高重叠通过、同名不同人低重叠拒绝、种子源逻辑、缓存复用与人工改写）。
- 编排：多源 enqueue → 各源 resolve → canonical 合并去重 → source_count 回填 的集成测试。
- coverage 端点契约测试。
- 上线前对真实站点跑 `JAVINFO_PROVIDER_SMOKE` 验证 JavBus/MinNano 演员页解析。

## 落地顺序（建议）

1. JavBus FilmographyProvider + 解析夹具（ROI 最高，传输层现成）。
2. 多鸡源编排 + source_count/seen_sources + 身份对齐（番号重叠校验 + `actress_source_identities`）。
3. coverage 端点 + JavHub 演员补全页展示净增。
4. MinNano FilmographyProvider（补老片）。
5. xslist / JavLibrary / DMM 视后续需要再议。

## 风险与待确认

- **身份对齐阈值**（0.30 / ≥3 部）需用真实数据调参；过松混片、过严漏并。
- MinNano 反爬强度未实测，可能需要更重的过盾/退避。
- 首版只支持已有锚定集的演员；无锚定演员（AVBase 全无）的种子方案留待增强。
