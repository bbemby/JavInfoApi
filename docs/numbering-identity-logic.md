# 番号识别与身份归一逻辑梳理

日期：2026-06-04

## 目标

JavInfoApi 的补全系统已经进入多源合并阶段。番号逻辑不再只是把 `ABP-588` 变成 `ABP588`，而是要回答三个问题：

1. 这个输入来自哪里，是用户输入、资源站详情页、搜索结果、r18.dev `content_id`，还是本地文件名。
2. 这个输入属于哪类番号体系，能不能和普通日本有码 DVD 番号共用匹配规则。
3. 这个输入应该产生哪些强/弱别名，用于跨源匹配，同时避免 FC2、国产、欧美日期类等误合并。

本文梳理当前实现、bonita 的可借鉴规则、外部站点格式线索，以及下一步可落地的规则和测试夹具。

## 2026-06-04 实现状态

第一轮已经落地：

- 新增 `number_profile_fixture_test.go`，锁住普通有码、FANZA CID、MGStage 素人、FC2、HEYZO、国产、欧美日期类等 profile 行为。
- 新增 `ExtractMovieNumberFromFilename(path)`，从本地文件名/父目录提取番号，并分离 `中文字幕`、`无码`、`流出`、`破解`、分片编号、特典标记等资源变体。
- 扩展 `BuildMovieNumberProfile`：`local_file` 来源可识别 SIRO/LUXU/MAAN/SCUTE/ARA/GANA 素人体系，无码/独立站点 prefix 改为列表驱动并补入 `HEYDOUGA`。
- Provider smoke 摘要增加 `canonical_number` 和 `number_family`，质量检查增加 identity warning。

## 当前实现地图

### 轻量归一化

文件：[cmd/javinfoapi/normalization.go](/Users/kongmei/Code/JavInfoApi/cmd/javinfoapi/normalization.go)

`normalizeMovieNumber(raw)` 负责旧式通用归一化：

- 去掉 AVBase 风格 source prefix，例如 `prestige:ABP-588` 只保留 `ABP-588`。
- 去掉空格、`-`、`_`。
- 转大写。

示例：

| 输入 | 输出 |
|------|------|
| `ABP-588` | `ABP588` |
| `SSIS_00123` | `SSIS00123` |
| `prestige:SIVR-438` | `SIVR438` |
| `FC2-PPV-1234567` | `FC2PPV1234567` |

`displayDVDID(raw)` 负责展示形态：

- `SIVR438` -> `SIVR-438`
- `300MAAN778` -> `300MAAN-778`
- `FC2PPV1234567` -> `FC2-PPV-1234567`

`r18ContentIDCandidates(raw)` 专门服务 r18.dev 匹配。普通字母+数字会补齐 3/4/5 位数字候选：

- `SIVR-397` -> `sivr397`, `sivr0397`, `sivr00397`
- `SSIS-00123` -> `ssis00123`, `ssis123`, `ssis0123`

它对非普通前缀和 FC2 保守处理，避免把 `FC2`、`3DSVR` 之类强行 padding。

### 新身份层 NumberProfile

文件：[cmd/javinfoapi/number_profile.go](/Users/kongmei/Code/JavInfoApi/cmd/javinfoapi/number_profile.go)

`BuildMovieNumberProfile(raw, source)` 是更重要的新入口。它产出：

- `RawNumber`：保留输入原文。
- `DisplayNumber`：适合展示的番号。
- `CanonicalNumber`：跨源匹配主键。
- `Family`：番号家族。
- `Aliases`：可参与匹配的强/弱别名。

当前家族：

| Family | 目的 | 当前识别线索 |
|--------|------|--------------|
| `censored_jp` | 普通日本有码番号 | 字母+数字，且数字非显式 padding 或非 FANZA |
| `dmm_padded` | FANZA/DMM padding 体系 | FANZA 来源或数字有前导 0 |
| `amateur_suren` | MGStage/素人类数字站点前缀 | `259LUXU1456`、`300MAAN778`、`SIRO/LUXU/MAAN/S-CUTE/...` |
| `fc2` | FC2 文章 ID | `FC2-PPV-1234567`、`FC2PPV1234567`、`FC21234567` |
| `uncensored` | 无码/独立站点 | `HEYZO`、`1PONDO`、`CARIB`、`TOKYOHOT` 等 |
| `domestic` | 国产/麻豆等 | 中文关键字或 `MD/MKY/KISS/MSD...` |
| `western_date` | 欧美日期类 | `Tokyo.Hot.21.02.01` 这类日期结构 |
| `unknown` | 未识别 | 保守处理 |

关键策略：

- 普通有码 canonical 去 padding：`SSNI-00644` -> `SSNI644`。
- 展示形态保留可读性：`SSNI644` -> `SSNI-644`。
- FANZA CID 会先解析：`125umd1010` -> `UMD1010`，展示 `UMD-1010`。
- FC2 canonical 统一为 `FC2PPV1234567`，展示为 `FC2-PPV-1234567`。
- MGStage 素人类会保留站点数字前缀作为 canonical，例如 `259LUXU1456`，同时给 `LUXU1456` 这种 provider-scoped 弱别名。

### 匹配层

文件：[cmd/javinfoapi/supplement_matcher.go](/Users/kongmei/Code/JavInfoApi/cmd/javinfoapi/supplement_matcher.go)

匹配流程不是“番号相等就合并”，而是评分：

- canonical 精确命中：+70。
- 强别名命中：+60。
- 弱别名命中：+45。
- 发行日一致：+15；接近：+8。
- 演员重合：+10。
- 制作方/厂牌重合：+5。
- 标题相似：最多 +5。
- 来源可信度：FANZA +5，MGStage +4，AVBase +3，JavBus +2。
- 唯一强候选额外 +20。
- 弱别名如果有二级证据确认额外 +20。

自动匹配门槛：

- 最佳候选分数至少 90。
- 单候选，或比第二候选高至少 10。
- 不存在 family conflict。

family conflict 当前会阻止这些跨体系误合并：

- FC2 与非 FC2。
- 国产与非国产。
- 欧美日期类与非欧美日期类。
- `censored_jp` 与 `dmm_padded` 互通。

### Provider 产出番号的现状

| Provider | source_movie_id | raw_number 来源 | 注意点 |
|----------|-----------------|-----------------|--------|
| AVBase | `prefix:work_id` 或 `work_id` | `work_id` | filmography 主来源；prefix 只用于 provider-native identity |
| FANZA | `cid` 小写 | 详情页 `品番`，fallback 到 `cid` | `cid` 可能带站点/厂家数字前缀，需要 `fanzaParseNumber` |
| MGStage | detail path basename，展示化 | 详情页 `品番`，fallback 到 source ID | 素人类常见 `259LUXU-1456` |
| JavBus | URL basename，展示化 | 页面 `品番`，fallback 到 source ID | 同时查有码和无码搜索路径 |
| JavLibrary | `?v=` 内部 ID 或搜索跳转 | `video_id`，fallback 到 source ID | source ID 常是 `javli...`，不能当番号 |
| FC2 | 纯数字 article ID | `FC2-PPV-` + article ID | source_movie_id 与 display/canonical 必须分离 |

Repository 层会用 `movieDetailNumberProfile(detail)` / `filmographyItemNumberProfile(item)` 重新构建 profile，因此后续增强最好集中在 `BuildMovieNumberProfile` 和输入提取层，避免 provider 各自实现一套 identity 规则。

## bonita 可借鉴的番号逻辑

参考项目：<https://github.com/Suwmlee/bonita>

重点文件：`backend/bonita/modules/scraping/number_parser.py`

bonita 的定位是本地媒体文件管理，所以它最强的是“从脏文件名里提取番号和资源标签”。它覆盖了 JavInfoApi 目前较少处理的输入噪声：

### 文件名噪声清理

bonita 会移除或识别：

- 域名前缀：`xxx.com@...`
- 清晰度/编码：`FHD`、`HD`、`SD`、`1080p`、`720p`、`4K`、`x264`、`x265`
- 资源状态：`uncensored`、`hack`、`leak`
- 多 CD：`-cd1`、`_cd02`
- 字幕标记：`-C`、`_C`、`-UC`、`中文`、`字幕`、`ch`
- 特典：`-sp-`

这些信息对 API 的远程 provider 匹配不是第一优先级，但对未来“本地 NFO/文件名导入 provider”很关键。

### 规则覆盖

bonita 的规则包括：

| 类型 | 例子 | 可借鉴点 |
|------|------|----------|
| 普通有码 | `ABP-123`, `PRED123` | 通用字母 2-6 + 3-4 数字 |
| FANZA 数字格式 | `123456-123` | 无码/素人或站点编号，不应走普通有码 |
| FC2 | `FC2-PPV-1234567`, `FC2-1234567` | 统一抽 article digits |
| HEYZO | `HEYZO-1234` | 无码 family |
| Caribbean/1Pondo/10Musume | `carib-123456-123`, `1pon-123456-123` | 日期+序号类，不应误 display 成普通 DVD |
| Heydouga | `heydouga-1234-567` | 无码 family |
| X-Art 日期 | `x-art.22.01.01` | 欧美日期 family |
| T28 | `T28-123` | 特殊 prefix |
| VR/站点前缀 | `h_1285vrkm-123` | 数字站点前缀不可简单丢弃 |
| 无码 prefix | `S2M`, `BT`, `LAF`, `CWP`, `MKD`, `RHJ` 等 | 可扩展 uncensored prefix 表 |

### 标签识别

bonita 的 `FileNumInfo` 会在识别番号同时给出资源标签：

- `中文字幕`
- `无码`
- `流出`
- `破解`
- `多部分`
- `特典`

这启发我们把“身份”与“资源变体”分开：

- identity：影片是什么，例如 `SSIS123`。
- variant：资源版本是什么，例如 `中文字幕`、`流出`、`破解`、`CD2`。

JavInfoApi 当前补全系统主要解决 identity。未来如果接入本地文件/NFO，variant 不应该进入 canonical_number，否则会导致同一影片被拆成多条 supplement movie。

## 外部格式线索

这些资料用于校验当前代码里的站点假设：

- FANZA/DMM 详情页 URL 使用 `cid=...` 形式，当前 provider 通过 `/mono/dvd/-/detail/=/cid=<sourceMovieID>/` 访问。DMM/FANZA 的公开商品数据通常也围绕 `content_id` / `product_id` / 品番等字段组织。
- FC2 内容页使用 `/article/<digits>/`，JavInfoApi 的 FC2 provider 将 `source_movie_id` 设计为纯数字 article ID，同时显示为 `FC2-PPV-<digits>`，这是正确分层。
- MGStage 商品详情页使用 `/product/product_detail/<product_id>/`，素人类 product ID 常带数字站点前缀，例如 `259LUXU-1456`，因此不能简单把 `259` 去掉后当全局强别名。

由于这些站点页面结构会变化，格式规则应当通过 provider smoke 和本地 fixture 持续验证，而不是只依赖文档记忆。

## 建议的统一模型

建议把所有番号处理分成五层：

### 1. RawInput

输入原文，不做语义解释：

- 用户搜索词。
- provider source ID。
- provider 页面上的品番。
- r18.dev `dvd_id` / `content_id`。
- 本地文件名/NFO。

### 2. ExtractedIdentity

从 RawInput 中提取“可能的番号主体”：

- 去除 URL。
- 去除 AVBase `prefix:`。
- 从 FANZA CID 解析真实品番。
- 从 FC2 URL 或文本抽 article digits。
- 从本地文件名去掉清晰度、字幕、多 CD、站点水印。

### 3. Family

先分类，再归一。分类必须早于 display/canonical，否则会把不同体系误格式化。

优先级建议：

1. FC2。
2. 欧美日期类。
3. 明确国产/麻豆。
4. 明确无码/独立站点。
5. MGStage/素人数字站点前缀。
6. FANZA/DMM padded。
7. 普通日本有码。
8. unknown。

### 4. Canonical + Display

每个 family 有自己的 canonical/display：

| Family | Canonical | Display |
|--------|-----------|---------|
| 普通有码 | `PREFIX` + 去 padding 数字 | `PREFIX-数字` |
| DMM padded | 和普通有码合流 canonical | 展示保留可读 DVD 形态 |
| FC2 | `FC2PPV` + 去 padding digits | `FC2-PPV-<digits>` |
| MGStage 素人 | 保留数字站点前缀 + label + digits | `259LUXU-1456` |
| 无码日期/站点 | 站点自定义 canonical | 保留站点习惯格式 |
| 国产 | 保留 source 风格 canonical | 保留输入可读格式 |
| 欧美日期 | 站点 + 日期 normalized | 保留点号或站点原格式 |

### 5. Aliases

别名需要带作用域和强度：

- Global strong：跨源可直接参与匹配。
- Provider weak：只在指定来源/二级证据确认下使用。
- Canonical：最高权重。

例子：

`SIVR-397`

- canonical: `SIVR397`
- strong aliases: `SIVR-397`, `SIVR397`, `SIVR0397`, `SIVR00397`

`259LUXU-1456`

- canonical: `259LUXU1456`
- strong aliases: `259LUXU-1456`, `259LUXU1456`
- provider weak aliases: `LUXU-1456`, `LUXU1456` only for MGStage-style matching

`FC2-PPV-001234567`

- canonical: `FC2PPV1234567`
- strong aliases: `FC2-PPV-1234567`, `FC2PPV1234567`, `FC2-1234567`, `FC21234567`
- 不参与普通字母+数字 padding。

## 当前缺口

### 1. 文件名提取入口仍需继续扩展

当前已有第一版 `ExtractMovieNumberFromFilename(path)`，能覆盖常见噪声、FC2 分片、父目录兜底和中文字幕标签。例如：

- `xxx.com@ABP-588-1080p-C.mp4` -> `ABP-588`，variant 包含 `中文字幕`。
- `FC2PPV-1123457-2.mp4` -> `FC2-PPV-1123457`，part 为 `2`。
- `SIRO-1234-C/main.mp4` -> 从父目录提取 `SIRO-1234`。

后续仍需要继续扩展更复杂的本地命名和数字/字母混合前缀：

- `S2M-001-FHD/S2MBD-001.mp4`
- `3DSVR-1949-C.mp4`
- `h_1285vrkm-123.mp4`

本地 NFO/文件名导入继续沿用这个输出模型：

- extracted raw number
- family hint
- variant tags
- part number
- confidence

不要把 `-C`、`-leak`、`-CD2` 拼进 canonical。

### 2. 无码/独立站点 family 偏粗

当前 `profileUncensoredRegex` 覆盖了 `HEYZO/1PONDO/CARIB/TOKYOHOT` 等，但 bonita 里的 prefix 表更广。建议把它扩成数据表或 fixture 驱动，而不是继续写长正则。

### 3. FANZA CID 解析需要被文档化和测试放大

`125umd1010 -> UMD1010` 已有测试，但 FANZA/DMM CID 可能还有：

- 厂牌数字前缀。
- 数字 padding。
- digital/mono 不同 URL 路径。

建议增加更多真实 fixture，保证 `fanzaSearchKeywords` 和 `fanzaParseNumber` 行为稳定。

### 4. `normalizeMovieNumber` 和 `BuildMovieNumberProfile` 双入口容易混淆

当前 provider DTO 仍填 `NormalizedNumber`，repository 再建 profile。这没问题，但规则增强时需要明确：

- provider 的 `NormalizedNumber` 是来源记录字段，偏“原始归一”。
- supplement identity 以 `MovieNumberProfile.CanonicalNumber` 为准。
- 新匹配逻辑不要只看 DTO `NormalizedNumber`。

### 5. family conflict 还可以更细

当前 conflict 重点防 FC2、国产、欧美日期类误合并。后续可考虑：

- uncensored vs censored 是否默认冲突。
- MGStage 素人与普通有码是否默认冲突，还是允许二级证据确认。
- unknown 是否只允许 manual/candidate，不自动合并。

## 推荐下一步

### 阶段一：扩充测试夹具，不改行为

目标是先锁住认知。

建议新增 `number_profile_fixture_test.go`，先区分“当前应锁住行为”和“下一阶段希望新增能力”。这样测试既能保护现有逻辑，也能把未覆盖体系显式标成待实现。

| 输入 | 来源 | 期望 family | 期望 canonical/display |
|------|------|-------------|------------------------|
| `ABP-588` | avbase | censored_jp | `ABP588` / `ABP-588` |
| `SSNI-00644` | avbase | dmm_padded | `SSNI644` / `SSNI-644` |
| `125umd1010` | fanza | censored/dmm | `UMD1010` / `UMD-1010` |
| `259LUXU-1456` | mgstage | amateur_suren | `259LUXU1456` / `259LUXU-1456` |
| `FC2-PPV-001234567` | fc2 | fc2 | `FC2PPV1234567` / `FC2-PPV-1234567` |
| `HEYZO-1234` | javbus | uncensored | `HEYZO1234` / `HEYZO-1234` |
| `MD-0125` | javbus | domestic | domestic |

下一阶段希望新增的 fixture：

| 输入 | 来源 | 目标 family | 目标行为 |
|------|------|-------------|----------|
| `carib-123456-123` | javbus | uncensored | 保留站点结构，不按普通 DVD 插入破折号 |
| `1pon-123456-123` | javbus | uncensored | 保留站点结构 |
| `heydouga-1234-567` | javbus | uncensored | 保留站点结构 |
| `x-art.22.01.01` | javbus | western_date | 日期类，避免与普通番号合并 |
| `xxx.com@ABP-588-1080p-C.mp4` | local_file | censored_jp + variant | 提取 `ABP-588`，variant 包含 `中文字幕` |
| `FC2PPV-1123457-2.mp4` | local_file | fc2 + part | 提取 `FC2-PPV-1123457`，part 不进入 canonical |

### 阶段二：新增文件名提取器

新增小接口：

```go
type MovieNumberExtraction struct {
    RawInput       string
    Extracted      string
    FamilyHint     MovieNumberFamily
    VariantTags    []string
    PartNumber     int
    Special        bool
    Confidence     float64
}
```

它只负责“从脏输入里提取”，不负责最终 canonical。最终仍调用 `BuildMovieNumberProfile(extraction.Extracted, source)`。

### 阶段三：把 prefix/规则数据化

把这些变成可维护列表：

- 无码 prefix。
- 国产 prefix。
- MGStage 素人 label/prefix。
- 文件名噪声 token。
- variant tag token。

短期可以放 Go slice；长期如果要用户可配置，再考虑配置表。

### 阶段四：provider smoke 增加 identity assertions

现有 provider smoke 主要看字段是否存在。可以补充：

- raw number 是否能构建非 unknown profile。
- source_movie_id 与 canonical 是否符合 provider 约定。
- FC2 source_movie_id 必须是 digits。
- JavLibrary source_movie_id 如果是 `javli...`，不能被当作 canonical。

## 实施原则

1. 先分类，再格式化。
2. canonical 只表达“同一部影片”，不表达字幕、破解、流出、多 CD 等资源变体。
3. 弱别名必须带 scope，不能全局强匹配。
4. r18.dev padding 候选只给普通字母+数字 family 使用。
5. provider-native ID 和影片番号分开存，FC2/JavLibrary 尤其如此。
6. 所有新增规则先写 fixture，再调整实现。
