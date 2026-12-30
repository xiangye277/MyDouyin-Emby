# MyEmby 31 个内嵌模块核验清单（0.1.14 接线参考）

核验日期：2026-12-31（Asia/Shanghai）。本文件区分模块格式、已验证函数、真实公开元数据与个人媒体库命中。逐项结果见第3节。

**0.1.14 最终接入：** 热映与在播采用15号，周趋势采用05号，今日动漫采用22号日历精确限制动画类型和上海当日。按需平台片单用13号，缺少原生工作室关联时可从25号公司片单匹配。后两者只在点选时查询，不是启动时执行所有模块。类型、人物、公司优先使用当前启用库的实际关联数据；演员/导演按样本中关联作品数排序，而非全网人气。芒果、爱奇艺、腾讯、优酷有13号的独立网络筛选路径，不等于已运行18至21号的专用脚本。没有凭据时不保证平台或公司远程检索可用。

**无密钥补充：** 北京院线20个公开豆瓣ID、周榜20条、共享日历一次取得在播20条与当天动画5条（2026-12-31样本）。豆瓣仅在当前库电影提供一致的豆瓣ID时采用。上述数字不是个人库命中数量，无同名猜测。

## 1. 结论与核验边界

- 本地资产总数 **31**；现有注册表测试确认 **21 个明文可编译/可读取元数据的资产、10 个受保护资产**。
- 当前执行白名单为 **12 个模块、22 个元数据入口**。其余入口即使出现在原始清单中，也不等于允许执行。
- 原始交接索引把全部资产写成 `encrypted:false`，该字段不能用作安全或可执行性依据。运行时对受保护格式仅识别标识并停用；本轮没有打开、分析、解析或解密这 10 个文件的封装内容。
- 本地核验使用注册表、既有明文及离线测试；线上核验使用网站提供的公开导入地址，未读取私人账户、登录文件或私有网关，未执行任何新增网络脚本。
- **可执行、数据存在、语义正确、身份可靠、本库命中是五个不同结论。** Fixture 通过只能证明已审入口在模拟响应下能调用对应宿主 API 并返回数据，不能证明线上可达、实时覆盖率或标题匹配准确率。
- 只有经过可信入口/参数约束产生的已观测 provider 身份，才能按 `movie/tv + TMDB/IMDb` 精确匹配 Emby。外部数字 ID 不是 Emby item ID；`type:"tmdb"` 也不是身份证明。未命中应隐藏，不能回退到按片名搜首项并直接播放。

### 主要证据

- [原始31项索引](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules.json>)：名称、文件、声明函数、provider；索引的加密标记不可靠。
- [执行白名单与状态生成](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/registry.go#L64-L158>)：只开放经过审核的元数据函数，受保护模块不执行。
- [运行时说明](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/README.md#L16-L43>)：21/10、12/22、网络与资源预算。
- [既有离线测试](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/runtime_test.go#L29-L247>)：计数、真实已审函数、模拟 TMDB/Trakt/HTML/Jikan/AniList/JSON 输入。
- [网络策略](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/network.go#L20-L84>)：只放行明确公共元数据路径，媒体扩展名、私人 Trakt 路径、任意地址等被拒绝。

### 网站公开导入地址核验

[Rex 合集站](https://rex.778477.xyz/)公开的 `/api/modules/{id}/raw` 单项导入路由，按交接合集内31个ID逐项检查，**31/31 HTTP 200**：21 项为 JS descriptor；06/08/09/10/11/18/19/20/21/30 仍为 REXENC。原合集清单与已核验 URL 集合完全一致。此处只核验链接响应格式，不代表已在其他客户端安装或验收。

- 下表将这份快照以“公开导入200/JS”或“公开导入200/REXENC”并入状态栏。该状态只说明正式导入响应可取得，不说明响应内的所有功能能在 MyEmby 执行。
- 公开 descriptor 中，05 显示1.4.0、23显示1.0.9、24显示1.0.4、26/27/29显示1.0.5、28显示1.0.4；这些项的原本地索引版本留空，**留空不是版本不一致或可自动升级的证据**。04快照也未提供版本。
- 其余已有非空版本的 JS descriptor 与索引版本一致；这不等于逐字节源代码一致，本轮未做远端源码替换或执行。
- 官方复制订阅/导入链接可作为独立使用方式，但受保护格式不会因此在 MyEmby 解锁或自动获得执行许可。

## 2. 首页优先接线契约

以下“已允许”指当前本地执行策略，不等于每个参数分支都有独立 fixture。`page` 是分页参数，不应把同一结果换标题重复展示。十类首页的最终清单由主代理按用户要求确定；不得用同一 `popular` 查询换名凑齐类别。

| 目标含义 | 本地入口与参数 | 实际请求/数据含义 | 配置、身份与接线限制 |
|---|---|---|---|
| 正在热映的电影 | 15 / `loadUpcoming({category:"movie_now_playing",page:1})` | TMDB `/movie/now_playing`；模块硬编码 `region:"US"` | 需要宿主 TMDB 访问能力。可按真实电影 TMDB ID 回库。不能称“中国院线热映”；若要区域可配置，应另加明确参数与 fixture。 |
| 正在播出的剧集 | 15 / `loadUpcoming({category:"tv_on_the_air",page:1})` | TMDB `/tv/on_the_air` | 返回系列，不是当前一集的播放地址或精确更新时间；不能替代 Emby 媒体库上架状态。 |
| 今日播出的剧集 | 15 / `loadUpcoming({category:"tv_airing_today",page:1})` | TMDB `/tv/airing_today` | 原模块文案写“今日首播”，但 endpoint 不是首播专用；首页应写“今日播出/更新”。不能把 `first_air_date` 当作最新一集日期。 |
| 本周电影/剧集趋势 | 05 / `routeTrendsHub({hub_source:"imdb",imdb_sort:"trending_week",mediaType:"movie"或"tv"或"all",page:1})` | **实际是 TMDB** `/trending/{mediaType}/week`，不是 IMDb 榜单 | 入口已允许，但现有 fixture 的成功分支主要是 Trakt/RT；本周分支是本轮静态契约核实，新增首页前应补周窗口断言。模块最后输出 identity-only，见下文。必须如实标 TMDB 周趋势，不能写 IMDb 权威榜。 |
| Trakt 实时趋势 | 05 / `routeTrendsHub({hub_source:"trakt",trakt_sort:"trending",traktType:"movies"或"shows"或"all",page:1})` | `/movies/trending` 或 `/shows/trending`，原生 `ids.tmdb` 再取 TMDB 资料 | 需要 Trakt Client ID（模块有内置默认值，可显式提供）及 TMDB callback。原始 provider crosswalk 可用；它是实时 trending，**不是本周 watched 榜**。不在文档复述任何 key 值。 |
| 今日国漫（维护者日历） | 04 / `loadTmdbItems({sort_by:"今天播出的国漫"})` | 维护者 Gist 的 `guoman_today.json`，再取 TMDB 详情 | 该分支有 fixture；需公共 JSON 与 TMDB。可候选参考，但需保留原 JSON 明确 `tmdb_id` 和类型的证据，不能仅信任其任意 `id`。不是 Bangumi 官方实时日历。 |
| 今日番剧（维护者日历） | 04 / `loadTmdbItems({sort_by:"今天播出的番剧"})` | COS 维护数据 `fetchDefaultData`，**不是**上一行 Gist 路径 | 本分支没有单独成功 fixture。不能凭国漫分支成功宣称番剧分支也已在线可用。需另补 schema、日期与身份验证。 |
| 今日动漫（Bangumi 官方日历候选） | 03 声明 `loadBangumiCalendar({sort_by:"today",page:1})`、`fetchDailyCalendarApi({filterType:"today"})`；22 也声明 `loadBangumiCalendar({sort_by:"today"})` | `api.bgm.tv/calendar` 后存在标题→TMDB 搜索映射 | **这些入口当前不在执行白名单。** 不能直接启用或把搜索命中的 TMDB ID 当精确 crosswalk；若采用独立已审公开适配器，应保留 Bangumi 原身份并单独验证回库映射。 |
| 热门人物 | 当前22个允许入口中**没有对应函数** | 当前没有已审 `/person/popular` recipe | Rex 的 TMDB path 白名单也未含 `person/`。需要新增独立 provider/DTO/fixture；人物 ID 不能传入电影/剧集 matcher。不能凭“31个资产”宣称已具备。 |
| 平台剧集/动漫/综艺 | 13 / `loadPlatformList({sort_by:"netflix",mediaType:"tv"或"anime"或"variety",sortBy:"hot"或"new"或"top",page:1})` | `/discover/tv` + network 映射；`tv` 排除动画/真人秀/脱口秀，`anime` 取 genre 16，`variety` 取 10764/10767 | TMDB 配置；按真实 TV ID 回库。平台 network 表示制作/播出网络关系，不等于当前地区可订阅观看。 |
| 平台电影 | 13 / `loadPlatformList({sort_by:"netflix",mediaType:"movie",sortBy:"hot",page:1})` | `/discover/movie` + `with_watch_providers` + 平台预置 `watch_region` | 和上一行 network 语义不同；例如 Netflix 使用 US/provider 8。无电影 provider 的频道会返回 text“无电影分类”，应作为空态，不是推荐卡。 |
| 指定播出网络的剧集 | 25 / `tmdbDiscoverByNetwork({with_networks:"213",air_status:"released",sort_by:"popularity.desc",page:1,language:"zh-CN"})` | `/discover/tv` + `with_networks`；`released` 仅约束系列 `first_air_date` | 已允许，network ID 必须来自已知映射/用户明确选择；不是列出“平台实体”的 API，也不是正在播出专用条件。 |
| 指定制作公司的电影 | 25 / `tmdbCompanies({with_companies:"1",air_status:"released",sort_by:"popularity.desc",page:1,language:"zh-CN"})` | `/discover/movie` + `with_companies`；`released` 约束 `primary_release_date` | 已允许，真实 movie ID 可回库。返回的是公司的电影，不是公司实体列表；不传公司时变成泛 discover，不能仍冠公司名。 |

### 重要输出形状差异

1. 14、15、13 等返回常规媒体卡，包含 ID/type/title、poster/backdrop 等字段，但本库融合最终应使用匹配到的 **Emby 原生卡片**，不能覆盖其标题、路由或播放身份。
2. 05 最后对 `routeTrendsHub` 等包装了 `identityRoute`，通常只返回 `{id:"movie.101",type:"tmdb"}` 或 `tv.101`，没有标题或独立 `mediaType`；不能直接使用要求非空 title 的14/15解析器。证据：[05 identityRoute](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/05_MakkaPakka-ALL.js#L1292-L1316>)。
3. 07 `loadDouban` 也投影为同类 identity-only 结果，源是维护者 JSON，不是当场直连豆瓣网页。证据：[07 投影和入口](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/07_makkapakka_hub_list_2.0.js#L588-L665>)。
4. “identity-only 格式正确”不保证身份来源正确：必须区分官方 TMDB ID、Trakt 明确 crosswalk、维护者提供的映射，以及标题搜索推测。

## 3. 31 项逐个盘点

标记：**A** = 至少一个当前允许且已有离线 fixture 的元数据入口；**D** = 明文资产存在，但当前没有允许入口；**P** = 既有注册分类中的受保护资产，本轮不读封装内容、不分析内部函数。表中的“声明”来自原始索引，不是执行许可。

回库评价：**直接候选**仍需校验类型/ID并命中当前账户启用库；**条件候选**需审查具体分支和身份证据；**否**不得进入默认精确回库链路。下表并未改变生产执行白名单。

| # / 资产 | 当前状态与有效入口（含主代理公开快照） | 配置/数据依赖 | 候选真实含义 | 能否精确回库、限制或不适用原因 |
|---|---|---|---|---|
| 01 [弹幕](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/01_rex.danmu.makka.js>) | D；公开导入200/JS；无允许入口。声明 `searchDanmu/getDetailById/getCommentsById/getCommentsWithSegmentTime` | 索引为弹幕/dandanplay；本轮未执行、未解析脚本实现 | 弹幕搜索、详情、评论或分段评论 | 否。不是电影/剧集推荐候选源，不能因为有搜索就映射成 Emby 播放项。 |
| 02 [Trakt追剧日历](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/02_trakt.js>) | D；公开导入200/JS；声明 `loadTraktProfile`，未允许 | Trakt 用户/个人列表、Client ID、TMDB；索引存在 `/users/...` 路径 | 用户观看、收藏或列表资料，不是无需用户信息的公共榜单 | 否。私人账号历史不在元数据执行策略内；不可拿它代替公共本周趋势。 |
| 03 [二次元全境聚合](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/03_anime.js>) | A（公开导入200/JS）：`loadTmdbAnimeRanking/loadAniListRanking/loadMalRanking`。其余 Bangumi/B站/日历入口未允许 | TMDB；AniList GraphQL 或 Jikan；后两支仍依赖 TMDB 搜索 | TMDB 日语动画 TV discover，或外部动漫榜单再标题搜索映射 | TMDB discover 分支为直接候选；AniList/Jikan 分支是条件/不宜自动回库候选，名称搜索不是可信 crosswalk。不是“今日动漫”的现成已验证入口。 |
| 04 [追剧日历](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/04_zjrllogvar.js>) | A（公开导入200/JS）：`loadTmdbItems/loadWeekTmdbItems` | 维护者 Gist/COS JSON + TMDB | 今天/明天播出清单、星期清单及维护榜单 | 条件候选。只采用有明确类型与 provider 映射证明的记录；代码接受 `id ?? tmdb_id`，不能把任意源 `id` 当 TMDB。日期由维护源决定，需检查时效。 |
| 05 [玛卡巴卡聚合](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/05_MakkaPakka-ALL.js>) | A（公开导入200/JS）：仅 `routeTrendsHub`；另6声明入口未允许 | TMDB；Trakt Client ID；RT/豆瓣公共页面或接口 | 名为“imdb”的分支实际 TMDB 趋势/高分；Trakt 是原生趋势；RT/豆瓣存在名称映射 | 按分支判定：TMDB原生与Trakt已观测crosswalk可作直接候选；RT/豆瓣标题映射不得自动回库。输出被包装成 identity-only。 |
| 06 [流媒体独家原创](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/06_lmtdjycRex.js>) | P；公开导入200/REXENC；无有效入口；保护拒绝路径已有历史测试 | 未核实；仅索引提示TMDB | 名称不能证明内容或参数 | 否。需要授权可运行明文版本；不猜内部 contract。 |
| 07 [平台剧场](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/07_makkapakka_hub_list_2.0.js>) | A（公开导入200/JS）：仅 `loadDouban`；其他11声明入口未允许 | 维护者 GitHub `douban-hot.json`；`channel/sort_type/page` | 发布者整理的影剧榜单，可按热度/评分/更新排序 | 条件候选。返回显式 typed identity，但需接受维护源的映射来源/时效约束；不是实时直连豆瓣，也不是所有平台接口都已启用。 |
| 08 [骨朵热度榜](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/08_gdrdbRex.js>) | P；公开导入200/REXENC；无有效入口 | 未核实；索引provider为unclassified | 仅登记名 | 否。未读取封装，不知道函数/参数/身份语义。 |
| 09 [极速弹幕](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/09_jsdmRex.js>) | P；公开导入200/REXENC；无有效入口 | 未核实；索引danmu | 仅登记为弹幕资产 | 否。保护资产且不是已验证媒体推荐源。 |
| 10 [影迷宝藏](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/10_ymbzRex.js>) | P；公开导入200/REXENC；无有效入口 | 未核实；索引TMDB | 仅登记名 | 否。不能从provider标签推断真实返回ID。 |
| 11 [欧美风向标](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/11_westRex.js>) | P；公开导入200/REXENC；无有效入口 | 未核实；索引TMDB | 仅登记名 | 否。不能替代已审趋势recipe。 |
| 12 [全球影视专区](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/12_qqyszq.js>) | A（公开导入200/JS）：`loadGlobalList/loadGenreRank` | TMDB；地区、mediaType、genre、sort参数 | 按制作国/原语言/类型筛选的 discover、热门/新片/高分 | 直接候选。需要分别校验 movie/tv；地区筛选不是该地区播放平台可用性，也不是院线日榜。 |
| 13 [影视聚合ALL IN ONE](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/13_ALLINONE.js>) | A（公开导入200/JS）：`loadPlatformList` | TMDB + 固定platform→network/provider/region映射 | TV按network、电影按watch provider；热门/最新/高分 | 直接候选。不可混淆network与watch-provider；平台无movie provider时返回文本空态。参数须枚举校验，避免未知platform访问空配置。 |
| 14 [全能电影榜](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/14_全能电影榜.js>) | A（公开导入200/JS）：`loadGeneralMovies/loadYearlyBestMovies/loadGenreMovies` | TMDB | popular、top_rated、revenue排序、关键词818候选、年度高分、类型热度 | 直接候选。`popular`不是本周trending；`oscar`只是关键词+票数阈值筛选，不是完整官方获奖名录。年度默认2024，不能不传参数就称“今年”。 |
| 15 [即将上映与热映榜](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/15_即映_热映.js>) | A（公开导入200/JS）：`loadUpcoming` | TMDB；category四选一；固定US region | upcoming/now_playing/on_the_air/airing_today | 直接候选。类别切换真实endpoint；注意地区和首播/播出语义，文字错误卡不能进片单。 |
| 16 [今天看什么](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/16_今天看什么.js>) | A（公开导入200/JS）：仅 `loadHistoryToday`；`loadRecommendations/loadRandomMix` 未允许 | 已允许分支只需TMDB；另两支可能取Trakt个人历史 | “那年今日”抽样14个历史年份的同月同日上映电影 | 直接候选，但不是穷尽历史全集、今日热映或个性化推荐。约14次discover请求且分批；不能放入每帧热路径。 |
| 17 [全球综艺追更热度榜](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/17_variety_hub_ultimate_v4_fix.js>) | A（公开导入200/JS）：`loadVarietyUltimate` | TMDB discover +逐作品TV详情；`listType/region/days/page` | 综艺/脱口秀类型热度，或未来7/14/30天排期候选 | 直接候选。`hot`已有fixture；`calendar`需有真实next/last episode日期，不能用首播回退日期伪造新集。多次详情请求要预算。 |
| 18 [芒果TV](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/18_mgtv.js>) | P；公开导入200/REXENC；无有效入口 | 未核实；索引mgtv | 仅登记名 | 否。不得用名字推断热门/日历/API能力。 |
| 19 [爱奇艺](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/19_爱奇艺>) | P；公开导入200/REXENC；无有效入口 | 未核实；索引iqiyi | 仅登记名 | 否。保护边界保持不变。 |
| 20 [腾讯视频](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/20_腾讯视频>) | P；公开导入200/REXENC；无有效入口 | 未核实；索引tencent-video | 仅登记名 | 否。保护边界保持不变。 |
| 21 [优酷](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/21_优酷>) | P；公开导入200/REXENC；无有效入口 | 未核实；索引youku | 仅登记名 | 否。保护边界保持不变。 |
| 22 [全球追剧时刻表](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/22_drama.js>) | A（公开导入200/JS）：`loadTvCalendar/loadVarietyCalendar`；Bangumi入口未允许 | TMDB；综艺today分支先Trakt公开calendar，再fallback TMDB | TV `air_date`今日更新或`first_air_date`未来首播；综艺按日历/趋势 | 直接或条件候选：TMDB原生/Trakt显式show.ids.tmdb可用；需保留来源/日期，fallback不能把热度当精确播出日。请求带Asia/Shanghai，但日期计算仍需明确时区。 |
| 23 [zyplay](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/23_zyplay.js>) | D；公开导入200/JS；声明 `loadList/loadResource/search`，均未允许 | 索引第三方VOD/资源站；本轮未读执行实现 | 资源列表/搜索/解析类，不是已审公共推荐recipe | 否。禁止用资源站解析结果替代 Emby 播放；未验证身份、合法可用性与元数据范围。 |
| 24 [MkAnime](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/24_MkAnime.js>) | D；公开导入200/JS；声明 `loadList/loadResource/search`，均未允许 | 索引动漫站点/解析服务；本轮未分析解析实现 | 资源服务入口，不是已允许今日动漫榜 | 否。声明TMDB provider不足以证明回库身份；不运行播放解析、未审代码。 |
| 25 [影视榜单](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/25_media_lists.js>) | A（公开导入200/JS）：`tmdbTopRated/tmdbDiscoverByNetwork/tmdbCompanies/tmdbUpcomingMovies`；其余14声明入口未允许 | 已允许分支TMDB；其余声明涉IMDb/豆瓣/Bangumi/维护JSON | 高分、网络剧集、制作公司电影、未来上映discover | 已允许4支为直接候选。公司/网络入口返回作品，不是公司/平台实体；`loadTodayHot*`虽然是明文声明，当前也未允许。 |
| 26 [mkgz360_tmdb](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/26_mkgz360_tmdb.js>) | D；公开导入200/JS；声明 `loadList/loadResource/search`，均未允许 | 索引第三方资源站；未执行实现 | 资源列表/解析 | 否。不能把模块名中的tmdb当可信身份，禁止未知解析。 |
| 27 [wsyzy_tmdb](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/27_wsyzy_tmdb.js>) | D；公开导入200/JS；声明 `loadList/loadResource/search`，均未允许 | 索引第三方VOD接口；未执行实现 | 资源列表/解析 | 否。不是已审核的本库推荐数据源。 |
| 28 [zhenxiang_tmdb](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/28_zhenxiang_tmdb.js>) | D；公开导入200/JS；声明 `loadList/loadResource/search`，均未允许 | 索引聚合多站点/VOD；未分析其解析实现 | 第三方资源聚合 | 否。provider标签多不等于全部平台在线可用；不能绕过元数据执行边界。 |
| 29 [shortdrama](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/29_shortdrama.js>) | D；公开导入200/JS；声明 `loadRankings/loadStudios/loadGenres/loadResource/search`，均未允许 | 索引freedramareels；未执行实现 | 第三方短剧、厂牌、分类或资源入口 | 否。`loadStudios`不是TMDB制作公司contract，不能用于首页公司分类冒名接线。 |
| 30 [国内弹幕](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/30_rex.danmu.makka.direct.js>) | P；公开导入200/REXENC；无有效入口 | 未核实；索引danmu | 仅登记名 | 否。不读保护封装、不猜弹幕或播放能力。 |
| 31 [无名小站](<C:/Users/Administrator/Documents/deepseek-harness/default-workspace/MyDouyin-Emby-wip-myemby-rex-20261229/internal/rex/embedded/modules/31_wmxz.makka.js>) | D；公开导入200/JS；声明 `checkStatus/loadList/loadResource/search`，均未允许 | 索引第三方服务；未执行状态检查或解析 | 站点状态/资源服务 | 否。`checkStatus`存在不等于服务已验证可用；不访问网关、不把资源ID作为本库ID。 |

计数复核：A = 12，D = 9，P = 10；A 类允许入口数 = 3+2+1+1+2+1+3+1+1+1+2+4 = **22**。

## 4. 语义与信任不能被模块标签替代

### 应优先采用的既有候选

- 15 的明确类别：热映、即将上映、正在播出、今日播出；须展示正确地区/日期含义。
- 05 的 TMDB 周趋势分支：应使用真实 provider 名，且为该分支单独加窗口与类型断言。
- 13、25 的 network/provider/company 筛选：映射ID固定、参数可审计，可回库的是作品而非平台/公司本身。
- 14、12 的高分、类型、地区筛选：不是周趋势或实时更新日历，标题必须对应查询。

### 不能直接充当“精确回库”证据

- 03 的 AniList/Jikan→TMDB 标题搜索；05 的 RT/豆瓣名称映射；03/22 未允许的 Bangumi标题映射。
- 04/07 的第三方维护JSON若只有含糊 `id` 或没有类型；返回一个存在的 TMDB ID 不能反证映射正确。
- 所有 `text` 错误/空态记录、人物/公司/平台实体ID、资源解析ID、无provider说明的数字ID。
- 模块内置日期和评分装饰、固定类型标签、注释中的“官方”“实时”等宣传语。

### 当线上失败或未命中时

应分别展示/记录：未配置、请求失败/超时、schema不符、空结果、身份不可信、本库未命中。不能把某源失败后的另一源热门榜仍标成原来的“正在播出/高分/本周趋势”，也不能借外部海报和片名制造本库已存在的假象。

## 5. 配置与执行预算

- Rex runtime 自身不读取 TMDB key：宿主注入 `TMDBGet`。未配置和线上故障必须保持可诊断，不能在本轮读取用户 secrets 来“测试”。
- Trakt公共分支使用 Client ID；个人用户历史入口不开放。文档不保存任何真实或内置 key 字符串。
- HTTP host/path allowlist只表示允许访问的公共元数据范围，不代表所有引用该host的函数已经审核。当前TMDB path allowlist没有 `person/`。
- 默认上限包括4个JS调用、每调用4个宿主并发请求、64个请求、16 MiB总响应、4 MiB单响应、256 KiB输入、2 MiB输出、64 MiB JS heap、单请求12秒、单调用30秒。多详情/历史跨年模块不能放在主线程或每帧触发。
- 首页融合应使用固定、已审 recipe（文件+函数+参数+来源+身份形状），而不是“任意模块返回type=tmdb就准入”。私有本库卡片不进入公共发现磁盘缓存；账户/启用库变化须清除旧匹配。

## 6. 本轮离线验证结果

执行的既有测试均使用本地/注入的模拟响应，没有真实外网或媒体请求：

```powershell
go test -short ./internal/rex -run '^(TestEmbeddedRegistryAll31|TestRuntimeRealTMDBModules|TestRuntimeRealTraktAndHTML|TestRuntimeJikanQueryParameters|TestRuntimeOtherMetadataModules|TestMetadataNetworkPolicy)$' -count=1 -v
```

**结果：PASS，douyin/internal/rex，0.251s。**

- `TestEmbeddedRegistryAll31`：31资产、21明文编译及metadata检查、10受保护停用、12模块22函数，registry输出不泄漏源码/封装。
- `TestRuntimeRealTMDBModules`：16个已审TMDB入口fixture，断言宿主调用及非空媒体结果。
- `TestRuntimeRealTraktAndHTML`：同一05入口的Trakt/RT模拟分支，断言typed identity-only输出。
- `TestRuntimeJikanQueryParameters`：03 Jikan分支传入page=3与filter=airing，并模拟TMDB搜索；**不证明搜索身份唯一**。
- `TestRuntimeOtherMetadataModules`：AniList、04国漫/周历JSON、07维护JSON共4个fixture。
- `TestMetadataNetworkPolicy`：禁止非公共地址、私人路径、媒体URL和不允许方法等。

原模块运行时没有扩大执行白名单。新首页另有应用层回归，捕获15号CN热映与在播参数、05周窗口及纯身份输出、22号当日动画的日期过滤、13号四个国内平台和25号指定公司请求。原有22个入口通过不表示每个枚举和所有在线服务都已验收。

## 7. 下一步验收建议

1. 每个首页栏目固定真实recipe，测试捕获endpoint、关键query与provider类型，不能只断言“返回非空”。
2. 热映断言region；正在播出/今日播出区分系列首播与单集更新；周趋势断言`week`，并排除person。
3. 今日动漫先选明确定义的源，保留日期/星期/时区；无可靠TMDB crosswalk时保持外部身份或不进入本库融合。
4. 平台TV network、电影watch provider、制作公司作品分开建模；人物/公司/平台实体使用独立DTO和动作，不走媒体播放路由。
5. 精确回库仅允许movie/tv+已证provider ID，测试同数字不同类型、错crosswalk、无命中、多库、账户切换与启用库revision变化。
6. 对保护/未审核资产保持显式不可执行；用户提供授权明文后另行审查，不尝试分析保护封装。
7. 公开服务会随网络与时间变化，用户库实际覆盖率需在已授权的本地环境确认。
