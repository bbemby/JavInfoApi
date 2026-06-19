# 番号规范化加固（P2）

日期：2026-06-19

## 背景

诊断抽屉里，一部 `BDST-10501` 的作品冒出了 `GAV321` 这种**误候选**。两类问题：
1. 带前缀/分隔符的原始番号（`H-145`、`BDST 10501`）要稳定归一到正确 canonical（`BDST10501`），去前缀去后缀。
2. 匹配器不能把**毫无 canonical/强别名命中、且番号家族不符**的无关番号当候选抛出来。

AVBase 作为鸡源给的番号是"母本"：可能带杂前后缀，但去掉后应得到正确番号——这正是 canonical 层要保证的。

## 目标与非目标

**目标**
- 锁定 BDST 及同类带前缀/分隔符番号的 canonical 归一（夹具驱动）。
- 收紧 `DecideMovieMatch` / `ScoreMovieMatchCandidate`：无 canonical 命中、无强别名、且家族不符的候选**不进候选列表**（而非低分排后）。
- 为 `GAV321 vs BDST-10501` 这类真实误配加回归夹具。

**非目标**
- 不改鸡源/蛋源抓取；不改多源合并（P3）。
- 不动正常自动匹配的高分通路（score≥90 unambiguous 仍自动匹配）。

## 现状

- `BuildMovieNumberProfile(raw, source)` → `CanonicalNumber / Family / Aliases`（`number_profile.go`）。`normalizeMovieNumber` 去 AVBase 风格 source prefix、去分隔符、大写（`normalization.go`）。
- 匹配器（`supplement_matcher.go`）：canonical 精确命中 +70，别名 +45/60，家族冲突 −100 并 `Rejected`；`Score<=0` 的候选已被丢弃，但**弱信号（发行日/演员/标题相似）可累加出正分**，可能让无关番号留在候选里。
- 番号家族冲突判定 `hasFamilyConflict` 已存在。

## 设计

### 1. canonical 归一加固
- 审计并补全前缀/分隔符剥离：`H-`、`BDST` 这类的 `BuildMovieNumberProfile` 行为，确保 `H-145 / BDST 10501 / BDST-10501` → 正确 canonical 与 Family。
- 用 `number_profile_fixture_test.go` 锁定（仿现有 fixture 风格）。

### 2. 候选准入门槛（核心）
- 在 `ScoreMovieMatchCandidate` / `DecideMovieMatch` 增加**准入判据**：候选必须满足"有 canonical 命中 **或** 强别名命中"才允许进入候选集；**仅靠弱信号（release_date/actress/title）累加的候选直接丢弃**（视为 `Score<=0` 同等处理，不返回）。
- 家族不符（`hasFamilyConflict`）的候选：从"标 Rejected 仍返回"改为在准入阶段**直接剔除**（除非有 canonical 精确命中这种极强证据，保留给人工看）。
- 目的：`GAV321`（与 `BDST10501` 既无 canonical、又无强别名、家族还可能不符）压根不出现在抽屉候选里。

### 3. 回归夹具
- `supplement_matcher_test.go` 增用例：输入 profile=BDST-10501，候选含 GAV321 等噪声 → 断言 GAV321 不在返回候选中；真候选（若有）正常。

## 错误处理与边界
- 准入收紧不得误杀真候选：保留"canonical 命中"与"强别名命中"两条强通路；只砍纯弱信号拼凑的。
- 自动匹配阈值不变，避免影响既有已匹配数据；只影响"候选列表呈现"与新匹配。

## 测试
- canonical 夹具（BDST/H- 等）。
- 匹配器准入夹具（GAV321 噪声剔除、真候选保留、家族冲突剔除、弱信号不成候选）。
- 跑 `go test ./cmd/javinfoapi/...` 确认无回归（注意既有长期红的 labels/makers/series 用例按用例名 diff，不看红绿计数）。

## 落地顺序
1. canonical 夹具先红（锁定期望）→ 改 `BuildMovieNumberProfile` 转绿。
2. 匹配器准入夹具先红 → 改 `ScoreMovieMatchCandidate`/`DecideMovieMatch` 转绿。
3. 全量 go test 回归。
