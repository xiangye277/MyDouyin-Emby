# Emby 最高画质输出：实现规格

> 配套：[rex-playbook.md](rex-playbook.md)（总方案）、[hdr-audio-subtitles.md](hdr-audio-subtitles.md)（HDR/音频/字幕可行性）。
> 目标：**内置播放器在能直连的前提下，输出与片源等价的画面——不转码、不降位深、不丢 HDR 元数据、不因字幕而降级。**
> 本文以你截图里的那部片子为基准样本，所有判断对着代码与本机 mygo 源码核过。

## 0. 结论

片源是 **4K HEVC Main10 / HDR / 74.54 Mbps / 79.96 GB / EAC3 5.1(Atmos) / SUBRIP 英文字幕**。这是"最高画质"最理想的形态，因为它**没有一处必须转码**：容器是 MKV、视频是 HEVC（DXVA 可硬解）、字幕是 SUBRIP（文本，可本地渲染）、音频是 EAC3（当前重封装就支持）。

所以最高画质不是"加一个更强的编码器"，而是**把现在会主动降级的四个决策点改对**：

| 闸门 | 现状 | 画质损失 |
|---|---|---|
| 1. 源选择 | `src := info.Sources[0]` | 8 条源里随机取第一条，可能取到慢线路或小文件 |
| 2. 直连判定 | `DirectStreamURL` 优先于 `SupportsDirectPlay` | 被服务端重封装成 TS（通常），**丢容器级 DOVI 配置与内嵌字幕**，多一次转封装 |
| 3. 字幕 | 非外挂轨一律 `burn=true` | 服务端 H.264 8-bit 转码：**HDR→SDR、74.54→上限码率** |
| 4. 呈现 | 引擎输出与 swapchain 都是 8-bit | 10-bit 量化成 8-bit，PQ 当 SDR 显示 |

前三个是**逻辑 bug，改动集中在几个判断上**；第四个是渲染管线，是唯一需要 spike 的重活。**修完前三个，画质就已经从"转码 1080p SDR"回到"直连 4K 10-bit 码流"**——这一步的收益远大于 HDR 呈现。

## 1. 样本画像（来自截图）

| 项 | 值 | 含义 |
|---|---|---|
| 版本数 | 8（`EMBY (8)`） | 同一部片多来源/多线路 |
| 分辨率 | 3840×2160 | 4K |
| 编码 | HEVC，Profile **Main 10** | 10-bit，DXVA 可硬解 |
| 色彩 | Primaries `bt2020`，Space `bt2020nc` | HDR 宽色域 |
| 动态范围 | HDR | 需 PQ/HLG 传输函数 |
| 码率 | **74.54 Mbps** | 2h25m ≈ 79.96 GB，与卡片一致 |
| 帧率 | 24.0 | 电影标准 |
| 音频 | EAC3，6 声道，5.1(side)，48 kHz | Dolby Digital Plus；`Dolby ATMOS` 徽标表示带 JOC 对象 |
| 字幕 | SUBRIP ×3（British / English / SDH） | **纯文本**，本地可渲染，无需烧录 |
| 其他源 | 25.25 GB / 23.04 Mbps | 同片低码率版，画质优先时不应选 |

两处值得注意的细节：

- 截图里视频面板写「文件大小 85.85 GB」，卡片写「79.96 GB」；「深度：无」。这说明该客户端的元数据展示并不完全可靠，**Emby 可能不返回 `BitDepth`**。所以我们的画质判定不能依赖 `BitDepth` 字段，要以 `VideoRange`/`Codec`/`Bitrate` 与实际码流为准。
- 8 个源的 `MediaSourceId` 各不相同，但大小/码率几乎一致（79.96 / 79.97 / 80.07 GB，均 74.54 Mbps）——**这是同一份文件的 8 条线路**，不是 8 个不同版本。选源要按"线路质量"排，而不是按"版本质量"排。

## 2. 什么叫"最高画质输出"（可测的定义）

不能只写"支持 4K HDR"。用六条可验证的指标：

| # | 指标 | 通过标准 | 怎么测 |
|---|---|---|---|
| Q1 | 零转码 | 播放期间 Emby 后台无 `Transcoding` 会话；`playMethod == DirectPlay` | 服务端 Dashboard + 客户端面板 |
| Q2 | 原始码流 | 实测平均码率与源一致（74.54 Mbps ±2%） | 代理统计字节数 / 时长 |
| Q3 | 10-bit 保留 | 解码后帧为 10-bit（P010/R10G10B10），非 8-bit 扩展 | 纹理格式断言 + 像素读回 |
| Q4 | HDR 呈现 | HDR 显示器：PQ 输出、>1.0 高光；SDR 显示器：正确 tone-map | 灰阶测试片 + 像素读回 |
| Q5 | 元数据送达 | `MaxCLL/MaxFALL/mastering display` 到达显示器（或明确 tone-map 策略） | `SetHDRMetaData` 参数 + 显示器 OSD |
| Q6 | 字幕不降级 | 选 SUBRIP 字幕后仍满足 Q1–Q4 | 切换前后对比面板 |

音频是独立维度（Atmos 位流），不阻塞画质；见 §4.5。

## 3. 闸门一：源选择

### 3.1 现状

```go
// emby_player.go: embyOpenAt
info, err := svc.PlaybackWith(ctx, item.ID, opts)
src := info.Sources[0]
```

8 条源只取第 0 条。没有排序、没有去重、没有线路探测。

### 3.2 排序规则（画质优先）

```go
type embyCand struct {
    src      emby.MediaSource
    label    string
    width    int
    height   int
    hdr      string        // "HDR10" / "HLG" / "DV.P8" / "DV.P5" / "SDR"
    bitrate  int
    direct   bool          // SupportsDirectPlay
    remux    bool          // 只有 DirectStreamUrl
    trans    bool          // 只能转码
    rtt      time.Duration // 线路探测结果，未探测为 -1
}
```

排序键，按优先级：

1. **可直连**（`SupportsDirectPlay`）优先于只能重封装，优先于只能转码；
2. **码率更高**优先（画质优先模式下这是主键之一）；
3. **HDR 优先于 SDR**（但 Windows 内置播放器未做 G1 时**反过来**，因为 HDR 会被 tone-map 成更暗的 SDR；这条开关由 §4.6 的状态决定）；
4. **线路 RTT 更低**优先（同一文件的 8 条线路，用 `HEAD`/`Range: 0-0` 测 3 次取中位数，并发测，超时 1.5 s）；
5. 同等条件下，`MediaSourceId` 稳定排序，保证同一部片每次选的线路一致（可记忆）。

**但这一组键不要写死。** Rex 的设置页（见 [rex-analysis.md](rex-analysis.md) §10.6）把选源做成一页可拖拽的排序规则：`色彩范围`、`分辨率`、`文件大小`、`视频码率` 四个维度各自可选「从大到小 / 从小到大」，右侧三横线拖动决定优先级，最后一行显示「当前排序规则：自定义」。这是对的——「最高画质」和「秒开」是两种用户，硬编码排序必然得罪一种。

改成：排序键是一张有序列表，默认三个预设 + 自定义。

```go
type sortKey int

const (
    sortDirect  sortKey = iota // 可直连优先
    sortBitrate                // 码率
    sortColor                  // 色彩范围（HDR/DV 优先）
    sortHeight                 // 分辨率
    sortSize                   // 文件大小
    sortRTT                    // 线路延迟
)

// 预设：首个是默认
var sortPresets = map[string][]sortKey{
    "画质优先": {sortDirect, sortBitrate, sortColor, sortHeight, sortRTT},
    "直连优先": {sortDirect, sortRTT, sortBitrate, sortHeight},
    "秒开优先": {sortDirect, sortSize, sortRTT, sortBitrate},
}
```

- 预设之外允许用户拖动覆盖，覆盖后规则名显示「自定义」；
- `sortColor` 是独立维度，不是 `hdr bool`——因为 DV、HDR10、HLG、SDR 的排序可能不同，且用户可能想「DV 优先」而不是「任何 HDR 优先」；
- `文件大小` 的「从小到大」在 Rex 里是默认值之一，说明**小文件起播快**是被验证过的真实需求，不要只按码率排；
- 记住每条目的手动锁定（`EmbyPicks`）仍然优先于任何预设。

### 3.3 去重

8 条线路的文件大小/码率几乎相同，UI 不该列 8 条让用户选。分组键：

```go
key := fmt.Sprintf("%d|%d|%d", src.Bitrate, src.RunTimeTicks, videoStream.Height)
```

同组只显示一条，标注「N 条线路」，展开后按 RTT 排序。不同组（例如 79.96 GB / 74.54 Mbps 与 25.25 GB / 23.04 Mbps）才作为不同版本列出。

### 3.4 失败切换

- 选中线路 `CheckStream` 或首帧超时（> 8 s）→ 自动换下一条同组线路，toast「已切换到线路 2」；
- 全部失败 → 才降级到低码率版本，并明确提示「已降级到 23 Mbps 版本」。

## 4. 闸门二~六

### 4.1 直连判定：把顺序倒过来

现状（`emby/extras.go: PlayURL`）：

```go
if src.DirectStreamURL != "" { return ..., "DirectStream" }   // ← 先于直连
if src.TranscodingURL != ""  { return ..., "Transcode" }      // ← 先于直连
if src.SupportsTranscoding  { return c.transcodeURL(...) }
if src.SupportsDirectPlay || src.SupportsDirectStream {
    return c.withToken(c.StreamURL(itemID, src.ID)), "DirectPlay"
}
```

问题有两处：

1. **`DirectStreamURL` 抢在 `SupportsDirectPlay` 前面。** Emby 的 DirectStream 是服务端**重封装**（通常转成 MPEG-TS）。对这部片子意味着：HEVC 码流本身逐字节不变（画质不降），但 **`dvcC`/`dvvC` 这类容器级 DOVI 配置会丢**（TS 没有对应的 box），内嵌字幕也会丢，还多一次服务端 CPU。我们自己的 MKV→fMP4 重封装（`mkv_fmp4.go`）是位拷贝且保留 `colr/mdcv/clli/dvcC`，**比服务端的 TS 重封装更保真**。
2. **`TranscodingURL` 非空就转码。** 只要 PlaybackInfo 的响应里带了 `TranscodingUrl`（服务端策略、或它认为客户端不支持），即使 `SupportsDirectPlay == true`，我们也会走转码。

改成画质优先的顺序：

```go
// 1. 原文件直连，逐字节不动
if src.SupportsDirectPlay || src.SupportsDirectStream {
    return c.withToken(c.StreamURL(itemID, src.ID)), "DirectPlay"   // static=true
}
// 2. 服务端重封装（仅在无法直连时）
if src.DirectStreamURL != "" {
    return c.withToken(c.abs(src.DirectStreamURL)), "DirectStream"
}
// 3. 转码
if src.TranscodingURL != "" { ... }
```

前提：本机确实能读这个容器。MKV/MP4/TS 都有本地重封装路径（`mkv_fmp4.go` / `mp4_split.go` / `ts_vod.go`），可以直连。遇到本地读不了的容器（AVI/WMV/FLV 之外的罕见格式）再退回 DirectStream。

> 这条改动单独就能把「服务端重封装」变成「本地无损重封装」，是四项里性价比最高的。

### 4.2 码率上限：画质优先必须为 0

`overCap := opts.Quality.Bitrate > 0 && src.Bitrate > opts.Quality.Bitrate`。74.54 Mbps 的片子，只要用户之前选过「1080p · 20 Mbps」，就会一直转码。

规则：

- 新增 `画质优先` 开关（默认**开**）。开启时 `p.quality = Qualities[0]`（原画，Bitrate 0），并且**清晰度菜单只显示原画 + 一行说明**「画质优先已开启，切换清晰度会转码」。
- 关闭时保留现有档位，但每档标注「转码」与预估画质损失。
- `deviceProfile` 的 `MaxStreamingBitrate` 在画质优先时为 140 Mbps（现有默认值），**不要**因为网络慢就自动降档——改为提示「当前网络 62 Mbps，低于片源 74.54 Mbps，可能缓冲」，把决定权交给用户。

带宽估算（给 UI 用）：

```
需要带宽 = 码率 × 1.25（缓冲余量）
74.54 Mbps → 建议 ≥ 95 Mbps 稳定下行
```

8 条线路探测时顺便测吞吐（读 4 MB 计时），低于阈值的线路标灰。

### 4.3 字幕：SUBRIP 一律本地渲染

你的片子是 `SUBRIP`（文本），所以**根本不需要烧录**。现状却因为 `!st.IsExternal` 就 `burn = true`，把一条 SRT 变成了整片转码。

改法（详见 [hdr-audio-subtitles.md](hdr-audio-subtitles.md) §5）：

```go
func subtitleKind(codec string) subKind {
    switch strings.ToLower(codec) {
    case "subrip", "srt", "ass", "ssa", "mov_text", "webvtt", "text":
        return subText
    case "pgssub", "hdmv_pgs_subtitle", "dvdsub", "dvbsub", "dvd_subtitle":
        return subImage
    }
    return subUnknown
}
```

- `subText` → `GET /Videos/{id}/{msid}/Subtitles/{index}/Stream.srt`，本地画，**不设 `SubtitleIndex`**；
- `subImage` → 才允许烧录（并在面板写明「选这条会转码，HDR 会降为 SDR」）；
- `transcodeURL` 去掉硬编码 `SubtitleMethod=Encode`；
- 默认轨要真正解析：`subIdx = -2` 现在从不解析，导致**默认字幕不显示**；按 `IsDefault` + 语言偏好（`zh-Hans > zh-Hant > zh > en`）解析，其次 `IsForced`。

三条 SUBRIP 并存时（British / English / SDH），建议默认选 `IsDefault` 那条；SDH 只在用户显式选择时用，避免常驻「[door slams]」这类描述。

### 4.4 解码与重封装：已经是对的，别动

- MKV → fMP4 是**位拷贝**：`remuxClustersToFMP4` 把 MKV block 原样搬进 fMP4 sample，不重新编码；
- `remuxClustersToFMP4` 里没有任何编码调用（`encode`/`transcode`/`ffmpeg` 各 0 处），只搬 sample 与时间戳；
- `selectMKVTracks` 对 HEVC 拷贝 `codecPrivate`（hvcC），Main 10 的 profile/bit-depth 原样保留；
- `parseMKVColour` 把 `colr/mdcv/clli` 写进 init segment，`dvcC/dvvC` 保留（P8/P7），P5 标 `dvh1`；
- 解码走 MediaEngine + DXVA，10-bit HEVC 硬解。

**结论：闸门四（解码）当前没有画质损失**，损失全在后面的呈现（闸门五/六）。

### 4.5 音频：EAC3 现在能出 5.1，Atmos 要额外一步

- `buildMKVAudioTrak` 支持 `ec-3` → EAC3 进 fMP4 → MediaEngine 解码为 6 声道 PCM。**5.1 是能出的**（前提是本机有 EAC3 解码器，Windows 自带）。
- `Dolby ATMOS` 徽标表示 EAC3 带 **JOC 对象**。解码成 PCM 时对象被丢弃，只剩 5.1。要真正点亮 Atmos，必须位流直通：WASAPI 独占 + IEC 61937（H1），见 [hdr-audio-subtitles.md](hdr-audio-subtitles.md) §4。
- 画质优先不等于音频降级：EAC3 直出 5.1 已经比现在的"静音/降级"好；Atmos 作为独立开关，设备不支持时静默回退，不阻塞画面。

### 4.6 呈现：8-bit → scRGB（G1）

两处断点：

- `ui/video/mf_windows.go:491`：`MF_MEDIA_ENGINE_VIDEO_OUTPUT_FORMAT = B8G8R8A8_UNORM`
- `internal/gpu/d3d11/d3d11.go`：swapchain `B8G8R8A8_UNORM`

方案是 scRGB（`R16G16B16A16_FLOAT` + `RGB_FULL_G10_NONE_P709`）：UI 仍按 sRGB 0..1 画，视频高光走 >1.0，`SetHDRMetaData` 用已经解析好的 `MaxCLL/MaxFALL`。

**但在 G1 完成前，HDR 片源的正确处理是"明确降级"而不是"假 HDR"**：

- 画质优先 + Windows + 未做 G1 → 默认选择 **SDR 版本**（如果有），并在面板写明「HDR 版本在当前版本会转 SDR，建议外部播放器」；
- 只有 HDR 版本 → 播放但面板标注「HDR → SDR（tone-map）」，不要显示 HDR 徽标。

这条规则必须写进选源排序（§3.2 第 3 条），否则"画质优先"会选一个显示更差的版本。

### 4.7 播放器参数

- 起播缓冲：现有 `fragStartBack` 等参数针对直播；VOD 74 Mbps 需要更大的读缓冲，建议 VOD 首段预取 ≥ 4 MB。
- 硬解失败回退：`embyNeedsHEVCExtension` 已处理 10-bit HEVC 缺扩展的提示，保留。
- 不要在画质优先模式下开启 `SplitAudio`（拆分音轨会增加一层时序复杂度，收益只在倍速场景）。

## 5. 改动清单

| 文件 | 改动 | 闸门 |
|---|---|---|
| `internal/emby/extras.go` | `PlayURL` 顺序改为 直连 → DirectStream → 转码；`burn` 只对图形字幕；`transcodeURL` 去 `SubtitleMethod` | 2、3 |
| `internal/emby/extras.go` | `MediaSource` 增 `Path/Size/VideoRange/BitDepth/FrameRate`；`MediaStream` 增 `Codec` 判定辅助 | 1、3 |
| `internal/app/emby_state.go` | `cands []embyCand`、`candIdx`、`lineRTT`、`qualityFirst bool` | 1 |
| `internal/app/emby_play_source.go`（新） | `embyCandidates`、`embyRank`、`embyProbeLines`、`embyGroupSources` | 1 |
| `internal/app/emby_player.go` | `embyOpenAt` 用 `p.cands[p.candIdx]`；`resolveSubtitle`；`embyPickSubtitle` 不重开流 | 1、3 |
| `internal/app/settings.go` | `EmbyQualityFirst bool`（默认 true）、`EmbyPicks`、字幕语言偏好 | 1、2 |
| `internal/app/emby_player.go` | 画质面板：`playMethod`/源码率/实测码率/解码位深/HDR 状态 | 全部 |
| `internal/gpu/d3d11/d3d11.go`（mygo fork） | swapchain 可选 FP16 + `SetColorSpace1` + `SetHDRMetaData` | 4 |
| `ui/video/mf_windows.go`（mygo fork） | 输出格式 `R10G10B10A2`、`sharedFrame` 格式 | 4 |

## 6. UI

**状态徽标**（播放器顶部，一行）：

```
[直连] [4K] [HDR] [10-bit] [74.5 Mbps] [HEVC] [EAC3 5.1]
```

- `直连` 绿色；`转码` 橙色并带原因（码率/字幕/音轨/编码）；
- `HDR` 仅在真正以 PQ 输出时点亮；tone-map 时显示 `HDR→SDR` 灰色；
- `Atmos` 仅在位流直通成功时点亮，否则 `DD+ 5.1`。

**画质优先开关**：设置 → 播放，默认开；开启时清晰度菜单只剩「原画」，并说明原因。

**源选择面板**：按 §3.3 分组，每组显示「N 条线路 · 74.54 Mbps · 79.96 GB」，展开按 RTT 排序，可手动锁定。

## 7. 验收

用截图这部片子（或同规格样本）逐条过：

| 项 | 步骤 | 通过标准 |
|---|---|---|
| Q1 零转码 | 打开 → 等 30 s → 看 Emby Dashboard | 无 Transcoding 会话；面板显示 `直连` |
| Q2 原始码率 | 播放 5 分钟，统计代理读入字节 / 300 s | ≥ 70 Mbps（74.54 ±2%，缓冲导致略高） |
| Q3 10-bit | 读回一帧纹理格式 | P010 / R10G10B10，非 B8G8R8A8 |
| Q4 HDR | HDR 显示器 + HDR10 测试片 | 100/1000/4000 nits 可区分；SDR 显示器 tone-map 不发灰 |
| Q5 元数据 | `SetHDRMetaData` 参数 | MaxCLL/MaxFALL 与 `mkv_fmp4` 解析值一致 |
| Q6 字幕不降级 | 依次切 British / English / SDH | 切换 < 200 ms；`playMethod` 仍 `直连`；HDR 仍点亮 |
| 选源 | 断掉当前线路（防火墙/VPN 断开） | 8 s 内自动切下一条并提示 |
| 降级透明 | 手动选「1080p 20 Mbps」 | 面板橙色 `转码 · 码率上限`，并写 `HDR→SDR` |

对照验证：用 `ffprobe` 看源（`bit_rate=74540000`、`profile=Main 10`、`color_transfer=smpte2084`），与本机实测逐项对齐。

## 8. 风险

| 风险 | 说明 | 处理 |
|---|---|---|
| 服务端返回 `TranscodingUrl` | 部分 Emby 配置即使可直连也带转码地址 | 直连优先 + 面板显示"服务端建议转码，已强制直连" |
| 74 Mbps 网络不足 | WAN 100 Mbps 波动即缓冲 | 线路探测 + 带宽提示，不自动降档 |
| 10-bit HEVC 无扩展 | Windows N/KN 版缺 HEVC 扩展 | 现有 `embyNeedsHEVCExtension` 提示，保留 |
| EAC3 解码器缺失 | 部分精简系统 | 已静音 + 提示，不阻塞画面 |
| HDR 未就绪时误标 | 面板谎报 HDR | 徽标只在 PQ 输出时点亮 |
| DirectPlay 容器不支持 | AVI/WMV 等本地无重封装 | 退回 DirectStream，面板注明 |

## 9. 实施步骤

按依赖排序，每步都给出「改什么」与「怎么算做完」。不做时间估算。

| 步 | 动作 | 产出 | 做完的标志 |
|---|---|---|---|
| 1 | **闸门 2：`PlayURL` 改成直连优先** | 判定顺序：`SupportsDirectPlay` → `DirectStreamURL` → `TranscodingURL` → 自建转码 | 打开该 4K MKV 时 `playMethod == DirectPlay`，Emby Dashboard 无 Transcoding 会话 |
| 2 | **闸门 3：字幕本地渲染 + 默认轨解析** | `subtitleKind()`、`resolveSubtitle()`；`burn` 只对图形轨；`transcodeURL` 去掉 `SubtitleMethod=Encode` | 选 SUBRIP 后 < 200 ms 出现字幕，`playMethod` 仍是 `DirectPlay`；默认中字开场即显示 |
| 3 | **闸门 1：源排序 + 分组 + 线路探测** | `embyCandidates`、`embyRank`、`embyGroupSources`、`embyProbeLines` | 8 条线路归为 1 组并标注「8 条线路」；断开当前线路后自动切下一条 |
| 4 | **码率闸门与画质优先开关** | `EmbyQualityFirst`（默认 true）；开启时 `Quality.Bitrate = 0`，清晰度菜单只剩原画并说明原因 | 播放 74.54 Mbps 片源不被 `overCap` 触发转码；手动降档时面板标出代价 |
| 5 | **徽标与实测码率** | 顶部状态行、`embyStats`（读入字节 / 播放时长） | 徽标与 Emby 后台一致；实测码率落在 74.54 ±2% |
| 6 | **闸门 4：G1 spike，再决定 HDR 路线** | spike 结论；通过则做 scRGB 呈现，不通过转 G1b 自建 VideoProcessor | Q3（10-bit 保留）、Q4（HDR 灰阶）、Q5（元数据）逐条通过 |

**顺序理由**：

- 第 1 步改的是判定顺序，产出直接决定"是否转码"，其余步骤都建立在"能拿到原始码流"之上。
- 第 2 步必须先于第 6 步。字幕还在烧录时上 HDR，用户一选中字就回到 SDR，前一步的收益被抵消。
- 第 3、4 步决定"选哪条流、用多少码率"，是第 5 步徽标能如实显示的前提。
- 第 5 步独立可做，但只有前面都成立，徽标才不是装饰。
- 第 6 步放最后，因为它是唯一可能推翻路线的一步（spike 不过就要换实现方式）。

**可以并行的**：第 3 与第 4 互不依赖；第 5 可与任一并行；第 6 的 spike 可与第 3–5 同时启动，但结论只影响第 6 步自身的实现选择。

## 10. 与其它文档的关系

- 本文 = **画质优先的决策与验收**（选源、直连、码率、字幕、徽标）。
- [hdr-audio-subtitles.md](hdr-audio-subtitles.md) = **呈现与音频的技术可行性**（scRGB、spike、DV 分档、WASAPI 位流、PGS）。
- [rex-playbook.md](rex-playbook.md) = **十项方案的总表与实施顺序**；本文对应其中的 S（字幕）、A（选源）、G1（HDR）、B（面板），是它们的"画质视角"合并版。

> 本文是实现规格，不是完成记录。闸门 1–3 未动工；G1 的 spike 未做。落地按 `tiered-code-review` 过 L1/L2/L3。
