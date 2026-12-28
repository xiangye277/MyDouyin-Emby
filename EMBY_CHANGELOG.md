# MyEmby 上游记录与版本历史

本文件记录 MyDouyin 内置 Emby 插件 **MyEmby**（`internal/plugin/builtin/emby`，插件 id `emby`）的上游提交、相关 PR / issue、上游发布记录、插件版本历史，以及本维护仓库（[xiangye277/MyDouyin-Emby](https://github.com/xiangye277/MyDouyin-Emby)）的同步记录。

- 上游宿主：[margbug01/MyDouyin](https://github.com/margbug01/MyDouyin)
- 数据截止：**2026-12-28**，上游 `main` 为 [`fb5b1c06`](https://github.com/margbug01/MyDouyin/commit/fb5b1c06)（`2026-12-28T14:16:22Z`）
- 分支说明：上游插件源码位于 `internal/plugin/builtin/emby/`；本维护仓库 `main` 跟随上游 `main` 并保留 Emby 相关加固
- 自动机器快照：[UPSTREAM_EMBY_LOG.md](UPSTREAM_EMBY_LOG.md)（由 `.github/workflows/emby-upstream-sync.yml` 定时生成；本文件保留人工整理内容）
- 核实原则：以 `main` 分支中实际存在的提交为准；提交信息中的 `(#xxxx)` 可能是 issue 也可能是 PR，需通过 GitHub API / 页面区分。上游部分 PR 由维护者调整后直接落库，GitHub 上可能显示为 closed / `merged=false`，对应关系以主线提交为准

---

## 一、插件版本记录

版本号来自 `internal/plugin/builtin/emby/manifest.json` 的 `version`（与 `api.ts` 的 `PLUGIN_VERSION` 同步）。

| 插件版本 | 日期（UTC） | 版本变更提交 | 主要改动 | 关联 issue / PR | 上游 CHANGELOG |
| --- | --- | --- | --- | --- | --- |
| `0.1.0` | 2026-12-21 | [`c96ab17a`](https://github.com/margbug01/MyDouyin/commit/c96ab17a) | 官方内置 MyEmby 首发：插件宿主升级（声明式密码字段、`0600` 独立密文存储、origin 显式授权/SSRF 防护）；动态媒体库、继续观看/最近添加、选季选集、原片直连与 HLS 自动转码回退、内嵌/外挂字幕与多音轨、弹弹play 弹幕、跨设备播放进度；桌面与 Android / iOS / TV 同步上线 | issue [#1002](https://github.com/margbug01/MyDouyin/issues/1002) | `0.3.32` / `mobile-0.4.11` |
| `0.1.1` | 2026-12-22 | [`01bae8f1`](https://github.com/margbug01/MyDouyin/commit/01bae8f1) | 直连与 HLS 播放地址改用 `/Videos` 路径，修复部分 Emby 服务器无法直连播放 | PR [#1356](https://github.com/margbug01/MyDouyin/pull/1356) | 并入 `0.1.2` 发布说明 |
| `0.1.2` | 2026-12-22 | [`b1406c28`](https://github.com/margbug01/MyDouyin/commit/b1406c28) | 集数统一为「第 N 季 第 M 集」；卡片显示电视剧/动漫/纪录片等类型；线路按画质规格命名；媒体层支持内封 PGS 图形字幕；修复单集卡片不列全剧集、CDN 流源授权、默认字幕语言不生效等问题 | issues [#1351](https://github.com/margbug01/MyDouyin/issues/1351) [#1352](https://github.com/margbug01/MyDouyin/issues/1352) [#1353](https://github.com/margbug01/MyDouyin/issues/1353) [#1355](https://github.com/margbug01/MyDouyin/issues/1355)；PRs [#1356](https://github.com/margbug01/MyDouyin/pull/1356) [#1358](https://github.com/margbug01/MyDouyin/pull/1358) [#1362](https://github.com/margbug01/MyDouyin/pull/1362) [#1363](https://github.com/margbug01/MyDouyin/pull/1363) | `0.3.33` / `mobile-0.4.12` |
| `0.1.3` | 2026-12-24 | [`164601d3`](https://github.com/margbug01/MyDouyin/commit/164601d3) | 转码线路续播时避免音画两个读者同时拉扯一个 ffmpeg 导致 404 卡死（另见目录外提交 `286cac04`） | issue [#1441](https://github.com/margbug01/MyDouyin/issues/1441) | `0.3.35`（另见 `0.3.36`） |
| `0.1.4` | 2026-12-24 | [`fbef0cf6`](https://github.com/margbug01/MyDouyin/commit/fbef0cf6) | 保存的密码按服务器 origin 隔离，不再串服务器；720P 档位与画质匹配修正（Emby / Jellyfin 共用） | — | `0.3.37` / `mobile-0.4.16` |
| `0.1.5` | 2026-12-25 | [`b40c6026`](https://github.com/margbug01/MyDouyin/commit/b40c6026) | 插件图标统一为 Porcelain 风格、去除不透明方角并加入图标门禁（内置插件共用资产） | — | — |
| `0.1.6` | 2026-12-28 | [`ddc5a5f3`](https://github.com/margbug01/MyDouyin/commit/ddc5a5f3) | 按 PR #1641 调整后合入：新增默认关闭的「兼容客户端名」开关；关闭时遇 403 `CLIENT_BLOCKED` 不再自动改报或重试，明确提示到 MyEmby 设置手动开启；去掉重复 `urlOrigin`，保留 `embyPostNoContent` 复用；版本 `0.1.5 → 0.1.6` | PR [#1641](https://github.com/margbug01/MyDouyin/pull/1641) | `0.3.42` / `mobile-0.4.21` |

> 版本 `0.1.1`、`0.1.3`、`0.1.5` 在上游 `CHANGELOG.md` 中没有单独以该版本号为标题的条目，但它们确实分别对应一次 `manifest.json` / `PLUGIN_VERSION` 的提交升版。`0.1.2` 的发布说明汇总了同日的多项修复。

---

## 二、上游主线提交（修改 `internal/plugin/builtin/emby/`，共 13 个）

以下按提交时间排序；「版本」为提交后的 `manifest.json` 版本。

| # | 日期（UTC） | 提交 | 作者 | 变更摘要 | 版本 | 关联 |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | 2026-12-21 | [`c96ab17a`](https://github.com/margbug01/MyDouyin/commit/c96ab17a) | marg | `feat(plugin,emby)`: 新增 Emby 插件宿主升级与内置 MyEmby，覆盖全平台 | `0.1.0` | issue #1002 |
| 2 | 2026-12-22 | [`01bae8f1`](https://github.com/margbug01/MyDouyin/commit/01bae8f1) | xiangye277 | `fix(emby)`: 直连与 HLS 播放地址改用 `/Videos` 路径 | `0.1.1` | PR #1356 |
| 3 | 2026-12-22 | [`7f2e2dc4`](https://github.com/margbug01/MyDouyin/commit/7f2e2dc4) | xiangye277 | `fix(emby)`: 打开单集卡片时列出完整剧集列表 | `0.1.1` | PR #1358 |
| 4 | 2026-12-22 | [`529e90ff`](https://github.com/margbug01/MyDouyin/commit/529e90ff) | marg | `fix(emby)`: 从单集卡片起播其自身集 | `0.1.1` | 配合 #1358 |
| 5 | 2026-12-22 | [`4698ac42`](https://github.com/margbug01/MyDouyin/commit/4698ac42) | marg | `fix(plugin)`: 支持播放由 CDN 提供的 Emby 流 | `0.1.1` | 相关 PR #1362 |
| 6 | 2026-12-22 | [`b1406c28`](https://github.com/margbug01/MyDouyin/commit/b1406c28) | marg | `feat(emby)`: 集数统一命名「第 N 季 第 M 集」 | `0.1.2` | issue #1351 |
| 7 | 2026-12-22 | [`dfb61d63`](https://github.com/margbug01/MyDouyin/commit/dfb61d63) | marg | `feat(emby)`: 卡片显示电视剧、动漫、纪录片等类型 | `0.1.2` | issue #1352 |
| 8 | 2026-12-22 | [`5136a0f1`](https://github.com/margbug01/MyDouyin/commit/5136a0f1) | marg | `feat(emby)`: 播放线路按画质规格命名，而不是按文件名 | `0.1.2` | issue #1353 |
| 9 | 2026-12-22 | [`19369593`](https://github.com/margbug01/MyDouyin/commit/19369593) | marg | `feat(media)`: 支持 MKV 内封 PGS 图形字幕（Emby 直连播放受益） | `0.1.2` | issue #1355 |
| 10 | 2026-12-24 | [`164601d3`](https://github.com/margbug01/MyDouyin/commit/164601d3) | marg | `fix(emby)`: 转码线路续播时避免两个读者争抢同一 ffmpeg | `0.1.3` | issue #1441 |
| 11 | 2026-12-24 | [`fbef0cf6`](https://github.com/margbug01/MyDouyin/commit/fbef0cf6) | marg | `fix(emby,jellyfin)`: 保存的密码按服务器隔离；720P 档位匹配修正 | `0.1.4` | — |
| 12 | 2026-12-25 | [`b40c6026`](https://github.com/margbug01/MyDouyin/commit/b40c6026) | marg | `assets(plugin)`: 统一 Porcelain 图标、去除不透明方角与图标门禁 | `0.1.5` | — |
| 13 | 2026-12-28 | [`ddc5a5f3`](https://github.com/margbug01/MyDouyin/commit/ddc5a5f3) | marg | `fix(emby)`: 按 #1641 评审意见合入默认关闭的「兼容客户端名」开关，去除静默改报 | `0.1.6` | PR #1641 |

---

## 三、插件目录外的相关上游提交

这些提交不改 `internal/plugin/builtin/emby/`，但直接影响 MyEmby 的播放、字幕、CDN 或宿主集成体验；对应的插件行为也会在上游发布说明中一并提及。

| 日期（UTC） | 提交 | 作者 | 涉及区域 | 变更摘要 | 关联 |
| --- | --- | --- | --- | --- | --- |
| 2026-12-21 | [`cdf4a3a2`](https://github.com/margbug01/MyDouyin/commit/cdf4a3a2) | marg | iOS 设置页 | iOS 15 构建守卫（`UIButton.Configuration.indicator`），保证内置插件设置页可编译 | #1002 后续 |
| 2026-12-22 | [`01363898`](https://github.com/margbug01/MyDouyin/commit/01363898) | xiangye277 | `internal/app/plugin_player.go`、`plugin_tracks.go` | Emby 字幕遵循默认字幕语言，并回退到内嵌字幕轨 | PR #1363 |
| 2026-12-22 | [`7ede8db4`](https://github.com/margbug01/MyDouyin/commit/7ede8db4) | marg | `internal/app/plugin_player.go`、`plugin_tracks.go` | 回退字幕按语言匹配并保留用户手动选择 | PR #1363 |
| 2026-12-22 | [`beb8922a`](https://github.com/margbug01/MyDouyin/commit/beb8922a) | marg | 插件播放 / host / 测试 | 合并 MyEmby 播放修复：`/Videos` 路径、完整剧集列表、CDN 流源（含 `host_http.go`、`emby_cdn_1362_test.go` 等） | #1356 #1358 #1362 |
| 2026-12-23 | [`803f99a7`](https://github.com/margbug01/MyDouyin/commit/803f99a7) | marg | `internal/media/mkv_fmp4.go`、`mkv_pcm_flac.go`、`mkv_tracks.go` | 合并 PR #1370：MKV 整数 PCM 音轨无损转封装为 fMP4 内的 FLAC，修复 MyEmby 播放 PCM 音轨失败 | issue #1354 / PR #1370 |
| 2026-12-24 | [`286cac04`](https://github.com/margbug01/MyDouyin/commit/286cac04) | marg | `internal/media/proxy.go` 等 | Emby Static 直连探测收紧为 256 KiB、大跨度 Range 按 4 MiB 分窗流式回源 | issue #1441 |
| 2026-12-25 | [`52f61462`](https://github.com/margbug01/MyDouyin/commit/52f61462) | marg | `internal/app/plugin_player.go`、Windows 媒体层 | Windows 插件视频支持 CPU 软解兜底；诊断日志增加画面帧率 | issue #1441 |

> 说明：`beb8922a` 是合并提交，GitHub 的按路径提交列表可能只列出其分支内的具体提交；此处单独记录以便追溯。

---

## 四、相关 issue / PR 索引

状态截至 2026-12-28（通过 GitHub API 核实）。

| 编号 | 类型 / 状态 | 作者 | 标题 | 对应主线提交 / 说明 |
| --- | --- | --- | --- | --- |
| [#1002](https://github.com/margbug01/MyDouyin/issues/1002) | issue / closed | xiangye277 | [功能建议] 插件市场增加 Emby 插件：连接用户自己的 Emby 服务器播放影视剧 | 由 `c96ab17a` 实现（`0.1.0`） |
| [#1351](https://github.com/margbug01/MyDouyin/issues/1351) | issue / closed | xiangye277 | [功能建议] Emby 剧集集数显示统一为「第 N 季 第 M 集 / 第 M 集」 | `b1406c28` |
| [#1352](https://github.com/margbug01/MyDouyin/issues/1352) | issue / closed | xiangye277 | [功能建议] Emby 卡片按剧目类型显示 电视剧 / 电影 / 动漫 / 纪录片 / 综艺 | `dfb61d63` |
| [#1353](https://github.com/margbug01/MyDouyin/issues/1353) | issue / closed | xiangye277 | [功能建议] Emby 播放线路标签显示简洁剧目规格 | `5136a0f1` |
| [#1354](https://github.com/margbug01/MyDouyin/issues/1354) | issue / closed | xiangye277 | [问题反馈] MyEmby 播放《漫长的季节》所有线路都失败：MKV 音轨为 PCM，内置播放器不支持 | `803f99a7`（PR #1370） |
| [#1355](https://github.com/margbug01/MyDouyin/issues/1355) | issue / closed | xiangye277 | [问题反馈] MyEmby 播放《漫长的季节》没有字幕：只有 PGS 图形字幕 | 媒体层 `19369593` |
| [#1356](https://github.com/margbug01/MyDouyin/pull/1356) | PR / closed | xiangye277 | fix(emby): use /Videos path for direct-play and HLS stream URLs | `01bae8f1`（并入 `beb8922a`） |
| [#1358](https://github.com/margbug01/MyDouyin/pull/1358) | PR / closed | xiangye277 | fix(emby): list all series episodes when opening an episode card | `7f2e2dc4`、`529e90ff`（并入 `beb8922a`） |
| [#1362](https://github.com/margbug01/MyDouyin/pull/1362) | PR / closed | chnanan007 | fix(emby): authorize CDN stream origins during playback | `4698ac42`（并入 `beb8922a`） |
| [#1363](https://github.com/margbug01/MyDouyin/pull/1363) | PR / closed | chnanan007 | fix(app): honor default subtitle language and fall back to embedded subtitles | `01363898`、`7ede8db4` |
| [#1370](https://github.com/margbug01/MyDouyin/pull/1370) | PR / merged | smysle | fix(media): remux MKV integer PCM tracks to lossless verbatim FLAC in fMP4 | `803f99a7`（合并提交，`2026-12-23`） |
| [#1441](https://github.com/margbug01/MyDouyin/issues/1441) | issue / **open** | shineben | [Bug] MyTV/Emby 内置播放器播放 HEVC 10-bit 长视频卡死：本地桥接发出近 1GB Range | `164601d3`、`286cac04`、`52f61462`；issue 本身仍未关闭 |
| [#1641](https://github.com/margbug01/MyDouyin/pull/1641) | PR / closed | xiangye277 | fix(emby): 兼容 CLIENT_BLOCKED 服务器回退到允许的客户端名 | 维护者按评审调整后以 `ddc5a5f3` 合入并保留 `Co-authored-by`；原 PR 已关闭，本仓库修订分支为 `fix/emby-client-blocked-403` |

---

## 五、上游 CHANGELOG 与发布记录

来源：[margbug01/MyDouyin CHANGELOG.md](https://github.com/margbug01/MyDouyin/blob/main/CHANGELOG.md)（截至 2026-12-28）。

| 上游发布版本 | 插件版本 | CHANGELOG 记录摘要 |
| --- | --- | --- |
| `0.3.32` / `mobile-0.4.11` | `0.1.0` | 官方内置 Emby 插件系统（MyEmby `v0.1.0`）与插件宿主安全升级；移动端同步上线声明式插件设置、多音轨/外挂字幕与媒体库直连播放 |
| `0.3.33` / `mobile-0.4.12` | `0.1.2` | MyEmby `v0.1.2`：图形字幕（PGS）、清楚的集数 / 类型 / 线路名称；修复部分服务器不能直连、单集卡片不列全剧集、默认字幕语言不生效 |
| `0.3.35` | `0.1.3` | 修复 Emby 转码线路续播时音画双读拉扯单个 ffmpeg 导致 404 卡死 |
| `0.3.36` | —（`0.1.3` 期间） | Emby Static 直连起播预读收紧为 256 KiB、大跨度 Range 按 4 MiB 分窗回源 |
| `0.3.37` / `mobile-0.4.16` | `0.1.4` | 修复 Emby / Jellyfin 多服务器密码隔离与 720P 档位匹配 |
| `0.3.42` / `mobile-0.4.21` | `0.1.6` | 内置 Emby 插件新增默认关闭的「兼容客户端名」开关（感谢 @xiangye，#1641） |

---

## 六、本维护仓库记录

仓库：[xiangye277/MyDouyin-Emby](https://github.com/xiangye277/MyDouyin-Emby)

| 日期（UTC） | 分支 / 提交 | 记录 |
| --- | --- | --- |
| 2026-12-08 | 旧 `main`：`75294747`、`38f3e6dd` | 旧版 MyEmby 原型与早期文档；已保存到备份分支 [`archive/main-before-20261228-sync`](https://github.com/xiangye277/MyDouyin-Emby/tree/archive/main-before-20261228-sync)（指向 `38f3e6dd`），不再参与现行内置插件 |
| 2026-12-28 04:41 | 上游 `ddc5a5f3` | 上游按 PR #1641 评审意见合入调整后的版本并保留 `Co-authored-by`；PR #1641 于 `04:52` 关闭；记录见上游 `0.3.42` / `mobile-0.4.21` |
| 2026-12-28 14:35 | 分支 `fix/emby-client-blocked-403` → [`b2cfa69`](https://github.com/xiangye277/MyDouyin-Emby/commit/b2cfa69) | 按评审意见修订的 PR 分支：默认关闭的显式兼容开关、`ClientBlockedError`、首页透传、回归测试；作为历史留档 |
| 2026-12-28 14:44 | `main` → [`65eade8`](https://github.com/xiangye277/MyDouyin-Emby/commit/65eade8) | 将 `main` 同步到上游 `fb5b1c06` 并保留 Emby 加固：JSON `ErrorCode` 优先解析、`compatClient` 布尔校验、开关参数别名；旧 `main` 已备份 |
| 2026-12-28 14:51 | `main` → [`a4739b2`](https://github.com/xiangye277/MyDouyin-Emby/commit/a4739b2) | 重写 README 为 MyEmby 专属说明；同步仓库 About 描述、主页与 Topics |
| 2026-12-28 | PR #1641 评论 | 回复维护者：致歉未能及时回复，说明已按意见更新分支，并感谢上游在 `main` 合入调整版及保留归属 |
| 2026-12-28 | 本文件 | 新增 `EMBY_CHANGELOG.md`（上游提交、PR/issue、CHANGELOG 与版本历史）；README 增加版本记录摘要与入口 |
| 2026-12-28 15:26 | `main` → [`2bac96f`](https://github.com/xiangye277/MyDouyin-Emby/commit/2bac96f) | 新增自动化工作流 `.github/workflows/emby-upstream-sync.yml`、记录脚本 `.github/scripts/update_emby_records.mjs`、自动记录文件 `UPSTREAM_EMBY_LOG.md` 与文档入口 |
| 2026-12-28 15:27 | `main` → [`0c3368e`](https://github.com/xiangye277/MyDouyin-Emby/commit/0c3368e) | 首次手动触发工作流成功：生成真实 `UPSTREAM_EMBY_LOG.md` 并自动提交；之后按 `23 */6 * * *` 定时运行 |

---

## 七、后续如何更新本记录

上游继续迭代时，按以下方式核对并追加：

```sh
# 在含上游 main 的仓库中查看插件目录提交与版本变化
git log --follow --oneline -- internal/plugin/builtin/emby
git log -p -- internal/plugin/builtin/emby/manifest.json
```

也可使用 GitHub REST API（本记录的数据来源）：

```text
GET https://api.github.com/repos/margbug01/MyDouyin/commits?path=internal/plugin/builtin/emby&per_page=100
GET https://api.github.com/repos/margbug01/MyDouyin/commits?path=internal/plugin/builtin/emby/manifest.json&per_page=100
GET https://api.github.com/repos/margbug01/MyDouyin/contents/internal/plugin/builtin/emby/manifest.json?ref=<提交>
GET https://api.github.com/search/issues?q=repo:margbug01/MyDouyin+is:pr+emby&per_page=100
GET https://api.github.com/search/commits?q=repo:margbug01/MyDouyin+emby&per_page=100
GET https://api.github.com/repos/margbug01/MyDouyin/issues/<编号>   # 有 pull_request 字段即为 PR
```

更新步骤：

1. 新增 `manifest.json` 版本提交：在「插件版本记录」追加一行，写清版本、日期、提交、改动、关联 issue/PR 与发布记录。
2. 新增修改插件目录或直接影响 Emby 体验的提交：分别追加到「上游主线提交」或「插件目录外的相关上游提交」。
3. 新增关联 issue / PR：更新索引表；状态写「截至日期」，之后变化时更新。
4. 上游 `CHANGELOG.md` 新增 MyEmby 条目：在发布记录表补映射。
5. 同步本维护仓库后：在「本维护仓库记录」追加分支/提交与操作说明，并更新文件顶部的数据截止日期。

---

## 八、自动化同步说明

- 工作流：`.github/workflows/emby-upstream-sync.yml`，每 6 小时定时运行（UTC `23 */6 * * *`），也支持 `workflow_dispatch` 手动触发；使用 `actions/checkout` 拉取本仓库 `main`，再 `git fetch` 上游 `margbug01/MyDouyin` 的 `main`。
- 上游同步：仅当 `upstream/main` 不在当前 `main` 历史中时执行 `git merge --no-ff --no-edit upstream/main`，保留本维护仓库的加固与文档提交；**不使用强制推送、不改写历史**。若冲突仅涉及 `README.md`，保留本维护仓库的 README 并继续合并；若涉及插件源码等其它文件，则 `git merge --abort`，本仓库 `main` 保持原样并使工作流失败提示人工处理。
- 记录刷新：脚本 `.github/scripts/update_emby_records.mjs` 从 Git 历史与 GitHub 搜索 API 生成 [UPSTREAM_EMBY_LOG.md](UPSTREAM_EMBY_LOG.md)（插件版本历史、插件目录主线提交、目录外 Emby 关键词命中提交、相关 PR/issue 状态、上游 CHANGELOG 命中）以及 [UPSTREAM_EMBY_METRICS.json](UPSTREAM_EMBY_METRICS.json)（供 README 动态徽章与统计读取）；无变化不会产生提交。
- 门禁：若本次同步改动了代码/资源（`go.mod`、`go.sum`、`internal/`、`ios/`、`android/`、`tv/`、`resources/`、`cmd/`），先运行 `go test -short ./internal/plugin -count=1` 与 `go vet ./internal/plugin`，通过后才推送；仅文档/记录变化时跳过 Go 测试。
- 推送：推送前确认远端 `main` 仍等于本次运行开始时的提交，再执行普通 `git push origin HEAD:main`（快进，不使用 `--force`）；如主分支在运行期间被人工维护提交更新，则本次不推送并等待下一轮。
- 可观测性：每次运行写入 `GITHUB_STEP_SUMMARY` 运行摘要；独立 `status` job 在同步结束后始终运行，刷新 [AUTOMATION_STATUS.md](AUTOMATION_STATUS.md)（最近运行时间、结果、触发方式、运行链接、main 前后提交、已记录上游 main 与插件版本）。同步失败时不会合入失败的上游代码，只更新状态文件（如推送成功）；配置仓库 Secret `EMBY_SYNC_WEBHOOK_URL` 后，失败还会向该 Webhook 发送包含 `text` / `content` / `result` / `run_url` 的 JSON 通知。
