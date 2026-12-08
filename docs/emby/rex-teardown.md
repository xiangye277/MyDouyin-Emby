# Rex 1.0.0 二次深挖

对象：`C:\Users\Administrator\Documents\Downloads\Rex_1.0.0_1795305395-signed`
版式：iOS IPA，`Payload/Rex.app`，主二进制 81 MB（Swift），模块 29 个。
方法：四个 JS 模块逐行读完；32 个 `.strings` 全量解析；二进制符号表按 Swift 命名解包；
所有对外数据源在构建机实测（2026-12-07）。

本文只记挖到什么，不含实施。实施计划见 `plan.md`。

---

## 一、数据源：能用的、不能用的

### 1. 豆瓣电影（新发现，可用）

```
https://assets.rexnow.tv/scripts/datas/rex/douban/latest_trending.json   200 / 31 219 B / 20 条
https://assets.rexnow.tv/scripts/datas/rex/douban/latest_latest.json     200 / 30 638 B / 20 条
回退：/douban/douban_<cat>_enriched_<YYYYMMDD>.json   （最近 7 天逐日）
```

条目字段（实测）：

```
id(豆瓣) title year rating rating_count genres[] countries[] directors[] actors[]
poster_url playable is_new is_tv languages[] aka[]
tmdb_info{ id, title, original_title, description, releaseDate, backdropPath,
           posterPath, rating, mediaType, genreTitle, popularity, voteCount,
           adult, originalLanguage }
```

要点：

- **20 条全部带 TMDB id**，可直接换 `image.tmdb.org` 海报，也可以拿 id 去 Emby 里对片子。
- `rating` 是**豆瓣分**，`rating_count` 是豆瓣评价人数（实测 95 776），比 TMDB 的 voteCount 有用得多。
- `countries` 是中文（`中国大陆`、`中国大陆 中国香港`），`genres` 是中文（`剧情`、`喜剧`）。
- 实测 20 条里 7–9 条是**中国大陆**片。
- **全是电影**：`is_tv` 全 false，Rex 的 `formatDoubanMovies` 也把 tv 直接丢掉了。

### 2. 地区剧集 / 综艺（新发现，可用，最贴合本项目）

```
manifest  https://assets.rexnow.tv/scripts/datas/rex/regional-tv/latest.json   200 / 1 781 B
条目      .../regional-tv/20261207/<region>_<category>.json
回退      manifest 的 date + 最近 7 天逐日尝试
```

manifest 实测（`schemaVersion 1`，`window 2026-11-07 → 2026-12-07`，`fallbackRegion western`）：

| 地区 id | 剧集 | 综艺 |
|---|---|---|
| chinese 中文 | 40 | 40 |
| western 欧美 | 40 | 40 |
| british 英剧 | 10 | 40 |
| taiwan 台剧 | 7 | 40 |
| hong_kong 港剧 | **0** | 40 |
| japanese 日文 | 20 | 35 |
| korean 韩文 | 37 | 40 |
| thai 泰文 | 15 | 40 |

（16 个组合全部实测，只有 `hong_kong_series` 为空，Rex 的 JS 会回退到欧美。）

条目比 bangumi 那套更全：

```
id type title originalTitle description releaseDate backdropPath posterPath
rating mediaType genreTitle genreItems[{id,title}] language originCountries[]
popularity voteCount isNew
```

`genreItems` 带中文名；`isNew` 标新片；`language`/`originCountries` 可用于按语言挑 logo。

**这套东西与本项目的 18 个媒体库一一对应**（国产剧 / 港台剧 / 日韩剧 / 欧美剧 / 综艺 / 动漫）。

### 3. 动漫（已有）

`https://assets.rexnow.tv/scripts/datas/rex/anime/latest.json` 等 7 个 feed，已接入 `internal/rex`。

### 4. AI 搜索（不可用）

```
POST https://api.rexnow.tv/api/discovery/ai-search/search
     {query, userId, language}  →  403 Forbidden
```

按 `userId` 限流、识别 Pro。没有 Rex 账号拿不到。**结论：不接。**

### 5. 弹弹play 官方 API（不可用），但自建兼容服可用

```
GET  https://api.dandanplay.net/api/v2/search/episodes?anime=…   → 403 Forbidden
```

官方已要求 `X-AppId` / `X-AppSecret`（JS 里这两行是注释掉的）。
但**自建 danmu_api 完全够用**——用本项目现成的两台实测：

```
GET https://dm.jayking.cc.cd/654321/api/v2/search/anime?keyword=…   → 200 / 12 条
    返回 { errorCode, success, errorMessage, animes[], tmdbSeasonBoundaries }
POST https://…/api/v2/match  {fileName:"庆余年 S02E03", matchMode:"fileNameOnly"}
    → 200 isMatched=true  animeTitle="庆余年第二季(2024)【电视剧】from tencent"
                          episodeTitle="【qq】 庆余年第二季 第3集 王启年投诚…"
```

国产剧、日番、电影三类都能命中。**多返回一个 `tmdbSeasonBoundaries`（季边界），Rex 没用，我们可以用。**

---

## 二、弹幕：Rex 的匹配算法（可整段移植）

`danmu.js` 的调用链，按优先级：

1. **构造规范文件名**，喂 `POST /api/v2/match`：

   ```js
   cleanAnimeTitle(seriesName||title)                      // 去括号内容、压空白
     .replace(/第[一二三…\d]+[季部]$/, "")                  // 去掉「第N季」
   → `${title} S${season:2}E${episode:2}`                   // "庆余年 S02E03"
   body: { fileName, fileHash:null, fileSize:0, videoDuration:0, matchMode:"fileNameOnly" }
   ```

   命中即得 `animeId` + `episodeId`，无需再搜。

2. **回退** `GET /api/v2/search/episodes?anime=<剧名>` → 从返回的 animes 里按**季号**选：
   `extractSeasonNumber()` 支持 `第N季`（含中文数字）、`S02`、`Season 2`、结尾裸数字。

3. **再回退** `GET /api/v2/search/anime?keyword=` → `GET /api/v2/bangumi/{id}` 取集列表。

4. **取弹幕**：

   ```
   GET /api/v2/comment/{episodeId}?async=1&withRelated=true&chConvert=1
   ```

   `chConvert=1` = **转简体**。`withRelated=true` = 带上关联剧集的弹幕。

5. **多源**：`globalParams.server` 支持多行，格式 `标题，服务器` 或纯网址；并发 5 个一批；
   按 server 去重；选中项把 `{title,server}` 编码进 id，用 `__REX_DANMU_SERVER__` 分隔，
   回放时能知道这条弹幕来自哪台服务器。

### 与本项目现状的差距（`internal/danmu` + `emby_danmaku.go`）

| 项 | Rex | MyEmby 现在 |
|---|---|---|
| match 请求体 | `fileName + matchMode:"fileNameOnly" + fileHash/fileSize/videoDuration` | 只有 `{fileName}` |
| 文件名 | 规范化为 `标题 SxxExx` | 直接用媒体源显示名（`… .2026 - 25.4G`） |
| 季号提取 | 三条正则，支持中文数字 | 无（只用服务器的季号） |
| `search/episodes` 回退 | 有 | 无 |
| 简体化 | `chConvert=1` | **无**（繁体弹幕原样显示） |
| `tmdbSeasonBoundaries` | 未使用 | 未使用 |

---

## 三、首页：Rex 与 MyEmby 最大的架构差

Rex 的首页不是一个固定页面，是**一份可编辑的 widget 文档**：

```
首页 = 分组[] → widget[]
widget = { 样式, 数据源, 参数, 标题, 副标题, 图标, 底部短句 }
```

**样式**（`Board*Cell` 16 个类型 + `homeEditor.copy.*` 的选项）：

- 焦点推荐 - 横幅（`BoardBannerCell`，含轮播：开启轮播图 / 轮播内容 / 选择轮播数据）
- 内容封面 - 小 / 中 / 宽（`BoardCoverCell`）
- 列表预览 - 小 / 中 / 大 / 宽 / 超大 / 全宽（`BoardCompactListCell` / `BoardListFeatureCell`）
- 海报墙 - 双排（`BoardPosterWallCell`）
- 海报拼贴 - 超大（`BoardStack4x4Cell` / `BoardStackGridCell` / `BoardStackSquareCell` / `BoardStackWideCell`）
- 排行榜 - 紧凑（`BoardListRankCell`）
- 观看进度 - 全宽（`BoardWatchProgressCell`）
- 热门人物 - 横向（`BoardPersonCell`）

**数据源**：模块（订阅的 JS）/ 资源库 / 网盘 / 我的列表（片单）/ 观看历史

**每条还能**：上移 / 下移 / 移到顶部 / 移到底部、组内拖拽（`ShelfDragSession` + `BoardHoverInsertPlaceholderView`）、
隐藏此分组、隐藏来源、分设备显示（`keep at least one display device type`）、
换模板（`ShelfTemplatePickerViewController`）、导出一个 `.rex.home` 文件、按密码同步。

**其它支持**：`BoardMissingArtworkView` / `BoardRedactedBar` / `BoardLoadingCell`（三档骨架屏）、
`BoardSectionEditChromeView`（编辑态外框）、`ShelfPullRefreshView`（下拉刷新）、
`ShelfSourceIconView`（来源角标）、`BoardWidgetBackgroundView`（每块自己的背景）。

MyEmby 现在：`embyHomeView` 里写死四个书架 + 幻灯片。

---

## 四、详情页：81 个组件，逐块对照

`RexDetails` 模块（按页面自上而下）：

| Rex 组件 | 作用 | MyEmby |
|---|---|---|
| `MediaDetailsHeaderView` / `HeaderIdentityView` | 顶部身份区（logo/标题/评分） | 有（hero + logo） |
| `MediaDetailsHeroCell` | 大图 | 有 |
| `MediaDetailsSeasonBar` / `EpisodesView` / `EpisodeItemView` | 季条 + 集列表 | 有 |
| `MediaDetailsEpisodeItemView`（`details.copy.episode2` = `第 %lld 集，%@`） | 集名与集数合并 | 刚做 |
| `MediaDetailsStreamInfoCardView`（位深/色彩范围/动态范围/编码/声道/声道布局） | 技术卡 | 刚做（媒体信息） |
| `MediaDetailsResourceSectionView` / `ResourceCardView` / `ResourcePickerViewController` / `ResourceFilterMenusView` / `ResourceTagView` | 多版本资源 + 筛选 + 排序（**独立 VC，不是页面里一块**） | 刚做（列表） |
| `MediaDetailsFileInfoView` / `FileListItemView` | 文件与文件列表 | 部分 |
| `MediaDetailsCategorySectionView` / `CategoryChip` | 类型 | 有 |
| `MediaDetailsPersonCardView` | 演职员 | 有 |
| `MediaDetailsRelatedView` / `RelatedItemView` | 相关 | 有（相似） |
| **`MediaDetailsStillSectionView` / `StillCardView` / `StillBrowserPresenter`** | **剧照** | **无** |
| **`MediaDetailsTrailerSectionView` / `TrailerCardView` / `MediaTrailerPlayerViewController`** | **预告与特辑** | **无** |
| **`MediaDetailsChapterCardView`**（`章节: `） | **章节** | **无** |
| `MediaDetailsParentsGuideView` / `ParentsGuideCardView`（5 个维度投票） | 家长指南 | 无（服务器无数据） |
| `MediaDetailsStudioView` | 出品方 | 部分 |
| **`WatchlistTicketView` / `TicketPresenter`**（票根样式） | **待看** | **无** |
| **`MediaFollowShowProgressViewController`** | **追剧进度** | **无** |
| `MediaRecognitionEditorViewController` / `SeasonViewController` | 手动纠正匹配 | 无 |
| `MediaBindBrowserViewController` / `BoundFoldersViewController` | 绑定目录 | 无（N/A） |
| `OfflineDownload*` 8 个 | 下载 | 无 |
| `MediaDetailsDescriptionSheet` | 长简介单独面板 | 部分 |
| `MediaDetailsThemeBox` / `TintCache` | **从海报取主色**给页面做主题 | 无 |
| `MediaDetailsJumpPageView` | 跳到某集 | 无 |

---

## 五、播放器：303 条词条里的 11 组能力

| 组 | 条目数 | 具体能力 |
|---|---|---|
| `player.skip_segments` / `skip_policy` | 23 | **片头 / 片尾 / 中间片段**，每类可设 自动 / 手动 / 关闭 / 跟随默认；**手动打点**（把当前时间标为片头结束 / 片尾开始 / 片段开始结束）；片段列表 + 跳转 + 重置为当前时间 |
| `player.subtitle` / `settings` | 89 | 主字幕 + **副字幕**（双语）、内封 / 外挂 / 导入、字体 / 字号 / 颜色 / 描边色 / 描边大小 / 阴影色 / 阴影位置 / 阴影大小 / 背景色 / 不透明度 / 垂直偏移 / 行间距 / 亮度 / 延迟；**内封字幕样式优先**；**翻译**（目标语言 + 原文+翻译 / 仅翻译 / 翻译+原文，按 tokens 计量） |
| `player.danmu` | 37 | 显示开关、行数、行间距、基础速度、延迟、**固定弹幕转滚动**、按类型开关（滚动 / 顶部 / 底部 / 普通）、**过滤关键词**（增删改）、导入弹幕、搜索弹幕、换源 |
| `player.forward` | 45 | 音轨 / 字幕 / 画质 / 画面比例 / 填充模式 / 音频延迟 / **AI 字幕** / 统计 / 更多 |
| `player.resource` / `picker` | 9 | **播放线路（服务器线路）与播放源（同片不同文件）是两个概念**：线路切换失败继续用当前线路并提示；播放源是 `播放资源:` 面板 |
| `player.disc` | 2 | **原盘版本切换**（BDMV 多版本） |
| `player.external` | 15 | **DLNA 投屏**：设备列表 / 查找 / 断开 / 投屏中；带兼容性说明（Emby、Jellyfin、WebDAV、网盘兼容性好，SMB 有限） |
| `player.video` | 10 | 适应屏幕 / 填满 / 拉伸、**旋转**、**截图**、画中画 |
| `player.interaction` | 3 | **上滑锁定快进**、锁定控制 |
| `player.status` | 2 | 硬解 / 软解状态 |
| `player.color` / `style` | 11 | 弹幕颜色（白/绿/黄/青）、字体、不透明度、柔和 |

MyEmby 现状：有画质、音轨、字幕（样式/位置/偏移）、倍速、弹幕（样式/区域/速度）、线路。**缺**：
跳过片段（含打点）、副字幕、字幕翻译、弹幕类型筛选与关键词过滤、投屏、旋转、截图、音频延迟、原盘版本、画中画、锁定。

---

## 六、设计系统（`RexDesign`，39 个类型）

可借的表面与动效件：

| 类型 | 作用 |
|---|---|
| `AtmosphereView` | 页面背景的「氛围」层 |
| `FlowGradientView` / `FlowBlobLayer` | 流动渐变（加载态、Pro 卡） |
| `MaterialBackdropView` / `SheetDetentBackground` / `SubtleSurfaceView` | 材质与半透明表面 |
| `CellPlate` / `ListPlateCell` / `ListSectionBackdropView` / `ListSectionGlassTableView` | 卡片与列表底板 |
| `PressScale` / `PressShadow` | 按压缩放与阴影 |
| `RatingRailView` / `RatingRailItemView` | 横向评分轨 |
| `WatchlistTicketView` | 票根式待看卡（有撕口、虚线、编号） |
| `ResourceBadgeView` / `RowView` / `Matcher` / `PackCenter` | 资源徽章（已接入） |
| `ResourceSourceIconView` | 来源角标 |
| `LibraryAvatarView` | 库头像（自动按库名生成） |
| `ToastStore` / `ToastWindowPresenter` / `BannerNotice` / `ProcessPlate` | 提示与进度 |
| `RexDino*` 8 个 | 像素恐龙吉祥物（彩蛋） |

**从图片取色**（三处独立实现，说明这是核心手法）：
`BoardImageColorTheme` / `MediaDetailsTintCache` / `ShelfCoverTintCache`
—— 详情页与首页卡片的主色由海报算出，页面背景、按钮、说明文字跟着变。

**设计令牌**：`RexPalette`、`ThemeStyle`、`radiusScale`、`backgroundCornerRadius`、
`bottomBarSpacing`、`selectionSpacing`、`windowControlInsets`、`horizontalTextInset`。
具体数值在 `Assets.car`（BOMStore 压缩格式），本机无 Apple 资产目录工具，**未提取**。

---

## 七、设置树（675 条词条，17 个路由）

`settings.route.*`：

```
数据与资源  外观与交互  播放  AI 字幕  资源库  模块  导航  反向代理
追剧日历  Trakt  iCloud  Telegram  存储与缓存  刮削中心  自建服务订阅  问题反馈  重新认识 Rex
```

### 「数据与资源」（66 条）—— 这部分信息量最大

| 设置 | 取值 | 意义 |
|---|---|---|
| 资源聚合 | 聚合有效资源库 / 优先当前库 / 仅使用当前库 | 详情页是否跨库汇总同一部片的所有版本 |
| **选片资源排序** | 分辨率 / 视频码率 / 文件大小 / 色彩范围 × 从大到小 / 从小到大 / 禁用；预设 画质优先 / 速度优先 / 默认 / 自定义 | 自动挑版本 |
| **Logo 语言** | 跟随元数据语言 / 影片原语言 | **按影片原始语言取 logo**（日片用日文 logo）；没有该语言图时按元数据语言回退 |
| 海报语言 | 同上 + 成本提示（额外 TMDB 请求、先显示旧的再替换） | |
| 隐藏的来源 | 列表，可移除记录 | 详情页聚合里某些来源被隐藏 |
| 片段标记来源 | Rex 手动标记 / **Emby 服务器章节** / **TheIntroDB** / **IntroDB** / **PublicMetaDB**，可拖拽排序、可关闭 | 跳过片段的四个来源 |
| 缩略图精灵 | 来源 | 服务器预处理的进度条缩略图 |
| **自定义 TMDB API** | 地址 + Key + 测试连接 + 「通过代理加载图片」 | 明确写了「中国大陆直连 api.themoviedb.org 可能不通，请改填可访问地址」 |

`settings.aggregated.sources.*` 还把**收藏 / 影片信息 / 搜索 / 观看记录**分别设来源。

### 「资源卡片 Badge」（28 条）

已接入的那套包，在 Rex 里是**可换**的：

- `Badge JSON 地址`（Xperience 格式），1 MB / 规则数上限，正则长度上限
- **实时预览**：输入资源名 → `标记：N 个`
- 黑白图标自适应（只测第一张图，纯黑/纯白自动适配深浅模式）
- 状态四态：已启用内置包（41 条）/ 未配置 / 加载中 / 使用缓存 + 刷新失败

---

## 八、其它值得知道的

**「在看」页是一个统计页**（`Watching*` 40+ 个类型）：
周条、月历网格、**热力图**、柱状图、趋势线、类型分布 / 类型趋势、当日与近期统计卡、
观看报告列表（`WatchingReportListViewController`）、票根堆叠、`WatchingStatisticsLockOverlay`（Pro 锁）。

**架构：详情页是「聚合」的**

```
protocol MediaDetailsProvider
  ├─ MediaServerDetailsProvider   （Emby / Jellyfin / Plex）
  ├─ DriveMediaDetailsProvider    （WebDAV / SMB / 115）
  └─ RexMediaDetailsProvider      （自己的库）
  ↓
AggregatingMediaDetailsProvider   （合并，按来源排序，可隐藏某来源）
```

所以一部片可以同时有 Emby 的多个版本、网盘的文件、模块推荐来的条目，
统一成「播放资源」一张列表 —— 这正是详情页那 5 个 Resource 组件在干的事。

**存储与凭据**：`KeychainMediaServerSecretStore`、`MediaServerAuthStore`、`MediaServerTrustAllowanceStore`（自签证书白名单）、
`MediaServerUserAgentPreference`（可改 UA）、`MediaServerPreloadRedirectDelegate`（预加载重定向）。

**加载管线**：`RequestCoalescer`（同一请求合并）、`ResponseCache`、`LoadScheduler` + `LoadPrioritySignal`（按可见性排优先级）。

**数据包**：整库导出/导入（资源库、首页、模块、观影记录、偏好、凭据），带冲突检测与诊断码。

**Trakt**：`RexTraktClient` + 设置页，登录、同步、需重新登录三态。

---

## 九、没拿到 / 未验证

- `Assets.car` 里的具体颜色值与圆角，未提取（无工具）。
- `cheerio.bundle.js`（579 KB）是打包的 HTML 解析器，只服务于 `片单` 模块抓 TMDB 网页，**与本项目无关**。
- Rex 的 Emby 客户端实现（`isEmbyMode` 等符号存在）在闭源二进制里，只能看到类名，**看不到协议细节**。
- `api.rexnow.tv` 的 AI 搜索、Pro 校验、iCloud 同步、推送：全部需要账号，未验证。
- 豆瓣 feed 的「每日 20 条」是抽样，不是全量；`is_tv` 目前全 false。

---

## 十、候选清单（供审查，不是计划）

按「本项目的窟窿有多大」排，不按工作量：

### A. 能立刻填的（数据已在手，只是没接）

1. **豆瓣电影两个 feed** —— 中文片名、豆瓣分、豆瓣评价人数、中文本土片占比高。
   详情页「豆瓣评分」一行，发现页「豆瓣热映 / 新片」两行。
2. **地区剧集 / 综艺 16 个 feed** —— 与本项目 18 个库同构。
   可直接做「国产剧 / 港台剧 / 日韩剧 / 欧美剧 / 综艺」的推荐行，并按库名自动对位。
3. **弹幕 match 的三个修正** —— 规范文件名 `标题 SxxExx`、`matchMode:"fileNameOnly"`、
   `chConvert=1`。这三条不改变结构，只改请求内容，收益直接。
4. **`search/episodes` 回退** —— match 不中时的第二跳，现在直接放弃了。
5. **`tmdbSeasonBoundaries`** —— 服务器已经返回，用来对齐季集，白捡。

### B. 架构级（决定后面所有界面怎么写）

6. **首页 widget 化** —— 把写死的四个书架换成「widget 列表 + 版式 + 数据源 + 参数」，
   配 8 种版式、拖拽排序、分组、导入导出。这是 Rex 与本项目最大的一处结构差。
7. **详情页 provider 聚合** —— 现在是「Emby 的 item」，Rex 是「一部片 + 多来源的版本」。
   要不要往聚合走，是这一次重构最需要你拍板的一件事。
8. **选片排序做成设置** —— 分辨率 / 码率 / 大小 / 色彩范围 × 升降序 + 四个预设。
   `emby_source.go` 里已经有一套固定优先级，可以变成用户可调的。
9. **Logo / 海报语言设置** —— 直接回答你前几轮反复提的「要中文 logo」：
   Rex 的做法是「跟随元数据 / 影片原语言」，并给每种语言一个回退。
   由于本服务器的 `RemoteImages` 返回 0 条，这条只有在接上 TMDB API 之后才有效。

### C. 缺件（现在完全没有）

10. 剧照、预告与特辑、章节、待看、追剧进度、手动纠正匹配
11. 播放器：跳过片段（含手动打点）、副字幕、字幕翻译、弹幕类型筛选与关键词过滤、
    投屏、旋转、截图、音频延迟、原盘版本、画中画、锁定控制
12. 「在看」统计页（热力图 / 趋势 / 类型分布 / 观看报告）
13. 换肤：从海报取主色

### D. 明确不做

- AI 搜索（403，需 Rex 账号）
- 弹弹play 官方 API（403，需 AppSecret）；只走自建兼容服
- iCloud / Trakt / Telegram / 推送 / 网盘绑定 / 数据包导入导出
- `cheerio` 片单抓取
