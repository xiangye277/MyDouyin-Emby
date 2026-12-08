# Rex 1.0.0 整包全面解析

**对象** `Rex_1.0.0_1795305395-signed.ipa`（94 015 235 B）解包后 `Payload/Rex.app`
**方法** Mach-O 段解析 · Swift 符号与源文件路径提取 · 32 个本地化表全量 · Frameworks 清点 · 端点与 SQL 提取 · 数据源实测
**日期** 2026-12-07　**未做** 反编译函数体、抓包、运行期调试

---

## 0. 一句话结论

Rex 不是「TV 客户端 + 几个脚本」，是**四层叠起来的**：

```
① 播放层   FFmpeg + libplacebo + libass + Anime4K + DoviMatrix  全套自建解码/渲染
② 聚合层   protocol MediaDetailsProvider → Emby/Jellyfin/Plex/网盘/WebDAV/SMB/模块
③ 编排层   首页文档（widget 化）+ 环境 + 模块 + 订阅
④ 账号层   passkeys 登录 + 播放租约（license lease）+ PRO
```

495 个源文件、30 个 module、3486 条界面文案。界面几乎**全是代码绘制，不依赖切图**。

---

## 1. 包结构

```
Rex.app/                             总计约 145 MB
  Rex                                81.3 MB  arm64 主二进制
  Frameworks/                        47.7 MB  22 个自建/第三方 framework
  RexDesign_RexDesign.bundle/         1.3 MB  资源徽章包（41 条规则 + 41 张 webp）
  RexHome_RexHome.bundle/             1.5 MB  首页示例图
  RexPlayer_RexPlayerUIKit.bundle/    0.2 MB  播放器 + 11 语言文案
  RexPlayer_RexPlayerKSPlayer.bundle/  —      PingFangSC.ttf（字幕字体）
  RexScript_RexScript.bundle/         0.6 MB  cheerio + 4 个官方模块
  Assets.car                          8.3 MB  压缩资源（无裸图）
  zh-Hans.lproj 等 12 种语言            —
```

最低系统 **iOS 17.0**，SDK 27.0，`arm64` 单架构，Bundle id `tv.rexnow.app`，支持 iPhone/iPad（`UIDeviceFamily [1,2]`）。

---

## 2. Mach-O

```
__TEXT        72.4 MB   __text(62.3MB)  __cstring(1.9MB)  __const(1.8MB)
                        __swift5_{typeref,fieldmd,reflstr,proto,types,mpenum,assocty,builtin,capture}
                        __objc_{classname,methname,methtype,stubs,methlist}
                        __oslogstring   __swift_as_{entry,ret,cont}
__DATA_CONST   1.9 MB   __objc_{classlist,catlist,protolist}  __cfstring  __got
__DATA         3.1 MB   __objc_{const,selrefs,protorefs,classrefs,ivar,data}
__LINKEDIT     5.2 MB
```

链接的系统框架里有几个说明问题：`JavaScriptCore`（跑模块脚本）、`CloudKit`、`CoreML`、`Speech`、`StoreKit`、`DeviceCheck`、`MultipeerConnectivity`（设备间传库）、`TipKit`、`Symbols`、`RealityFoundation`、`BackgroundTasks`、`MediaAccessibility`。

**Info.plist 能力**

- `UIBackgroundModes`: `remote-notification`、`audio`
- `NSBonjourServices`: `_rex-lib-sync._tcp`、`_smb._tcp`、`_webdav._tcp`、`_webdavs._tcp`
- `NSLocalNetworkUsageDescription`: 找 NAS 与文件共享、设备之间传索引
- `NSAppTransportSecurity`: 对 `api.rexnow.tv` 做了 **SPKI 证书固定**（两把公钥）；`NSAllowsArbitraryLoads: true`（为了连任意媒体服务器）
- URL scheme `rex://`
- 文档类型：`.js`（模块）、**`video.fika.rex.home-package`**（首页包）

---

## 3. Frameworks（22 个，47.7 MB）

| 库 | 大小 | 作用 |
|---|---|---|
| **libplacebo** | 18.1 MB | GPU 渲染、色彩管理、HDR 色调映射 |
| **Libavcodec** | 13.6 MB | 解码（AV1/HEVC/DV） |
| Libavformat | 8.9 MB | 解封装 |
| Libavfilter | 2.9 MB | 滤镜 |
| Libswscale / Libswresample | 1.5 MB | 缩放 / 重采样 |
| Libavdevice / Libavutil | 1.0 MB | 设备 / 基础 |
| **AMSMB2** | 0.6 MB | SMB2/3 |
| libzvbi | 0.55 MB | 图文电视字幕（广播字幕） |
| libfribidi | 0.19 MB | 双向文本（阿拉伯/希伯来字幕） |
| libass / freetype / fontconfig / harfbuzz | 各 40 KB | ASS/SSA 排版 |
| libdav1d | 40 KB | AV1 |
| libdovi | 40 KB | Dolby Vision 元数据（P7→P8.1） |
| lcms2 | 40 KB | 色彩配置 |
| libsrt / libssl / libcrypto / libopus / onnxruntime | 各 40 KB | 传输 / 加密 / 音频 / 推理 |

配合二进制里的 `Anime4K_*.glsl` **14 个 shader**、`MPVShader`、`MetalRender`、`DoviMatrix`、`HDRVividFrameCompositor`、`SherpaAudioSubtitleRecognitionProvider`：
**解码与渲染完全自建，不受 AVPlayer 能力限制。**

---

## 4. 30 个 module，495 个 Swift 源文件

| module | 文件 | 职责 |
|---|---|---|
| **Rex** | 133 | 应用主体：资源库、设置、账号、模块中心、环境、Pro、首页配置、播放调度 |
| **RexHome** | 113 | 首页：widget 版式、编辑、拖拽、模板、搜索列表、在看统计、骨架屏 |
| **KSPlayer** | 73 | 播放内核（FFmpeg / AVPlayer / ME 三套）+ Anime4K + DV P7 + 语音识别接口 |
| **RexDetails** | 38 | 详情页 81 个组件 |
| **RexDesign** | 31 | 设计系统：材质、渐变、按压、评分轨、票根、Toast、徽章 |
| **RexPlayerUIKit** | 25 | 播放器界面：控制栏、菜单、弹幕层、跳过按钮、缩略图预览 |
| **RexData** | 11 | 数据库、CloudKit 同步、离线下载、进度账本 |
| **PreLoadIOContext** | 7 | 预读上下文（HLS 缓存、BDMV、缓存目录） |
| RexCatalog | 7 | 资源库目录、115、Plex 认证、请求合并、响应缓存 |
| ProAVPlayer | 6 | 转封装 / 本地 HLS 服务 |
| RexPlayerKSPlayer | 5 | 内核封装、原盘选项、系统翻译桥 |
| RexPlayerServices | 4 | DLNA 投屏、系统播放协调、语音识别 |
| RexScript | 4 | 脚本暂停闸、请求合并闸 |
| RexPlayerCore | 3 | 预加载、资源偏好、播放会话 |
| RexBackend | 2 | TMDB 客户端 + 请求调度 |
| 其它 | | Alamofire / Nuke / WCDBSwift / SwiftDraw / DanmakuKit / JXPhotoBrowser / DoviMatrix / RexIntegrity / RexImagery / RexKit / RexScrape |

完整 495 个文件名见附录 A。

---

## 5. 播放：四档内核

| 内核 | 说明 |
|---|---|
| **内核 1.0**（App） | 自带 KSPlayer，支持音轨 AI 识别字幕，字幕/弹幕/画质增强/控制最完整，默认 |
| **系统内核** | AVPlayer，兼容性好，无 AI 识别，App 内核回退 |
| **实验内核** | 仅 Dolby Atmos 优先，无 AI 识别，异常回退 |
| **内核 2.0** | 直通系统渲染：**原生杜比视界（含蓝光 P7 转换）+ Atmos**，拖动更快，异常回退 |

`ISO/BDMV 原盘自动使用 App 内核`，以保证原盘结构与多版本。

**画质增强（Anime4K）**：A / A+ / B / B+ / C / C+ 六种管线 × 快/高画质 = 12 个模式；另有 `A+A`、`B+B`、`C+A` 组合；专门面向 720p/1080p 动漫。

**杜比**：DV7→DV8.1 元数据转换、杜比亮度增强、`DoviMatrix` 的 P5 显示模型 + `HDRVivid` 合成。

**播放器能力（303 条词条）**

- **跳过片段**：片头 / 片尾 / 中间；自动 / 手动 / 自定义 / 关闭；提醒「N 秒前 / N 秒后」；自动跳过后保留按钮；**手动打点**（片头结束、片尾开始、片段起止）
- **片段来源四个**：Rex 手动 / **Emby 服务器章节** / TheIntroDB / IntroDB / PublicMetaDB，可拖拽排序、可单独关闭
- **字幕**：主 + 副字幕、内封/外挂/导入、字体/字号/颜色/描边色/描边宽/阴影色/位置/模糊/背景色/不透明度/垂直偏移/行间距/亮度/延迟、**内封样式优先**开关
- **字幕翻译**：iOS 系统翻译（12 种源语言）+ 大模型翻译（服务商 + 模型 + API Key + 自定义提示词 + 测试 + **token 用量统计**）；三种显示：原文+翻译 / 仅翻译 / 翻译+原文
- **AI 字幕**：onnxruntime + sherpa-onnx，按语言下载模型（轻量/均衡/高质量），内存不足自动降级小模型，全部本机运行
- **音频**：标准引擎（硬件变速/音量/均衡器）vs HiFi 环绕声引擎；空间音频可关
- **缓冲**：Wi-Fi / 蜂窝分别设上限、详情页起播加速（始终/仅 Wi-Fi/始终关）、平滑过渡（提前预加载下一集）、预缓冲到文件（beta）
- **手势**：双击中间 / 两侧、双指缩放、上下滑调音量亮度、长按快进 + 上滑锁定 + 左右调速度
- **其它**：投屏（DLNA）、画中画、旋转、截图、锁定控制、精确定位进度、拖动缩略图预览、起播显示片源规格、显示剩余时长、每次从头播放

---

## 6. 端点全表（`__cstring` 里共 99 个 URL）

### 6.1 Rex 自有

```
https://auth.rexnow.tv
  /v1/native/email/{login,verify,code,bind,change/code,change/verify}
  /v1/native/passkeys/{register,login,add}/{options,verify}
  /v1/native/passkeys/{list,remove}
  /v1/native/{exchange,token/refresh,session/logout,account/delete,account/delete/code}
https://api.rexnow.tv
  /api/metadata                       /api/metadata/playback/metadata
  /api/license/playback/{challenge,claim,lease,report}
  /api/device/attestation/
  /api/discovery/ai-search/search     （403，需账号）
  /v1/{changes,status,player,heartbeat,unregister,grant/redeem,stream/traffic/me}
  /v1/snapshot/{begin,commit,batch}
https://feedback.rexnow.tv            /api/rex/session
https://assets.rexnow.tv/scripts/     + /datas/{rex,anime,douban,regional-tv}/
https://assets.getrex.tv/ksplayer/ai-subtitle-models
```

### 6.2 媒体服务器与网盘

```
Emby / Jellyfin   /Users/AuthenticateByName            + X-Emby-Authorization
Plex              https://plex.tv/api/v2/pins?strong=true
                  https://plex.tv/api/v2/resources
                  https://app.plex.tv/auth             + X-Plex-Client-Identifier
                  （另有 X-Plex-Container-Start / -Size 分页头）
115               https://passportapi.115.com/open/{authDeviceCode,deviceCodeToToken}
                  https://proapi.115.com/open/ufile/{files,downurl}
                  https://qrcodeapi.115.com/get/status/
WebDAV / SMB      Bonjour: _webdav / _webdavs / _smb._tcp
Drivemby          https://drivemby.com
```

### 6.3 第三方元数据 / 字幕 / 片段

```
TMDB            https://api.themoviedb.org    https://image.tmdb.org/t/p
豆瓣            https://m.douban.com/search
Trakt           https://api.trakt.tv          https://auth.trakt.tv/oauth/authorize
OpenSubtitles   https://api.opensubtitles.com/api/v1
伪射手          https://www.shooter.cn/api/subapi.php
Assrt           http://api.assrt.net/v1
TheIntroDB      https://api.theintrodb.org/v2/media
IntroDB         https://api.introdb.app/segments
PublicMetaDB    https://publicmetadb.com/api/external/skips
弹弹play        https://api.dandanplay.net（v2: match / search/anime / search/episodes / bangumi / comment）
YouTube         https://www.youtube.com/youtubei/v1/player   https://img.youtube.com/vi/
MoviePilot      自建（REST，订阅聚合）
```

### 6.4 内置 AI 供应商（字幕翻译，12 家）

```
OpenAI         https://api.openai.com/v1/chat/completions
DeepSeek       https://api.deepseek.com/v1/chat/completions
Groq           https://api.groq.com/openai/v1/chat/completions
MiniMax        https://api.minimax.cn/v1/chat/completions
Moonshot       https://api.moonshot.cn/v1/chat/completions
硅基流动        https://api.siliconflow.cn/v1/chat/completions
xAI            https://api.x.ai/v1/chat/completions
火山方舟豆包    https://ark.cn-beijing.volces.com/api/v3/chat/completions
阿里通义        https://dashscope.aliyuncs.com/compatible-mode/v1/chat/completions
智谱 GLM       https://open.bigmodel.cn/api/paas/v4/chat/completions
Gemini         https://generativelanguage.googleapis.com/v1beta/openai/chat/completions
OpenRouter     https://openrouter.ai/api/v1/chat/completions
```

### 6.5 播放租约（Rex 的 DRM 式控制）

```
POST /api/device/attestation/         设备证明
POST /api/license/playback/challenge  挑战
POST /api/license/playback/claim      占用
POST /api/license/playback/lease      租约
POST /api/license/playback/report     回报
```

配合 `X-Rex-Account-Token`、`X-Rex-Attest-Trace` 两个头，与 `PlaybackLeaseCoordinator`、`RexPlaybackPaidPolicy` 联动 —— 免费版「每天 3 次、限制杜比/HDR10/120 帧/模块来源」就是这一层拦的。

---

## 7. 数据库

WCDBSwift 之上，SQL 直接写在 `__cstring` 里：

```sql
CREATE TABLE work_identity (
  kind TEXT NOT NULL CHECK(kind IN ('movie','series')),
  tmdb_id INTEGER NOT NULL CHECK(tmdb_id > 0),
  imdb_id TEXT, trakt_id INTEGER CHECK(trakt_id > 0),
  PRIMARY KEY(kind, tmdb_id), UNIQUE(kind, imdb_id), UNIQUE(kind, trakt_id));

CREATE TABLE episode_identity (
  kind TEXT NOT NULL CHECK(kind='series'),
  episode_imdb_id TEXT NOT NULL, root_tmdb_id INTEGER NOT NULL,
  PRIMARY KEY(kind, episode_imdb_id),
  FOREIGN KEY(kind, root_tmdb_id) REFERENCES work_identity(kind, tmdb_id));
```

外加 SQLite FTS 全文索引（`_content/_segments/_segdir/_docsize` + `term/token/position` 三种分词表）。
`PRAGMA user_version=2`、`application_id`、`work-identities-v1.json` 可导出。

**意义**：用 TMDB id 作全局主键，把豆瓣 id / IMDb id / Trakt id 挂到同一部片上 —— 跨源去重的基石。

---

## 8. 本地化：32 个表，3486 条

| 表 | 条数 | 内容 |
|---|---|---|
| Library | 412 | 资源库：7 种来源、多线路、设备传输、Drivemby、刮削、分组、文件浏览 |
| Settings | 675 | 设置树 17 个路由 |
| SettingsPlayback | 184 | 播放设置（见 §5） |
| Details | 168 | 详情页 81 个组件 |
| AppSettings | 171 | 调试器、自建服务订阅、模块 |
| HomeEditor | 151 | 首页编辑器：8 种版式 + 全部字段 |
| AppHome | 139 | 首页文档、分享、导入 |
| Watching | 137 | 在看：热力图、类型分布、趋势、报告 |
| Onboarding | 132 | 首次引导 + 61 部电影 / 41 部剧示例 |
| SettingsSubtitle | 131 | AI 字幕 + 翻译 + 模型 + 用量 |
| Search | 123 | 筛选、排序、平台/公司/地区/语言/年份 |
| Pro | 114 | 商业化 |
| SettingsFeedback | 105 | 反馈 |
| Home | 102 | 首页文案 |
| SettingsModules | 98 | 模块管理（5 类） |
| SettingsEnvironment | 95 | 环境 |
| Shell | 88 | 侧栏与菜单 |
| 其余 15 个 | | AppWatching 57 / Offline 52 / Services 48 / People 47 / ... |

**`Genres.strings` 是官方中英对照表**（29 条），可直接当类型词典用：

```
动作 动作冒险 动画 喜剧 犯罪 纪录 剧情 合家欢 家庭 奇幻 历史 恐怖 儿童
音乐 悬疑 新闻 真人秀 爱情 科幻奇幻 科幻 肥皂剧 脱口秀 惊悚 电视电影
战争 战争政治 西部
```

---

## 9. 设计：代码绘制，不靠切图

- 主 `Assets.car` 8.3 MB / 设计 `Assets.car` 1.26 MB / 播放器 0.02 MB —— 对 81 MB 的 App 来说极少，且 car 里**没有裸 PNG/JPEG**（BOMStore 压缩）。
- 对应地 `RexDesign` 有 31 个专门画界面的文件：`FlowGradient`（流动渐变）、`AtmosphereView`（氛围背景）、`MaterialBackdropView`（材质）、`PressScale`/`PressShadow`（按压）、`CellPlate`/`ListPlate`（底板）、`RatingRailView`（评分轨）、`WatchlistTicketView`（票根）、`SheetDetentBackground`（半屏）、`RexDino*`（像素恐龙彩蛋）。

**从海报取主色**有三处独立实现：`BoardImageColorTheme` / `MediaDetailsTintExtractor` / `ShelfCoverTintCache` —— 页面主色由封面算出，这是「每部片看起来都不同」的来源。

设计令牌名（值在 car 里，未解）：`RexPalette`、`ThemeStyle`、`radiusScale`、`backgroundCornerRadius`、`bottomBarSpacing`、`selectionSpacing`、`windowControlInsets`、`horizontalTextInset`。

---

## 10. 首页：一份可编辑文档

```
首页文档 = 分组[] → widget[]
widget   = { 版式, 数据源, 参数, 标题, 副标题, 图标, 底句, 展示设备 }
```

**8 种版式**：
焦点横幅（含轮播）/ 内容封面（小·中·宽）/ 列表预览（小·中·大·宽·超大·全宽）/ 海报墙双排 / 海报拼贴（4×4·网格·方形·宽）/ 排行榜紧凑 / 观看进度全宽 / 热门人物横向

**数据源**：模块 / 资源库 / 网盘 / 我的片单 / 观看历史

**编辑**：上移·下移·移顶·移底、拖拽插入、隐藏分组、隐藏来源、分设备显示、换模板、**导出 `.rex.home`**、按密码发布分享（路径 3–20 字符）

**状态**：三档骨架屏、下拉刷新、编辑态外框、每块独立背景

**内置首页模板**（`HomeBuiltIn` 37 条）：高分电影 / 高分剧集 / 正在热映 / 正在播出 / 今日趋势 / 本周趋势 / 近一月热门剧集 / 近一月热门综艺 / 今日动漫 / 最新电影 / 热门人物 / 分类浏览 / 电影公司 / 播出平台（爱奇艺·腾讯·优酷·芒果）/ 值得追完的好故事 / 值得反复回味

---

## 11. 详情页：81 个组件

```
HeaderView / HeaderIdentityView / HeroCell / RatingRail
SeasonBar · EpisodesView · EpisodeItemView（第 N 集，集名）
StreamInfoCard（位深·色彩范围·动态范围·编码·声道·声道布局）
ResourceSection · ResourceCard · ResourcePicker（独立路由）· ResourceFilterMenus · ResourceTag
FileInfo / FileList / ChapterCard（章节:）
CategorySection / CategoryChip · PersonCard · RelatedView
StillSection + StillBrowser（剧照，可全屏）
TrailerSection + TrailerPlayer（预告与特辑，可自动播放/带声）
ParentsGuide（5 维投票）· StudioView
WatchlistTicket（票根式待看）· FollowShowProgress（追剧进度）
DescriptionSheet（长简介独立面板）· JumpPage（跳到某集）
RecognitionEditor / SeasonPicker（手动纠正匹配）
ThemeBox / TintExtractor（取主色）
```

**「播放资源」是独立路由**（`MediaResourcePickerViewController`），不是页内一块：

```
resource.category: 当前服 / 网盘 / 文件 / 离线 / 原画 / 其他
排序维度：分辨率 · 视频码率 · 文件大小 · 色彩范围 × 升/降序
预设：画质优先 / 速度优先 / 默认 / 自定义
```

---

## 12. 资源库：7 种来源 + 多线路

| 来源 | 细节 |
|---|---|
| **媒体服务器** | Emby / Jellyfin / Plex（Plex 走官方登录页 + PIN） |
| **网盘** | 115（扫码 + 设备码）、百度（需服务端持 Secret）、光鸭、绿联、飞牛、Drivemby |
| **WebDAV / SMB** | Bonjour 发现、路径、账号密码、忽略 HTTPS 证书 |
| **本地文件夹** | 浏览、关联字幕、删除 |
| **模块** | 脚本提供的资源 |

**多线路**：主服务器 + 备用服务器（可多条）+ 线路别名 + 连通性测试 + 自动同步线路 + 可选服务器菜单。

**设备间传库**：MultipeerConnectivity + 验证码核对，只传资源库与已扫描索引，**不传密码与令牌**；数据版本不兼容会拒绝。

**扫描与刮削**：`searchDepth` 递归层数（单子文件夹自动多搜一层）、目录缓存、完整扫描才算完成、中断保留待处理、手动纠正识别、目录内视频自动匹配季集、**关联字幕**。

**其它开关**：`preferOriginalStrm`（始终播放 STRM 原始路径，带「请务必确保你知道这个开关的意图」警告）、未播放提醒（N 天 + 菜单右上角显示未观看天数）、向 Trakt 上报进度、分组拖拽、库图标可上传到服务器。

---

## 13. 模块系统

- **5 类模块**：订阅模块（MediaHook）/ 搜索模块 / 资源模块（Stream）/ 字幕模块 / 弹幕模块
- **来源管理**：模块库（URL）、导入的模块、官方模块、未归属环境的模块
- **调试器**（`AppSettings` 61 条）：注入 animeId / commentId、模拟五种流程（搜索弹幕→剧集→弹幕、订阅钩子、资源加载、字幕搜索、直接取弹幕）、看 JS 日志、看前 N 条结果
- **加密模块**：`this encrypted module is not supported, use a version re-encrypted for Rex`（专属加密格式）
- **重复模块**：按 ID 检测、可保留最新、可手动挑选
- **使用中保护**：被首页使用的模块删除时要选「同时删首页 / 强制删」

---

## 14. 环境（多用户 / 多场景）

- 一个「观影环境」= 独立的资源库集合 + 模块集合 + 首页 + 观看数据
- 免费版 1 个，PRO 无限；可创建、复制、切换、删除
- 可选**面容 ID 解锁**、后台自动锁定（立刻 / N 分钟 / 从不）、默认进入哪个环境
- 删除时明确写清：删全部发现页 / 进度 / 已看 / 待看 / 收藏；共享资源库保留

---

## 15. 「在看」是统计页

```
本周观看 %@ 小时，%lld 部电影，%lld 集剧
观看概览 · 历史观看热力图 · 类型分布 · 分类走势（两条）
周条 · 月历网格 · 柱状图 · 趋势线 · 当日卡 · 近期卡
观看报告列表 · 票根堆叠
免费版只给最近 7 天，PRO 完整
```

---

## 16. PRO 模型

**免费版限制**：1 个资源库、1 个环境、每天 3 次播放、只 7 天统计。

**播放限制维度**：Dovi P5 / Dovi P8 / 杜比·HDR10 / 120 帧 / 媒体信息不完整 / 模块来源。

**PRO 权益**：不限量资源库与环境、高画质播放、AI 字幕、平滑过渡、智能文件识别、观影日历、观影统计、追剧通知、播出通知、家庭共享（成员环境）、Drivemby VIP 赠送。

**形态**：月 / 年订阅、终身买断（12 期分期）、免费试用、首期特惠、**孵蛋抽折扣**（最多 5 次、最高 5 折）、恢复购买、绑定邮箱以便换机找回、授权管理。

---

## 17. 与 MyEmby 的差距

| 层 | Rex | MyEmby 现在 |
|---|---|---|
| 解码 | FFmpeg + libplacebo + libass + Anime4K + DoviMatrix | Media Foundation + 自写 TS 虚拟 HLS |
| 内核切换 | 4 档 | 1 档 |
| 画质增强 | Anime4K 12 模式 | 无 |
| 杜比 | P5/P7/P8.1 + HDRVivid + 亮度增强 | 8 位管线，优先避开 HDR |
| 跳过片段 | 3 类 × 4 模式 × 4 来源 + 手动打点 | 无 |
| 副字幕 / 翻译 / AI 字幕 | 有（含 token 统计） | 无 |
| 投屏 / 画中画 / 截图 / 旋转 | 有 | 无 |
| 资源库来源 | 7 种 + 多线路 + 设备传输 | Emby 一种 |
| 详情页 | 81 组件（剧照/预告/章节/待看/追剧/家长指南） | hero + 选集 + 资源 + 媒体信息 |
| 首页 | widget 文档 + 8 版式 + 编辑 + 导出 | 写死四书架 + 幻灯片 |
| 搜索 | 6 维筛选 + 5 种排序 + 多源 | 关键字 + 类型 |
| 统计 | 热力图 + 趋势 + 类型分布 + 报告 | 无 |
| 模块系统 | 5 类 + 调试器 + 加密 + 重复检测 | 内置 rex 包，不加载外部脚本 |
| 账号 | passkeys + 播放租约 + PRO | 服务器账号 |
| 设计 | 代码绘制 + 封面取色 | 令牌 + 少量组件 |

---

## 18. 明确无法复用

| 项 | 原因 |
|---|---|
| `api.rexnow.tv` 的 AI 搜索、播放租约、Pro 校验 | 需 Rex 账号与设备证明，实测 403 |
| 弹弹play 官方 API | 需 `X-AppId`/`X-AppSecret`，实测 403（自建兼容服可用） |
| `cheerio.bundle.js`（579 KB） | 只服务于「片单」模块抓 TMDB 网页 |
| `Assets.car` 的具体色值与圆角 | 无 Apple 资产目录工具，BOMStore 压缩解不出 |
| Rex 的 Emby 协议细节 | 闭源函数体，只有类名与 URL 片段 |
| KSPlayer / libplacebo / Anime4K 的 iOS 二进制 | 平台不同；Anime4K 的 glsl 思路可借 |
| Drivemby / iCloud / Trakt / Telegram / 推送 | 需各自账号体系 |

---

## 附录 A：495 个源文件（按 module）

```
Rex(133) CatalogPageRefreshBinder DiscoverHomeViewController DockItemContentView DockSegmentedControl
  DriveFileBrowserViewController DriveMediaDetailsProvider DriveMediaRecognitionSession DrivembyLinkCenter
  DrivembyLinkSheet FeatureStatusViewController GlassDockBarView HomeConfigurationListViewController
  HomePackageImportStatusViewController LibraryDeviceTransferViewController LibraryHomeBottomBar
  LibrarySourceImage LibrarySourcePickerViewController LocalFolderBrowserViewController
  LocalFolderLibraryPicker LocalNetworkShareBrowser LocalizedPosterCenter MediaServerDetailsProvider
  MediaServerLibraryFormViewController ModuleMarkProvenanceRunner PasscodeImportViewController
  PlaybackPreferenceStore PlexLibraryLoginViewController ResourceLibraryViewController
  RexAIRecommendCenter RexAccountAuthorizationViewController RexAccountSession
  RexAggregatedDataSettingsViewController RexAggregatedPlaybackResourceProvider RexAppDelegate
  RexAudioRecognitionModelsSettingsViewController RexBackendPushSubscriptionService RexBackupStartup
  RexCacheSettingsViewController RexDuplicateModulesViewController RexEmailVerificationViewController
  RexEnvironmentCenter RexEnvironmentCreateViewController RexEnvironmentManagementViewController
  RexEnvironmentSwitcherViewController RexEnvironmentSyncViewController RexEnvironmentUI
  RexEnvironmentWatchMutationSyncer RexEpisodeWatchSyncer RexFeedbackConversationViewController
  RexFeedbackListViewController RexFeedbackService RexFeedbackViewController
  RexHomeScriptReferencesViewController RexICloudSettingsViewController RexIconsManageViewController
  RexKernelRuntime RexLaunchMaintenance RexLibrarySettingsViewController RexLicenseEntitlement
  RexLicenseManagementViewController RexLicenseOrderViewControllers RexLocalPaidAccess
  RexLocalSkipSegmentEditing RexMediaDetailsProvider RexMetricKitCollector RexModuleCells
  RexModuleDebugConsoleViewController RexModuleDebugRunner RexModuleDebugViewController
  RexModuleListViewController RexModuleManagementViewController RexMoviePilotViewController
  RexPadSidebarView RexPasskeyManagementViewController RexPaywallAiringNotificationsFeatureView
  RexPaywallFamilyProfilesFeatureView RexPaywallFeaturesView RexPaywallFileRecognitionFeatureView
  RexPaywallFileRecognitionPhysicsView RexPaywallFlowFeatureView RexPlaybackDanmuProvider
  RexPlaybackLeaseCoordinator RexPlaybackPaidPolicy RexPlaybackPreloadPolicy
  RexPlaybackQueueProvider RexPlaybackResourcePreferenceProvider RexPlaybackSettingsViewController
  RexPlaybackSkipSegmentProvider RexPlaybackSubtitleProvider RexPlayerButtonsSettingsViewController
  RexPlayerLauncher RexProLotteryOfferView RexProStore RexProViewController RexPushTokenReporter
  RexResourceBadgePlaybackDecorator RexResourceBadgeSettingsViewController
  RexReverseProxyViewController RexRootCoordinator RexSceneDelegate RexScriptDebugLogStore
  RexSettingsDinoHatch{Model,Store,View} RexSettingsForm RexSettingsRoot{Footer,Header}View
  RexSettingsSectionCells RexSettingsViewController RexShelfConfirmEnumLoader
  RexSubtitleSettingsViewController RexTabBarView RexTabContainerViewController RexTabPreferences
  RexTraktClient RexTraktViewController RexWatchCalendarSettingsViewController ScriptModuleCenter
  ScriptModuleDirectory ScriptModuleImportStatusViewController ScriptShelfProvider
  ShelfHeaderEnrichmentBinder TabBarCustomizationViewController TitleDisplayCenter
  WatchCalendar{DayCell,Feed,SectionTitleView,SkeletonView,ViewController,Support}
  WatchContinueListViewController WatchDownloadsViewController WatchJournal WatchMarkListViewController
  WatchSurfaceSupport WatchingLiveDataSource

RexHome(113) BoardBackdropFeatureCell BoardBannerBackgroundView BoardBannerCell
  BoardBannerEditOverlay{Surface,View} BoardCardStackView BoardCompactListCell BoardCoverCell
  BoardEditorialStackCell BoardHome{CompositionalLayout,DataSource,Layout}
  BoardHoverInsertPlaceholderView BoardImageView BoardList{Feature,Rank}Cell
  BoardMissingArtworkView BoardPersonCell BoardPoster{Card,Wall}Cell BoardPressableCell
  BoardProcessors BoardSection{EditChrome,Header}View BoardSkeletonOverlayView
  BoardStack{4x4,Grid,Square,Wide}Cell BoardStatusCardCell BoardTemplateBannerCell BoardTextFit
  BoardThumbCardCell BoardWatchProgressCell CalendarShowCell CommittedTextField DVDShelfView
  EditorialPosterComposer EpisodeCue{Sheet,TimePicker}ViewController GridThumbComposer
  HomeShareViewModel MediaDiscoverFilterViewController MediaHeaderEnrichment MediaItemMenu
  MediaList{Carousel,Grid,History}Cell MediaListLoadingFooter MediaListPressableCell MediaListSort
  MediaListTopView MediaListViewController MediaSearch{ChromeView,GenreListViewController,
  ItemCell,KeywordBar,PersonCell,Session,SourceFilterController,ViewController}
  MediaShowCard{Cell,SkeletonView} MorphingLoader OfflineDownloadCardCell
  OnboardingWatchingTicketView PersonListViewController PersonTimeline{ViewController,Views}
  RexLogoView RexMorphingLoader RexOnboardingViewController ShelfAddButton
  ShelfAddButtonAutoScroller ShelfAmbientBackground ShelfBoardViewController
  ShelfBoardViewController+DragMenu ShelfBoardViewModel ShelfConfirm{BackdropView,FormCells,
  PreviewView,Session,ViewController} ShelfDocumentStore
  ShelfEdit{Button,ModeState,SwiftUIChrome,TransitionDriver} ShelfHome{StatusOverlay,ThemeState}
  ShelfOverviewSheetViewController ShelfPullRefreshView ShelfSectionMenu
  ShelfSourcePickerViewController ShelfTemplatePickerViewController ShelfTopBarView
  WatchEpisodeSegmentBarView WatchMonth{Grid,Overlay}View
  Watching{Cells,ChartCallout,MockDataSource,ModuleCells,ModuleGridLayout,ModuleManagement,
  PageHeaderView,ReportListViewController,StatisticsCards,StatsCells,TicketView,ViewController,
  ViewModel}

KSPlayer(73) AVFFmpegExtension Anime4K Anime4KPipeline AudioEnginePlayer AudioGraphPlayer
  AudioOutput AudioPlayerView AudioRecognitionPreloader AudioRendererPlayer
  AudioSubtitleRecognition{ModelStore,Provider} AudioUnitPlayer BrightnessVolume CircularBuffer
  Color CompressedPixelBufferStub DecodeFailureDiagnostics
  DolbyVisionProfile7{Decode,FramePairer} EmbedDataSource FFmpeg+Conversion FFmpegAssetTrack
  FFmpegDecode FFmpegSubtitleParse FFmpegUtility FFmpegUtility+Thumbnail FormatContext GestureView
  IOSVideoPlayerView KSAVPlayer KSCorePlayerView KSMEPlayer KSMenu KSOptions KSPlayerLayer
  KSSampleBufferPlayer KSSubtitle KSVideoPlayer KSVideoPlayerView KSVideoPlayerViewBuilder
  LocalFileServer MEPlayerItem MEPlayerItemTrack MPVShader MediaPlayerProtocol MetalPlayView
  MetalRender MetalSubtitleView Model NSLayoutConstraint PassthroughDecode PipPlayerView
  PixelBufferProtocol PlayerFullScreenViewController PlayerSlider PlayerToolBar
  PlayerTransitionAnimator PlayerView Resample SeekView SettingsView SubtitleDecode SubtitleModel
  SubtitlePart SystemAudioTranslationSubtitleInfo UIKitExtend UXKit Utility VideoControllerView
  VideoPlayerView VideoToolboxDecode ViewExtension

RexDetails(38) DetailCells DetailHeroCell DetailRatingRailView DetailViewController
  MediaBindBrowserViewController MediaBoundFoldersViewController MediaDetailsAggregation
  MediaDetailsBackgroundView MediaDetailsCategorySectionView MediaDetailsDescriptionSheet
  MediaDetailsEpisodeItemView MediaDetailsEpisodesView MediaDetailsFileInfoView
  MediaDetailsHeaderView MediaDetailsJumpPageView MediaDetailsMockSheetSessions
  MediaDetailsMotion MediaDetailsNavigationBar MediaDetailsParentsGuideView
  MediaDetailsPlayButton MediaDetailsPressableView MediaDetailsRelatedView
  MediaDetailsResourceSectionView MediaDetailsSeasonBar MediaDetailsStillViewer
  MediaDetailsStudioView MediaDetailsTappableView MediaDetailsTintExtractor
  MediaDetailsViewController MediaDetailsViewModel MediaDetailsWatchlistTicket
  MediaFollowShowProgressViewController MediaRecognitionEditorViewController
  MediaResourcePickerViewController MediaTrailerPlaying OfflineDownloadDetail{ViewController,Views}
  OfflineDownloadSelectionViewController

RexDesign(31) AtmosphereView BannerNotice BottomToastStackView CellPlate FlowGradient
  FormKeyboardSupport LibraryAvatarView ListPlate OverlayCenter OverlayHostView PressScale
  PressShadow ProcessPlate RatingRailView ResourceBadgePackCenter ResourceBadgeRowView
  ResourceSourceIconView RexDino{Accessories,Canvas,Renderer,Session,Ticker,View}
  RexNavigationController RexProCardView SheetDetentBackground SurfaceStyles ToastMessage
  ToastWindowPresenter WatchlistTicketView

RexPlayerUIKit(25) BatteryView PlayerBottomPickerView PlayerBufferingIndicatorView
  PlayerControlsView PlayerDVD{KeyframeStage,NativeView,TransitionView}
  PlayerDanmuBlockedKeywordsEditor PlayerDanmuOverlayView
  PlayerDanmuSearchSheetViewController PlayerEpisodeCollectionView PlayerExternalPlaybackViews
  PlayerInteractionHUDView PlayerMenuButton PlayerMotionOrientationProvider
  PlayerNumericTextLabel PlayerPresentationSettingsSheetView PlayerResourceBadgeRowView
  PlayerSearchOverlayView PlayerSkipFloatButtonView PlayerStartSpecHUDView
  PlayerSubtitleSearchSheetController PlayerThumbnailPreviewView PlayerViewController

RexData(11) CloudKitSyncTransport DatabaseActor EpisodeCueHub EpisodeCueStore KernelMarkHub
  LoadScope MediaChangeCenter OfflineDownloadHub SyncEngine WatchSessionLedger
  WatchingRefreshScheduler

PreLoadIOContext(7) BDMVIOContext CacheDirectoryRegistry CacheIOContext HLSCacheIOContext
  LimitPreLoadIOContext PreLoadIOContext ReadCacheIOContext

RexCatalog(7) DriveFileProvider LoadScheduler MediaServerSession Pan115DriveFileProvider
  Persistence PlexAuthentication ResponseCache

ProAVPlayer(6) ConversionInfo ConversionToM3U8 LocalHLSServer ProAVPlayer RemuxerIO RemuxerIOAction
RexPlayerKSPlayer(5) KSPlayerDiscOptions KSPlayerPlaybackEngine KSPlayerSystemTranslationBridge
  PlaybackMemoryTelemetry
RexPlayerServices(4) RexDLNAExternalRouteProvider RexPlaybackSystemLifecycleProvider
  RexSpeechRecognitionProvider RexSystemPlaybackCoordinator
RexScript(4) ScriptPauseGate ScriptRequestCoalescer ScriptRequestGate
DoviMatrix(4) DoviProfile7FrameCompositor HDRVividFrameCompositor P5DisplayModel
RexPlayerCore(3) PlaybackPreload PlaybackResourcePreference PlaybackSession
WCDBSwift(3) ColumnTypeDecoder TableDecoder TableEncoder
RexBackend(2) TMDBClient TMDBRequestScheduler
DanmakuKit(2) DanmakuCell DanmuTextCell
Alamofire(7) DataRequest DownloadRequest Request RequestTaskMap Session UploadRequest WebSocketRequest
Nuke(6) AsyncPipelineTask AsyncTask Deprecated ImagePipeline ImagePrefetcher TaskFetchOriginalData
SwiftDraw(5) AsyncSVGView CanvasUIView SVGView UIImage+SVG View+Task
```

## 附录 B：未解析 / 未验证

- `Assets.car` 内的颜色、圆角、阴影数值（BOMStore 压缩，本机无 Apple 资产工具）
- `__swift5_types` / `fieldmd` 的完整结构体字段（可由 reflstr 部分推断，未逐条还原）
- 运行期网络流量（未抓包）
- 需账号的部分（AI 搜索、播放租约、PRO、iCloud、推送、Trakt 同步）只看到请求形状，未看到响应
- `__text` 段 62 MB 的函数体未反编译

---

## 19. 重构候选（按窟窿大小排，供你审）

### A. 数据层：三套从没接的中文源

| 源 | 端点 | 内容 | 价值 |
|---|---|---|---|
| 豆瓣热映 / 新片 | `/datas/rex/douban/latest_{trending,latest}.json` | 20 条/份，全带 TMDB id；豆瓣分 + 豆瓣评价人数（实测 95 776）+ 中文类型 + 中文出品国 | 中国大陆片占 7–9 条；豆瓣分比 TMDB 的 voteCount 有用 |
| 地区剧集 | `/datas/rex/regional-tv/<date>/<region>_series.json` | 8 地区（中文 40/欧美 40/英剧 10/台剧 7/港剧 0/日文 20/韩文 37/泰文 15） | 与你 18 个库同构 |
| 地区综艺 | 同上 `_variety.json` | 8 地区各 35–40 | 综艺库现在只能靠「最新添加」 |

三套都实测 200，且都带 `ReleaseDate` / `Popularity` / `VoteCount` / `genreItems[{id,中文名}]` / `isNew`。

### B. 弹幕：三处硬伤

| 项 | Rex | 我们 |
|---|---|---|
| 文件名 | `标题 SxxExx`（去括号、去「第N季」、中文数字转阿拉伯） | 直接拿媒体源显示名 |
| 请求体 | `fileName + matchMode:"fileNameOnly" + fileHash/fileSize/videoDuration` | 只有 `{fileName}` |
| 简体化 | `chConvert=1` | 没传，繁体弹幕原样出 |
| 回退链 | match → search/episodes → search/anime → bangumi | 只有 search/anime |

实测自建 danmu_api 全部支持这些参数。

### C. 播放器：缺的整块能力

1. **跳过片段** —— 片头/片尾/中间 × 自动/手动/关闭 × 提醒提前延后 + 手动打点 + 四个来源（含 **Emby 章节**）
2. **副字幕**（双语）+ 字幕翻译（本机 AI 或系统翻译）
3. **弹幕类型筛选**（滚动/顶部/底部）+ **关键词过滤**
4. **投屏（DLNA）**、画中画、截图、旋转、音频延迟、原盘版本
5. **起播规格 HUD**（`PlayerStartSpecHUDView`）：左上角显示分辨率/动态范围/编码/音频

### D. 详情页：缺的六个区块

剧照（可全屏浏览）· 预告与特辑（可自动播放）· 章节 · 待看（票根样式）· 追剧进度 · **从封面取主色做页面主题**

### E. 首页：从「写死」到「文档」

8 种版式 + 拖拽排序 + 分组 + 隐藏来源 + 分设备 + 导出 `.rex.home` + 内置模板名。
这是这次重构最大的分叉：不做，后面每加一个推荐行都要改代码；做了，加行就是改文档。

### F. 资源库

多线路（主 + 备用 + 别名 + 连通性测试）、`preferOriginalStrm`（**这正是 STRM 直连的开关**）、`searchDepth` 递归层数、关联字幕、未播放提醒、库分组。

### G. 可以不做的

AI 搜索（403）、播放租约 / PRO（需 Rex 账号）、Drivemby / 115 / 百度 / 光鸭 / 绿联 / 飞牛（每家一套 OAuth）、CloudKit / Trakt / 推送、模块加密、孵蛋抽奖。

---

## 20. 三个需要你拍板的

1. **首页要不要 widget 化** —— 决定后面所有界面怎么写。
2. **详情页要不要走 provider 聚合** —— 现在是「一个 Emby item」，Rex 是「一部片 + 多来源版本」。
3. **播放器要不要换内核路线** —— 现在是 Media Foundation + 自写 TS 虚拟 HLS；Rex 是 FFmpeg + libplacebo。前者省事，后者才有 Anime4K / DV P7 / 全格式。
