# TMDB 接入：识别、素材、剧照、手动纠正

**日期** 2026-12-08　**键** 服务器页「影片信息与字幕来源」填 **v3 密钥或 v4 读访问令牌**（自动识别，前者进 query，后者进 `Authorization: Bearer`）

---

## 1. 识别顺序（先精确，后猜）

| 顺序 | 依据 | 代价 |
|---|---|---|
| 1 | `Item.ProviderIds.Tmdb` — 服务器自己刮到了 TMDB id | 一次 `/3/movie/{id}`，**不搜** |
| 2 | `ProviderIds.Imdb` → `/3/find/{tt…}?external_source=imdb_id` | 一次 find + 一次详情 |
| 3 | `ProviderIds.Tvdb`（仅剧集） | 同上 |
| 4 | 片名：先文件夹名、再目录名、最后服务器标题；`meta.Resolve` 拆年份/scene tag 后按相似度打分 | 一次 search + 一次详情 |

**缓存**：`emby-matches.json`（与设置同目录）。键是 item id；**剧集按 SeriesID 归并**，一集识别、全剧共用。
**手动绑定优先**：`Manual=true` 的条目不会被自动识别覆盖，只能手动改或取消。

---

## 2. 页面用什么

| 项 | 取值顺序 |
|---|---|
| 标题 | 服务器名；**若服务器名非中文而 TMDB 有中文名，用 TMDB 的** |
| 片名艺术（logo） | **TMDB 中文 logo** → 服务器 logo |
| 背景 | 服务器 backdrop → TMDB backdrop → 服务器海报 |
| 海报 | 服务器海报（中文封面）→ TMDB 海报 |
| 简介 | 服务器 → TMDB（服务器为空才补） |
| 类型 | 服务器 → TMDB |
| 年份 / 评分 | 服务器 → TMDB |
| 剧照 | **只用 TMDB**（服务器基本没有），横向可拖，点开全屏，可上一张/下一张 |

「服务器优先」是刻意的：页面不能和库里的列表自相矛盾；TMDB 只补空缺。

---

## 3. 手动纠正

详情页名字下面一行：

```
● TMDB 34019 · 隐剑鬼爪 · 2004 · 7.6            [更改] [取消匹配]
```

- **更改 / 搜索匹配** → 面板：输入片名（可带年份）→ 12 条结果（海报、中文名、年份、电影/剧集、评分）
- 点一条 → 拉完整详情 → 绑定为 `Manual`
- **取消匹配** → 删缓存、立刻重新自动识别

---

## 4. 改动清单

```
A internal/app/emby_match.go      识别、缓存、手动绑定、取值规则
A internal/app/emby_tmdb_ui.go    识别行、剧照行、全屏剧照、匹配面板
A internal/app/emby_match_test.go 11 条测试
A internal/meta/find.go           /3/find 外部 id 查询
M internal/emby/emby.go           Item.ProviderIds + Item.Provider() + Fields 追加
M internal/app/emby_ui.go         详情页接 match；设置页「保存并识别」
M internal/app/emby_state.go      matches/gallery/still 等状态
```

---

## 5. 测试

| 测试 | 断言 |
|---|---|
| `TestAMatchStartsWithTheServersOwnTMDBID` | 有 id 时不发 `/3/search/multi` |
| `TestAMatchFallsBackToTheNameAndTheYear` | 同名两部片，按年份挑对 |
| `TestASeriesMatchReadsItsSeasonCount` | 3 季 24 集，行文案对 |
| `TestWithoutAKeyNothingIsLookedUp` | 没 key 一次请求都不发 |
| `TestAManualMatchIsNotReplaced` | 手动绑定后不再自动识别 |
| `TestMatchesAreKeptBetweenLaunches` | 落盘再读回 |
| `TestThePagePrefersTheServersOwnWordsAndFallsBackToTMDB` | 服务器优先、TMDB 补空；**非中文名才被中文名替换** |
| `TestAnEpisodesMatchBelongsToItsSeries` | 剧集按 SeriesID 归并 |
| `TestAProvidersIDIsReadWhateverTheCase` | `tmdb`/`IMDB` 大小写通吃 |
| `TestTheDetailPageDrawsTheMatchAndItsStills` | 页面画出 TMDB 行与剧照行 |
| `TestWithoutAKeyThePageSaysWhatAKeyWouldAdd` | 无 key 只提示、不画剧照 |
| `TestSavingAKeyMakesEveryFilmLookAgain` | 换 key 清空旧匹配并重建客户端 |
| `TestTheKeyTypedInTheSettingsIsTheOneTMDBIsCalledWith` | **端到端**：点输入框、打字、点「保存并识别」，客户端真的拿到这把 key |

---

## 5.5 实盘验证（2026-12-08，用户真实 Key）

### 第一道坎：Go 不走系统代理

第一次跑全超时。查下来：

```
dns   api.themoviedb.org → 154.83.15.20   （污染后的地址，不在 TMDB 的 CDN 里）
tcp   dial tcp 154.83.15.20:443: i/o timeout
python urllib → 200（读 Windows 注册表代理）
Go → 超时（只认 HTTP_PROXY/HTTPS_PROXY 环境变量）
```

这台机器的系统代理是 `127.0.0.1:7892`（`ProxyEnable=1`）。Python 读注册表所以通，Go 不读所以死。

**修法**：`meta` 的 transport 接 `internal/netproxy`（项目本来就有，就是读注册表/系统设置的）：

```go
netproxy.NewTransport(func(req *http.Request) (*url.URL, error) {
    if u := netproxy.System(req.URL.Scheme); u != nil { return u, nil }
    return http.ProxyFromEnvironment(req)
})
```
并且 transport 全局共用一份（每次新建 = 每次新建连接池）。

`image.tmdb.org` 直连本来就通，所以海报一直是好的 —— 只有 `api.` 挂了，这也是为什么问题不容易发现。

### 第二道坎：Key 没被读进来

`settings.json` 里有 `embyTmdbKey`，但 `loadSettings` 没读它 —— 我上一轮加赋值时锚点没匹配上，静默失败。表现就是：界面上填了 Key、保存了、重启后 Key 还在文件里，但程序里是空的，详情页永远显示"没有识别到"。

同时发现 `embyBoardSaved`（首页文档）**也只存不读** —— 首页改过分组、重启就回到默认。一并修了。

补了测试 `TestAKeyInTheSettingsFileReachesTheClient`：写一份 settings.json → `loadSettings` → 断言 `a.embyTMDBKey`、四个开关、首页文档都回来了，且 `a.current()` 会原样写回去。

### 实盘结果

用一台真实的 Emby 服务器（地址以 `<你的服务器>` 代）+ 真实 Key：

```
key: 239 chars, prefix "eyJ" -> v4 read token (Authorization: Bearer)
signed in as <你的账号>

疍家风云        Movie  2026 → TMDB 1858073 「疍家风云」        logo ✓  956ms
魔法秘境        Movie  2026 → TMDB 1538497 「魔法秘境」Hexed   logo ✓  244ms
守护你，遇见爱   Movie  2026 → TMDB 1551025 「守护星」         logo ✓  240ms
狗狗的完美圣诞节  Movie  2026 → TMDB 1570488 「狗狗的完美圣诞节」 logo ✓  241ms
4 of 4 resolved    （全部走 ProviderIds，一次搜索请求都没发）
```

剧集同样 6/6，例如 `拔刺` → 343233（1 季 36 集）、`天赋` → 302987（原名 기프트）。
清空 ProviderIds 再跑一次：**仍然 6/6，同一批 TMDB id** —— 说明按名字+年份的兜底也准。

页面级验证（`TestProbeRealPageDrawsTMDB`）：

```
first draw:  16 texts, 无 TMDB 行
（match 到达）
second draw: TMDB 343233 · 拔刺 · 2026 · 1 季 36 集   更改  取消匹配
fetch:  https://image.tmdb.org/t/p/w500/43Cka…png   118359 B   ← TMDB 中文 logo
fetch:  https://image.tmdb.org/t/p/w1280/qaN2c…jpg  285578 B   ← TMDB 剧照
```

真实运行的 exe 也确认在写 `%LOCALAPPDATA%\Douyin\emby-matches.json`（已落 2 条剧集匹配，均为真实 TMDB id）。

## 6. 详情页的字段清单（全量 TMDB）

详情页一次请求把整部片拿全，不再是一张海报加一段简介：

```
GET /3/{movie|tv}/{id}
    ?append_to_response=images,external_ids,credits,videos,
                        release_dates,content_ratings,keywords,
                        alternative_titles,recommendations
    &include_image_language=zh,en,null&language=zh-CN
```

`meta.Work` 收下全部字段，页面按「服务器优先、TMDB 补空」取值：

| 页面位置 | TMDB 字段 | 取值规则 | 缺的时候 |
|---|---|---|---|
| 名字（文字） | `title` / `name` | 服务器名优先；**服务器名非中文而 TMDB 有中文名才换** | 服务器名 |
| 片名艺术（logo） | `images.logos` | `zh` → `en` → 任意，按 `vote_average` 挑 | 服务器 `Logo` tag |
| 背景 | `backdrop_path` / `images.backdrops` | **服务器 backdrop 优先** | TMDB → 服务器海报（半透明铺底） |
| 海报 | `poster_path` | 服务器 `Primary` 优先（中文封面） | TMDB |
| 标语 | `tagline` | 原样 | 整行不画（国产片多数为空） |
| 元信息行 | 见下 | 用 ` · ` 拼，空项跳过 | — |
| ↳ 年份 | `release_date` / `first_air_date` | 服务器 `ProductionYear` 优先 | — |
| ↳ 片长 | `runtime` | **服务器 `RunTimeTicks` 优先**（那才是要坐下看的时长） | 分钟数 |
| ↳ 分级 | `release_dates[].certification`（电影）/ `content_ratings[].rating`（剧集） | 服务器 `OfficialRating` 优先；国别 **CN → HK → TW → SG → US → GB**，都没有取第一个非空 | 不画 |
| ↳ 季集 | `number_of_seasons` / `number_of_episodes` | 仅剧集 | — |
| ↳ 类型 | `genres` | 最多 3 个，走 `embyGenre` 中英映射 | — |
| ↳ 状态 | `status` | `Released/Ended/Returning Series/In Production/Post Production/Planned/Canceled/Pilot` → 已上映/已完结/连载中/制作中/后期制作/计划中/已取消/试播集 | 不画 |
| 评分玻璃卡 | `vote_average` + `vote_count` | **服务器 `CommunityRating` 优先**，副行注明来源（服务器 / TMDB）与人数（`1.2万人`） | 不画整卡 |
| 简介 | `overview` | 服务器优先；>190 字折叠成 7 行 + **展开全部 / 收起** | 不画 |
| 类型胶囊 | `genres` | 服务器 `Genres` 优先，中文映射 | — |
| 导演 | `credits.crew[job=Director]` | 全是中文译名 | 不画 |
| 编剧 | `credits.crew[job∈Writer/Screenplay/Story]` | 同上 | 不画 |
| 主创 | `created_by`（剧集） | 同上 | 不画 |
| 制作 | `production_companies` | **服务器 `Studios` 优先**（此服务器 `Studios` 恒空 → 实际总走 TMDB） | 不画 |
| 关键词 | `keywords.keywords`（电影）/ `keywords.results`（剧集） | `# ` 前缀，最多 10 条，原样英文 | 不画 |
| 主演 | `credits.cast[0..17]` | `profile_path` → `w185`；`character` 去掉 `(voice)` 尾巴；无头像用姓名首字画圆 | TMDB 空则回落到服务器 `People` |
| 剧照 | `images.backdrops[0..23]` | **只用 TMDB**（服务器基本没有）；横向可拖，点开全屏，左右翻 | 整行不画 |
| 预告片 | `videos.results[site=YouTube]` | `Trailer` 优先于 `Teaser`，`official` 加权；`https://www.youtube.com/watch?v=<key>` 交系统浏览器 | 不画 |
| 详细信息 | 见下 | 两列网格，空项跳过 | — |
| ↳ 原始片名 | `original_title` / `original_name` | 与标题相同则不画 | — |
| ↳ 上映 / 首播 | `release_date` / `first_air_date` | `2004 年 10 月 30 日` | — |
| ↳ 片长 / 状态 / 分级 | 同元信息行 | — | — |
| ↳ 语言 | `spoken_languages[].english_name` | ` / ` 拼 | — |
| ↳ 国家/地区 | `production_countries[].name` | ` / ` 拼 | — |
| ↳ 制作公司 / 播出平台 | `production_companies` / `networks` | ` / ` 拼 | — |
| ↳ 季数 / 集数 / 最近播出 | `number_of_seasons` / `number_of_episodes` / `last_air_date` | 仅剧集 | — |
| ↳ 预算 / 票房 | `budget` / `revenue` | `1.2 亿美元` / `4500 万美元`（无汇率换算） | 0 不画 |
| ↳ 合集 | `belongs_to_collection.name` | — | — |
| ↳ 又名 | `alternative_titles.titles` / `.results` | 去掉与标题相同的，最多 4 条 | — |
| ↳ 热度 / 评分人数 | `popularity` / `vote_count` | 整数 / `12345 人` | — |
| ↳ TMDB / IMDb | `id` / `imdb_id` | 永远有 id | — |
| ↳ 官方网站 | `homepage` | 一行「官方网站」，点了开浏览器 | 不画 |
| 你可能也喜欢 | `recommendations.results[0..11]` | 必须有海报；点了**去库里按名字找**，命中开详情、未命中跳搜索 | 不画 |

三条总规则：

1. **服务器有就不覆盖**，唯一例外是「服务器名不是中文、TMDB 有中文名」
2. **空的整块不画**，不占位、不用假数据凑
3. 每个「也能给」的字段都写明回落到谁，页面不会出现两种来源打架

数据形状的坑：`keywords`、`alternative_titles` 在电影里是 `.keywords`/`.titles`，在剧集里是 `.results`；`release_dates` 只有电影、`content_ratings` 只有剧集 —— `tmdbExtras` 两套都读。

---

## 7. 缓存：v2 与旧条目升级

`embyMatch` 现在带 `Detail *meta.Work`（整条 TMDB 条目）与 `V`（写入时的形状版本，当前 `embyMatchV = 2`）。

| 情况 | 行为 |
|---|---|
| 老版本写下的匹配（`V < 2`） | **按已知 TMDB id 重读一次**（`TMDBWork`），既精确又不耗搜索配额；`Manual` 原样保留 |
| 重读失败 | 老匹配**继续画**（它仍然是对的，只是知道得少），并记 `matchFailed` |
| 重读成功 | 覆盖并落盘，`V` 升到 2 |
| 换 Key / 取消匹配 | 清空匹配与 `matchFailed`，重新识别 |

`matchFailed` 现在对**刷新**也生效：一帧一帧重试会把提供方打爆，所以失败只记一次，等 key 变了或者人工点「搜索匹配」才再试（`TestAMatchThatCannotBeRefreshedIsNotAskedForEveryFrame`）。

体积：每部片 3–6 KB（20 位演员 + 12 条推荐），100 部约 0.5 MB，和 `settings.json` 放一起可接受。

---

## 8. 网络：名字服务被污染时怎么还能用

上一节记的「Go 不走系统代理」只是其中一半。真实现场是：**这台机器后来把系统代理关了**（`ProxyEnable=0`，7892 不再监听），于是：

```
dns  api.themoviedb.org → 108.160.163.102 / 69.171.242.11 / 154.83.15.20   （都不是 TMDB）
tcp  全部超时
dns  image.tmdb.org     → 143.244.50.209（偶然能通，纯属运气）
```

而 TMDB 自己的地址（`3.169.231.119` 等）**是通的**，`65.9.130.126` 也通 —— 也就是说坏的只有解析，不是路由。

**做法**（`internal/netproxy/dns.go`，`netproxy.FallbackDial`）：

1. 系统给的地址先试连，**2 秒**为限 —— 网络正常时这就是全部代价（0）
2. 连不上：并发问四个加密解析器（`doh.pub` / `dns.alidns.com` / `cloudflare-dns.com` / `dns.google`，**IP 直连 + SNI**，所以问它自己不需要能解析它），2 秒总预算
3. 各解析器给的地址可能不是同一个 CDN 边缘，**一起并发试连**，第一个连上的胜出
4. 胜出的地址记 12 小时，下次直接用；它失效了会重新走 2→3

安全：TLS 的 `ServerName` 仍然是域名，证书照常校验，所以坏答案顶多让连接失败，不能冒充站点。DoH 请求本身 `Proxy: nil`，避免「想绕开解析故障却卡在代理上」的死循环。

`meta`（调 API）与 `internal/emby`（拉 TMDB 图片走 `Client.Image`）现在**共用同一个拨号器**，否则会出现「文字有了、图全裂」。

实测（无代理、DNS 被污染）：

```
TestLiveThroughTheDialer      魔法秘境 5.43s / 20 演员 / 9 关键词 / PG / 12 推荐
                              第二次（搜索）0.18s
TestLiveImageThroughTheDialer 200 OK 113289 bytes 1.71s
```

冷启动那 5 秒里有 2 秒是「先给系统答案一次机会」，属于刻意留的保守时间；之后同一进程内都是毫秒级。

---

## 8.5 五层兜底（2026-12-08 补）

一层不够。这一轮把 TMDB 的失败面拆成五层，每层一条测试：

| 层 | 什么时候轮到它 | 做什么 | 边界 |
|---|---|---|---|
| 主机 | 连不上 / 5xx / 超时 | `[设置里的, api.themoviedb.org, api.tmdb.org]` | 404 不换主机 |
| 主机记忆 | 上一次成功过 | 记住 30 分钟，下次先打 | 过期就重走链 |
| 单主机超时 | — | 每主机 5 秒 | 不能拿整页预算等一个死地址 |
| 鉴权 | 401 / 403 | Bearer 与 query 两种都试 | 两种都被拒就收手 |
| 语言 | 条目回来了但**没有标题** | `zh-CN → zh-TW → en-US` | 404 是"没这部片"，不是"没翻译" |
| 请求形状 | 400 / 422 / 500 | 全量 append → lite → 不带 append | 只在这三种状态下退 |

实测的现场：`api.themoviedb.org` 被解析到 `108.160.163.102` 之类的地址（连不上），而 `api.tmdb.org` **是通的**。所以主机这一层现在比 DoH 那一层更常用，冷启动 5 秒（等死主机）+ 落 alt 主机，之后靠记忆走 0.3 秒。

`Client.TMDBHosts` 可以覆盖整条链 —— 测试必须用它，否则一次"拒绝"会被交给真站点，测试要跑几十秒。

## 9. 本轮新增测试

| 测试 | 断言 |
|---|---|
| `TestAMovieEntryIsReadWhole` | 一部片：标语/状态/预算/票房/合集/公司/国家/语言/分级/演员与角色/导演/编剧/预告片/关键词/又名/推荐/上映日 全部读对；`(voice)` 被去掉；公司去重 |
| `TestASeriesEntryUsesTheSeriesShapes` | 剧集走 `content_ratings`、`keywords.results`、`alternative_titles.results`、`networks`、`created_by`、`last_air_date` |
| `TestAnEmptyEntrySaysNothing` | 稀疏条目**不许编造**：空数组、空串、0 |
| `TestThePageDrawsWhatTMDBKnows` | 页面真的画出标语、导演、编剧、演员与角色、分级、关键词、详细信息网格的每一项、预告片、主演计数 |
| `TestAnOldMatchReadsItsEntryAgain` | v1 匹配按 id 重读，不发搜索，`Manual` 不被改；`Detail` 到位 |
| `TestAFreshMatchIsNotAskedForAgain` | 当前版本匹配一帧都不再请求 |
| `TestAMatchThatCannotBeRefreshedIsNotAskedForEveryFrame` | 刷新失败后不再每帧重试，老匹配继续画 |
| `TestACardNamesAnEpisodeByItsSeries` | **卡片标题是剧名**，副行只有 `S01E07`，不再拼集名 |
| `TestLiveThroughTheDialer`（`TMDB_KEY`） | 真 Key、真网络、无代理：整条条目 + 搜索 |
| `TestAnAddressThatWorksIsTakenAsItIs` / `TestAnIpLiteralIsDialledAsGiven` | 网络正常时拨号器一次解析都不发（不改变健康网络行为） |
| `TestTheResolverAnswersWhenTheNameServiceDoesNot` | 系统解析不了时加密解析器的答案被拨通 |
| `TestALearnedAddressIsAskedForAgainOnlyWhenItStops` | 学到的地址被复用，重复三次只问一次 |
| `TestAResolverThatAnswersNothingIsNotBelieved` | 解析器空手而归时失败，不空转 |
| `TestLiveImageThroughTheDialer`（`IMAGE_URL`） | 真图 200 / 113 KB |

---

## 10. 未包含

- **TMDB 的分集表不接**：TMDB 的集没有服务器 item id，点了也播不了；只用 `number_of_seasons/episodes` 做信息。选集仍走 `Shows/{id}/Episodes`
- **演职员「全部」页**：只画前 18 位，没有分页
- **预告片不内嵌**：交系统浏览器打开（站点为 YouTube，内嵌要 webview 或 YouTube 播放器）
- **推荐只做「库里找同名」**：没有 TMDB id → 库内 item 的映射表，因此库里叫别的名字的片找不到
- **豆瓣只补中文名与评分**，不做豆瓣 ↔ TMDB id 互查
- **预算/票房只有美元口径**，不做汇率
- **关键词不本地化**：TMDB 只给英文，原样显示
- **推荐没有相似度排序**：按 TMDB 给的顺序取前 12
- 卡片/书架仍不预识别（一屏 20 张卡就是 20 次请求）
