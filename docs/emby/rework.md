# 本轮重构：解码路线、第三方、小组块、下载、在看

**范围** 用户拍板的五件事：widget 化首页、provider 聚合（数据层）、换解码路线、接十家第三方、下载缓存、在看统计。
**日期** 2026-12-08　**审查** 三级（L1 低级 / L2 中级 / L3 高级），结论见末节。

---

## 1. 解码路线：默认仍走系统解码，ffmpeg 改为可选

> **已回退（2026-12-08）**：用户实测后决定改回系统解码路线。ffmpeg 管线保留，但**默认关闭**，在「服务器」页用开关打开。默认路径回到 Media Foundation：硬件解码、自己播声音、`PlayURL` 直连。
>
> - `media.StreamOptions.FFmpeg`（默认 false）决定一次打开走哪条路
> - `settings.embyFfmpeg`（默认 false）存用户的选择
> - 关掉时不加载 ffmpeg，`FindFFmpeg` 都不跑

### 当初为什么做

| 文件 | 作用 |
|---|---|
| `internal/media/ff.go` | 找 ffmpeg/ffprobe（环境变量 → 程序目录 → 程序目录\ffmpeg → `%LOCALAPPDATA%\MyEmby\ffmpeg` → PATH）、探测、色调映射滤镜链、单帧抓取 |
| `internal/media/ff_video.go` | 一个 ffmpeg 进程把画面写成 rawvideo RGBA，4 帧环形缓冲，seek 就是重启进程 |
| `internal/media/ff_audio.go` | 直接实现 `audio.Decoder`（f32le / 48 kHz / 立体声），交给 `mygo/audio` 播放 |
| `internal/media/ff_live.go` | 画面与声音对齐：音频时钟打拍子，落后 400 ms 丢帧、提前 40 ms 上屏 |
| `internal/media/ff_subs.go` | `-f srt` 读容器字幕，剥 ASS 覆盖与 `<i>` 标签 |
| `internal/media/ff_stream_windows.go` | 挂进 `openStreamOptions`：VOD 先走 ffmpeg，失败回落 Media Foundation |
| `internal/media/mf_windows.go` | `Live` 加 `ff *ffLive` / `shut atomic.Bool`，17 个方法分支 |

**当初为什么这么做**：原来的 SourceReader 是软件 RGB32，1080p 只能 36.9 fps；而且 Media Foundation 对 Matroska 的 PGS 字幕、HEVC Main 10 都要 Store 的扩展。ffmpeg 一次解决容器、编码、字幕三件事。

**实测**（`go test ./internal/media -run TestFFmpeg`）：
- HEVC 10-bit MKV 640×360：72 帧 / 0.16 s
- 声音：3 s 精确到 48 kHz × 2 ch
- seek 到 1.5 s：首帧落在 1.5 s
- 容器字幕：读出 2 条，文本与时间都对
- HDR 链路：`setparams` 补齐 colr 后 zscale→tonemap→bt709 成立（缺 colr 的测试片必须先 setparams，真片自带）

**代价（回退的原因）**：ffmpeg 一路是 CPU 解 + CPU 缩放到 RGBA 再上屏，4K 片实测只有 11.0 fps（0.46x），必须先把画面裁到窗口宽度才够 24 fps；系统解码走 GPU 共享纹理，4K 也不掉帧。所以默认回到系统解码。

**没做**：Anime4K shader（需要 GPU 渲染管线，L3 级工作量）、DV P7 合成、HDR 保留（现在一律 tone map 到 SDR）。

---

## 2. 第三方：`internal/meta`

| 站点 | 文件 | 能力 |
|---|---|---|
| TMDB | `tmdb.go` | 搜索、详情（含 `images` + `external_ids`）、中文 logo 优先、剧照、季集 |
| 豆瓣 | `douban.go` | `m.douban.com/rexxar/api/v2/search/subjects`、详情；带 referer |
| OpenSubtitles | `subtitles.go` | 搜索 + `/download` 换链接 |
| 伪射手 | `subtitles.go` | POST 表单，从发布名读语言 |
| Assrt | `subtitles.go` | 搜索 + detail 取 URL |
| TheIntroDB / IntroDB / PublicMetaDB | `skips.go` | 三个源**统一解析**：递归找 start/end，毫秒自动换算 |
| Trakt | `trakt.go` | 设备码授权 + 轮询、scrobble、history、watchlist |
| MoviePilot | `trakt.go` | 订阅列表 |
| 弹弹play | `internal/danmu` | `matchMode:fileNameOnly` + `fileHash` + `fileSize` + `videoDuration` + `chConvert`，`search/episodes` 回退 |

`resolve.go` 是聚合层：把「文件夹名 / 刮削标题」拆成候选名（整名、去年份、去 scene tag、点转空格），按年份与类型打分，取最高分；`Similarity` 用最长公共子序列，中文按字、英文按词。

**测试**：`internal/meta` 14 条，全部 httptest 打真实请求形状；`internal/danmu` 4 条。

---

## 3. 首页 widget 化：`emby_board.go`

```
文档 = 分组[] → 小组块[]
小组块 = { 版式, 数据源, 标题, 条数 }
```

**六种版式**：焦点横幅 / 海报行 / 列表预览 / 海报墙（双排）/ 排行榜（带名次）/ 观看进度（带进度条与剩余时间）

**数据源**：`banner`、`resume`、`nextup`、`latest`、`favorites`、`library:<id>`（按需拉第一页）、`rex:<moduleID>`（复用发现页的模块）

**编辑器**：每块一行，`换版式` 循环六种、`换来源` 循环全部来源、`上移`、`删除`、`加一块`、`加分组`、`删分组`、`恢复默认`。改动立即存 `settings.embyBoard`。

**空文档**：用户把分组全删了就是空的 —— 只有「从没写过」或「写坏了」才回默认。

---

## 4. 下载：`emby_download.go` + `emby_download_ui.go`

- 队列、一次一个、`.part` 断点续传（`Range` + `Content-Range` 校正）
- 落盘改名只在最后一字节到达后
- JSON 持久化，启动时 `running/queued` 一律转 `paused`
- 暂停 / 继续 / 删除（连文件）/ 播放本地副本
- 详情页「下载」按钮拿 `embyBestSource` 的那条源

**播放本地副本**：走同一条 ffmpeg 管线（`openVOD`），同一个 `embyPlayer` 与同一条控制栏，`say("本地文件")`。

---

## 5. 在看：`emby_watch.go`

- 记录：每部片每天一行，`Note` 累加，保留一年
- 统计：总时长、电影数、集剧数、天数、本周
- 图：7×24 热力图（单色相强度）、类型占比条、近十二周柱、本月日历、30 天趋势、最近 14 条报告
- 记录时机：`embyTick` 每帧采样（跳变 > 5 s 视为 seek，不计入），`embyStopPlayer` 落盘，阈值 30 s

---

## 6. 设置页

`服务器` 页新增「影片信息与字幕来源」：TMDB key（v3/v4 自动识别）、TMDB 地址（镜像）、TMDB 语言、豆瓣开关、伪射手开关、解码器状态（读 `ffmpeg -version`）。

---

## 6.5 导航与卡顿（2026-12-08 修）

用户报「导航有问题」，`main-thread-stall.txt` 给出了真因：

```
goroutine 1 [syscall, locked to thread]:
  ui/video.callGetDouble -> mfEngine.Duration -> VideoPlayer.Duration
  media.(*Live).Duration -> app.(*embyPlayer).duration
  app.(*app).embyStage.func1  emby_player.go:1321
main thread stalled 5s
```

`embyStage` 每帧调 `p.currentPos()` 与 `p.duration()`，而这两者在 Windows 上是**同步 COM 调用**（`IMFMediaEngine::GetDouble`）。引擎加载、seek、重新缓冲时这个调用会挂住，主线程就整帧卡死 5 秒 —— 表现就是「点什么都没反应、导航坏了」。

**修法**：把时间读取挪出绘图线程。

| 文件 | 内容 |
|---|---|
| `emby_clock.go`（新） | 一个 goroutine 每 100 ms 读一次 `Live.Position()` / `Live.Duration()`，存快照；`at()` 用「快照 + 距上次读取的时间 × 倍速」外推，外推上限一个读取间隔 |
| `emby_player.go` | `at()` 只读快照，不再问引擎；`duration()` 依次用服务器 `RunTimeTicks` → 快照 → item ticks，**完全不问引擎**；`release()` 先停表再关流；`applySpeed` 记住倍速给外推用 |
| 起表位置 | 开流成功处 `startEmbyClock(stream, from)`，用「开播位置」播种，第一次读取发生在 goroutine 里 —— 开播那一帧也不碰引擎 |

**顺带**：`embyHomeHead`（我的 Emby 标题 + 刷新 + **编辑**）在 widget 化时被我漏接了，首页因此进不去编辑器。已接回，并加测试。

**测试**
- `TestTheLengthComesFromTheServerNotTheEngine` —— 用一个「被问时间就报错」的假播放器，断言 `duration()` 不碰它
- `TestTheBarReadsTheSnapshotAndNeverThePlayer` —— 同上，覆盖 `at()`
- `TestTheClockMovesTheBarOnBetweenReadings` —— 暂停精确、播放外推、陈旧读数不许跑飞
- `TestTheDockReachesEveryPage` —— 点 dock 八项，逐一断言 root
- `TestHomeCarriesTheWayIntoTheEditor` —— 首页有「编辑」，点了能打开，打开后有「换版式」

## 6.6 在看 / 下载 点不动（2026-12-08 修）

用户报「在看与下载导航点击不了」。dock 里的点击其实是生效的（root 变了），但 `embyView` 的 `switch e.root` **没有这两个分支**，于是落到 `default: embyHomeView` —— 画出来还是首页，只有 dock 高亮动了，看上去就是「点了没反应」。

```go
case embyRootFavorites:
    a.embyFavoritesView(c)
case embyRootWatching:      // 补
    a.embyWatchingPage(c)
case embyRootDownloads:     // 补
    a.embyDownloadsView(c)
default:
    a.embyHomeView(c)
```

**为什么之前没被测出来**：上一版测试只在「dock 单独挂载」的情况下点，断言 root 变了就通过；没有一条测试断言「这个 root 画出来的是它自己的页面」。补的测试就是这条：

| 测试 | 断言 |
|---|---|
| `TestEveryDockEntryTakesARealPointer` | 八个入口逐个真点击，root 必须跟着变 |
| `TestEveryRootDrawsItsOwnPage` | 首页/在看/下载 各自画出自己的标志文案；**且除首页外任何 root 都不许出现「我的 Emby」**（首页的标题），防止再有人漏接分支 |
| `TestWatchingShowsWhatWasWatched` | 记入一小时后，在看页必须出现片名、「1 小时」、「类型分布」 |
| `TestDownloadsShowTheQueue` | 入队一部片后，下载页必须出现片名与「删除」 |

## 7. 三级审查

### L1 低级（已修）

| # | 问题 | 修法 |
|---|---|---|
| 1 | `embyPlayLocal` 用 `e.gen()` 既取号又比较，比较时又自增 → 永远不等 → 本地副本永远打不开 | 取号存 `gen`，比较用 `p.gen != gen \|\| e.player != p` |
| 2 | `EMBEDDEDCUES` 同步跑 ffmpeg 解整轨 → 界面冻几秒 | 改 goroutine，回来时加锁落 `set.cues` |
| 3 | `ffVideo.Seek` 在 Close 后能把解码器复活 | 加 `dead`，Close 后 Seek 直接报错 |
| 4 | `d.changed` 在锁外 close | `notify` 全程持锁 |
| 5 | `t.Done` 原子写 / 非原子写混用 | 统一持锁写 |
| 6 | worker 退出与新任务入队之间的丢唤醒 | 置 `running=false` 时同锁再查一次队列 |
| 7 | `http.DefaultTransport.(*http.Transport)` 断言会 panic | 带 ok 断言 |
| 8 | 关闭后 `Position/Seeking/Duration/UntilEnd/StreamBitrate` 仍答旧值（上游测试抓到） | `Live.shut atomic.Bool`，五个分支前置 |
| 9 | `sections: []` 被当成「没写过」→ 删空后重启又回来 | 只认 `nil` 与解析失败 |
| 10 | **闪退**：`newStreamPlayer` 拿 `live.Next()` 的第一帧就 `ui.NewBitmap(f.Image)`，而 ffmpeg 路径在还没解出画面时返回 `Image == nil` 的帧 → nil 解引用，一按播放就崩 | 两处：`openFFLive` 在返回前先解出第一帧（与 Media Foundation 一致），`newStreamPlayer` 再兜一层，等最多 30 s 拿不到画面就报 `errNoFirstPicture` |
| 11 | `ffLive.SoundError` 对无音轨的片子也报「解不了声音」→ 明明有画无声却被标成失败 | 只有「文件有音轨但没解出来」才算失败 |
| 12 | `ffLive.Seek` 绕过 `audio.Player` 直接 `adec.Restart` → 声音的播放位置记账错位 | 改走 `ap.Seek(at)` |
| 13 | 设置页每帧跑一次 `ffmpeg -version`（110 MB 进程，40 ms） | `embyApp.ffLine` 只读一次 |

### L2 中级（已修）

| # | 问题 | 修法 |
|---|---|---|
| 10 | 下载每 250 ms 写一次 JSON | 保持（写盘小、且崩溃时不丢进度）；记为可优化 |
| 11 | `embyWidgetItems` 在渲染里改 `boardLoading` | 单线程渲染，安全；注释写明 |
| 12 | 切集不记 `wAccum` | **未修**，见「未包含」 |
| 13 | ffmpeg 一律软解 | `Hardware` 开关已通到 `ffVideo`，默认关；实测 d3d11va 可行但需要先验证真片 |

### L3 高级（已看，未做）

| # | 事 | 为何不做 |
|---|---|---|
| 14 | Anime4K 12 模式 | 需要把画面交给 GPU 着色器，现在走 CPU RGBA 上屏 |
| 15 | DV P7 / HDRVivid | 同 14，且需要 libdovi 等价实现 |
| 16 | 跳过片段（片头/片尾） | 数据源已接（`meta.Skips`），播放器 UI 未接 |
| 17 | 字幕双语 / AI 翻译 | 未接 |
| 18 | 首页拖拽插入 | 编辑器目前是按钮式，没有拖拽 |

---

## 8. 未包含（明确列出）

- 音乐、照片、直播电视、播放列表
- 投屏、画中画、截图按钮、旋转
- Trakt / MoviePilot 的界面（客户端已写，无 UI 入口）
- 字幕下载的界面（`meta.Subtitles` 已通，无入口）
- 跳过片段的播放器 UI
- 首页拖拽排序（按钮排序已有）
- 切集时把 `wAccum` 落盘（只有停止播放才落）
- provider 聚合的**界面**：数据层（`meta.Resolve`）已就绪，详情页仍只用服务器数据

---

## 9. 验收记录

```
go build ./internal/app ./internal/media ./internal/meta ./internal/danmu   ✅
go test  -run TestPlayingAFileBuildsTheStageAroundAPicture                  ✅ 崩溃路径的回归测试
go vet   同上                                                              ✅
go test  ./internal/media ./internal/meta ./internal/danmu ./internal/emby ./internal/badges ./internal/rex  ✅
go test  ./internal/app -run 'TestEmby|TestEnglish|TestShownText|...'       ✅
gofmt -l 全部改动文件                                                       ✅ 无输出
douyin.exe 32 800 256 B，ffmpeg\ 已随包
```

`TestWindowsMFLiveStreamWithHeaders` 在装了 ffmpeg 的机器上会 skip：VOD 现在归 ffmpeg，这条测的是 MF 自己的路径。
