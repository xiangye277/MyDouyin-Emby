# MyEmby 该抄 Rex 的十件事（重排版 v3）

> 配套：[Rex 的 Emby 播放器分析](rex-analysis.md)。
> v2 把 AI 字幕和弹幕收进主方案；v3 再补进「内置播放器做 HDR/Atmos」与「字幕直通」，并修正 v2 的一个错误判断——**双轨不是终局**，能收拢回内置的都要收拢。技术可行性、spike 方法与验收见 [hdr-audio-subtitles.md](hdr-audio-subtitles.md)。

## 0. 重排的四个发现

### 发现一：Emby 是仓库里唯一「哑巴 + 瞎子」的播放器

| 模式 | 弹幕 | AI 字幕 |
|---|---|---|
| 抖音 / TikTok | ✅ `danmaku.go` + 自建 | — |
| 红果 | ✅ `hgLoadDanmaku` 分页 + 发送 + 抽屉 | ✅ `hg.aiSubSource()` |
| B 站 | ✅ `biliEnsureDanmaku` + 彩色/模式字段 | ✅ |
| 人人 / TV / YouTube | — | ✅ |
| **Emby** | **❌ 0 处引用** | **❌ 0 处引用** |

代码计数：`emby_player.go` / `emby_state.go` / `emby_ui.go` 里 `danmaku`、`aisub` 各出现 0 次；`hg_player.go` 里是 41 / 6，`bili_player.go` 里是 28（AI 字幕在 `bili_interact.go`）。

结论：这不是「少四个功能」，而是**唯一一个没接内容层的模式**。用户从红果切到 Emby，弹幕和 AI 字幕同时消失——这是产品一致性问题，不是加分项。

### 发现二：所谓「双轨」是暂时的，能收拢的都要收拢回内置

上一版把「弹幕/AI 字幕」和「HDR/Atmos/ISO」写成两条互斥的播放轨，据此把外部播放器当成 HDR 的唯一出路。这个判断要修正：

- **能收拢的**：HDR10、E-AC-3 位流（Atmos over DD+）、文本字幕、PGS，都能在内置播放器里做。仓库的 HDR 信令（`colr/mdcv/clli/dvcC`）已经写好了，断的只是呈现链的两处 8-bit；音频断在 MKV 重封装只带 AAC/AC-3/E-AC-3。
- **收不拢的**：杜比视界 P5（Windows 无原生解码）、TrueHD/Atmos（无解码器，只能位流，二期）、蓝光 ISO（需要 UDF 解析）。
- **因此**：内置轨是主线，外部播放器降级为**兜底**，不再是"另一半"。能力面板（B）仍然要有，但它描述的是「内置现在能给什么」，而不是「你不选一条就没有」。

### 发现四：字幕是 HDR 的前置条件

这是最容易做反顺序的地方，代码已经给出了证据：

- `emby_player.go` 的 `subIdx` 默认 `-2`（"服务器挑"），但**客户端从不解析它**，`embyLoadSubtitle` 见到负数直接 return；
- `MediaStream` 里的 `IsDefault`、`IsForced` **全仓库只出现在结构体声明处，没有任何读取**；
- `PlayURL` 里只要选中的不是外挂轨就 `burn = true` → 服务端转码 H.264 8-bit。

所以现状是：**Emby 里明明有字幕，这里一条都不显示；一旦手动去选，HDR 立刻被打回 SDR，还搭上服务器 CPU。** 字幕必须排在 HDR 之前，否则 HDR 的收益留不住。

### 发现三：两个引擎的真实状态，和直觉相反

- **AI 字幕比想象中强**：`media.OpenSubtitleAudio` 会先问播放器要音频来源——只要把 `*media.Live` 传进去，它就走播放器自己的解封装路由。MKV 之所以能播，是因为 `internal/media/mkv_fmp4.go` 把 MKV 重封装成了本地 HLS（`mkvPlan.masterPlaylist`），`subtitle_hls.go` 再从这个 HLS 取音频。**所以 Emby 的 MKV 也能做 AI 字幕，前提是传 `p.pl.live` 而不是原始 URL。**
- **弹幕比想象中弱**：`internal/dy/client.go` 的 `Danmaku` 只有 `At` 和 `Text`；`bili/types.go` 明明解析了 `Mode`（1/2/3 滚动、4 底部、5 顶部）和 `Color`，但 `biliFly` 转换时丢掉了：`dy.Danmaku{At: d.At, Text: d.Text}`。也就是说**现有渲染器只会画白色滚动弹幕**。弹弹play 的彩色、顶部、底部弹幕会全部退化。

## 1. 新的优先级

| 顺序 | 事项 | 轨 | 前置 | 做完的标志 |
|---|---|---|---|---|
| 1 | **S 字幕直通**（默认轨 + 文本本地渲染 + 修转码 bug） | 内容 | 无 | 选文本字幕后 `playMethod` 仍是 `DirectPlay`；默认中字自动显示 |
| 2 | **A 播放前选源 / 多版本** | 决策 | S | 多版本可列可选；断线自动切线路 |
| 3 | **G1 HDR10 呈现**（先 spike，再 scRGB） | 呈现 | S、A | HDR 片源以 PQ 输出（或明确 tone-map） |
| 4 | **B 能力面板**（含 HDR/字幕/音频状态） | 决策 | G1 | 面板字段与实际码流一致 |
| 5 | **E AI 字幕** | 内容 | S（互斥规则） | 无字幕片源自动出 AI 字幕，有字幕时不抢 |
| 6 | **H1 E-AC-3 位流**（Atmos over DD+） | 呈现 | G1 | 功放点亮 Atmos；设备不支持时回退 PCM |
| 7 | **D1/D2 弹幕** | 内容 | A（片源标识） | 匹配可见、可手改、时间轴正确 |
| 8 | **G3 PGS 本地渲染** | 呈现 | G1、S | PGS 中字显示且画面仍是 HDR |
| 9 | **C 外部播放器**（P5 / TrueHD / ISO 兜底） | 兜底 | 无（可与任一步并行） | 交接后进度回写正确 |
| 10 | **F 片头尾 / 广告跳段** | 决策 | A | 跳过可撤销、误跳降级为标色 |

**为什么 S 第一**：它是唯一同时修掉「看不到字幕」「选字幕就转码」「转码就丢 HDR」三个问题的项，而这三条正好卡在 HDR 前面。先做 HDR 再修字幕，用户一选中字就回到 SDR，等于白做。

**为什么 A 第二**：HDR 片源只有在**直连**时才是 HDR；选源决定"能不能直连、走哪个版本"，是 G1 的前提。

**为什么 G1 先 spike**：MediaEngine 是否保留 PQ 决定后面走 scRGB 还是自建 VideoProcessor，两条路工作量差一倍。先拿到结论再动手，不做就是赌。

**为什么 C 掉到第 9**：它不再是 HDR 的唯一出路。剩下的价值是 P5、TrueHD、蓝光 ISO 三个内置暂时做不到的场景——重要，但不是主线。

**为什么不先做 H1（音频）**：画面是主要观感，且 H1 要动时钟（engine 静音 + 自建音频），风险高于 G1。等 HDR 稳了再动音频。

详细技术判断、spike 方法与验收见 [hdr-audio-subtitles.md](hdr-audio-subtitles.md)；**从「输出最高画质」的角度把 S/A/G1/B 合并成一份实现规格**，见 [max-quality.md](max-quality.md)。

## 2. 先立的规矩

1. **UI 不发 HTTP**：请求留在 `emby_state.go` 或 `internal/emby`、新增的 `internal/danmaku`。
2. **异步回调一律 `a.post` + `gen`**：候选、弹幕、段数据、AI 会话各自带 generation，过期就丢。
3. **所有用户可见文案过 `tl()`**，`i18n_en.go` 补英文；`TestEnglishHasEveryString`、`TestShownTextGoesThroughTl` 必须绿。
4. **失败必须可见**：不吞错。拿不到弹幕要说「没匹配到」，不能静默什么都不显示。
5. **弹幕**、**AI 字幕**的会话与缓存，必须在 `embyStopPlayer` 里显式关闭／清空，不能跨集泄漏（AI 字幕泄漏等于持续计费）。

---

## 3. 事项 A：播放前选源 / 多版本

> A 在总表里是第 2 项；第 1 项 S 的摘要见 §5A。

### 3.1 Rex 的做法

官方称「同一部作品的多个来源、多个版本自动合并」；第三方介绍称播放前会列出 4K、HDR、码率、文件大小与所在服务器；深链支持 `line1`、`line2` 备用线路。

### 3.2 现状

`internal/app/emby_player.go` → `embyOpenAt`：

```go
info, err := svc.PlaybackWith(ctx, item.ID, opts)
src := info.Sources[0]
url, method := svc.PlayURL(item.ID, src, opts)
```

- 无条件取第一个 source；多版本条目（4K/1080p、HDR/SDR）无法选择。
- `embyQualityMenu` 只能改码率（触发转码），不能换文件。
- `internal/emby/extras.go` 的 `MediaSource` 缺分辨率、HDR、位深、帧率，做不出「版本对比」。

### 3.3 设计

```go
type embyCand struct {
    src       emby.MediaSource
    label     string // "4K HDR · HEVC · 18.5 Mbps · 国语 5.1"
    width     int
    height    int
    hdr       string // HDR10 / DV / SDR
    bitrate   int
    direct    bool
    transcode bool
}
```

- `embyCandidates(srcs []emby.MediaSource) []embyCand` 从 `MediaStreams` 归纳摘要。
- 排序：可直连优先 → 分辨率高的优先 → HDR 优先（**Windows 内置播放器降权**，见下）→ 上次播放卡顿过的降一档。
- **Windows 规则**：`mode.go:320` 已写明 HDR 会被 tone-map 成更暗的 SDR，所以内置播放器默认不选 HDR，并在候选里标注「HDR（内置播放器会转 SDR，建议外部播放器）」——这句话同时是 C 项的入口。
- 记忆：`EmbyPicks map[string]string`（`itemID → MediaSourceID`），失效回退 `auto` 并只提示一次。
- 播放中换版本：`embyReopenWith(p, cand)`，保留 `p.at()`，`p.release()` 先关旧流。

### 3.4 改动清单

| 文件 | 改动 |
|---|---|
| `internal/emby/extras.go` | `MediaSource` 增 `VideoRange`、`BitDepth`、`FrameRate`、`DefaultAudioStreamIndex`、`Path`、`Size`；`MediaStream` 增 `Profile`、`Level`、`ChannelLayout`、`SampleRate`、`IsInterlaced` |
| `internal/emby/emby.go` | `Item` 增 `Path string`（管理员才返回）；Items 请求补 `Fields=Path,MediaSources,Chapters` |
| `internal/app/emby_state.go` | `embyPlayer` 增 `cands []embyCand`、`candIdx`、`playURL`、`headers` |
| `internal/app/emby_player.go` | `embyOpenAt` 用 `p.cands[p.candIdx].src`；新增 `embyPickSource` / `embyReopenWith`；`embyControls` 加「版本」chip |
| `internal/app/emby_ui.go` | 详情页「选择版本…」与候选面板 |
| `internal/app/settings.go` | `EmbyPicks` 持久化（零值兼容旧配置） |

### 3.5 边界

- `Sources` 为空：保留「服务器没有给出可播放的片源」。
- 选中候选 `PlayURL` 为空：自动试下一个，toast 说明「已改用 …」。
- 全部失败：留在当前播放状态，不甩回详情页。
- 转码候选要重新 POST `PlaybackInfo`（`DeviceProfile` 随码率变），不能复用旧 `info`。

### 3.6 验收

- 双版本条目正确列出，标签与文件一致。
- 选中 1080p 后 `p.source.ID`、`embyReportStart` 的 `MediaSourceId` 一致。
- 退出重进记住选择；文件消失能回退且只提示一次。
- 切换版本位置误差 < 2 秒。
- Windows 默认不选 HDR，且提示明确。

---

## 4. 事项 B：能力面板（不只是「播放信息」）

### 4.1 Rex 的做法

1.2 起播信息提示「补帧是否生效」；美区评价要求扩展成完整码流信息（分辨率、帧率、码率、编码、缓冲、延迟）。它把「可解释性」当功能做。

### 4.2 现状

`embyPlayer` 已保存 `playback`、`source`、`playMethod`（`DirectPlay`/`DirectStream`/`Transcode`），但 UI 一处都没展示；`embyControls` 只有播放/暂停、时间、上/下一集、清晰度、音轨、字幕、剧场。

### 4.3 设计：两栏

**左栏：这一路在播什么**

| 项 | 值 |
|---|---|
| 播放方式 | 直连 / 直连流 / 转码（+ 原因） |
| 容器 / 时长 | `MKV` · `1:47:32` |
| 视频 | `HEVC Main10@L5.1` · `3840×1608` · `23.976 fps` · `10-bit` · `HDR10` |
| 码率 | `18.5 Mbps`（源） |
| 音频 | `DTS-HD MA 5.1` · `48 kHz` · `国语`（当前） |
| 字幕 | `外挂 SRT` / `内嵌 PGS（服务端烧录）` / `AI 字幕` / `关闭` |
| 片源 | `4K HDR 版`（`MediaSource.Name`） |

**右栏：这条路能给你什么**

| | 内置播放器 | 外部播放器（mpv） |
|---|---|---|
| 弹幕 | ✅（D 项） | ❌ |
| AI 字幕 | ✅（E 项） | ⏳ 需导出 SRT |
| 字幕（文本） | ✅ 本地渲染，不转码（S 项） | ✅ |
| 字幕（PGS） | ✅（G3）/ ⚠️ 烧录则丢 HDR | ✅ |
| HDR10 | ✅（G1） | ✅ |
| 杜比视界 | ⚠️ P8/P7 以 HDR10；P5 不支持 | ✅ |
| Atmos / DTS | ⚠️ E-AC-3 位流（H1）；TrueHD 需 C | ✅ |
| 补帧 / 超分 | ❌ | ✅ |
| 蓝光 ISO | ❌ | ✅ |

这张表是**实现后**的样子。B 先只做左栏，右栏随 S/G/H 逐项点亮（没做完显示 ⏳）。最后一行放「用外部播放器打开」。它不再是"双轨路由器"，而是**一张诚实的现状表**：告诉用户内置能到哪、剩下什么只能靠外部播放器。

### 4.4 「为什么转码」

`PlayURL` 现在只返回 `(url, method)`。扩成 `(url, method, reason string)`：

1. 从 `TranscodingUrl` 的查询参数判断（`VideoCodec`、`AudioCodec`、`MaxStreamingBitrate`、`SubtitleMethod`）；
2. 客户端自己的决策（码率上限、内嵌字幕、音轨不支持）直接给原因。

调用点只有 `embyOpenAt` 和测试，改动可控。**注意**：面板里说「因为内嵌字幕烧录」，比说「转码」有用十倍。

### 4.5 改动清单

| 文件 | 改动 |
|---|---|
| `internal/emby/extras.go` | `PlayURL` 返回 `reason`；解析 `TranscodingUrl` 参数 |
| `internal/app/emby_player.go` | `playReason` 字段；`embyInfoPanel(c, p)`；`embyControls` 加 `ⓘ`；`playerKeys` 加 `I`（先查重） |
| `internal/app/emby_state.go` | 切版本/改画质时清空重算 |
| `internal/app/i18n_en.go` | 字段名、「能给你什么」的文案 |

### 4.6 边界

- 老版本 Emby 不返回 `BitDepth`/`VideoRange`：显示 `—`，不显示 `0`。
- 无视频流（音频库）：只显示音频与容器。
- 转码后实际码率拿不到：只显示源码率并注明「源」。
- 面板文本可复制（右键/长按），方便贴给服主。

### 4.7 验收

- 任意片源 `I` 出面板，字段与 `ffprobe` / Emby 后台一致。
- 转码时至少给一个可读原因；直连时不显示空原因。
- 双轨表里的「弹幕/AI 字幕」状态与实际一致（开关联动）。
- 4K 全屏、剧场模式下不挡字幕与控制条。

---

## 5. 事项 E：AI 字幕（内容轨最便宜的一项）

### 5.1 Rex 的做法

定价页把 AI 字幕列为免费能力；官方卖点是「外语剧集搭配 AI 字幕」。

### 5.2 现状

`internal/aisub` 是完整引擎：`StreamSource{Key, URL, Headers, DecryptKey, Client, Live, Duration, Media}`、`Engine.Start`、`Session.UpdatePlayhead/Snapshot`，支持 VAD 切分、按需窗口、LLM 翻译（带前后文）、双语。UI 侧一条 `syncAndDrawAISubtitle` 就能画。

已接：红果、B 站、人人、TV、YouTube。**Emby 是唯一没接的**。

### 5.3 设计

```go
func (p *embyPlayer) aiSubSource() aisub.StreamSource {
    if p == nil || p.item.ID == "" || p.soundNote != "" {
        return aisub.StreamSource{}
    }
    return aisub.StreamSource{
        Key:      p.item.ID + "|" + p.source.ID + "|" + strconv.Itoa(p.audioIdx),
        URL:      p.playURL,
        Headers:  p.headers,
        Client:   p.svc.HTTPClient(),
        Duration: p.duration(),
        Media:    p.pl.live, // 关键：复用播放器的解封装/重封装路由
    }
}
```

调用点（`embyStage` 里，紧接 `embySubtitleOverlay`）：

```go
subBottom := onOff(wantControls, float32(76), 28)
a.syncAndDrawAISubtitle(c, "emby", p.aiSubSource(), at, p.paused, embyHasSubtitle(p), subBottom, box.Bounds().H)
```

**为什么 `Media: p.pl.live` 是决定性的**：`media.OpenSubtitleAudio` 第一件事就是断言 `active.(interface{ subtitleSource() subtitleLocation })`，拿到播放器自己的代理地址。MKV 播放走的是 `mkv_fmp4.go` 重封装出的本地 HLS，不是 MF 直接读 MKV；不传 `Live`，AI 字幕会去读原始 MKV 而失败。传了，`subtitle_hls.go` 就能按段取音频。

**互斥规则**（重要，避免双字幕叠在一起）：

- 字幕菜单合并为单选：`关闭 / 内嵌或外挂轨 / AI 字幕`。选 AI 时 `p.subIdx = -1` 且不加载外挂；选轨时 `a.setAISubEnabled(false, key)`。
- `embyHasSubtitle(p)`：只要当前实际会显示字幕轨（`p.subIdx >= 0`）就是 true。文件里有但没选的内嵌轨不算——否则用户永远等不到自动 AI 字幕。
- `p.soundNote != ""`（`stream.SoundError()` 说明本机没有该音轨解码器）→ 直接不给 AI 字幕入口，提示「这个片源在本机没有声音，AI 字幕无法识别」。
- `embyStopPlayer`、换集、切版本：`a.closeAISubSession()`。

### 5.4 成本与开关

- 默认**关闭**，`aiSub.autoEnable` 只对「无任何字幕」的片源生效——这正是 Emby 场景的价值点（生肉/无中字）。
- 设置页沿用现有 `aiSub` 面板（Presets：Groq / 硅基流动 / OpenAI / 本机服务），不新增一套。
- 面板/菜单里标一句「按识别时长计费，由你配置的服务商收取」。这句必须写，否则用户会以为是本地免费。

### 5.5 改动清单

| 文件 | 改动 |
|---|---|
| `internal/app/emby_player.go` | `aiSubSource()`、`embyHasSubtitle()`；`embyStage` 里调用；字幕菜单改单选；`embyStopPlayer` 关会话 |
| `internal/app/emby_state.go` | `playURL`、`headers` 保存；切源/换集时 `closeAISubSession` |
| `internal/app/aisub_ui.go` | 若 `keyPrefix` 需要额外 inset，复用现有参数即可，不动 |
| `internal/app/i18n_en.go` | 「AI 字幕」「按识别时长计费」等 |

### 5.6 边界

- 没有配置 ASR：菜单项置灰，点击进设置页，不报错。
- 401/403 的 Emby 源：`PlayURL` 重取一次；仍失败给明确提示，不重试风暴。
- 转码 HLS 源：`Live` 路由可用（`subtitleHLS`）；但如果是服务端烧录字幕的转码流，音频仍在，可识别。
- 2 小时 4K 源：音频窗口按需读取，不整片预读；仍受网络影响，给出「准备中…」状态（`StatusPreparing` 已有）。
- 外部播放器交接：内置会话关闭；若要保留字幕，走 §7.3 的导出。

### 5.7 验收

- 无字幕的外语 MKV：开启后 10–30 秒内出第一句，时间轴与画面误差 < 1 秒。
- 有内嵌中字的片源：`autoEnable` 不抢，不重复显示。
- 静音片源（无解码器）：不出现 AI 字幕入口，提示准确。
- 离开播放器/换集后，`aiSub.session == nil`，无后台请求（抓包确认）。
- 4K HDR 片源（内置播放器转 SDR）仍能出 AI 字幕。

---

## 5A. 事项 S：字幕直通（第 1 项，摘要）

> 完整技术说明见 [hdr-audio-subtitles.md](hdr-audio-subtitles.md) §5。

**现状三连 bug**（全部已核对）：

1. `subIdx` 默认 `-2`（"服务器挑"），客户端从不解析，`embyLoadSubtitle` 见负数直接 return → **默认字幕永不显示**。这就是「Emby 里明明有字幕」的答案。
2. `IsDefault` / `IsForced` 全仓库只在结构体声明处出现，**零读取** → 无法跟随服务器默认轨，也无法自动开 forced。
3. `PlayURL` 里非外挂轨一律 `burn = true` → 服务端 H.264 8-bit 转码 → **HDR 当场降回 SDR**。

**做法**：

- `resolveSubtitle` 把 `-2` 解析成具体轨（`IsDefault` + 语言偏好 `zh-Hans > zh-Hant > zh > en`，否则 `IsForced`，否则关闭）。
- 文本字幕（`subrip`/`ass`/`ssa`/`mov_text`/`webvtt`）一律取 `Subtitles/{index}/Stream.srt` 本地渲染，**不设 `SubtitleIndex`**、**不重开流**。
- `burn` 只对图形轨（`pgssub`/`dvdsub`/`dvbsub`）成立；`transcodeURL` 去掉硬编码的 `SubtitleMethod=Encode`。
- 字幕菜单改单选（关 / 文本轨 / 图形轨 / AI 字幕），切换即时。

**验收**：默认中字开场即显示；切字幕 < 200 ms 且 `playMethod` 仍是 `DirectPlay`；Emby 后台无 Transcode 会话；HDR 片源选字幕后仍是 HDR。

---

## 5B. 事项 G：HDR10 与杜比视界（摘要）

> 完整技术说明、spike 方法与验收见 [hdr-audio-subtitles.md](hdr-audio-subtitles.md) §2–§3。

**已经对的**：`mkv_fmp4.go` 解析并写出 `colr/mdcv/clli/dvcC/dvvC`，HLS 带 `VIDEO-RANGE`。**断在**两处 8-bit：引擎输出（`ui/video/mf_windows.go:491`，`formatB8G8R8A8Unorm = 87`）与窗口 swapchain（`internal/gpu/d3d11/d3d11.go`，`B8G8R8A8_UNORM`）。

**G1 路线**：scRGB（`R16G16B16A16_FLOAT` + `RGB_FULL_G10_NONE_P709`），UI 仍按 sRGB 0..1 画，视频高光走 >1.0；引擎输出改 `R10G10B10A2`，着色器做 PQ→线性；`SetHDRMetaData` 用已解析的 MaxCLL/MaxFALL；非 HDR 显示器走 BT.2390 简化 tone-map。

**先 spike**：改输出格式，把纹理读回 CPU，看 4000 nits 灰阶是否高于 1000 nits 且都高于 SDR 白。不通过则走 G1b（自建 D3D11 VideoProcessor + P010）。

**杜比视界分档**：P8/P7 → G1 完成后以 HDR10 正确呈现（丢动态元数据）；**P5 在 Windows 无原生路径**，检测后引导外部播放器，不做软件 reshaping。

---

## 5C. 事项 H：音频直通（摘要）

> 完整说明见 [hdr-audio-subtitles.md](hdr-audio-subtitles.md) §4。

**为什么现在是零**：`mkv_fmp4.go: buildMKVAudioTrak` 只带 AAC/AC-3/E-AC-3，TrueHD/DTS 进不了管道；Windows 无 TrueHD 解码器；MediaEngine 只能播 PCM，不能位流。`StreamOptions.passthrough` 的注释已经写明内置播放器会丢「Dolby Vision, TrueHD, DTS, ASS/PGS」。

**路线**：不 remux 音频 → 读原始 MKV 的压缩帧 → WASAPI 独占 + IEC 61937（E-AC-3 直接分帧，TrueHD 走 MAT 2.0）→ MediaEngine `SetMuted(true)`，音频当时钟。

**分档**：H1 E-AC-3/AC-3（覆盖绝大多数流媒体与 Web-DL）→ H2 TrueHD（MAT 2.0）→ H3 DTS-HD。每档都要设备探测与 PCM 回退。

---

## 6. 事项 D：弹幕（用户感知最强，但要分两步）

### 6.1 Rex 的做法

官方卖点；1.2 修「双字幕重叠、换集刷新」；隐私政策明确会拿媒体名/集数/语言去第三方数据方查。它把弹幕当一等公民。

### 6.2 现状

- 渲染引擎完整：`danmakuLayer`、`flyDanmakuArea`、`dmField` 泳道、碰撞检测、字号/速度/描边/透明度/高度比例、关键词屏蔽 `dmBlocked`、设置面板 `danmakuSettingsButton`、sprite 缓存。
- 红果是现成模板：`hgLoadDanmaku(hp, ep, startMs, cursor)` 分页 + `gen` 判重 + 按时间排序 + `hp.dmCursor` 续页 + 抽屉列表。
- **缺口一：没有数据源。** Emby 不提供弹幕；仓库里没有 `internal/danmaku`。
- **缺口二：渲染只支持白色滚动。** `dy.Danmaku{At, Text}`；`biliFly` 把 `Mode`/`Color` 丢了。

### 6.3 数据源：弹弹play 协议 + 自建兼容

**协议**（文档已核对）：

- `POST /api/v2/match`：`{fileName, fileHash, fileSize, videoDuration, matchMode}`；`fileHash` 是文件前 16MB 的 MD5；返回候选列表与 `isMatched`。
- `GET /api/v2/comment/{episodeId}?withRelated=true`：返回聚合后的弹幕（官方 + A/B/C 站关联网站）。
- 发送走 `/api/v2/comment/{episodeId}/app`，需要应用鉴权与额度——**v1 不做发送，只读**。

**为什么必须支持自定义 base**：本机实测直接请求 `https://api.dandanplay.net/api/v2/search/episodes` 与 `/api/v2/match`，均返回 **403 空响应**（官方文档也提到「任何页面都 403 可能是 IP 被屏蔽」）。无法区分是 IP 屏蔽还是鉴权策略变化。因此：

```go
type Config struct {
    BaseURL   string // 默认 https://api.dandanplay.net，可填自建 danmu_api / misaka
    AppID     string // 可选：X-AppId
    AppSecret string // 可选：X-AppSecret（凭证模式）
    Timeout   time.Duration
}
```

- 不带凭证先试；403 时提示「该服务需要 AppId 或你的 IP 被限制，可在设置里换自建服务」。
- 设置页加「测试」按钮（照 `sponsorTest` 的写法）。

**第三个来源：本地 XML**。很多 Emby 用户库里有同名 `.xml` 弹幕（B 站格式 `<d p="时间,模式,字号,颜色,...">`）。有 `Path` 时优先读同目录 `.xml`：零网络、零合规风险，还能当离线兜底。

**厂商中立**：不要把 dandanplay 写死成唯一后端。`internal/danmaku` 定义接口，`dandan` / `localxml` 两个实现；B 站直连（复用 `internal/bili`）留到以后。

### 6.4 匹配

| 场景 | 策略 |
|---|---|
| 管理员可见 `Path`/`Size` | `match` 传文件名（不含目录与扩展名）+ 大小 + 时长；`isMatched` 直接用，否则进候选面板 |
| 能读前 16MB | 可选传 `fileHash`（前 16MB 的 MD5）提高精确率；Emby 上这是一次额外的 Range 请求，读不到就跳过，不阻塞播放 |
| 非管理员（无 `Path`） | 用 `SeriesName + SxxEyy + ProductionYear` 走搜索接口，候选面板手选 |
| 手动匹配 | 面板列候选（番剧名 / 集名 / 年份），选中即写入映射 |
| 映射记忆 | `seriesID + season → episodeID`，逐集可覆盖；换季/换版本不串 |
| 偏移 | 每条映射存 `Offset time.Duration`（±30 s），解决删减版时间轴对不上 |

匹配错是这类产品的第一投诉源（dd-danmaku 的 README 专门列了译名、多季、OVA 三类失败）。所以：**首次播放必须让用户看到「匹配到的是哪一集」**，并给「不对？手动匹配」。

### 6.5 设计（分两步）

**D1：接上，滚动 + 单色**

```go
// internal/danmaku：D1 只保留渲染器现在能用的两个字段。
type Comment struct {
    At   time.Duration
    Text string
}
// D2 再扩 Mode（1/2/3 滚动、4 底部、5 顶部）与 Color（0xRRGGBB）。
```

D1 里直接把它转成 `dy.Danmaku{At, Text}` 交给 `flyDanmakuArea`；不提前放 `Mode`/`Color`，免得过 L1 审查时被当成死字段。

- `internal/danmaku/dandan.go`：`Match`、`Comments`，从 `p` 字段 `"时间,模式,字号,颜色,uid"` 里取出时间与文本（模式/颜色 D2 再解析）。
- `internal/app/emby_danmaku.go`：`embyLoadDanmaku(p)` 异步加载 + `gen` 判重 + 过滤空文本 + 按 `At` 排序（照 `hgLoadDanmaku`）。
- 渲染：`embyStage` 里 `a.danmakuLayer(c, "emby-danmaku", !p.paused, func(...) { flyDanmakuArea(...) })`，映射 `danmaku.Comment → dy.Danmaku{At, Text}`。
- 控制条：`弹` chip（开关）+ 齿轮（复用 `danmakuSettingsButton`）+ 匹配信息 chip。
- 首次加载上限 8000 条，超过提示「已加载前 8000 条」。

**D2：彩色 + 顶部/底部**

- 扩 `dy.Danmaku`：`Mode uint8`、`Color uint32`（零值兼容现有调用）。
- 渲染：`Mode==5` 顶部、`==4` 底部 → 固定 4 秒居中，走独立 lane；颜色复用 sprite 现有的 `tint` 参数（`dmSprites.draw(..., tint, ...)`），把「颜色 + 透明度」合成一个 tint，**不按颜色分缓存**。
- 这一步顺带修好 B 站：`biliFly` 里把 `Mode`/`Color` 传下去。
- 同步做「简繁转换」开关（现有仓库没有转换器，要么引表，要么先不做；Rex 有，属于加分项）。

### 6.6 改动清单

| 文件 | 改动 |
|---|---|
| `internal/danmaku/`（新） | `Source` 接口、`dandan.go`、`localxml.go`、缓存、错误类型 |
| `internal/app/emby_danmaku.go`（新） | `embyLoadDanmaku`、`embyEnsureDanmaku`、`embyFly`、候选面板、映射与偏移 |
| `internal/app/emby_player.go` | `embyStage` 挂 `danmakuLayer`；`embyControls` 加 `弹` chip 与齿轮；`embyTick` 里续页 |
| `internal/app/emby_state.go` | `embyPlayer` 增 `danmaku []danmaku.Comment`、`dmGen`、`dmLoading`、`dmCursor`、`dmTotal`、`dmMap` |
| `internal/app/settings.go` | 弹幕源配置、映射与偏移持久化（与备份结构同步） |
| `internal/app/i18n_en.go` | 全部新文案 |
| `internal/dy/client.go` | D2：`Danmaku` 增 `Mode`、`Color` |
| `internal/app/bili_player.go` | D2：`biliFly` 透传 `Mode`/`Color` |

### 6.7 边界

- 没匹配到：显示「未匹配到弹幕 · 手动匹配」，不静默。
- 服务器 403/超时：错误进匹配面板，可切源或重试。
- 片长与弹幕时间轴差：偏移可调，按映射记忆。
- 剧集连播：换集必须 `dmGen++` 并清空 `danmaku`，不能沿用上一集（Rex 的「换集刷新」就是这类 bug）。
- 转码 HLS 时间轴：以 `p.at()` 的媒体时间为准；若 `TranscodingUrl` 带 `StartTimeTicks`，偏移要减掉起点。
- 4K 弹幕量：`dmField.prune` 已有，但仍要限制总量，避免长片内存增长。
- 弹幕发送：v1 不做（需要 dandan 应用鉴权与额度，且要处理用户身份）。

### 6.8 验收

- 一部番剧：首次播放弹出匹配结果，正确集数；错误时可手动改并记住。
- 进度条拖动/切集后，弹幕时间轴正确（误差 < 1 秒）。
- 关闭弹幕后无绘制开销（`danmakuLayer` 直接 return）。
- 8000 条弹幕 4K 全屏 60 fps 不掉帧（对照现有 B 站基准）。
- D2 后：顶部/底部弹幕位置正确，彩色弹幕颜色正确；B 站模式无回归。
- 弹幕配置在重启后保留；换服务器不串库。

---

## 7. 事项 C：外部播放器（兜底，不再是另一半）

### 7.1 Rex 的做法

**没有**。美区评价明确请求 external player；同时它的 Atmos 播放被吐槽。这说明「闭源播放器 + 无逃生通道」是风险。

### 7.2 现状

`internal/app/ext_player.go` 已有 `extStream{url, opts, live, title, at}`、`extHandoff`（`media.ExposeProxy` 起本地代理、`extStartAt` 传起播点、60 秒超时、失败 toast）、`extPlayer()` 探测 mpv/PotPlayer/IINA/VLC。已接红果（解密）、B 站（DASH）、YouTube、人人、TV；**Emby 0 处**。

### 7.3 设计

```go
func (a *app) embyHandoff() {
    p := a.embyPlayer()
    if p == nil || p.playURL == "" {
        a.toast = "还没开始播放，等它播起来再试"
        return
    }
    s := extStream{
        url:   p.playURL,
        opts:  media.StreamOptions{Headers: p.headers, Client: p.svc.HTTPClient()},
        title: embyItemLabel(p.item) + embyEpisodeCode(p),
        at:    p.at(),
    }
    a.extHandoff(s, func() {
        a.embyReportStoppedAt(p, p.at()) // 先回写，再暂停
        if !p.paused { p.pauseMedia() }
    })
}
```

关键点：

1. **先回写 `Sessions/Stopped`**，否则 Emby 侧进度停在最后一次 10 秒上报。
2. **字幕**：当前选的是外挂轨，就 `SubtitleURL` 取下来交给 `--sub-file`；内嵌轨交给 mpv 自己选（`--sid`），不要让服务端烧录。
3. **音轨**：`--aid=<n>` 用现有 `embyAudioOrdinal` 换算。
4. **AI 字幕导出**（可选但很值）：`a.aiSub.session.Cues()` 写成临时 `.srt`，一并 `--sub-file`。这样「换外部播放器」不会把 AI 字幕弄丢。
5. **弹幕导出**（P2）：把 `danmaku.Comment` 转成 ASS（滚动用 `\move`），mpv `--sub-file` 加载。工作量不小，但能让两条轨在外部播放器里重新合流。
6. **清理**：`a.ext.release` 让掉上一次的流；`p.release()` 释放 MF 解码器。

### 7.4 改动清单

| 文件 | 改动 |
|---|---|
| `internal/app/emby_player.go` | `embyHandoff`、`embyStreamURL`、`embyReportStoppedAt`；控制条按钮 |
| `internal/app/emby_state.go` | `embyReportStoppedAt`（照 `embyCheckpoint` 的字段拷贝） |
| `internal/app/ext_player.go` | `extStream` 增 `subFiles []string`、`audioIdx int`；`extHandoff` 拼 mpv 参数 |
| `internal/app/i18n_en.go` | 按钮、toast、回来后提示 |

### 7.5 边界

- 没装播放器：沿用现有 toast。
- 源只能转码（HLS）：提示「这个片源只能转码，外部播放器可能打不开」，仍允许尝试。
- 403/签名过期：重新 `PlayURL`，不复用旧地址。
- 自签名 HTTPS：必须用 `svc.HTTPClient()`。
- 交接前报一次 `Sessions/Playing`，防止服务端把会话判死。
- **明确告知**：外部播放器没有弹幕；AI 字幕需导出。B 项的面板已经写了这一点。

### 7.6 验收

- 4K HEVC HDR：内置发灰时，一键交给 mpv 能正确点亮。
- DTS-HD/Atmos：mpv 有声音。
- 起播位置误差 < 2 秒；Emby 后台 `Stopped` 位置等于交接点。
- 外挂字幕在 mpv 里显示；AI 字幕导出版本可用。
- 连续交接 3 次无端口/进程泄漏。

---

## 8. 事项 F：片头尾 / 广告跳段（放最后）

### 8.1 Rex 的做法

官方卖点；1.1 支持「画面关键词」跳过；1.2 修「轮换台标误跳」「同一段反复跳过」。这恰好说明：自动识别一定会错，必须可撤销。

### 8.2 现状

`bili_sponsor.go` 有一整套：`sponsorCategories`（含 `intro`/`outro` 的颜色与默认策略）、`sponsorStep` 状态机、`biliSponsorTick`、`biliSponsorSkip`/`Undo`、`biliSponsorMarks`/`drawSponsorMarks`/`sponsorMarkAt`、`biliSponsorOverlay`。只绑在 B 站。

Emby 侧 `embyProgressBar` 只有单层进度与拖拽手柄。

### 8.3 设计

- 抽通用 `playSegment{kind, start, end, label}` 与 `segmentStep`；`bili_sponsor.go` 变适配层（`bili.SponsorSegment` → `playSegment`），行为不变、测试全绿。
- 数据源按可用性降级：`MediaSegments`（新版 Emby/Jellyfin）→ `Chapters`（名匹配 intro/opening/片头/credits/片尾/outro）→ 本地记忆（用户手动跳过的区间）→ 手动标记。
- **不做 OCR/画面关键词**：Rex 自己都在修误跳。
- 策略：`intro` 自动、`outro` 手动提示下一集、`ad` 自动但段长 < 180 s、`recap` 手动、`highlight` 仅标色。
- 防误跳：段长 < 5 s 不跳、> 20% 总时长不自动跳、连续两次撤销降级为仅标色、跳过 3 秒内可撤销。
- 进度条：`embyProgressBar` 复用 `drawSponsorMarks` 画 2 px 色条 + hover 标签。

### 8.4 改动清单

| 文件 | 改动 |
|---|---|
| `internal/app/play_segments.go`（新） | `playSegment`、`segmentStep`、`segmentMarks`、`drawPlayMarks`、策略表 |
| `internal/app/bili_sponsor.go` | 改适配层 |
| `internal/app/emby_state.go` | `segs`、`segPolicy`、`segUndo`、`embyLoadSegments` |
| `internal/app/emby_player.go` | `embyTick` 调 `segmentStep`；`embyProgressBar` 挂标记；`embySeek` 区分用户与跳段 |
| `internal/emby/extras.go` | `Chapters` 拉取与 `MediaSegments` 探测；失败静默降级 |
| `internal/app/settings.go` | 段记忆持久化 |

### 8.5 边界

- 无章节/无段落：不显示标记，不报错。
- 章节名无意义（`Chapter 1`）：不猜。
- 换集重载段；转码时间轴减 `StartTimeTicks`；倍速用媒体时间。
- 手动 seek 进段内不触发自动跳过。

### 8.6 验收

- 有章节的剧集出现片头/片尾色块，hover 有标签。
- 自动跳过可撤销；撤销后本次不再跳。
- 连续 10 集误跳 0 次；人工造错段，第二次撤销后降级标色。
- 转码播放段位置误差 < 2 秒。
- B 站空降助手无回归。

---

## 9. 实施顺序

只有顺序与依赖，不做时间估算。

**第一步（阻塞其余）**

1. **S 字幕直通** —— 默认轨解析、文本字幕本地渲染、`burn` 只对图形轨、去掉硬编码 `SubtitleMethod`。
2. **A 选源 / 多版本** —— 候选、排序、分组、线路探测。

**第二步（呈现主线，依赖 S 与 A）**

3. **G1 spike** —— 只回答一个问题：MediaEngine 输出 10-bit 时是否保留 PQ。
4. **G1 实现** —— spike 通过走 scRGB；不通过转 G1b 自建 VideoProcessor。两条路只选一条，不要并行。
5. **B 能力面板** —— 把 1–4 步的结果变成可读状态（播放方式、码率、位深、HDR、字幕、音频）。
6. **H1 E-AC-3 位流** —— 音频独立于画面，可在 5 之后任何位置插入。
7. **G3 PGS 本地渲染** —— 依赖 G1（否则做了也没有 HDR 可保）。

**第三步（内容轨，可与第二步交叉）**

8. **E AI 字幕** —— 依赖 S 的互斥规则，避免与字幕轨叠加。
9. **D1 弹幕接入** → **D2 渲染升级** —— D1 依赖 A 的片源标识（匹配要按版本存）；D2 会动 B 站共用的渲染器，单独一轮回归。

**第四步（兜底与收尾）**

10. **C 外部播放器** —— 不阻塞任何人，随时可插入；覆盖 P5 / TrueHD / ISO。
11. **F 片头尾跳段** —— 最后做，且先只上「仅标色」，观察误跳再开自动跳过。

**关键依赖链**：`S → A → G1-spike → G1 → {B, H1, G3}`；`E` 与 `D1→D2` 挂在内容轨旁支；`C`、`F` 收尾。

**先交付什么**：只做 S，就能解决「Emby 有字幕却看不到」和「选字幕就转码」。**HDR 之前必须先有 S**，否则一选字幕就回到 SDR。

---

## 10. 风险与合规

| 风险 | 说明 | 处理 |
|---|---|---|
| 弹弹play 403 | 本机实测空 403，官方文档提到 IP 屏蔽；接口策略可能收紧 | 自定义 base + 可选 AppId/Secret + 自建兼容服务 |
| 匹配错误 | 译名、多季、OVA、剧场版 | 首次可见 + 手动匹配 + 记忆 + 偏移 |
| 商用条款 | 官方明确：接入了弹幕就必须免费，不能作为付费卖点 | MyDouyin 免费，合规；但不要写「弹幕」当卖点收费 |
| AI 字幕费用 | 按识别时长计费 | 默认关、无字幕才自动、离开即停、明确提示 |
| 双轨互斥 | 外部播放器拿不到弹幕/AI 字幕 | 能力面板如实说明；后续导出 SRT/ASS |
| HDR 与转码 | 服务端转码是 H.264 8-bit，任何转码都会丢 HDR | 面板标注「HDR → SDR」；优先直连；字幕本地渲染 |
| MediaEngine 10-bit | 是否保留 PQ 未知，spike 失败则整条路线推翻 | G1 先 spike，失败走 G1b 自建 VideoProcessor |
| DV P5 | Windows 无原生解码 | 检测 + 引导外部播放器，不做软件 reshaping |
| 音频直通时钟 | engine 静音后音频成为主时钟，易 A/V 漂移 | H1 单独验收（拖动后误差 < 100 ms） |
| PGS 与 HDR 冲突 | 烧录即丢 HDR | G3 本地位图渲染；烧录只作兜底 |
| 弹幕量 | 单集可达上万条 | 上限 8000、按需续页、`prune` |
| 换集串味 | 状态不清会沿用上一集 | `gen` + 清空 + 验收用例 |

---

## 11. 与 Rex 对照

| 能力 | Rex | 做完之后 |
|---|---|---|
| 多版本选源 | ✅ 自动合并 + 播放前选 | ✅ 候选 + 记忆 + Windows HDR 规则 |
| 播放信息 | ✅ 起播提示（部分） | ✅ 码流面板 + 转码原因 + **双轨能力表** |
| 片头尾跳过 | ✅ 关键词（有误跳） | ✅ 章节/接口/记忆 + 可撤销（最后做） |
| 外部播放器 | ❌ | ✅ mpv 交接 + 进度回写 + 字幕导出 |
| 弹幕 | ✅ 自动匹配 | ✅ 弹弹play/自建/本地 XML + 手动匹配 + 偏移 |
| AI 字幕 | ✅ | ✅ 复用本机 ASR 配置，MKV 走重封装路由 |
| 双字幕 | ✅ | ⏳ 引擎支持双语，可后续加副轨 |
| HDR10 | ✅（Apple 原生） | ✅ scRGB + 元数据（G1） |
| 杜比视界 | ✅（Apple 原生，含 P5） | ⚠️ P8/P7 以 HDR10；P5 走 mpv |
| Atmos | ⚠️（用户反馈差） | ✅ E-AC-3 位流（H1）；TrueHD 二期 |
| 字幕默认轨 | ✅ 跟随 Emby | ✅ 解析 IsDefault/IsForced（S） |
| 字幕是否转码 | ❌ 不转 | ✅ 文本字幕永不转码（S） |
| PGS | ✅ 原生 | ✅ 本地渲染（G3） |
| 点击进度条 | ❌ 只能拖 | ✅ 已有 |
| 付费墙 | 追剧通知等进 PRO | 无 |

---

## 12. 不建议做

1. **用 R10G10B10 swapchain 做 HDR。** UI 所有颜色要改成 PQ 编码，等于重写整套着色；用 scRGB（FP16）只改视频那一条 draw。
2. **自己实现杜比视界 P5 的 RPU reshaping。** 正确性风险高、占比远小于 P8；P5 交给 mpv。
3. **在字幕仍走烧录的情况下先上 HDR。** 用户一选中字，HDR 就没了。
4. **OCR/画面关键词识别片头。** Rex 自己还在修误跳。
5. **为了「像 Rex」砍掉点击进度条跳转。** 我们已有按下-抬起即 seek。
6. **v1 做弹幕发送。** 需要应用鉴权、额度、用户身份与审核，收益远小于风险。
7. **把弹幕/AI 字幕做成收费点。** 弹弹play 条款明确禁止；AI 字幕只收服务商的钱。
8. **在外部播放器路径上假装支持弹幕。** 做不到就说做不到，能力面板要如实。

---

## 13. 参考

- [Rex 的 Emby 播放器分析](rex-analysis.md)
- [内置播放器的 HDR / 杜比视界 / Atmos 与字幕直通](hdr-audio-subtitles.md)
- [Emby 最高画质输出：实现规格](max-quality.md)
- [Rex 官方模块 JS 逐个说明](rex-modules.md)
- 代码锚点
  - `internal/app/emby_player.go`：`embyOpenAt`、`embyStage`、`embySubtitleOverlay`、`embyControls`、`embyProgressBar`
  - `internal/app/danmaku.go`：`danmakuLayer`、`flyDanmakuArea`、`danmakuSettingsButton`、`dmBlocked`、`dmField.prune`
  - `internal/app/hg_player.go`：`hgLoadDanmaku`、`aiSubSource`、`syncAndDrawAISubtitle` 调用点
  - `internal/aisub/types.go`：`StreamSource`、`Config`、`Session`
  - `internal/media/subtitle_audio.go`：`OpenSubtitleAudio` 的 `subtitleSource()` 断言
  - `internal/media/mkv_fmp4.go`：MKV → fMP4/HLS 重封装
  - `internal/media/subtitle_hls.go`：从 HLS 取音频
  - `internal/bili/types.go`：`Danmaku{Mode, Color}`；`internal/dy/client.go`：只有 `At/Text`
  - `internal/app/ext_player.go`：`extStream`、`extHandoff`、`extStartAt`
  - `internal/app/bili_sponsor.go`：`sponsorStep`、`drawSponsorMarks`、`sponsorMarkAt`
  - `internal/app/mode.go:320`：Windows 8-bit BGRA 与 `SDROnly`
  - `ui/video/mf_windows.go:491`（mygo fork）：`MF_MEDIA_ENGINE_VIDEO_OUTPUT_FORMAT = B8G8R8A8_UNORM`
  - `internal/gpu/d3d11/d3d11.go`（mygo fork）：swapchain `B8G8R8A8_UNORM`
  - `ui/yuv.go`（mygo fork）：BT2020 只取矩阵，"HDR video shows with the transfer of SDR"
  - `internal/gpu/metal/metal.go`（mygo fork）：`pixelFormatRGBA16Float`，macOS 已有宽色容器
  - `internal/media/mkv_fmp4.go`：`parseMKVColour`、`colrBox`、`mastering`、`contentLight`、`selectMKVTracks`、`buildMKVAudioTrak`
  - `internal/media/proxy.go`：`StreamOptions.passthrough` 注释（内置会丢 DV/TrueHD/DTS/ASS/PGS）
- 外部资料
  - [弹弹play 开放弹幕网络](https://doc.dandanplay.com/open/)：`/api/v2/match`、`/api/v2/comment/{episodeId}`、签名头、缓存建议、商用条款
  - [dd-danmaku](https://github.com/chen3861229/dd-danmaku)：Emby 弹幕注入插件，匹配失败的三类原因
  - [danmu_api](https://github.com/Fiz2Z/danmu_api2)：dandan 兼容自建服务，可作 BaseURL
  - Rex 证据来源见分析文档第 11 节

> 本文是实施方案，不是完成记录。六项均未动工；落地时按 `tiered-code-review` 过 L1/L2/L3，审查记录追加到 `docs/emby/review.md`。
