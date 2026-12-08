# 内置播放器的 HDR / 杜比视界 / Atmos 与字幕直通

> 配套：[rex-playbook.md](rex-playbook.md)（方案总表）、[rex-analysis.md](rex-analysis.md)（Rex 分析）。
> 这份文档回答两个被上一版回避的问题：**HDR/杜比视界/Atmos 到底能不能在内置播放器里做、要多少代价**；**Emby 条目自带字幕时为什么现在看不到、怎样做到不转码也不丢 HDR**。
> 所有结论都对着仓库与本机 mygo 源码核过，行号可查。

## 0. 结论先行

1. **HDR10 可以做，代价集中在呈现链，不在解码。** 色彩解析和 HDR 信令仓库里**已经写好了**（`mkv_fmp4.go` 解析 `colr/mdcv/clli/dvcC` 并写进 fMP4 init segment），断在两处 8-bit：MediaEngine 输出格式（`mf_windows.go:491`）和窗口 swapchain（`d3d11.go`）。要先做一个 spike 验证 MediaEngine 是否保留 PQ；保留则走 scRGB，不保留则走自建 VideoProcessor——两条路工作量差一倍，所以 spike 单独成步。
2. **杜比视界要分档说，不能笼统承诺。** P8/P7 的 base layer 就是 HDR10，做完 HDR10 就"能播、画面正确、丢动态元数据"——这覆盖绝大多数 DV 资源。**P5（IPTPQc2）在 Windows 上没有原生解码路径**，只能走 mpv，或自己实现 RPU reshaping（2–4 周、有正确性风险）。这一条是平台事实，不是实现偷懒。
3. **Atmos 的瓶颈在容器层，不在音频层。** 内置播放器的 MKV 重封装只带 AAC/AC-3/E-AC-3（`buildMKVAudioTrak`），TrueHD/DTS 根本进不了这条管道；`StreamOptions.passthrough` 的注释已经写明内置播放器会丢掉「Dolby Vision, TrueHD, DTS, ASS/PGS subtitles」。Atmos 只有一条路：**不重封装，读原始 MKV，WASAPI 独占 + IEC 61937 直通**。先做 E-AC-3 档（Atmos over DD+），再做 TrueHD（MAT 2.0）。
4. **字幕是 HDR 的前置条件，不是附属功能。** 现在选任何内嵌字幕都会触发服务端转码（`PlayURL` 的 `burn` 分支，H.264 8-bit），**HDR 当场降回 SDR**；而默认的 `subIdx = -2`（"服务器挑"）在客户端从不解析，`IsDefault` 全仓库一次都没读——所以"Emby 里明明有字幕，我这里没有"。先修字幕，HDR 的收益才留得住；PGS 想保住 HDR，只能本地渲染。

**排序结论**：字幕直通（S）→ 选源（A）→ HDR10（G1）→ 能力面板（B）→ 音频直通（H1）→ 弹幕（D）→ 外部播放器（C，降级为 P5/TrueHD/ISO 的兜底）→ 跳段（F）→ PGS 本地渲染（G3）。

## 1. 现状：一条已经 80% 正确、最后 20% 全错的链路

```text
Emby 服务器
  │  /Videos/{id}/stream?static=true          直连，原字节
  ▼
MyGo 本地代理 (media/proxy.go)
  │  MKV → fMP4 + 虚拟 HLS (media/mkv_fmp4.go)
  │     · 解析 videoColour → colr / mdcv / clli  ✅
  │     · 解析 DOVI 配置  → dvcC / dvvC          ✅
  │     · HLS 打 VIDEO-RANGE 标记                ✅
  │     · 只声明「视频 + 一条音轨」               ⚠️ 音轨仅 AAC/AC-3/E-AC-3
  ▼
IMFMediaEngine（DXVA 解码，自有 D3D11 设备）
  │  TransferVideoFrame → B8G8R8A8 texture       ❌ 8-bit 断点 1（mf_windows.go:491）
  ▼
共享 NT handle 纹理 + keyed mutex
  ▼
MyGo 渲染器（D3D11）
  │  采样 → 画进 swapchain B8G8R8A8_UNORM         ❌ 8-bit 断点 2（internal/gpu/d3d11/d3d11.go）
  ▼
DWM → 8-bit sRGB 桌面                            ❌ 8-bit 断点 3（无 HDR 元数据）
```

三处断点都是 8-bit，但**上游全是通的**。这是"能修"和"重写"的区别。

### 1.1 已经做对的部分（不要重复造）

| 能力 | 位置 | 说明 |
|---|---|---|
| HDR 静态元数据解析 | `mkv_fmp4.go: parseMKVColour` | primaries/transfer/matrix + mastering display（ST 2086）+ MaxCLL/MaxFALL |
| 写进 fMP4 | `v.colour.colrBox()`、`mastering`、`contentLight` | 解码器侧拿得到完整信令 |
| DV 配置 | `mkv_fmp4.go: selectMKVTracks` | P5 → `dvh1`，P8 → 保留 `dvvC`，P7 等 → 丢 DV 走 HDR10 base |
| HLS 标记 | `mkvTrack.videoRange()` | `VIDEO-RANGE=PQ` / `HLG` |
| macOS 宽色容器 | `internal/gpu/metal/metal.go` | `pixelFormatRGBA16Float`，注释写明"holds the components of wide colors" |

也就是说：**信号链是对的，呈现链是 8-bit 的**。上一版说"HDR 要重写视频输出"，只对了一半——要改的是输出，不是解析。

### 1.2 MyGo 自己的注释已经承认了 SDR 化

`ui/yuv.go`：

```go
// BT2020 is UHD video's. Only its matrix applies: HDR video shows with the
// transfer of SDR.
BT2020 YUVMatrix = iota
```

这句话就是当前行为的准确描述：BT.2020 的矩阵用了，PQ/HLG 曲线没做，所以 HDR 片源被当成 SDR 显示——高光被裁、暗部发灰。这是"发灰"观感的来源，不是片源问题。

## 2. HDR10：怎么做，为什么不是直接换 10-bit swapchain

### 2.1 两个候选，选 scRGB

| 方案 | swapchain 格式 | 色彩空间 | UI 影响 | 结论 |
|---|---|---|---|---|
| A. HDR10 直出 | `R10G10B10A2_UNORM` | `DXGI_COLOR_SPACE_RGB_FULL_G2084_NONE_P2020` | 所有 UI 颜色必须改成 PQ 编码，文字/抗锯齿/混合全部重算 | ❌ 等于重写整个 UI 着色 |
| B. scRGB 宽色 | `R16G16B16A16_FLOAT` | `DXGI_COLOR_SPACE_RGB_FULL_G10_NONE_P709` | UI 仍按 sRGB 0..1 画，**视频高光走 >1.0** | ✅ 只改视频那一条 draw |

Windows 上做混合 UI + HDR 视频的通行做法是 B。原因很直接：scRGB 的 0..1 段就是 sRGB，现有 UI 代码一行不动；HDR 靠超出 1.0 的数值表达，DWM 再按显示器能力映射。代价是每像素 8 字节、带宽翻倍，4K 60fps 下需要确认 GPU 撑得住（本机指标后面给验收）。

### 2.2 实施步骤（G1）

1. **swapchain**：`internal/gpu/d3d11/d3d11.go` 的 `buffers()` 增加格式开关；`Format: formatB8G8R8A8Unorm` 改为可选，创建后 `IDXGISwapChain3::SetColorSpace1(RGB_FULL_G10_NONE_P709)`。
2. **元数据**：`IDXGISwapChain4::SetHDRMetaData(HDR10, ...)`，MaxCLL/MaxFALL/mastering display 从 `mkv_fmp4` 已经解析的值透传上来（需要给 `media.Picture` 或 `StreamOptions` 加一个 `ColourInfo`）。
3. **引擎输出**：`mf_windows.go:491` 的 `formatB8G8R8A8Unorm = 87` 改成 `R10G10B10A2 = 24`；ring 纹理同格式；`transfer()` 不变（TransferVideoFrame 支持 10-bit 目标）。
4. **采样着色**：视频纹理是 R10G10B10，值域是 PQ 编码的 0..1。着色器里做 `PQ(E) → 线性(scRGB)`，输出到 FP16。UI 层不动。
5. **显示器检测**：`DISPLAYCONFIG_GET_ADVANCED_COLOR_INFO`（Win10 1803+）判断是否 HDR；不是 HDR 就走 **tone-map 回退**：PQ → 线性 → BT.2390 简化曲线 → sRGB 0..1，写回现有 8-bit 路径。
6. **SDR 片源在 HDR 显示器上**：反过来要做 sRGB → scRGB（数值不变即可，因为 scRGB 0..1 = sRGB），所以天然正确。

### 2.3 必须做的 spike（决定后续路线，不先做就是赌）

**问题**：MediaEngine 的 `TransferVideoFrame` 在输出 `R10G10B10A2` 时，是否保留 PQ 编码？还是它内部已经做了 YUV→RGB 的 BT.709 转换并 clamp 到 SDR 范围？

**方法**：

- 用一段已知的 HDR10 测试片（例如 AVSForum 的 HDR10 校色片，或自己用 `ffmpeg` 生成 PQ 灰阶：10bit、BT.2020、PQ、100/1000/4000 nits 三档白块）。
- 改 `formatB8G8R8A8Unorm` → `24`，把 `transfer()` 拿到的纹理 `CopyResource` 回 CPU，读第 N 行的几个像素值。
- **通过标准**：4000 nits 白块的码值明显高于 1000 nits，且都远高于 SDR 白（例如 SDR 白约 0.58 in PQ-encoded float）；不通过则说明被 clamp 或已转换。

**失败后的 Plan B（G1b）**：绕过 MediaEngine 的视频输出，自建 D3D11 视频处理器：

```
原始 MKV/TS ──► 自己的 demux（已有：mkv_fmp4.go / ts_vod.go）
            ──► 硬件解码器（MFT / D3D11VA）
            ──► ID3D11VideoProcessor::VideoProcessorBlt
                 input : P010 + DXGI_COLOR_SPACE_YCBCR_STUDIO_G2084_TOPLEFT_P2020
                 output: R16G16B16A16_FLOAT (scRGB)
            ──► 直接进 MyGo 的纹理
```

这条路是 EVR-CP / mpv 的做法，确定可行，但要自己做解码器协商、帧队列、时钟同步。**先 spike，别直接跳到这里。**

### 2.4 转码即降级

服务端转码是 `VideoCodec=h264, AudioCodec=aac`（`emby/extras.go: transcodeURL`），输出 8-bit SDR。所以规则必须写死：

- HDR 片源播放时，**任何触发转码的操作（选画质、选内嵌图形字幕、音轨不支持）都要在 UI 上明说"HDR → SDR"**；
- 能力面板（playbook 的 B 项）要多一行：`HDR10 ✅ / 转码后 SDR ⚠️`；
- 选源（A 项）在 HDR 片源上要优先可直连的版本。

## 3. 杜比视界：三档，只有一档真正要额外工作

| Profile | base layer | 内置播放器现状 | 目标 | 复杂度 |
|---|---|---|---|---|
| **P8.1 / P8.4** | HDR10 / HLG（DV 元数据可选） | 保留 `dvvC`，按 HEVC 解 | G1 完成后**正确显示 HDR10**，丢 DV 动态元数据 | 无（G1 附带） |
| **P7**（Blu-ray 双层） | HDR10 base + DV 增强层 | 代码丢 DV 配置，走 base | 同 P8：HDR10 正确，增强层忽略 | 无（G1 附带） |
| **P5**（IPTPQc2） | 无 HDR10 兼容层 | `mp4Codec = "dvh1"` | MF 不认识 → 偏色/发灰 | 高（见下） |

P5 的三条路：

1. **检测 + 引导外部播放器**：`doviProfile(rec) == 5` 时，在能力面板与起播提示里写「这是杜比视界 P5，Windows 内置播放器无法正确显示，建议用外部播放器」。诚实、便宜、不骗人。
2. **软件 reshaping**（不建议）：解析 RPU，做 polynomial/MMR reshaping + 每帧元数据，等价于在 Go 里重写 `libdovi`。正确性风险高（一个系数错就是全片偏色），且 P5 资源占比远小于 P8。
3. **外部播放器**（mpv + libplacebo 已支持）：playbook 的 C 项，做完即可覆盖。

**不要承诺"内置播放器支持杜比视界"**。准确说法是：**P8/P7 以 HDR10 呈现，P5 引导到外部播放器**。这是 Windows 平台的能力边界——Windows 11 的 Dolby Vision 只对 OEM 授权管线开放，没有公开 API。

## 4. Atmos：先解决容器，再解决位流

### 4.1 现在为什么不可能

两个独立的原因，缺一不可：

1. **容器层**：`mkv_fmp4.go: buildMKVAudioTrak` 只支持 `mp4a`(AAC)、`ac-3`、`ec-3`。TrueHD(MLP)、DTS-HD、DTS:X 根本进不了 fMP4，被 `selectMKVTracks` 选掉或整个音轨丢失。
2. **解码层**：Windows 没有 TrueHD 解码器；E-AC-3 能解但只到 5.1，**Atmos 的高度声道（JOC 对象）在解码时就被丢弃**。

而 MediaEngine 负责出声（`engineSetVolume` / `engineSetMuted`，`ui/video/mf_windows.go`），它只能播解码后的 PCM，不能位流直通。所以"Atmos"在内置播放器里，**当前是零**，不是"效果差"。

### 4.2 唯一正确路线：不重封装 + WASAPI 位流

```text
原始 MKV（直连，不 remux）
  ├─ 视频轨 ──► 现有 MKV 重封装（只取视频）──► MediaEngine 画面
  └─ TrueHD / E-AC-3 轨 ──► 不解码，按帧读出
                        ──► MAT 2.0 打包（TrueHD）或直接分帧（E-AC-3）
                        ──► WASAPI 独占 + KSDATAFORMAT_SUBTYPE_IEC61937_*
                        ──► 功放/电视点亮 Atmos
```

配套：**MediaEngine `SetMuted(true)`**，音频时钟成为主时钟，画面跟随（`SetRate` 微调或丢帧）。这是最容易出 A/V 不同步的地方。

### 4.3 分三档交付

| 档 | 覆盖 | 复杂度 | 风险 |
|---|---|---|---|
| **H1** E-AC-3 / AC-3 位流（Atmos over DD+） | 大多数流媒体与 Web-DL rip | 中 | 中（设备能力探测、回退） |
| **H2** TrueHD / Atmos（MAT 2.0） | Blu-ray 原盘 | 高 | 高（MAT 打包、时钟） |
| **H3** DTS-HD MA / DTS:X | 部分 rip | 中 | 中 |

每档都必须有**探测 + 回退**：`IAudioClient::IsFormatSupported(AUDCLNT_SHAREMODE_EXCLUSIVE, ...)` 不支持就退回现在的 PCM 解码路径，并在面板上写"这台设备不支持直通"。

### 4.4 为什么外部播放器不能替代

能替代 90%——mpv 自带 passthrough，且已经有 `ext_player.go`。但用户想要的是**内置播放器 + 弹幕 + AI 字幕 + HDR + Atmos 同时成立**。这正是 playbook 说的"能收拢的都要收拢回内置"，Atmos 是其中一条。

## 5. 字幕：Emby 侧的真实情况

### 5.1 四类字幕，三种处理

| 类型 | 例子 | 能否本地渲染 | 正确做法 |
|---|---|---|---|
| **外挂文本** | 同目录 `.srt` / `.ass` / `.vtt` | ✅ | `Subtitles/{index}/Stream.srt` 或 `DeliveryUrl` 原文件 |
| **内嵌文本** | MKV `S_TEXT/UTF8`、ASS/SSA、MP4 `mov_text` | ✅（服务端可转 SRT） | `Subtitles/{index}/Stream.srt`，**不设 SubtitleIndex** |
| **内嵌图形** | PGS（蓝光）、VobSub/DVD、DVB | ❌ 需位图解码 | ① 本地 PGS 渲染 ② 烧录（丢 HDR） ③ 外部播放器 |
| **外挂图形** | `.sup` | ❌ | 同上 |

### 5.2 现在三个实打实的 bug

**Bug 1：默认字幕永远不显示。**

```go
// emby_player.go
// audioIdx and subIdx are the tracks chosen: -1 for none, -2 for the
// server's pick.
subIdx:   -2,
```

`-2` 表示"服务器挑"，但客户端**从不把它解析成具体轨道**：

- `embyLoadSubtitle` 开头 `if p.subIdx < 0 { return }` —— -2 直接返回；
- `embyOpenAt` 把 `SubtitleIndex: -2` 交给服务器，直连时服务器不会内嵌任何字幕。

结果：Emby 里标了"默认"的中文字幕，在 MyEmby 里一条都不显示。**这正是"Emby 里有字幕文件却看不到"的直接原因。**

**Bug 2：`IsDefault` 全仓库一次都没读。**

`internal/emby/extras.go` 的 `MediaStream` 解析了 `IsDefault`、`IsForced`，但 `internal/app` 里没有任何引用。所以既不能"跟随服务器默认轨"，也不能"外语对白自动开 forced"。

**Bug 3：选内嵌字幕 = 全片转码 + 丢 HDR。**

```go
// emby/extras.go: PlayURL
if opts.SubtitleIndex >= 0 {
    for _, st := range src.MediaStreams {
        if st.Type == "Subtitle" && st.Index == opts.SubtitleIndex && !st.IsExternal {
            burn = true          // ← 内嵌轨一律让服务器烧录
        }
    }
}
if src.TranscodingURL != "" && (burn || overCap) {
    return c.withToken(c.abs(src.TranscodingURL)), "Transcode"
}
```

后果链：选字幕 → `Transcode` → H.264 8-bit + AAC → **HDR/DV 全部丢失、码率下降、服务器 CPU 拉满、拖动变慢**。而这是**唯一**能给内嵌文本字幕显示的路径，因为它先判断 `!st.IsExternal`。

**附带 bug 4**：`transcodeURL` 硬编码 `"SubtitleMethod": {"Encode"}`，即使没选任何字幕，转码也会把默认字幕烧进画面。应改为按选择决定。

### 5.3 字幕直通设计（S）

核心原则：**文本字幕一律本地渲染，永不为字幕转码。**

```go
// 解析 -2
func (p *embyPlayer) resolveSubtitle(tracks []emby.MediaStream) int {
    // 1. 已显式选择：用它
    // 2. -2：优先 IsDefault && 字幕语言 ∈ 偏好；否则 IsForced（外语对白）
    // 3. 都没有：-1（关闭）
}

// 选择字幕不再重开流
func (a *app) embyPickSubtitle(p *embyPlayer, index int) {
    p.subIdx, p.cues, p.subState = index, nil, ""
    if index < 0 { return }
    tr := p.track(index)
    if tr != nil && !tr.IsImage {   // 文本：永远本地
        a.embyLoadSubtitle(p)        // GET Subtitles/{i}/Stream.srt
        return
    }
    a.embyPickImageSubtitle(p, index) // 图形：见 5.4
}
```

配套：

- `PlayOptions.SubtitleIndex` 只在**图形字幕且决定烧录**时才 >= 0；
- `PlayURL` 的 `burn` 判断加 `st.IsImageCodec()`（`pgssub`/`dvdsub`/`dvbsub`）；
- `transcodeURL` 去掉硬编码 `SubtitleMethod`；
- 语言偏好：设置里加"字幕语言优先级"，默认 `zh-Hans > zh-Hant > zh > en`，与 AI 字幕的 `TargetLang` 分开；
- 编码识别：`MediaStream.Codec` 判断 `subrip`/`ass`/`ssa`/`mov_text`/`webvtt` = 文本；`pgssub`/`dvdsub`/`dvbsub`/`hdmv_pgs_subtitle` = 图形。

收益：字幕切换**即时**（不再重开流、不再转码）、HDR 保住、服务器不烧 CPU、双字幕成为可能。

### 5.4 PGS：为什么它从"可选"变成"HDR 的必要配套"

蓝光 rip 绝大多数带 PGS 中字。今天只有两条路：烧录（丢 HDR）或没有。做完 HDR 之后，这个矛盾会变得刺眼：**用户为了看中字，必须放弃刚做好的 HDR**。

三个选项：

| 方案 | 做法 | 工作 | 结论 |
|---|---|---|---|
| **烧录** | 现状 | 0 | ❌ 与 HDR 冲突，只保留为兜底 |
| **本地 PGS 渲染** | 解码 PGS 段（RLE + 调色板 + 窗口/调色板定义），合成 RGBA 位图，按 PTS 贴到画面上 | 高 | ✅ 唯一能同时保 HDR 与蓝光字幕的方案 |
| **外部播放器** | mpv 原生 | 0（C 项） | ✅ 兜底，但失去弹幕/AI 字幕 |

PGS 解码本身不复杂（段类型 0x14 调色板、0x15 位图、0x16 合成、0x80 结束；RLE 是定长游程），难的是**时序与显示集**（display set 的 PTS/状态机）。建议作为 G3，在 G1 之后、弹幕之前或并行。

### 5.5 与 AI 字幕、双字幕的关系

- 有可用文本字幕时，**不要**自动开 AI 字幕（现状 `autoEnable` 已按"无字幕"判断，但 `embyHasSubtitle` 现在只看外挂，要改成看"解析后的实际轨"）。
- 双字幕 = 主轨 + 副轨，两条都走本地渲染，`embySubtitleOverlay` 加第二个 cue 源；引擎侧（`aisub` 的 `Bilingual`）已经支持译文双行。
- ASS 样式：`Stream.srt` 会丢样式。要保样式就取 `Stream.ass` 原文件，但要自己解析 `Style`/`Dialogue`（字体、颜色、描边、`\pos`、`\an`）。建议一期用 SRT，二期做 ASS 子集。

## 6. 改动清单（S / G / H）

| 文件 | 改动 | 项 |
|---|---|---|
| `internal/emby/extras.go` | `MediaStream` 加 `IsImageCodec()`；`PlayURL` 的 `burn` 只对图形字幕；`transcodeURL` 去掉硬编码 `SubtitleMethod`；加 `SubtitleURL(…, format)` | S |
| `internal/app/emby_player.go` | `resolveSubtitle`；`embyPickSubtitle` 不再重开流；`embyLoadSubtitle` 支持内嵌文本；`embyHasSubtitle` 用解析后的轨；`embySubtitleOverlay` 支持双轨 | S |
| `internal/app/emby_state.go` | `subLang` 偏好；`imageSubIdx`；字幕缓存（按 item+index，避免重复下载） | S |
| `internal/app/settings.go` | 字幕语言优先级；HDR 开关（自动/强制 SDR/强制 HDR）；音频直通档位 | S/G/H |
| `internal/gpu/d3d11/d3d11.go`（mygo fork） | swapchain 格式可选 `R16G16B16A16_FLOAT`；`SetColorSpace1`；`SetHDRMetaData` | G1 |
| `ui/video/mf_windows.go`（mygo fork） | 输出格式 10-bit；`sharedFrame` 格式；`ColourInfo` 透传 | G1 |
| `internal/media/proxy.go` | `StreamOptions` 加 `ColourInfo`、`HDRPassthrough` | G1 |
| `internal/app/emby_player.go` | 着色器路径：PQ→线性；tone-map 回退 | G1 |
| `internal/media/wasapi_*.go`（新） | 独占模式 + IEC 61937；MAT 2.0 打包；设备探测 | H1/H2 |
| `internal/app/emby_player.go` | `SetMuted(true)` + 自建音频；A/V 时钟 | H1 |
| `internal/media/pgs.go`（新） | PGS 段解析 + 位图合成 | G3 |

## 7. 实施顺序

只排顺序，不排时间。

| 步 | 动作 | 前置 | 做完的标志 |
|---|---|---|---|
| 1 | **S 字幕直通**（默认轨、文本本地渲染、`burn` 收窄） | 无 | 选字幕后不转码、不重开流 |
| 2 | **G1 spike**（MediaEngine 输出 10-bit 是否保留 PQ） | S | 得出结论：走 scRGB 还是 G1b |
| 3 | **G1 实现**（scRGB swapchain + 引擎输出 + PQ 着色 + `SetHDRMetaData`） | spike 通过 | HDR 测试片灰阶可区分，SDR 显示器正确 tone-map |
| 4 | **G1b**（可选，仅在 spike 失败时） | spike 失败 | 自建 VideoProcessor 出画且保 HDR |
| 5 | **B 能力面板**（记录 HDR/字幕/音频实际状态） | G1 | 面板不谎报 HDR |
| 6 | **H1 E-AC-3 位流**（WASAPI 独占 + IEC 61937） | G1 | 功放点亮 Atmos；不支持时回退 PCM |
| 7 | **G3 PGS 本地渲染** | G1、S | PGS 中字显示且画面仍是 HDR |
| 8 | **H2 TrueHD / H3 DTS-HD**（按需） | H1 | 位流直通，时钟稳定 |

**为什么 S 在最前**：文本字幕现在会触发服务端转码（H.264 8-bit），HDR 只要一选字幕就没了。不修 S，G1 做了也用不上。

**为什么 spike 单独成步**：它不改产品行为，只回答一个技术问题；答案决定第 3 步还是第 4 步，两条路不能同时开工。

## 8. 验收

**字幕**

- 默认字幕：条目有 `IsDefault` 中字时，开场即显示，无需手动选。
- 切换文本字幕 < 200 ms，**不重开流**，`playMethod` 保持 `DirectPlay`。
- 选字幕前后 Emby 后台无 `Transcode` 会话。
- HDR 片源选内嵌文本字幕，画面仍是 HDR（面板显示 HDR10）。
- forced 字幕：外语对白场景自动出现（按 `IsForced`）。

**HDR**

- HDR10 测试片：100/1000/4000 nits 灰阶肉眼可区分；用 `CopyResource` 读回像素，4000 > 1000 > SDR 白。
- 非 HDR 显示器：自动 tone-map，不出现发灰/过曝；面板注明"SDR 显示器"。
- 8-bit SDR 片源在 HDR 显示器上颜色与旧版一致（回归）。
- 转码时面板明确写 `HDR → SDR`。

**Atmos**

- E-AC-3 Atmos 片源：功放/电视点亮 Atmos，Windows 音量图标显示位流；MediaEngine 已静音。
- 设备不支持直通：自动回退 PCM，提示准确，不静音不崩溃。
- 直通下拖动进度：A/V 同步（误差 < 100 ms），无爆音。

**PGS**

- 蓝光 rip 的 PGS 中字正确显示，位置/颜色/描边与 mpv 对照一致。
- HDR 片源 + PGS：仍是 HDR。
- 连续换 10 集，无残留位图、无内存增长。

## 9. 不建议做

1. **P5 的软件 reshaping。** 正确性风险高、占比小；交给 mpv。
2. **把 HDR10 做进 R10G10B10 swapchain。** UI 全量重写，收益与 scRGB 相同。
3. **先做 TrueHD 再做 E-AC-3。** 覆盖率相反，复杂度正相反。
4. **给 PGS 做烧录兜底以外的东西之前就宣布"支持蓝光字幕"。**
5. **在字幕还是 burn 的路径上先上 HDR。** 用户一选字幕，HDR 就没了。

## 10. 与 Rex 对照

| 能力 | Rex | 做完 S/G/H |
|---|---|---|
| 字幕默认轨 | 跟随 Emby 默认 | ✅ 解析 `IsDefault`/`IsForced` + 语言偏好 |
| 字幕是否转码 | 不转（Apple 原生） | ✅ 文本字幕永不转码 |
| HDR10 | ✅（AVPlayer） | ✅ scRGB + 元数据 |
| 杜比视界 | ✅（Apple TV 原生；P5 也支持） | ⚠️ P8/P7 以 HDR10；P5 走 mpv（Windows 平台限制） |
| Atmos | 部分（用户反馈差） | ✅ E-AC-3 位流；TrueHD 二期 |
| PGS | ✅（Apple 原生位图字幕） | ✅ G3 本地渲染 |
| 成本 | 平台免费给的 | Windows 上要自己搭 |

> 本文是技术方案与可行性判断，不是完成记录。S/G/H 均未动工；spike 未做，G1 的路线以 spike 结果为准。落地按 `tiered-code-review` 过 L1/L2/L3。
