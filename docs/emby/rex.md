# Rex 1.0.0 的源码级研究

从 `Rex_1.0.0_1795305395-signed.ipa` 解包得到的东西，以及 MyEmby 采用了什么。

## 包里有什么

```
Payload/Rex.app/
  Rex                                    81 MB，Swift 主二进制（模块：RexHome / RexDetails /
                                         RexPlayerUIKit / RexPlayerKSPlayer / RexDesign / RexScript）
  RexDesign_RexDesign.bundle/            设计模块的资源：Assets.car、ResourceBadgeDefault.json、
                                         41 张资源规格徽章 webp、PROVENANCE.md
  RexHome_RexHome.bundle/                首页资源：dayUnderline.png、几张 mock 海报
  RexPlayer_RexPlayerUIKit.bundle/       播放器资源 + 11 种语言 Localizable.strings（二进制 plist）
  RexPlayer_RexPlayerKSPlayer.bundle/    PingFangSC.ttf（字幕用的中文字体）
  RexScript_RexScript.bundle/            cheerio.bundle.js + OfficialModules/{bangumi,danmu,
                                         nlsearch,rex-tmdb}.js + manifest.json
  zh-Hans.lproj/                         32 个 .strings：Home / Details / Library / Search /
                                         People / Genres / Calendar / Settings…
```

## 采用了什么

### 1. 资源规格徽章（`internal/badges`）

Rex 用一张表把片源名字里的词读成图片徽章：

- 7 个组：Resolution / Quality / Visual / Audio / Channels / Codec / Provider
- 41 条规则，每条一个正则 + 一张 webp
- Provider 组就是**剧目的官方平台**：Netflix、Prime Video、Apple TV+、Disney+、HBO Max、
  Hulu、Peacock、Paramount+、Crave、Crunchyroll——白字反白标，为深色界面设计

MyEmby 原样带走：`internal/badges/badges.json` + `internal/badges/assets/*.webp`（41 张，字节未改）。
`PROVENANCE.md` 记了来源与快照日期。

Go 的 regexp 不支持 `(?=…)` / `(?!…)`，所以加载时把每条正则读成它陈述的条件：
每个 `(?=…)` 是要找的表达式，每个 `(?!…)` 是不能紧接着出现的。带嵌套守卫的
（`5[. ][01](?![0-9])`）先找表达式再在匹配点后测守卫，第一次被守卫否掉会继续往后找。

比 Rex 多两条别名：Rex 只认 `NFLX`、`HBO Max`，而发布名常写 `NF`、`MAX`。

### 2. 规格来源不同

Rex 的自有库是 scene 命名（`...2160p.BluRay.REMUX.HEVC.DV.TrueHD.Atmos.7.1-FGT.mkv`），
所以直接读文件名。Emby 服务器的文件名是 `隐剑鬼爪.2004 - 37.2G.strm`，读不出东西，
于是 `embyBadgeText` 用**服务器给的流信息**补出同一批词（2160p / DV / HDR10 / HEVC /
TrueHD / Atmos / 7.1），再交给 Rex 那张表——图片与语义都不改，只是词的来源换了。

### 3. 详情页结构（`Details.strings` 给的词汇）

| Rex | MyEmby |
|---|---|
| 播放资源: / 来源 | 播放资源块：每个 MediaSource 一行，名字 + 徽章 + 规格，各自一个播放按钮 |
| 展开媒体信息 | 展开媒体信息：文件 / 文件大小 / 文件路径 / 容器 / 码率 / 视频 / 音频 / 字幕 |
| 选集 / 第 %lld 集 / 第 %lld 季 | 已有；集名与集数合并为「第 3 集 · 双帝之战」 |
| 演职员 / 相似作品 / 剧照 / 预告与特辑 | 演职员、相似推荐已有；剧照、预告未做（服务器无该字段） |
| 收藏 / 标记已观看 / 追剧进度 / 待看 | 收藏、标记已看已有；待看与追剧进度未做 |
| 家长指南 / 播出日历 | 未做（服务器无该数据） |

### 4. 界面词汇

- 媒体库计数：`%1$d 部电影 · %2$d 部剧集`（Rex `library.counts.format`）
- 类型名采用 `Genres.strings`：动作 / 动作冒险 / 动画 / 喜剧 / 犯罪 / 纪录 / 剧情 /
  合家欢 / 家庭 / 奇幻 / 历史 / 恐怖 / 儿童 / 音乐 / 悬疑 / 新闻 / 真人秀 / 爱情 /
  科幻奇幻 / 科幻 / 肥皂剧 / 脱口秀 / 惊悚 / 电视电影 / 战争 / 战争政治 / 西部
- 搜索筛选按 `Search.strings`：类型 / 分类 / 平台与公司 / 地区 / 语言 / 年份，
  排序：评分 / 热度 / 评价人数 / 票房 / 日期

## 没采用什么

- **KSPlayer / FFmpegKit / DoviMatrix**：iOS 侧的解码栈，桌面端用 Media Foundation + 自写 TS 虚拟 HLS。
- **Drivemby / 网盘绑定**：Rex 自己的网盘→Emby 打通，与我们无关。
- **Speech recognition、字幕下载、翻译**：需要额外服务端与模型。
- **`ResourceBadgeDefault.json` 的 `resources` 自定义包**：Rex 允许用户换成 HTTP(S) 徽章包，
  MyEmby 只带内置快照。
