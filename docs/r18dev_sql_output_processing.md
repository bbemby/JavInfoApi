# R18dev_SQL 输出环节处理逻辑清单

> 来源：https://github.com/javstash/R18dev_SQL

---

## 一、输入解析

1. **番号正则提取** — 从 title/code/name 中用正则 `([A-Z]+|[3DSVR]+|[T28]+|[T38]+)-?(\d+[Z]?[E]?)` 提取番号前缀和数字，忽略 `-pt01` 等 part 后缀
2. **URL 解析** — 从三种 URL 模式提取 content_id：`r18.dev.*id=`（不变）、`dmm.*mono.*cid=`（service_code=mono）、`dmm.*videoa.*cid=`（service_code=digital）
3. **dvd_code → content_id 映射** — 查 derived_video 表按 dvd_id ASC, service_code ASC 排序取第一条，查不到则去掉 `-` 直接当 content_id
4. **content_id 统一小写**

## 二、文本处理

5. **反审查还原（decensor）** — 用 decensor.csv（101 组映射）对英文标题、英文简介、英文标签名、英文厂牌名、英文系列名做字符串替换（如 R***e→Rape）
6. **多语言回退链** — 所有实体统一：英文名 → 机器翻译(target_en) → 日文原名。适用：标题、简介、演员、导演、标签、片商、厂牌、系列
7. **Wikidata 补充演员英文名** — 演员 name_romaji 为空时，查 Wikidata P9781 属性（R18 actress_id）获取英文名

## 三、图片处理

8. **封面图 URL 按 service_code 拼接** — digital: `awsimgsrc.dmm.com/dig/{url}.jpg`；mono: 同上但去掉 `adult/` 路径段；其他: `pics.dmm.co.jp/{url}.jpg`

## 四、Studio / Label

9. **use_label_as_studio 开关** — False 用 maker 作 studio，True 用 label（如 Moodyz Acid），stashdb_mode 强制用 label

## 五、URL 组装

10. **场景 URL 列表** — 始终含 r18.dev 链接，digital 追加 dmm.co.jp/digital/videoa 链接，mono 追加 dmm.co.jp/mono/dvd 链接
11. **实体关联 URL** — 演员/片商/厂牌/系列各自拼接 r18.dev 列表页 URL，演员额外拼 DMM 演员页 URL

## 六、StashDB 模式

12. **stashdb_mode 特殊处理** — title 强制为番号，details 合并英文标题+英文简介，强制用 label 作 studio

## 七、语言切换

13. **LANG 配置** — JA/EN 切换，两套独立数据结构分别组装后选用

## 八、输出格式

14. **JSON 结构** — sceneByName 返回数组，其他返回单对象，null 字段不写入
15. **演员搜索结果格式** — `{name_kanji}\t{romaji或wikidata英文名}\t ({id})`，tab 分隔
16. **演员详情语言处理** — JA 模式 name=汉字 aliases=罗马字；EN 模式 name=罗马字 aliases=汉字
