# Rex 官方模块 JS 逐个说明

> 配套：[rex-analysis.md](rex-analysis.md) §10（设置结构）、[rex-playbook.md](rex-playbook.md)（改造方案）、[max-quality.md](max-quality.md)（画质）。
> 本文的写法与前几份不同：**不是推测，是把四个脚本下载下来逐个读的**。脚本已留档在 [rex-scripts/](rex-scripts/)，可对照。

## 0. 证据与方法

| 项 | 值 |
|---|---|
| 脚本来源 | `https://assets.rexnow.tv/scripts/{bangumi,rex-tmdb,nlsearch,danmu}.js` |
| 抓取方式 | 直接 GET，公开可访问，无需鉴权 |
| 抓取时间 | 2026-12-07（本机时间） |
| 校验 | 见本文 §7 的 sha256 前 16 位 |

| 文件 | 行数 | 函数数 | 模块数 | 语言数 |
|---|---|---|---|---|
| `bangumi.js` | 513 | 11 | 5 | 9（en/zh-Hant/ja/ko/es/fr/pt-BR/ru/ar） |
| `rex-tmdb.js` | 1743 | 28 | 12 | 9 |
| `nlsearch.js` | 249 | 1 | 1（+1 个 search 入口） | 9 |
| `danmu.js` | 1070 | 46 | 4 | 9 |

截图与脚本对得上：截图里「模块列表」只露 3 项，是因为页面可滚动；`bangumi.js` 实际有 5 个模块，`rex-tmdb.js` 有 12 个。

## 1. 宿主契约（四个脚本共同遵守的部分）

这是从四个脚本归纳出的**模块 API**，不是 Rex 官方文档。字段名都是脚本里真实出现的。

### 1.1 顶层 `WidgetMetadata`

```js
WidgetMetadata = {
  id: "rex.danmu",              // 全局唯一
  title: "自定义弹幕",           // 显示名，可被 i18n 覆盖
  version: "1.0.5",             // 模块版本（卡片上显示的）
  requiredVersion: "0.0.2",     // 最低内核版本，低于它不加载
  description: "...",           // 卡片说明
  author: "Rex",
  site: "https://rexnow.tv",
  iconurl: "https://assets.rexnow.tv/scripts/rex-icon.png",
  i18n: { "en": {...}, "zh-Hant": {...}, ... },  // 9 种语言
  modules: [ ... ],             // 内容模块
  search: { ... },              // 可选：全局搜索入口
  globalParams: [ ... ],        // 可选：模块级参数
}
```

四个脚本都带一份**机器生成的 i18n**（注释写着 `Rex generated i18n`），键是中文原文，值是译文。9 种语言，含 `zh-Hant` 但不含 `zh-Hans`（简体即原文）。

### 1.2 `modules[]`：一个模块 = 一个函数 + 一组参数

```js
{
  id: "dailySchedule",          // 模块 id
  title: "每日播出",
  functionName: "dailySchedule",// 必须是本文件里的顶层函数
  cacheDuration: 3600,          // 可选，秒；不写则用宿主默认 60 秒
  type: "danmu",                // 可选，唯一已知取值；见 §5
  params: [ ... ],              // 参数，宿主渲染成表单
}
```

**缓存是两层的**：UI 上「详情缓存时长 60 秒」是**宿主默认**，四个脚本里只有 `nlsearch.js` 显式覆盖：

```js
cacheDuration: 3600,   // nlsearch.js 的 aiDiscover 模块
```

其余三个模块完全没有 `cacheDuration`，所以显示 60 秒。这条可以直接指导我们：**缓存时长应该是模块声明的，不是内核写死的。**

### 1.3 `params[]`：宿主支持的类型

| type | 渲染 | 例子 |
|---|---|---|
| `enumeration` | 下拉/分段控件，配 `enumOptions: [{title, value}]` | `day` 的「今天/星期一…」 |
| `input` | 文本框，可带 `placeholders[]` | AI 搜索的「描述你想看的内容」 |
| `page` | 页码 | TMDB 的 `page` |
| `language` | 语言选择，默认 `zh-CN` | TMDB 每个模块都有 |
| `userId` | 由宿主注入的匿名用户标识 | AI 搜索用来限流/识别 Pro |

参数还能带 `value`（默认值）和 `description`（副标题）。`placeholders` 是「示例输入」，点一下就填进去——AI 搜索模块靠它在空输入时给出「去年高分科幻片」「诺兰的电影」这类引导。

### 1.4 统一返回形状

四个脚本返回的条目都是同一套字段（`bangumi.js` 与 `rex-tmdb.js` 最完整）：

```js
{
  id, type: "tmdb", title, description, releaseDate,
  backdropPath, posterPath, rating, mediaType: "movie"|"tv",
  genreTitle,
  // 可选扩展
  bangumiUrl, tmdbInfo, hasTmdb, seasonInfo, originalTitle, popularity
}
```

`type: "tmdb"` 是关键约定：宿主拿到 `id` 后自己拼 TMDB 图片地址、自己查详情，脚本**不返回图片 URL**，只返回路径片段。这是 Rey 能把「多来源」统一起来的原因——所有来源最后都归一到 TMDB id。

## 2. `bangumi.js`（动漫数据 1.0.1）

### 2.1 身份

| 项 | 值 |
|---|---|
| id | `rex.bangumi` |
| 版本 / 最低内核 | 1.0.1 / 0.0.1 |
| 数据来源 | `assets.rexnow.tv/scripts/datas/rex/anime/*.json`（静态 JSON，CDN 直出） |
| 依赖 | `Widget.http.get` |

### 2.2 五个模块

| id | 标题 | 参数 | 数据文件 |
|---|---|---|---|
| `dailySchedule` | 每日播出 | `day`: enumeration（今天/星期一…星期日） | `latest.json`，失败回退 `bangumi_enriched_YYYYMMDD.json`（向前 7 天） |
| `trending` | 近期注目 | 无 | `latest_bangumi_trending.json` |
| `ranking` | 排行榜 | 无 | `latest_bangumi_rank.json` |
| `seasonal` | 年度新番 | 无 | `latest_bangumi_seasonal.json` |
| `category` | 分类 | `cat`: enumeration（tv/web/movie/ova） | `latest_bangumi_cat_{cat}.json` |

### 2.3 值得抄的两个设计

1. **两级取数 + 7 天回退**。先取 `latest.json`（今日汇总），失败再按日期逐个往前试 `bangumi_enriched_20261206.json` 这样的归档。全部失败返回**空结构而不是抛错**：

```js
return { "星期一": [], ..., "星期日": [] };
```

用户看到的是「今天没有更新」，不是错误弹窗。这是数据类模块应有的失败姿态。

2. **过滤比格式化更严格**。`formatAnimeData` 要求 `bangumi_name`、`bangumi_url`、`tmdb_info.id` 三个字段都在，否则丢弃；id 三级回退：

```js
id = tmdb_info?.id || bangumi_url?.split('/').pop() || random()
```

`hasTmdb` 标记也一起返给宿主，让 UI 知道这条能不能进详情页。

### 2.4 局限

分类只有 4 种放送类型，没有按年代/制作公司/标签筛。榜单是 CDN 上预生成的静态文件，**不是实时 Bangumi API**——所以更新频率取决于服务端工作流，不是用户请求。

## 3. `rex-tmdb.js`（Rex TMDB 1.2.4）

### 3.1 身份

| 项 | 值 |
|---|---|
| id | `rex.tmdb` |
| 版本 / 最低内核 | 1.2.4 / 0.0.1 |
| 依赖 | **`Widget.tmdb.get(api, {params})`** + `Widget.http.get` |

**这是四个脚本里最重要的一处架构决策**：TMDB 请求不直接打 `api.themoviedb.org`，而是走宿主的 `Widget.tmdb`。脚本里没有 API Key、没有 base URL、没有语言映射逻辑——全由内核代劳。好处是密钥不落脚本、换 key 不用改模块、限流与缓存集中管理。

### 3.2 十二个模块

| id | 标题 | 关键参数 | 数据通道 |
|---|---|---|---|
| `nowPlaying` | 正在热映 | `type`(movie/tv)、`page`、`language` | `Widget.tmdb` → `movie/now_playing` 或 `tv/on_the_air` |
| `trending` | 趋势 | `time_window`(day/week)、`language` | `trending/all/{window}` |
| `popular` | 备受欢迎 | `type`、`page`、`language` | `movie/popular` 或 `tv/popular` |
| `topRated` | 高分内容 | `type`、`page`、`language` | `movie/top_rated` / `tv/top_rated` |
| `categories` | 分类 | `with_genres`(13 个类型：合家欢/动画/喜剧/犯罪/纪录/剧情/悬疑/西部/儿童/科幻/动作/惊悚/真人秀)、`type`、`with_origin_country`(中/美/英/日/韩)、`sort_by`、`page`、`language` | `discover` |
| `networks` | 播出平台 | `with_networks`(枚举 7 家：Netflix/Disney+/Apple TV+/HBO Max/Hulu/Prime Video/Paramount+)、`type`、`sort_by`、`page`、`language` | `discover` |
| `companies` | 出品公司 | `with_companies`(枚举 7 家：迪士尼/华纳/哥伦比亚/索尼/环球/派拉蒙/二十世纪)、`sort_by`、`page`、`language` | `discover` |
| `list` | 片单 | `url`（TMDB 片单地址） | 解析 URL 后取 `list/{id}` |
| `regionalSeries` | 近一月地区剧集 | 无（内部按语言/地区推导） | 静态 feed |
| `regionalVariety` | 近一月地区综艺 | 无 | 静态 feed |
| `trendingMovies` | 热门电影 | 无 | 豆瓣榜（静态） |
| `latestMovies` | 最新电影 | 无 | 豆瓣榜（静态） |

枚举值都是 TMDB 的 genre id 原文（`10751` 合家欢、`16` 动画、`35` 喜剧…），说明宿主不重映射，直接透传。`sort_by` 五档：热度从高到低、日期从新到旧、日期从旧到新、评分从高到低、评价人数从高到低。

### 3.3 两条非 TMDB 通道

**A. 地区剧集/综艺 feed**（`regionalSeries` / `regionalVariety`）

```
GET https://assets.rexnow.tv/scripts/datas/rex/regional-tv/latest.json     ← manifest，含日期
GET https://assets.rexnow.tv/scripts/datas/rex/regional-tv/{YYYYMMDD}      ← 按日期
```

校验很硬：

```js
payload.schemaVersion !== 1 || payload.category !== category ||
payload.region.id !== region || !Array.isArray(payload.items)  → 返回 []
```

再过滤 `item.type === "tmdb"`、`slice(0, 40)`。**schemaVersion 校验**是模块化数据源的必要动作，否则服务端改结构时客户端会静默显示错数据。

**B. 豆瓣榜单**（`trendingMovies` / `latestMovies`）

```
GET .../douban/latest_{category}.json
GET .../douban/douban_{category}_enriched_{YYYYMMDD}.json   ← 7 天回退
```

`enriched` 的意思：服务端已把豆瓣条目补全了 TMDB 信息。格式化时**两种结构都兼容**（扁平条目或 `{douban_info, tmdb_info}`），并用 `douban.genres.join(", ")` 补 `genreTitle`——因为 TMDB 那边可能没有类型。

### 3.4 一个细节：media_type 的推断

`fetchData` 里 TMDB 返回的条目可能没有 `media_type`（`trending/all` 有，`discover` 没有）：

```js
if (mediaType == null) mediaType = item.title ? "movie" : "tv";
```

有 `title` 是电影，只有 `name` 是剧集。这个兜底很实用，我们的 `Item.Type` 判断可以参考。

## 4. `nlsearch.js`（AI 搜索 1.0.1）

### 4.1 身份

| 项 | 值 |
|---|---|
| id | `rex.nlsearch` |
| 版本 / 最低内核 | 1.0.1 / 0.0.1 |
| 后端 | `POST https://api.rexnow.tv/api/discovery/ai-search/search` |
| 缓存 | `cacheDuration: 3600`（唯一显式覆盖的模块） |

### 4.2 双入口

同一个函数 `nlSearch` 挂两处：

1. `modules[0]`：`aiDiscover`「AI 发现」——首页卡片，参数带 `placeholders`（随便推荐一点 / 去年高分科幻片 / 诺兰的电影 / 类似盗梦空间）。
2. `search`：「AI 搜索」——全局搜索入口，参数换成「搜索关键词」，默认值不同。

`search` 是宿主契约里的可选字段，**一个模块可以同时是内容源和搜索源**。

### 4.3 请求与响应

```js
POST /search
body: { query: keyword, userId: params.userId || "", language: params.language || "zh-CN" }
headers: { "Content-Type": "application/json" }
```

- `userId` 由宿主注入（`type: "userId"`），注释写明用途：**限流与 Pro 识别**——免费用户每天次数受限，靠这个字段算。
- 响应必须 `{success: true, data: [...]}`；否则抛错。
- 错误一律被改写成一句话：`"AI 搜索服务暂时不可用，请稍后再试"`，不把后端细节暴露给用户。

整份脚本只有 1 个函数、1 个请求——**它本质是别人家大模型的薄壳**。这也解释了为什么它默认「在资源库中展示 = 关」：它不是内容源，是一次性工具。

## 5. `danmu.js`（自定义弹幕 1.0.5）——四个里最复杂的一个

### 5.1 身份

| 项 | 值 |
|---|---|
| id | `rex.danmu` |
| 版本 / 最低内核 | 1.0.5 / **0.0.2**（唯一高于 0.0.1 的） |
| 类型 | `type: "danmu"`（播放期提供者，不是内容源） |
| 全局参数 | `server`：自定义服务器，placeholder 为 `https://api.dandanplay.net` |
| 内部缓存 | `DANMU_DIRECTORY_TTL = 3 分钟`（自己实现的 Map，不是宿主缓存） |

**为什么最低内核是 0.0.2**：它依赖播放器时间轴（`segmentTime`）和「弹幕提供者」这套能力，都是后加的内核接口。这是版本闸门存在的意义。

### 5.2 宿主注入的参数（脚本头部注释，原文）

`type: "danmu"` 的模块，宿主在调用时自动带上：

| 参数 | 说明 |
|---|---|
| `tmdbId` | TMDB ID，可选 |
| `type` | `tv` / `movie` |
| `title` | 搜索关键词 |
| `seriesName` | 剧名，可选 |
| `episodeName` | 集名，可选 |
| `airDate` | 播出日期，可选 |
| `runtime` | 时长，可选 |
| `premiereDate` | 首播日期，可选 |
| `season` / `episode` | 季/集，电影为空 |
| `link` | 链接，可选 |
| `videoUrl` | 视频链接，可选 |
| `commentId` | 弹幕 ID，**搜到列表后实际加载时才带** |
| `animeId` | 动漫 ID，同上 |

**这份表就是弹幕提供者接口的全部输入。** 注意它是"上下文注入"而不是"用户填表"——播放器知道自己放的是哪一集，模块只负责把它翻译成 dandanplay 的 episodeId。

### 5.3 四个子模块（三段式 + 一个分片变体）

| id | 标题 | 函数 | 作用 |
|---|---|---|---|
| `searchDanmu` | 搜索弹幕 | `searchDanmu` | 剧名 → 候选番剧列表 |
| `getDetail` | 获取详情 | `getDetailById` | 候选 → 分集列表 |
| `getComments` | 获取弹幕 | `getCommentsById` | 分集 → 整集弹幕 |
| `getCommentsWithSegmentTime` | 获取弹幕 | `getCommentsWithSegmentTime` | 按 `segmentTime` 取 30 秒切片 |

两个「获取弹幕」同名不同 id：宿主的播放器会优先用带 `segmentTime` 的那个（边播边取），旧内核不支持时才退整集。

### 5.4 多服务器：把来源编码进 id

`globalParams.server` 是**多行文本框**，每行一个服务器，支持 `标题，地址` 语法：

```js
getDanmuSources(server)   // 按行解析，去重，可绑定
```

因为宿主只把 id 当字符串传来传去，模块把「来源」编进 id：

```js
bindDanmuServerId(id, source, shouldBind)
// → "{"title":"MyServer","server":"https://.../"}%3A%3A12345"
```

前缀是 URL 编码的 JSON，分隔符后接真实 id；`parseDanmuServerId` 拆回来。**解码时故意不信任标题**（注释写明：避免把自动生成的标题误当成用户命名）。这是"无状态接口 + 有状态语义"的常见解法。

### 5.5 四级回退（`getDetailById`）

拿到候选后取分集，按顺序试四种：

1. `fetchEpisodesByBangumi(source, id)` —— 有选中项时走 `GET /api/v2/bangumi/{id}`
2. `fetchEpisodesByMatch(...)` —— 用 `标题 SxxEyy` 拼规范文件名打 `/api/v2/match`
3. `fetchEpisodesByResearch(...)` —— `GET /api/v2/search/episodes?anime=`
4. `fetchEpisodesByLibrary(...)` —— 库内检索

任一级成功即止。注释点明原因：不同兼容服务（如 Misaka）的端点行为不一致，有的只认 `bangumiId`（`A900016`）不认数字 id，所以 `animeId: anime.bangumiId || anime.animeId`。

规范文件名是这么拼的：

```js
`${title} S${season.padStart(2,"0")}E${episode.padStart(2,"0")}`   // 例："葬送的芙莉莲 S01E05"
```

同时会剥掉标题末尾的「第X季/第X部」，避免 `S01` 拼成 `S01 第二季`。

### 5.6 弹幕正文：整集 与 30 秒分片

整集：

```
GET {server}/api/v2/comment/{id}?async=1&withRelated=true&chConvert=1&format=json
```

分片目录：

```
GET ...&segmentflag=true
→ {segmentList:[{type,segment_start,segment_end,url}]}
```

再按段 `POST /api/v2/segmentcomment?format=json`。脚本对边界处理得很细：

- 只把 **400/404/405/422** 当作"旧服务不支持分片"而降级；网络/鉴权错误必须抛出（注释原文）。
- 分片按 `Math.floor(t/30)*30` 对齐，30 秒一档。
- **爱奇艺分片包含右端点**（`segment_end === start` 也要算进来），代码里有专门的分支。
- 分片入口可以由响应头 `X-Danmu-Segment-Endpoint` 热备切换，但校验必须是 `https` + 路径 `/api/v2/segmentcomment` + 无 query/hash，防止被服务端指到任意地址。

### 5.7 三个数据契约

| 返回 | 形状 |
|---|---|
| `searchDanmu` | `{animes: [{animeId, animeTitle, type, ...}]}` |
| `getDetailById` | `{episodes: [{episodeId, episodeTitle, ...}]}` |
| `getCommentsById` | `{comments: [{p: "时间,模式,字号,颜色,uid", m: "文本"}, ...]}` 或分片目录 |

`danmuCommentTime` 直接 `comment.p.split(",")[0]` 取秒数——**弹幕格式就是 dandanplay 的 `p` 字段**，一行一个，没有额外包装。这个设计让任何一个 dandan 兼容后端都能直接用。

## 6. 四个 JS 横向对比

| 维度 | bangumi | rex-tmdb | nlsearch | danmu |
|---|---|---|---|---|
| 类型 | 内容源 | 内容源 | 工具/搜索 | 播放期提供者 |
| 数据 | CDN 静态 JSON | 宿主 TMDB 代理 + CDN 静态 | 自家后端 LLM | 用户配置的 dandan 兼容服务 |
| 网络出口 | `Widget.http` | `Widget.tmdb` + `Widget.http` | `Widget.http` | `Widget.http` |
| 密钥 | 无 | 无（内核持有） | 无（后端计费） | 无（用户自填服务器） |
| 缓存 | 宿主 60s | 宿主 60s | 显式 3600s | 自建 3min |
| 最低内核 | 0.0.1 | 0.0.1 | 0.0.1 | **0.0.2** |
| 失败姿态 | 返回空结构 | 返回 `[]` / `null` | 抛可读错误 | 逐源降级，全失败才抛 |
| 多来源 | 无 | 无 | 无 | **是（编码进 id）** |
| 分页 | 无 | `page` 参数 | 无 | 30s 分片 |
| 函数数 | 11 | 28 | 1 | 46 |

**一句话**：前三个是"数据展示"模块，写法可以很薄；`danmu.js` 是"协议适配"模块，46 个函数里绝大多数在处理匹配、编号、来源绑定与分片边界，复杂度不在一个量级。

## 7. 对 MyEmby 的落点

### 7.1 值得照搬（按价值）

1. **弹幕提供者的注入参数表**（§5.2）。这 14 个字段就是我们的 `DanmakuSource` 接口签名。我们的 `embyPlayer` 全都有：`item.SeriesName`、`IndexNumber`、`ParentIndexNumber`、`RunTimeTicks`、`PremiereDate`… 直接一一对应。
2. **三段式 + 分片**：搜索番剧 → 取分集 → 取 30 秒切片。我们 playbook 的 D1 只写了"整集拉取"，应当补上分片，否则 4K 长片一次拉几千条弹幕。
3. **来源编码进 id**。我们要支持"官方 dandan + 自建 danmu_api + 本地 XML"，同样可以把来源编码进 `danmakuSourceID`，避免状态外溢。
4. **分片的右端点与降级判定**。直接决定弹幕会不会在段边界丢漏或重复。
5. **缓存两层**：内核默认 + 模块声明（`cacheDuration`）。我们的 `internal/danmaku` 应该用同一套。

### 7.2 值得借鉴但要改写

- **`Widget.tmdb` 代理**：我们不做 TMDB 内容源，但同样的思路可以用在「字幕/弹幕/片段标记」上——内核持有令牌与限流，模块只给参数。
- **schemaVersion 校验**：我们的 danmu 后端如果自建，返回体必须带版本号，客户端校验后才用。

### 7.3 不照搬

- **9 语言 i18n 嵌在脚本里**：我们只有中英，放在 Go 的 `i18n_en.go` 里更合适。
- **46 个函数的匹配启发式**：我们只需要 dandan 标准协议 + 手动匹配，不需要兼容 Misaka/爱奇艺的边界差异。
- **把「在资源库中展示」做成开关**：我们没有资源库概念，弹幕只属于播放器。

### 7.4 一条结论

`danmu.js` 的存在证明了：**"弹幕"不是一个播放器功能，而是一个需要独立适配层的协议族。** 我们 playbook 里把 D 拆成 D1（接上）/ D2（渲染升级）是对的，但 D1 里必须包含「分片」「来源绑定」「手动匹配」三件事，否则只能算 demo。

## 8. 本地留档

| 文件 | 字节 | sha256 前 16 位 |
|---|---|---|
| [bangumi.js](rex-scripts/bangumi.js) | 17,569 | `ede29ac16135edf7` |
| [rex-tmdb.js](rex-scripts/rex-tmdb.js) | 53,898 | `784cbaff5196912b` |
| [nlsearch.js](rex-scripts/nlsearch.js) | 11,691 | `c822ae0036f0567c` |
| [danmu.js](rex-scripts/danmu.js) | 42,360 | `a3003bf239767add` |

脚本会随 Rex 更新而变化；本文的版本号与上述哈希对应 2026-12-07 抓取的这一版。若日后脚本变了，先看 `version` 与 `requiredVersion`，再决定要不要重读。

## 9. 未验证

- `Widget.tmdb` / `Widget.http` 的完整签名（超时、重试、代理、缓存键），只能从调用方式反推。
- `search` 字段的完整契约：`nlsearch` 用了它，但 `danmu` 用 `type: "danmu"` 走另一条路，两者是否互斥未知。
- 宿主对 `cacheDuration` 的实际实现（是否按模块 id + 参数哈希做键）。
- 模块沙箱的权限边界（能否读文件、能否访问非白名单域名）。
- 「导出」生成的 `.rex` 文件格式。
