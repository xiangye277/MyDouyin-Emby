# MyEmby 审查记录

三级审查员（低 L1 / 中 L2 / 高 L3）对 `internal/emby` 与 `MyEmby` 的实现做了独立审阅，全部结论为 **changes**。下面按问题记录结论与处理。状态：✅ 已修复并复验，⬜ 记录在案（本阶段不做）。

## L1 低级审查（实现规范）

| # | 问题 | 位置 | 处理 |
|---|---|---|---|
| 1 | 切根页/搜索/开库时只清栈不停播放器，后台留下僵尸播放 | emby_ui.go / emby_state.go | ✅ 统一走 `embySelectRoot`：先 `embyStopPlayer` 再清栈 |
| 2 | Emby 的 `images` 缓存从不 `sweep`/`clear`，海报与像素无界增长 | emby_state.go | ✅ `embyView` 里 `defer e.img.sweep()`；登出/会话重置 `clear()` |
| 3 | suspend 不保存位置，回来从头播；`p.stopped` 不复位，二次停播漏发 `ReportStopped` | emby_player.go | ✅ `release`/`embyCheckpoint` 回写 `p.resume`；`embyOpenAt` 复位 `p.stopped` |
| 4 | Emby 搜索框复用抖音的 `a.query`，两个模式互相污染 | emby_ui.go | ✅ 改为 `embyApp.query` |
| 5 | 用假 404 表示「没有片源」，被 404 文案覆盖 | emby_player.go | ✅ 删除假 `APIError`，直接给准确文案 |
| 6 | `internal/emby` 的中文（画质名、登录/快速连接错误）没有 enText | emby/extras.go | ✅ 补 `原画（直连）` 等键，客户端错误经 `embyError` 后同样过 `tl()` |
| 7 | 新 chip 叫 `chip2`，与播放器 `chip` 混淆 | emby_ui.go | ✅ 改名 `embyChip` 并写明区别 |
| 8 | `firstNonEmptyStr`、`quickPoll` 缺前缀，与其它模式重名 | emby_state.go | ✅ `embyFirstNonEmpty`、`embyQuickPoll` |
| 9 | `embyDetail.scroll` 从未被 `TrackScroll` | emby_ui.go | ✅ 详情页 `TrackScroll(&d.scroll)` |
| 10 | `embyPage.player` 只写不读 | emby_state.go | ✅ 删除 |
| 11 | 测试里 `_ = io.Discard` 残留 | emby_test.go | ✅ 删除 |
| 12 | 客户端死代码：`PlayInfo`、`Playback`、`Search`、播放列表端点、未读字段 | emby/*.go | ✅ 删除（播放列表整块移除，见 L3 #6） |
| 13 | `⌘1..⌘8` 注释过期 | mode.go | ✅ 改为 ⌘1..⌘9 |
| 14 | 徽标注释说「不是嵌入资源」与 `//go:embed` 相反 | logo.go | ✅ 改写 |
| 15 | `setup.info.Version` 永远为空，拼接出悬空分隔符 | emby_ui.go | ✅ 只在非空时拼 |
| 16 | `embyEscape` 返回 bool 但调用方丢弃 | emby_state.go / app.go | ✅ 改为无返回值 |
| 17 | 客户端 `Item.Label()` 拼展示文案，且与 UI 的 SxxEyy 重复 | emby/emby.go | ✅ 移到 app：`embyItemLabel` / `embyEpisodeCode` |

## L2 中级审查（协议、并发、健壮性）

| # | 问题 | 位置 | 处理 |
|---|---|---|---|
| 1 | `PlaybackInfo` 用 GET 传协商参数，服务器不返回 `TranscodingUrl` | emby/extras.go | ✅ 改 POST（`PlaybackInfoRequest` + `DeviceProfile`），405/404 回退 GET |
| 2 | 只在头里带 token，部分部署只认查询串 | emby/emby.go | ✅ `doURL` 统一补 `api_key`，头与查询串都带 |
| 3 | `PlayURL` 只在码率上限时才用转码，内嵌字幕选择静默无效 | emby/extras.go | ✅ 内嵌字幕/超码率优先转码；无地址且可转码时自建 `master.m3u8` |
| 4 | 播放上报恒为 `DirectStream` | emby/extras.go | ✅ `Progress.PlayMethod` 由选路结果填 DirectPlay/DirectStream/Transcode |
| 5 | `emby.Client.cfg` 跨 goroutine 无锁读写 | emby/emby.go | ✅ `sync.RWMutex` + `snapshot`，登录/登出/图片/上报各自取快照 |
| 6 | 详情 `gen` 归零导致旧结果覆盖新条目 | emby_state.go | ✅ gen 单调递增 |
| 7 | 快速连接轮询无上限、读共享状态、登录后不停 | emby_state.go | ✅ 3 分钟截止、按 secret 匹配、成功/登出即停 |
| 8 | `embyCheckpoint` 在 goroutine 里读会被改写的字段 | emby_state.go | ✅ 启动前拷贝 itemID/sourceID/session/position/method |
| 9 | 401 只显示文案，不清理登录态 | emby_state.go | ✅ `embyErrorText`：401/403 清 token、清会话、回服务器页 |
| 10 | 暂停/停止时位置不回写，详情页“继续播放”过期 | emby_state.go | ✅ `embyRememberPosition` + `embyPatchUserData` |
| 11 | 自签名 HTTPS 只覆盖 API/图片，播放流仍证书失败 | emby_player.go | ✅ 流改用 `svc.HTTPClient()`（同一 Transport） |
| 12 | 剧场按钮先全屏后被 `embyStopPlayer` 取消 | emby_ui.go | ✅ 先开播再 `setFullScreen` |
| 13 | 详情剧集失败被吞成「没有选集」 | emby_state.go | ✅ 失败进错误卡片并保留重试 |
| 14 | 换账号/换服务器残留旧库、旧收藏、旧搜索 | emby_state.go | ✅ `embyResetSession` 统一清空 |
| 15 | 长剧一次渲染几百个选集 chip | emby_ui.go | ✅ 默认 60 集 + 「显示全部 N 集」 |
| 16 | 发现循环对非超时错误空转 | emby/extras.go | ✅ 非超时错误直接退出 |
| 17 | 打开片源无超时，卡在「载入中…」 | emby_player.go | ✅ 由 `http.Client` 超时兜底（30 s），错误进重试路径 |

## L3 高级审查（产品、交互、架构）

| # | 问题 | 处理 |
|---|---|---|
| 1 | 播放器没接全局快捷键（空格/←→/H/Y/[ ]） | ✅ `seekBy`、`playerKeys`、`playPause` 加 `modeEmby` |
| 2 | 播放页收藏只回写详情，永远无法取消收藏 | ✅ `embyPatchUserData` 同步详情/列表/书架/播放器 |
| 3 | 播放页缺「标记已看」 | ✅ 播放页标题栏补按钮 |
| 4 | 合集（BoxSet）三条路径都走不通 | ✅ boxsets 库按 BoxSet 查询；合集详情列子项并提供「播放全部」 |
| 5 | Dock/搜索/开库清栈不停播放器 | ✅ 见 L1 #1 |
| 6 | 播放列表端点只被测试调用 | ✅ 整块删除，矩阵不列该能力 |
| 7 | 错误卡片复制 `rrErrorBanner` | ✅ 改为委托 `rrErrorBanner` |
| 8 | 网格 key 三页共用 `emby-grid` | ✅ `emby-grid:lib|search|fav` |
| 9 | 音乐/照片库可点进去但永远为空 | ✅ 标注「暂不支持」且不可点 |
| 10 | 搜索空串无反馈 | ✅ toast「请输入要搜索的内容」 |
| 11 | UI 直接改 `embyApp` 状态 | ⬜ 已把清栈/播放器收起收敛到 `embySelectRoot`；筛选类字段仍在渲染里赋值，后续统一 |
| 12 | 每次收藏都整页重拉收藏列表 | ✅ 改为 dirty 标记 + 首页书架就地增删 |
| 13 | 详情对同一 item 发两次请求（Item + People） | ✅ `Item` 带 `People` 字段，一次请求 |
| 14 | 测试缺口：收藏、续播、401、Episode→Series、app 侧导航 | ✅ 补 `SetFavorite`/`Resume`/错误解码/`Item.People`，新增 app 层导航与登出测试 |
| 15 | `review.md` 缺失 | ✅ 本文件 |

## 复验

- `go build ./internal/app/ ./internal/emby/`：通过
- `go vet ./internal/app/ ./internal/emby/`：通过
- `go test ./internal/emby/`：通过
- `go test -run 'TestEmby' ./internal/app/`：通过（导航/返回/登出清态/收藏回写）
- `go test -run 'TestEnglishHasEveryString|TestShownTextGoesThroughTl' ./internal/app/`：通过

## 记录在案、本阶段不做

- 音乐、照片、直播电视：需要独立的音频/图片/直播播放器，本模式定义为视频客户端。
- 播放列表：客户端端点已删除，避免「只有测试在调」的死代码。
- 远程控制/投屏/下载/元数据编辑：属于 Emby 生态的额外能力，不在本次范围。
- UI 层筛选字段的就地赋值（L3 #11）：已收敛清栈与播放器生命周期，剩余为样式一致性问题。
## 2026-12-07 复验：窗口缩放、弹幕设置、显示区域

用户报告三项：窗口放大画幅不跟随、弹幕设置面板能开但点不动、全屏下显示区域无效果。

| # | 级 | 发现 | 处理 |
|---|---|---|---|
| 1 | L3 | 播放页复用 `rrPageInset`，内容宽被 MyRenren 的 1500 px 阅读宽卡住，2560 宽窗口里画面停在 1500 | ✅ 新增 `embyPageInset`/`embyPlayerInset`，播放页只留 16 px 边距，页面跟着窗口变宽 |
| 2 | L2 | `showsPlayer()` 没有 `modeEmby` 分支，播放时最小尺寸仍是 960×620，窗口拖小被弹回 | ✅ 加 `case modeEmby: return a.embyPlaying()`，与其它播放模式一致 |
| 3 | L2 | 弹幕 chip 菜单与齿轮面板共用 `p.dm.menuOpen`，两层同时打开，上层吃掉下层点击 | ✅ 加 `dm.settingsOpen`，两者互斥；Esc 一并关闭 |
| 4 | L3 | `dmLaneCount` 被 `dmLanesMax = 24` 截断：1392 行画面下 半屏=22、3/4屏=24、满屏=24，且 24 轨只铺 720 px | ✅ 上限提到 96（4K 最小字号的容量），只当守卫不当限额 |
| 5 | L3 | **根因**：`placeIn` 只取「最上面一条空轨」，稀疏片源（0.5 条/秒，同屏 4–5 条）永远挤在顶部 5 轨，所以区域比例只是上限、从不起作用 | ✅ 在空轨中按黄金比步进选轨（`dmSpread`），密时自然回落到紧凑排布 |
| 6 | L3 | 满屏时最下几轨压在常驻控制栏下 | ✅ 弹幕带下沿让出 `embyControlsH = 96` |

复验：`go vet ./internal/app/` 通过；`go test -run 'TestDanmaku|TestEmby|TestEnglishHasEveryString|TestShownTextGoesThroughTl|TestBili|TestRenren'` 通过；
新增 `danmaku_area_test.go`（四档区域必须递增、满屏≥90% 画面高、稀疏弹幕必须跨到 1/4 屏以下）。
既有 `TestDanmakuHoverLetGoFliesAcross` 依赖「两条弹幕同轨」，改为显式把第二条放进同轨后继续验证按住/放开。
## 2026-12-07 增补：字幕开关与具体设置

用户要求「字幕也要设置开关以及具体功能」。此前 Emby 只有轨道选择，没有样式/位置/偏移，而 `subtitlesOff`
在 Emby 里除了设置页那个开关外无入口，且选轨不会把它打开（选了字幕还是不显示）。

| # | 级 | 发现 | 处理 |
|---|---|---|---|
| 1 | L3 | Emby 播放器无字幕设置入口，只有轨道列表 | ✅ 字幕 chip 旁加齿轮 `embySubSettingsButton`，独立 `subSetOpen`，与轨道菜单、弹幕菜单互斥 |
| 2 | L2 | `字幕样式/位置/偏移` 三处硬编码：`Background(0,0,0,0.62)`、`Bottom(96)`、无偏移 | ✅ 抽出 `captionLook`/`captionBottom`/`captionTime`，六个播放器（Emby、B站、TVBox、YouTube、TikTok、AI 字幕）统一走同一套外观 |
| 3 | L2 | 选了字幕轨仍可能不显示（`subtitlesOff` 未复位） | ✅ `embyPickSubtitle(index>=0)` 复位 `subtitlesOff` |
| 4 | L2 | 字幕 chip 在关闭时不显示状态 | ✅ 关闭时显示「字幕关」且不高亮 |
| 5 | L3 | TVBox / B站 字幕不吃全局 `subtitlesOff` | ✅ 一并接入，开关对各播放器一致 |
| 6 | L2 | `embyOffsetText` 按整秒格式化，0.5 秒偏移会显示成「0 秒」 | ✅ 新增 `captionDelayText`，保留半秒 |

新增选项（均即时生效并写入 `settings.json`）：显示字幕、字号（小/标准/大/特大）、
字幕样式（描边/半透明底/无）、字幕位置（靠下/居中/较高）、时间偏移（±0.5 秒步进，±5 秒封顶）、重置。
设置页「字幕与弹幕」组同步提供字幕样式、字幕位置、字幕时间偏移。

复验：`go build ./internal/app/ ./internal/emby/ ./internal/media/ .` 通过；`go vet ./internal/app/` 通过；
`go test -run 'TestCaption|TestSubtitle|TestPicking|TestEnglish|TestShownText|TestEmby|TestTv|TestBili|TestYT|TestAISub|TestPlatform'` 通过。
新增 `subtitles_settings_test.go`：默认貌、半秒格式化、齿轮点击后四个选项确实改到状态。
`go test -short ./internal/app/` 仍有 5 个既有环境性失败（权限 666、浮点 573.0791/573.0792、帧节拍、副栏布局、伴侣导出），与本改动无关。
## 2026-12-08 控制栏重做（L1/L2/L3）

用户：「Emby 播放器控制栏，全面重新设计，太乱七八糟了」。原栏是 15 个控件平铺、常驻不隐藏、两个齿轮图标重复出现。

L1 卫生 / L2 状态与并发 / L3 产品，逐条：

| # | 级 | 发现 | 处理 |
|---|---|---|---|
| 1 | L3 | 栏常驻，永远压着画面底部一条 | ✅ 接 `hgStageHUD`：动指针出现、静止 2.5 s 淡出并隐藏光标；暂停/拖动/载入/出错/菜单开/指针在栏上/在顶栏上，一律钉住 |
| 2 | L3 | 15 个控件平铺，无分组无主次 | ✅ 一行三组，1px 竖线分隔；`fitBar` 按宽度逐级取舍 |
| 3 | L3 | 弹幕设置、字幕设置两个齿轮图标并列（同一图标两个用途，点开还串的是同一个 bool） | ✅ 两个齿轮删除，设置并进各自 chip 的面板；`dm.settingsOpen`、`embySubSettingsButton` 一并移除 |
| 4 | L3 | 没有倍速控件（Emby 只能靠快捷键） | ✅ `embySpeedMenu` + `speeds[modeEmby]`，菜单一次只开一个 |
| 5 | L3 | 没有音量控件 | ✅ 复用 `a.volumeButton`（带滑杆同一 hover 区） |
| 6 | L3 | 只有一个「剧场」按钮走 `setFullScreen`，没有网页全屏 | ✅ 网页全屏 / 全屏 各一 |
| 7 | L2 | 39 条字幕轨道的菜单把面板顶出画面 | ✅ 轨道列表 `ui.Scroll().Height(min(条数*30+2, 200))`，先写了 headless 探针确认 popover 内定高滚动能正确布局 |
| 8 | L2 | **`embyBarBase` 402 > 最窄窗口 400**，`fitBar` 在最窄时把全屏按钮也丢掉，用户可能没有出路 | ✅ base 降到 217（只留 padding/播放/时间/全屏），全屏按钮改为**永不参与取舍**；集数按钮纳入取舍。新增 `TestEmbyBarKeepsTheWayOutWhenNarrow` 断言 400 宽下「全屏」仍在且不出界 |
| 9 | L2 | **`embyControlsH` 与栏实际高度差 8 px**（进度条自带 `Margin(0,4)`，margin 在 height 之外），字幕会压进栏里 | ✅ 去掉该 margin，`embyControlsH` 现在等于 24+18+6+44+10=102，是栏的真实高度 |
| 10 | L2 | **全屏时状态徽标与标题行重叠**（都在画面顶部左侧 12 px） | ✅ `embyStateRow` 增加 `top` 参数，网页全屏/全屏时下移到 46 |
| 11 | L1 | 字幕大小有两份列表（`subSizes` 结构体 + `subSizeScales` dmChoice），会各自漂移 | ✅ `subSizes` 由 `subSizeScales` 生成 |
| 12 | L2 | 弹幕 chip 与字幕 chip 共用一个 `&p.dm.menuOpen` 的旧 bug | ✅ 随 #3 一起消失；新增 `openMenu`/`closeMenus`，栏上永远只有一个菜单 |
| 13 | L3 | 全屏/网页全屏没有返回、标题、收藏、标记已看 | ✅ `embyStageTop`：返回、标题、`第 N / M 集`、收藏、标记已看，跟栏同淡入淡出，网页全屏下可拖窗 |
| 14 | L3 | 左上角一排彩色胶囊徽标（绿/橙底色）视觉噪 | ✅ 改一行带阴影小字 `直连 · 2160p · HEVC · 79.0 Mbps · EAC3 6ch`，并跟栏一起淡出 |
| 15 | L2 | 进度条播放时不重绘（跳格），拖动时时间不动，无悬停时间 | ✅ `AnimationFrameRate(progressFPS)`；拖动时时间跟手；悬停显示目标时间气泡；无片源不可拖 |

复验：
- `go build ./internal/app/` 通过；`go vet ./internal/app/` 通过
- `go test -run 'TestEmbyBar|TestEmbySubtitleMenu|TestEmbyDanmakuMenu'` 通过（6 条，新增 `emby_bar_test.go`）
- `go test -run 'TestEmby|TestCaption|TestPicking|TestDanmaku|TestEnglish|TestShownText|TestTv|TestBili|TestYT|TestAISub|TestPlatform|TestControls'` 通过
- `go test -short ./internal/app/ ./internal/emby/ ./internal/danmu/ ./internal/media/`：
  **5 条 app + 1 条 media 失败在干净 HEAD `5fca241` 的 `base-worktree` 上逐字复现**（见下），另有 `TestSpeedKeys`/`TestSpeedKeysMyTV`/`TestSideBarFitsTheSidePane`/`TestHGPlayerListEpisodesErrorDoesNotLoopLoading` 在不同轮次随机失败 —— 基线同样随机（`base -v` 第 3 轮出现 `TestHGPlayerListEpisodesErrorDoesNotLoopLoading`），属负载敏感的时序抖动，非本次回归。

既有失败（基线复现）：
- `TestCompanionServiceServesAPairedTV`（伴侣导出内容断言）
- `TestCommentListLoadsMoreOnScroll`（浮点 573.0791 vs 573.0792）
- `TestSettingsBackupThroughWebDAV`（Windows 文件权限 0666 vs 0600）
- `TestPacedSeek`（1.5 s 内 30 帧的节拍断言）
- `TestSplitPickerShowsDramaPosters`（副栏布局）
- `TestExposeProxyDASHPlaysWithBothTracksInFFmpeg/flac`（FLAC 不入 remux bridge）
## 2026-12-08 模块融合与苹果设计语言

用户：融合 Rex 的模块，并把 Emby 界面做成苹果设计语言。

| # | 级 | 发现 | 处理 |
|---|---|---|---|
| 1 | L3 | 模块数据只存在于 Rex 的 JS 脚本里，客户端没有可用的模块层 | ✅ 新建 `internal/rex`：Module（ID/Title/Subtitle/Param/Cache/load）+ 统一 Item + 按模块声明时长的缓存；7 条单测 |
| 2 | L3 | 数据源需实测，不能凭文档写 | ✅ 直连 `assets.rexnow.tv` 五个 feed 全 200；`latest.json` 按星期分组、条目带 `tmdb_info`；图片为 TMDB 路径 |
| 3 | L3 | 发现页要有「条目 → 能不能播」的落点，否则只是陈列 | ✅ `embyPlayRexItem`：库内按标题搜 Movie/Series，归一化比对（去标点/空格/年份），命中开详情，未命中开搜索并提示 |
| 4 | L2 | **「今天」与「星期二」取值相同**，控件按值匹配时显示成星期几 | ✅ 今天 用自己的值 `今天`，`Daily` 里再解析为具体星期；单测同步 |
| 5 | L2 | 39 条字幕轨道那样长的模块行会把页面撑爆 | ✅ 每模块横向 `ScrollHorizontal`，默认 12 张，`查看全部` 展开到 60 |
| 6 | L2 | 一个模块的 feed 挂了会拖垮整页 | ✅ 每个模块独立 `gen/loading/err`，失败只降级该行，页面给出 `embyErrorCard` 可重试 |
| 7 | L1 | 图片来自第二个 host（TMDB），要复用同一个图片缓存 | ✅ `embyImg` 走 `e.img.getSized`，与库内海报共享缓存与并发上限 |
| 8 | L3 | 界面是「功能拼装」而非设计语言 | ✅ 新增 `apple.go`：13/15/22/32 的字号阶梯、10/14/20 的圆角、4pt 间距网格、`appleLargeTitle`、`appleSectionHead`、`appleSegmented`、`appleMaterial`；首页/媒体库/收藏/搜索/详情/发现统一走它们 |
| 9 | L3 | 筛选与类型是一排 chip + 菜单，层级混乱 | ✅ 选项 ≤4 的（搜索类型、分类）改 `appleSegmented` 分段控件；选项多的（星期、排序、类型）仍走菜单，避免八段挤爆 |
| 10 | L2 | 详情页标题 26、书架标题 16、首页标题 22，三级不成体系 | ✅ 统一到 32/19/15/13/11.5 五级，详情大标题 30，书架标题 19 |
| 11 | L1 | 卡片悬停只升 2px、圆角 10，与苹果的层叠感不符 | ✅ 圆角 14、升 4px、阴影 `0,16,34,-12` |
| 12 | L2 | 发现页的测试要能脱离网络 | ✅ 用 `httptest` 假 feed + `a.posted` 通道驱动，断言五个模块与来源说明；`TestEmbySameTitleIsOneFilm` 覆盖标题归一 |

复验：`go build ./internal/app/ ./internal/rex/` 通过；`go vet ./internal/app/ ./internal/rex/` 通过；`go test ./internal/rex/` 7 条通过；
`go test -run 'TestEmbyDiscover|TestEmbySameTitle|TestEmby|TestEnglish|TestShownText'` 通过。真机：发现页五个模块出图，海报为 TMDB 真图，标题/参数/查看全部就位。


---

# 第二轮：详情页全量 TMDB + 卡片只留剧名（2026-12-08）

范围：`internal/meta/{tmdb.go,tmdb_rich.go,meta.go}`、`internal/netproxy/dns.go`、`internal/emby/{emby.go,insecure.go}`、`internal/app/{emby_detail.go,emby_ui.go,emby_match.go,emby_state.go,emby_board.go,emby_hero.go,i18n_en.go}`。
三级审查全部给出 **changes**，逐条如下。状态：✅ 已改并复验　⬜ 记录在案，本阶段不做。

## L1 低级审查（实现规范）

| # | 问题 | 位置 | 处理 |
|---|---|---|---|
| 1 | `embyMoney` 用 `fmt.Sprintf("%.2f")` + `TrimSuffix(".00")`：`120000000` 出「1.20 亿美元」，`45000000` 出「4500.0 万美元」 | emby_detail.go | ✅ 改 `strconv.FormatFloat` + `trimZeros`，`1.2 亿美元` / `4500 万美元` |
| 2 | 新加 39 条中文没有英文 | i18n_en.go | ✅ `TestEnglishHasEveryString` 抓出全部并补齐 |
| 3 | 10 处 `ui.Text` / `Label` 直接吃中文，没过 `tl()` | emby_detail.go / emby_ui.go | ✅ `TestShownTextGoesThroughTl` 抓出，逐处包 `tl()` |
| 4 | 两处 enText 键重复（`展开全部`、`%s 人评分`）→ map 字面量编译错 | i18n_en.go | ✅ 去重（保留原有那条） |
| 5 | `Opacity(onOff(hint, 1, 0.86))` 传 `float64`，`Opacity` 要 `float32` | emby_detail.go | ✅ 显式 `float32(1)` / `float32(0.86)` |
| 6 | `tmdbExtras.Origin`（`origin_country`）读进来没人用 | tmdb_rich.go | ✅ 删除，不留死字段 |
| 7 | `embyDetailFacts` 里 `!strings.EqualFold(original, m.Title)` 在 `m == nil` 时是否会崩 | emby_detail.go | ✅ 已核：`embyOriginalOf(nil)` 返回 `""`，`original != ""` 先短路，`m.Title` 不会被求值 |
| 8 | `dialAny` 的 goroutine 若 ctx 被取消会不会漏写 channel | netproxy/dns.go | ✅ 已核：channel 缓冲 = 地址数，每个 goroutine 必写一次，不阻塞不泄漏 |

## L2 中级审查（行为、并发、健壮性）

| # | 问题 | 位置 | 处理 |
|---|---|---|---|
| 1 | **刷新失败会被每帧重试**：`embyEnsureMatch` 对「已有但过期的匹配」跳过了 `matchFailed` 判断，`V` 又只在成功时才升，于是详情页每帧发一次 TMDB 请求。原来是 `!known && e.matchFailed[id]` | emby_match.go | ✅ 改为 `e.matchBusy[id] \|\| e.matchFailed[id]`；失败**无论新旧**都记 `matchFailed`，老匹配继续画。新增 `TestAMatchThatCannotBeRefreshedIsNotAskedForEveryFrame`（假 500，连调 5 次断言 0 新请求） |
| 2 | 老匹配（`V<2`）升级走 `embyResolve` 会重新搜索，可能把一部已经对上的片换成同名的错片 | emby_match.go | ✅ 有 TMDB id 时只 `TMDBWork(ctx, kind, id)` 重读，**不搜索**；`Manual` 保留。`TestAnOldMatchReadsItsEntryAgain` 断言没发 `/3/search/multi` |
| 3 | 「文字有了、图全裂」：`emby.Client` 的 `applyTransport` 把 `Transport` 设为 `nil`（Go 默认拨号），TMDB 图片走的是它，DNS 一被污染图片全挂 | emby/emby.go | ✅ 用 `http.DefaultTransport.Clone()` + `netproxy.FallbackDial`；`insecure` 分支同样接上 |
| 4 | 详情页每帧调两次 `embyEnsureMatch`（`embyDetailView` 与 `embyDetailHero` 各一次） | emby_ui.go | ⬜ 保留：hero 也会被单独挂载（测试里就这么用），重复调用只是一次加锁的 map 查找，去重会让两处耦合 |
| 5 | `embyOpenTitle` 没有「正在找」去抖，连点会发多次搜索 | emby_detail.go | ⬜ 记录：点一次就切页面/开详情，连点的实际影响是一次多余请求 |
| 6 | `applyTransport` 每次 `SetConfig` 新建 transport，旧连接池不显式关 | emby/emby.go | ⬜ 记录：`SetConfig` 只在登录、改地址、换 key 时调用，量级可忽略 |
| 7 | `emby-matches.json` 每片涨到 3–6 KB（20 演员 + 12 推荐） | emby_match.go | ⬜ 记录：100 部约 0.5 MB，与 settings 同目录可接受；真要瘦身就只存 id 再按需拉 |
| 8 | 稀疏条目下页面会「空一块」（国产片常见 tagline/预告片/演员全空） | 全局规则 | ✅ 刻意：空的不画、不占位、不编造。文档第 6 节末写明 |

## L3 高级审查（分层、一致性、可维护性）

| # | 问题 | 处理 |
|---|---|---|
| 1 | DNS 兜底最初写在 `internal/meta`，但 TMDB 图片是 `internal/emby` 用自己的 client 拉的，两边会不一致 | ✅ 下沉到 `internal/netproxy/dns.go`，两边共用 `netproxy.FallbackDial`；`meta` 不再拥有网络策略 |
| 2 | 卡片标题与页面标题混在一个 `embyItemTitle` 里，改一处会全站变 | ✅ 拆 `embyCardTitle`（卡片 = 剧名）与 `embyItemTitle`（页面/玩家 = 剧名 · 集名），职责写进注释 |
| 3 | 详情页取值散落在 UI 里，谁都直接摸 `m.Detail` | ✅ 全部收进 `emby_detail.go` 的 `embyXxxOf(m)` 系列，页面只调函数；`Detail` 为空（老匹配）时函数自己回落 |
| 4 | 页面长度失控（原 `embyDetailView` 400+ 行） | ✅ 拆成 hero / overview / cast / trailer / facts / recommends / rec 卡七个函数，`embyDetailView` 只负责顺序 |
| 5 | 字段清单只存在于代码里，无法核对「TMDB 的字段到底用了哪些」 | ✅ `docs/emby/tmdb.md` 第 6 节逐行列表，与 `tmdb_rich.go` 一一对应 |
| 6 | 加密解析器只问一个，而不同解析器返回不同 CDN 边缘（实测 AliDNS 给 `103.73.161.52` 不通、`doh.pub` 给 `65.9.130.126` 通） | ✅ 四个解析器并发问、候选地址并发试连、胜者记 12 小时 |
| 7 | 安全：兜底会不会让坏答案冒充站点 | ✅ 已核：TLS `ServerName` 是域名，证书照常校验；DoH 请求本身 `Proxy: nil`，不会绕回代理死循环 |
| 8 | 健康网络被兜底拖慢 | ✅ 顺序是「系统答案 2 s → 解析器」，`TestAnAddressThatWorksIsTakenAsItIs` 断言网络正常时一次解析都不发 |

## 复验

```
gofmt -l（本轮 17 个文件）                    无输出
go build ./internal/app ./internal/meta ./internal/netproxy ./internal/emby   通过
go vet   同上三包                              通过
go test ./internal/netproxy ./internal/meta ./internal/emby -short            通过
go test ./internal/app -short                  6 条失败，全部在基线 5fca241 逐字复现
go test ./internal/app -run 'TestEmby|TestEveryDock|...|TestAMatchThatCannotBeRefreshed'  通过
真 Key 实盘（无代理、DNS 被污染）：
  TestLiveThroughTheDialer       魔法秘境 5.43s / 20 演员 / 9 关键词 / PG / 12 推荐
  TestLiveEntryParses            两京十五日 17 演员 / 分级 15 / 预告片 ✓
  TestLiveImageThroughTheDialer  200 OK 113289 bytes 1.71s
发布包：C:\Users\Administrator\Desktop\MyEmby\douyin.exe  33 074 688 B，启动无 stall、无 panic
```

**仍然等人工测的**：详情页在新的编译器下排版是否合眼（海报高度、详细信息两列宽度、主演横拉手感），以及「接下来」卡片只剩剧名后的观感。这些截图我不代拍。

## 追补：标题里的「剧名 · 集名」残留（同日）

上一轮把**卡片**改用 `embyCardTitle`，但拼接本身在 `embyItemTitle` 里，而它同时喂着**详情页大标题（标题艺术与柔光）、顶栏、播放器**。所以用户在看「接下来」打开的剧集页时，仍能看到 `隐剑鬼爪 · 双帝之战`。

| # | 级别 | 问题 | 处理 |
|---|---|---|---|
| 1 | L2 | 拼接在源头：`embyItemTitle` 对 Episode 返回 `SeriesName + " · " + Name`，四处在用 | ✅ `embyItemTitle` 只返回作品名（Episode → 剧名）；删掉这轮加的 `embyCardTitle`（它变成同义词），四处调用点统一 |
| 2 | L2 | 删掉拼接后，剧集页会丢掉「这是第几集」 | ✅ 新增 `embyEpisodeLine`，把 `第 7 集 · 双帝之战` 放进详情页元信息行首位 |
| 3 | L1 | 播放器副行 `p.series.Name` 回填会与标题重复 | ✅ 删掉该分支，副行只留 `S01E07` / 第 x 集 / 服务器名 |
| 4 | L1 | 只改调用点会漏掉以后新增的页面 | ✅ 测试直接从源头断言：`embyItemTitle` / `embyTitleOf` 对剧集都等于剧名，且不含 `·`、不含集名；另加页面级 `TestAnEpisodesPageNamesItsShowOnThePage`（挂载真实详情页，断言没有 `隐剑鬼爪 · ` 这种文本、且存在 `第 7 集`） |

复验：`gofmt -l`（7 个文件）无输出；`go vet ./internal/app/` 通过；Emby 相关 25 组测试全过；`go test ./internal/app -short` 仍是基线那 5 条。发布包 33 094 144 B，pid 22032，无 stall/panic。

## 追补：剧名 logo 与海报的融合（同日，第三轮）

用户第二次指出这块：「logo 与剧目海报融合效果不好，logo 太小并与背景封面明显分层」。上一版用的是「柔光副本」——把 logo 缩到 40px、模糊、alpha 乘 0.30、再放大到 640，单独画在横幅左下。问题不在参数，在结构：

| 症状 | 真因 |
|---|---|
| logo 太小 | 详情页 58px / 首页 61px，而横幅高 300–360：**17%**。真正的问题不是"小"，是小 logo 压不住一块 486px 高的柔光，两者根本不是同一个东西 |
| 明显分层 | 柔光副本的锚点是 `Left(0).Bottom(0)`，logo 在 `padding-left:26`；一个是 486px 高、一个 61px 高 —— **两者尺寸差 8 倍、左边缘差 26px**，所以「光」不在名字周围 |
| 贴上去的感觉 | logo 用 `Shadow(0,4,20,0,0.45)` 单独画一层硬阴影；柔光副本本身是 30% 白，在暗底上就是一块灰板，有形状可辨 |
| 背景"糊" | `embyImg` 按 URL 缓存，先被卡片以 640 宽解码，横幅拿到的就是 640 → 拉到 1400 宽。**清晰的名字 + 糊的背景 = 两张图** |
| 名字落在亮处 | 文字块 `Padding(hh*0.30, …, 22, …)` 且 `Justify(Start)`，内容顶在 padding 上沿 —— 名字停在渐变最弱的位置 |

### 改法：把名字和它的暗底烘成一张图

新 `internal/app/emby_logoart.go`：

- `logoPlateImage(data, px)` —— 把 logo 缩放成 `px` 高，**在四边留出暗底的余量**（左右/上 0.5×px，下 0.15×px），暗底 = 把 logo 的 alpha 缩到 1/3、模糊（`px/12` 圈）、按 0.62 强度涂黑，再放大回原尺寸叠在名字下面
- **明暗自适配**：`logoIsDark()` 采样不透明像素的平均亮度，`< 96/255` 就改用白色暗底（0.46），否则深色名字压在深背景上会看不见
- `embyLogoPlate(url, h)` —— 按 `url@像素高` 缓存；**原始字节也缓存**，改窗口大小重建不重新下载
- `embyTitleArt()` 直接画这张图：`Height(h*(1+0.5+0.15))`、`Left(-h*0.5)`、`Bottom(-h*0.15)`，暗底溢出到名字的框外面，**没有矩形可看**
- 尺寸：`embyHeroLogoH()` = 横幅高的 **30%**（46–132 夹取）——详情页 90px、首页 108px
- 删掉 `emby_soft.go` 整个文件（柔光副本、`embySoftArt`、`softBitmap`、`embyArtFade`），`blurRGBA`/`boxPass` 移进新文件

配套：

| 改动 | 位置 |
|---|---|
| 横幅底部补一层左侧暗角 `LinearGradient(black 0.44 → 0, 90°)`，宽度 62%，给名字一个稳定的底 | 三处横幅 |
| 底部渐变从 `0.78h` 扩到 `0.86h`，暗角与渐变叠出"摄影暗角"而不是"遮罩" | 同上 |
| 文字块 `Justify(ui.End)` + `Padding` 收到 `heroPadX/heroPadY`（24–40 / 18–30），**贴在横幅地面上** | `embyTitleBlock` |
| 文字颜色随主题：暗色白、亮色 `pal.strong`；行/简介带 0.86/0.72 透明度 | `heroWord/heroLine/heroSoft` |
| `embyHeroImg()` —— 横幅图片用 `@hero:` 前缀的独立缓存键、1600 宽解码，**不再被卡片的 640 拖累** | `emby_state.go` |

### 逐项验证

| # | 级别 | 问题 | 处理 |
|---|---|---|---|
| 1 | L1 | `ui.LinearGradient` 不是函数，是结构体 `{From,To,Angle}` | ✅ 改结构体字面量 |
| 2 | L1 | `e.dl.Has()` 返回两个值，写成单值判断 | ✅ `if _, kept := …` |
| 3 | L2 | 暗底若四周等宽，会盖住名字正下方的信息行（黑色压在白字上） | ✅ 下方余量收到 0.15×px，上方 0.5×px |
| 4 | L2 | 名字很宽时会顶出横幅 | ✅ `heroArtMaxW` = min(760, 58% 窗宽)，超出时整张图等比缩小 |
| 5 | L2 | 亮底片上深色 logo 看不见 | ✅ `logoIsDark` → 白色暗底 |
| 6 | L2 | 每帧重新合成一张 400×165 图 | ✅ 按 `url@px` 缓存，原始字节也缓存 |
| 7 | L3 | 三处横幅（首页/详情/发现）各写一遍 | ✅ 全部走 `embyTitleBlock` + `embyTitleArt` + `embyHeroImg` |
| 8 | L3 | 旧测试断言"有一层柔光" | ✅ 换成 `TestTheNameCarriesItsOwnShade`（暗底在名字上方、向外淡出、到边缘接近 0）与 `TestTheBannerDrawsTheNameAtItsOwnSize`（红条高度 = 请求高度的 1/3，且控件贴地 8–40px） |

### 眼看的验证

`internal/app/emby_shot_test.go`（`MYEMBY_SHOT=<dir>` 才跑）用真服务器把两块横幅渲成 PNG：

```
banner of "名侦探柯南：独眼的残像"
detail-hero.png / home-hero.png
```

裁出左上角交给看图：

```
(1) logo 周围有没有可见的方形暗块或硬边？  → 没有
(2) 笔画边缘有没有柔和的暗底承托？          → 有，不是方块底板
(3) logo 占横幅高度多少？                  → 28%–30%
```

改前同一位置是：黑色背景上一行 240px 的灰色大字（柔光副本还没好时走的文字兜底）+ 一块暗灰矩形 + 58px 的小 logo。

### 复验

```
gofmt -l（8 个文件）                      无输出
go vet ./internal/app/                    通过
Emby 相关 32 组测试                        全过
go test ./internal/app -short             6 条，全部是基线那几条（SpeedKeys 本身是 flaky）
发布包 33 099 776 B，pid 26160，无 stall/panic
```

## 追补：五处观感与来源（同日，第四轮）

用户的五条：logo 仍偏小；封面要从最顶部开始、显示更多；详情页尽量中文且播放平台用平台 logo；首页幻灯片只要封面 + 剧名；发现里为什么只有动漫。

| # | 诉求 | 真因 | 处理 |
|---|---|---|---|
| 1 | logo 太小 | 30% 的份额在 300px 横幅上只有 90px；上限 132 也压着 | `embyLogoShare` 0.30 → **0.46**，floor 46→64、ceil 132→**210**；`heroArtMaxW` 760→980 |
| 2 | 封面要从最顶部、显示更多 | 横幅在 `Padding(10, inset+barGutter, …)` 的滚动区里，四周各让出一圈，且只在 300px 高 | 详情/首页/发现三处都改成 `Column{ 横幅; Scroll{其它} }`：横幅**满血贴顶**（`FillWidth`、无圆角、无内缩），详情横幅高 `min(560, max(300, winH*0.56))`，首页/发现 `min(480, max(240, winW*0.38))` |
| 3 | 详情页尽量中文 | TMDB 的 `production_countries`/`spoken_languages`/`production_companies`/`keywords` 无论 `language=zh-CN` 都回英文 | 新增 `emby_zh.go`：国家 76、语言 40、公司 68、关键词 146 条中英对照；关键词**翻不出来的就不显示**（宁缺不英）；`CCTV-8` → `央视 8`；英文界面时这些函数直接返回原词（`uiEnglish.Load()` 短路） |
| 3b | 播放平台用 logo | 之前只有 `制作` 一行文字，也早已把 `embyStudioBadge`（取前两个字当标记）弃用 | 新增 `emby_platform.go`：Rex 徽章表里 10 张平台图（Netflix/Disney+/Prime/Apple TV+/HBO Max/Hulu/Peacock/Paramount+/Crave/Crunchyroll）直接解码成标记；国内 20 多家（爱奇艺/腾讯视频/优酷/芒果TV/哔哩哔哩/央视/湖南卫视/TVB…）按各自品牌色画白字胶囊。详情横幅里名字下面一行 |
| 4 | 首页幻灯片只要封面 + 剧名 | `embyTitleBlock` 一直带着元信息行与简介，首页也传了 | `embyHeroOpts.Words`：首页/内嵌横幅为 false，只画 logo；发现页保留（那是推荐位） |
| 5 | 发现只有动漫 | 发现的**全部**数据来自 `rex.Modules()`，而 Rex 的 base 是 `assets.rexnow.tv/scripts/datas/rex/anime/` —— 就是新番订阅 | 发现页改成「库优先」：`embyLibShelves()` 四块自有板块（最新添加 / 高分佳作 / 看得最多 / 剧集）从 Emby 读；Rex 的八个模块收进「动漫订阅」小节，并保留周表 |

顺带修掉的真问题：

| 级别 | 问题 | 处理 |
|---|---|---|
| L2 | `embyCreditLine` 没有 `len(names)==0` 的短路：「导演」「编剧」「主创」在数据为空时挂着空标签，看着像没加载完 | ✅ 空就不画（截图核对过：改前三行空标签，改后整行消失） |
| L1 | `embyStudioBadge` / `embySpecChips` 已成死代码 | ✅ 删除，顺带清掉 `emby_specs.go` 的 `ui` 导入 |
| L1 | 翻译表里 273 条中文被 i18n 审计当成"界面文案"要求配英文 | ✅ 审计加 `inTranslationTable`：`…Zh` 结尾的 var 里的字面量是数据，不是句子；剩下的 34 条平台/板块名逐条配了英文 |
| L1 | 首页在没有 banner 板块时不该留白 | ✅ `embyFirstBanner` 找不到就整页从滚动区开始，不画横幅 |

验证（真服务器，截图为无头渲染）：

```
TestTheFrontPageIsAPictureAndAName      横幅上没有简介/年份/规格
TestThePagesHeadRunsToTheWindowsEdge    (1,1)(w/2,1)(w-2,1) 都不是页面底色；1/3 窗高处仍是图
TestAPlatformIsAMarkNotAWord            Netflix 出图、爱奇艺出绿字标；重名去重；大小写/控股公司名都能认出
TestDiscoverShowsTheLibraryNotOnlyAnime  最新添加 / 高分佳作 在「动漫订阅」之前
gofmt -l（16 个文件）无输出；go vet 通过；app -short 仍是基线那 5 条
```

出图核对（`MYEMBY_SHOT`，真服务器）：

- 详情：横幅贴顶满幅、logo 约占横幅 1/3–2/5、`NETFLIX` 图 + 绿底「爱奇艺」都在、正文全中文
- 首页：幻灯片上只有封面与剧名，无简介无时长
- 发现：`发现 → 最新添加 → 高分佳作 → 看得最多 → 剧集 → 动漫订阅`

发布包 33 167 872 B，pid 11924，无 stall/panic。

## 追补：透明 logo、官方平台图、TMDB 多层兜底（同日，第五轮）

三条：logo 必须是透明格式、播放平台用官方 logo 图（含国内）、TMDB 要多层兜底。

### 1. logo 只认透明格式

上一轮的暗底是拿 logo 的 alpha 长出来的；**如果图本身不透明，暗底就是一块实心方块** —— 那正是之前"分层"的观感。所以先立规矩：

```go
const logoAlphaFloor = 0.03   // 至少 3% 的像素完全透明
func logoIsCutOut(img) (ok bool, share float32)
```

- 不达标 → `logoPlateImage` 直接返回 nil，页面**改用自排字名**，不画那张图
- 判定结果按地址记进 `logoArt.bad`，`embyLogoPlate` 见到就立刻返回 nil，**不再每帧重下**
- 顺带把"每帧重试"这个坑封住：找图失败也是一次性的

### 2. 播放平台用官方 logo

TMDB 的 `networks` 和 `production_companies` 都带 `logo_path`（实测 CCTV-8、Disney Animation、iQIYI 都有，且都是带透明的 PNG）。于是：

- `meta.Platform{Name, Logo}`，`Work.Platforms` 先网络后制片公司，重名去重
- 详情横幅里那一行（元信息下方、规格徽章上方）按这个顺序取图：
  1. **TMDB 的官方 logo**（`w300`）
  2. **Rex 徽章表里的图**（Netflix/Disney+/Prime/Apple TV+/HBO Max/Hulu/Peacock/Paramount+/Crave/Crunchyroll）
  3. **品牌色字标**（爱奇艺/腾讯视频/优酷/芒果TV/哔哩哔哩/央视频/各卫视/TVB/日韩台…）
- 官方图先过同一道透明检查；**深色字标的图放白色圆角底板**上，不改它的颜色
- 匹配从"整名"放宽到"关键词 + 词边界"：`Walt Disney Animation Studios` 认成 Disney，
  但 `江苏稻草熊影业` **不再**被认成江苏卫视（加 `keyHolds`/`standsAlone`，两侧不能贴字母）
- 行里显示的是提供方自己的名字：`CCTV-8` 就写 CCTV-8，不简写成 CCTV

出图核对（真 TMDB 图）：CCTV-8 与 Disney Animation 的官方字标画在白底板上，iQIYI 的绿色字标直接压在暗底上。

### 3. TMDB 多层兜底

`internal/meta/tmdb_fallback.go`，五层，每层都有一条自己的测试：

| 层 | 触发 | 做法 |
|---|---|---|
| 主机 | 连接失败 / 5xx / 超时 | `[设置里的, api.themoviedb.org, api.tmdb.org]`；**实测 api.tmdb.org 现在通、api.themoviedb.org 被墙**，所以这是最常见的那一层 |
| 主机记忆 | 上一次成功 | 记 30 分钟，下次直接打它；否则每次都要等那 5 秒 |
| 单主机超时 | — | 每个主机 5 秒，不能拿整个请求预算去等一个死地址 |
| 鉴权 | 401/403 | v4 token 走 Bearer、v3 key 走 query，两种都试；**两种都被拒就收手**（换主机也是 401） |
| 语言 | 条目回来但**没有标题** | `zh-CN → zh-TW → en-US`；TMDB 对没翻译的片返回 200 + 空字段，不是 404 |
| 请求形状 | 400/422/500 | `全量 append → lite(images,external_ids) → 不带 append`，一个块被拒不该让整页空白 |

两条边界是刻意的：**404 不重试**（片不存在，换语言也没用）；**鉴权失败不换主机**（错 key 在哪儿都错），否则一个错 key 要付 6 次请求 + 3 次超时。

顺带把 `doJSON` 的失败改成 `*meta.StatusError`（带状态码），重试才分得清"401 换个问法"和"503 换个地方"。

### 4. 顺手修掉的真问题

| 级别 | 问题 | 处理 |
|---|---|---|
| L2 | `江苏稻草熊影业` 因 `Keys: ["江苏"]` 被认成江苏卫视，画了个电视台标 | ✅ 短省名键全部删掉，只留全名；再加 `keyHolds` 词边界 |
| L2 | 测试用 `TMDBBase` 指 httptest，但主机链会把拒绝交给真 TMDB，跑 5–60 秒 | ✅ `Client.TMDBHosts` 覆盖主机链，测试一概只给自己那一个 |
| L2 | 截图测试的临时缓存目录在结束时还在写，`TempDir` 清理失败 | ✅ 截图测试不再用磁盘缓存 |
| L1 | 平台名被品牌名覆盖（CCTV-8 → CCTV） | ✅ 行里用提供方的原名 |
| L1 | `哔哩` 这个匹配键没有英文 | ✅ 补 enText |

### 5. 复验

```
gofmt（12 个文件）无输出；go vet 通过
go test ./internal/meta      全部通过（新增 8 条：主机/记忆/鉴权/语言/append 两级/404 不重试/平台 logo）
go test ./internal/app -short  仍是基线那 5 条
真 Key 实盘（无代理、无 DoH 提示）：魔法秘境 9.13s 冷启（5s 死主机 + 落 api.tmdb.org），之后 0.3s
出图：platforms.png（CCTV-8 / iQIYI / Disney 三张官方标）、detail.png、home.png、discover.png
```

## 追补：《观相》的白边（同日，第六轮）

用户报"《观相》的 logo 还是不透明状态被使用了"。查下去发现**闸门没漏，是我的暗底选错了颜色**。

### 现场

从服务器取 `itm_d75179e53362006ca124fdb9` 的 Logo（`tag=ebc3c3d25ff6fc2e`）：

```
PNG 800×259 RGBA，289 231 B
transparent 40.8%   opaque 42.2%   semi 17.0%
```

**它是真透明**，40.8% 完全透底，所以 `logoIsCutOut` 放行是对的。

### 真因

`logoIsDark` 量到这张图是黑墨（亮度均值 < 96），于是暗底被换成**白色**、强度 0.46 —— 一圈白雾包住黑字。再叠上两个数：

| 项 | 值 | 后果 |
|---|---|---|
| 白底强度 | 0.46 | 白得刺眼 |
| 模糊半径 | `px/12` 圈，且在 1/3 尺寸上做再放大 3 倍 | **等效约 40 px**，不是描边是云 |

看图确认："剧名周围确实有一圈明显的白色描边/白色毛边，像白色雾气…很像贴上去的"。

### 改法：把墨提亮，别给它垫白

1. **暗底只会变暗**（永远是黑色，强度 0.58）。亮雾这条路整条删掉 —— 白雾在暗背景上就是一块不透明板子。
2. **黑墨提亮**：`liftedLogo()` 逐像素判断，**又暗又没彩**（亮度 < 150 且饱和度 < 0.35）的像素换成白色，保留原 alpha；红色英文因为有饱和度**原样留下**。于是"觀相大師"变白字、红色副标题保住，什么都不用垫。
3. **模糊收紧**：`embyShadeBlurShare = 1/90`，160 px 的字约 2 圈 ≈ 最终 6 px —— 接触阴影，不是云。
4. **明暗跟窗口**：提亮只在暗色外观下做（`pal.dark`）。亮色外观的白底上提亮等于把字擦了，所以那里保持原墨色。这个判断在**绘图线程**读，作为参数传进 goroutine —— 不能让 worker 读一个每帧被写的全局。

### 前后对比（同一张真图）

| | 改前 | 改后 |
|---|---|---|
| 中文 | 黑字 + 白色雾圈 | **白字** |
| 白边 | 一圈 40 px 白雾 | 无（红色英文那圈白边是图自带的描边） |
| 矩形/板子 | 有 | 无 |
| 暗背景可读性 | 靠白雾 | 白字本身 |

### 测试

```
TestADarkNameIsLiftedAndNeverHaloed   黑墨→白墨；周围只有黑阴影（RGB 都 ≤ 40）；亮色外观下不提亮
TestTheShadeHugsTheName               离墨 6 px 处 alpha ≤ 60，2 px 处 ≥ 40（是阴影不是云）
TestTheNameCarriesItsOwnShade         仍然过（阴影随字淡出，到边缘接近 0）
TestALogoMustBeCutOut                 仍然过（不透明图依旧被拒）
gofmt / vet 干净；app -short 仍基线 5 条；exe 33 193 472 B pid 24408 无 stall/panic
```
