<div align="center">

<img src="internal/plugin/builtin/emby/icon.png" width="120" height="120" alt="MyEmby 图标">

<h1>MyEmby</h1>

<p><strong>把自建 Emby 媒体库，接进 MyDouyin 的原生播放体验。</strong></p>

<p>原生 Emby 客户端插件 · 原片直连优先 · 字幕 / 音轨 / 弹幕 / TMDB</p>

<p><strong>简体中文</strong> · <a href="README.en.md">English</a></p>

<p>
  <a href="https://github.com/xiangye277/MyDouyin-Emby/tree/emby-v0.1.6"><img src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fraw.githubusercontent.com%2Fxiangye277%2FMyDouyin-Emby%2Fmain%2FUPSTREAM_EMBY_METRICS.json&amp;query=%24.plugin_version&amp;label=%E6%8F%92%E4%BB%B6%E7%89%88%E6%9C%AC&amp;color=52B54B&amp;labelColor=0B0F19&amp;style=for-the-badge" alt="插件版本"></a>
  <a href="UPSTREAM_EMBY_LOG.md"><img src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fraw.githubusercontent.com%2Fxiangye277%2FMyDouyin-Emby%2Fmain%2FUPSTREAM_EMBY_METRICS.json&amp;query=%24.version_releases&amp;label=%E7%89%88%E6%9C%AC%E8%8A%82%E7%82%B9&amp;color=6E56CF&amp;labelColor=0B0F19&amp;style=for-the-badge" alt="版本节点"></a>
  <a href="UPSTREAM_EMBY_LOG.md"><img src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fraw.githubusercontent.com%2Fxiangye277%2FMyDouyin-Emby%2Fmain%2FUPSTREAM_EMBY_METRICS.json&amp;query=%24.plugin_commits&amp;label=%E4%B8%8A%E6%B8%B8%E6%8F%90%E4%BA%A4&amp;color=0EA5E9&amp;labelColor=0B0F19&amp;style=for-the-badge" alt="上游提交"></a>
  <a href="UPSTREAM_EMBY_LOG.md"><img src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fraw.githubusercontent.com%2Fxiangye277%2FMyDouyin-Emby%2Fmain%2FUPSTREAM_EMBY_METRICS.json&amp;query=%24.related_prs&amp;label=%E7%9B%B8%E5%85%B3%20PR&amp;color=F59E0B&amp;labelColor=0B0F19&amp;style=for-the-badge" alt="相关 PR"></a>
  <a href="UPSTREAM_EMBY_LOG.md"><img src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fraw.githubusercontent.com%2Fxiangye277%2FMyDouyin-Emby%2Fmain%2FUPSTREAM_EMBY_METRICS.json&amp;query=%24.related_issues&amp;label=%E7%9B%B8%E5%85%B3%20Issue&amp;color=10B981&amp;labelColor=0B0F19&amp;style=for-the-badge" alt="相关 Issue"></a>
  <a href="UPSTREAM_EMBY_LOG.md"><img src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fraw.githubusercontent.com%2Fxiangye277%2FMyDouyin-Emby%2Fmain%2FUPSTREAM_EMBY_METRICS.json&amp;query=%24.changelog_hits&amp;label=%E6%9B%B4%E6%96%B0%E6%97%A5%E5%BF%97%E5%91%BD%E4%B8%AD&amp;color=E879F9&amp;labelColor=0B0F19&amp;style=for-the-badge" alt="更新日志命中"></a>
  <a href="UPSTREAM_EMBY_LOG.md"><img src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fraw.githubusercontent.com%2Fxiangye277%2FMyDouyin-Emby%2Fmain%2FUPSTREAM_EMBY_METRICS.json&amp;query=%24.upstream_date&amp;label=%E4%B8%8A%E6%B8%B8%E6%97%A5%E6%9C%9F&amp;color=6B7280&amp;labelColor=0B0F19&amp;style=for-the-badge" alt="上游日期"></a>
</p>

<p>
  <a href="https://github.com/xiangye277/MyDouyin-Emby/actions/workflows/emby-upstream-sync.yml"><img src="https://github.com/xiangye277/MyDouyin-Emby/actions/workflows/emby-upstream-sync.yml/badge.svg?branch=main" alt="Emby upstream sync"></a>
  <a href="https://github.com/margbug01/MyDouyin"><img src="https://img.shields.io/badge/%E5%AE%BF%E4%B8%BB-MyDouyin-111827?style=flat-square&amp;labelColor=0B0F19" alt="宿主 MyDouyin"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/%E8%AE%B8%E5%8F%AF%E8%AF%81-Apache--2.0-2563EB?style=flat-square&amp;labelColor=0B0F19" alt="许可证 Apache-2.0"></a>
  <a href="internal/plugin/builtin/emby/plugin.ts"><img src="https://img.shields.io/badge/%E6%BA%90%E7%A0%81-plugin.ts-0EA5E9?style=flat-square&amp;labelColor=0B0F19" alt="插件源码"></a>
</p>

<sub><a href="#快速开始">快速开始</a> · <a href="#项目数据与统计">数据与统计</a> · <a href="#核心亮点">核心亮点</a> · <a href="#功能特性">功能特性</a> · <a href="#设置项参考">设置项</a> · <a href="#常见问题">FAQ</a> · <a href="EMBY_CHANGELOG.md">上游记录</a> · <a href="https://github.com/margbug01/MyDouyin/issues/new/choose">问题反馈</a></sub>

</div>

> [!NOTE]
> 本仓库 `xiangye277/MyDouyin-Emby` 是用于维护 **MyEmby** 插件的 fork。宿主应用 MyDouyin 的主体功能、其他模式与发布说明以上游 [margbug01/MyDouyin](https://github.com/margbug01/MyDouyin) 为准；本仓库的 `main` 跟随上游并保留 Emby 插件加固。

> **设计主张**：不自建播放器，不做浏览器套壳。MyEmby 复用 MyDouyin 的原生播放管线，只把 Emby 媒体库与元数据接入进来。

---

## 插件简介

MyEmby 是 MyDouyin 内置的 Emby 客户端插件，插件标识 `emby`，显示名称 **MyEmby**（别名 `emby` / `myemby`），分组为影视模式，当前版本 `0.1.6`。

它不是独立应用，也不是另装一个 Emby 客户端：插件在 MyDouyin 的插件运行时中直接调用 Emby HTTP API，复用宿主的原生播放器、字幕、弹幕、详情页与设置页。播放以**原片直连优先**，在需要时回退到服务端 HLS 转码（1080p / 720p），并支持切换音轨与字幕。

## 项目数据与统计

> 数据快照：2026-12-28。实时上游数据由工作流刷新在 [UPSTREAM_EMBY_LOG.md](UPSTREAM_EMBY_LOG.md)，最近运行状态见 [AUTOMATION_STATUS.md](AUTOMATION_STATUS.md)。

| 指标 | 当前值 | 数据来源 |
| --- | --- | --- |
| 插件版本 | `0.1.6` | `manifest.json` / `PLUGIN_VERSION` |
| 插件版本节点 | `7`（`0.1.0` → `0.1.6`） | `UPSTREAM_EMBY_LOG.md`（自动统计） |
| 上游插件目录提交 | `13` | 同上（自动统计） |
| 相关 PR / Issue | `6` PR / `8` Issue | 上游搜索自动统计（可能含间接相关项） |
| 自动同步 | 每 6 小时 UTC + 手动触发 | [emby-upstream-sync.yml](.github/workflows/emby-upstream-sync.yml) |
| 最近同步结果 | 见 [AUTOMATION_STATUS.md](AUTOMATION_STATUS.md) | 每次运行自动刷新 |

> 实时指标徽章已全部集中在页面顶部的徽章面板，并自动读取 [UPSTREAM_EMBY_METRICS.json](UPSTREAM_EMBY_METRICS.json) 刷新；下表为 2026-12-28 的静态快照与数据口径说明。

### 为什么没有“安装次数 / 使用次数”？

MyEmby 是 MyDouyin 的**内置插件**，上游与插件均不包含遥测；GitHub 也不提供按插件拆分的安装或运行统计。因此本仓库无法获得可信的“上游插件安装次数 / 使用次数”，也不会用宿主下载量冒充插件数据：

- 上游 Release 下载量统计的是 MyDouyin 宿主应用的下载（多平台、多资产合计），不是插件安装量或使用次数。
- 本仓库可持续、公开统计的是维护侧数据：版本节点、上游插件提交、相关 PR/Issue、自动同步状态与记录新鲜度，均见上表及自动记录。
- 如果未来需要真实使用数据，应由上游维护者在客户端中加入**默认关闭、用户明确同意**的匿名统计与独立后端；在此之前保持零遥测。

> 仓库自身的 14 天访问 / 克隆量可在 GitHub Insights → Traffic 查看（仅维护者可见），同样不等于插件用户数。

## 核心亮点

| 原生集成 | 播放管线 | 发现与管理 | 隐私可控 |
| :--- | :--- | :--- | :--- |
| 复用 MyDouyin 的窗口、播放器与设置页，不起浏览器、不另装客户端 | 原片直连优先；HLS 1080p / 720p 回退；多音轨与字幕按语言偏好自动选中 | 继续观看、接下来播放、最近添加；多条件筛选、搜索联想、详情与合集 | 凭证进入宿主安全存储并按 origin 隔离；无遥测；兼容客户端名默认关闭 |

## 界面预览

> 以下为按 MyEmby 插件代码与 MyDouyin 视觉风格绘制的界面预览示意，非真实运行截图；实际界面以 MyDouyin 对应版本为准。点击图片查看 1600×1000 原图。

<table>
  <tr>
    <td width="50%" align="center">
      <a href="docs/screenshots/emby-home.png"><img src="docs/screenshots/emby-home.png" width="100%" alt="MyEmby 首页界面预览"></a><br>
      <sub><b>首页</b> · 继续观看 / 接下来播放 / 最近添加</sub>
    </td>
    <td width="50%" align="center">
      <a href="docs/screenshots/emby-detail.png"><img src="docs/screenshots/emby-detail.png" width="100%" alt="MyEmby 剧集详情界面预览"></a><br>
      <sub><b>剧集详情</b> · 选集列表、观看进度、TMDB 演职员</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <a href="docs/screenshots/emby-player.png"><img src="docs/screenshots/emby-player.png" width="100%" alt="MyEmby 播放线路界面预览"></a><br>
      <sub><b>播放与线路</b> · 原片直连 / HLS 转码、音轨、字幕、弹幕</sub>
    </td>
    <td width="50%" align="center">
      <a href="docs/screenshots/emby-settings.png"><img src="docs/screenshots/emby-settings.png" width="100%" alt="MyEmby 设置界面预览"></a><br>
      <sub><b>MyEmby 设置</b> · 连接、兼容客户端名、媒体库与播放偏好</sub>
    </td>
  </tr>
</table>

## 功能特性

### 连接与认证

- **服务器地址**：支持局域网 IP、Tailscale、公网域名、`http://` / `https://`，以及反向代理子路径；自动探测 `/emby` 前缀与根路径，也兼容直接以 `/emby` 结尾的地址。
- **两种认证方式**：
  - **账号密码登录**：使用 Emby 用户名与密码换取 Token。
  - **API 密钥直连**：填写 Emby API Key；可绑定指定用户 ID 或用户名，留空时自动选择可用的管理员或首个可用用户。
- **测试后保存**：点击「测试并保存连接」会依次验证服务器可达性、凭证有效性与媒体库读取权限，全部成功后才写入当前连接与凭证；失败不会破坏已有连接。
- **凭证隔离**：密码与 API 密钥保存在宿主的安全存储中，不写入明文配置；只发送给录入该凭证的服务器 origin，切换服务器地址时会丢弃为其他 origin 暂存的草稿凭证。
- **稳定设备标识**：首次使用时生成随机 DeviceId 并持久化，同一安装内复用。

### 媒体库与首页

- **媒体库同步与显示控制**：登录后同步服务器媒体库列表，可在设置页逐个开启或隐藏；媒体库频道按电影、剧集、动漫、合集、音乐等类型展示。
- **频道**：首页、每个已启用的媒体库、我的收藏、合集（BoxSet）。
- **首页三行**：
  - 「继续观看」：来自 Emby 的续播列表（`Items/Resume`）。
  - 「接下来播放」：来自 Emby 的 `Shows/NextUp`。
  - 「最近添加」：按媒体库读取 `Items/Latest`。
- **媒体库筛选**：支持排序（最近添加 / 上映日期 / 评分最高 / 名称 A-Z / 随机发现）、观看状态（全部 / 未观看 / 观看中 / 已观看 / 已收藏）、按类型和年份筛选，以及分页加载。

### 浏览、搜索与详情

- **搜索**：按关键词跨媒体库搜索电影、剧集、合集与单集；顶栏输入联想使用 `Search/Hints`，返回类型、年份与所属剧集信息。
- **详情页**：展示海报/背景图、标题、简介、评分、年份、类型与演职员；剧集支持按季展开并列出全部集数，合集可查看内部条目，并提供相似/相关条目。
- **标签跳转**：类型、演员、导演等标签可继续搜索或按人员筛选。
- **交互操作**：收藏/取消收藏（`FavoriteItems`）、标记已看/未看（`PlayedItems`）。

### 播放、字幕与音轨

- **播放协商**：调用 `POST /Items/{Id}/PlaybackInfo`，携带 Video / Audio / Subtitle 的 DeviceProfile；无可用片源时明确报错。
- **线路生成**：
  - 媒体源支持直连时生成原片直连线路（`/Videos/{Id}/stream.{container}?Static=true…`）。
  - 为主片源及不支持直连的片源生成服务端 HLS 转码回退线路：1080p 与 720p；若服务器返回 `TranscodingUrl` 会优先复用。
  - 可在多条线路中切换，也可按音频流索引切换到对应转码音轨。
- **播放策略**：「原片直连优先」（默认）或「转码兼容优先」，只影响线路优先级，不会隐藏其他可用线路。
- **码率偏好**：可选原画、40 Mbps、20 Mbps、8 Mbps、4 Mbps，用于播放协商的最大流码率与转码档位上限。
- **字幕**：读取媒体源的字幕流并生成字幕地址，按默认字幕语言自动选中；支持简体中文、繁体中文、英语或关闭。
- **音轨**：按默认音轨语言选择音轨（中文 / 原声 / 日语 / 英语），并支持在多音轨媒体源中切换。
- **进度上报**：播放开始、暂停/时间更新与停止会上报 `Sessions/Playing`、`Progress`、`Stopped`；停止时进度达到 92% 及以上会自动标记为已看。

### 弹幕与 TMDB 增强

- **弹幕匹配**：默认启用，默认使用弹弹play（`https://api.dandanplay.net`）；也可配置自建 `danmu_api` 地址（兼容弹弹play v2 接口）。可随时在设置里关闭。
- **TMDB 元数据补全**：可选的 TMDB v3 API Key。只有当 Emby 条目缺少背景图、简介、演职员或评分时，才请求 TMDB 补全覆盖缺失字段；不覆盖 Emby 已提供的内容。未填写 Key 时不发起 TMDB 请求。

### 隐私与网络

- 不包含遥测；媒体库、观看进度与设置保存在你的 Emby 服务器及宿主本地存储中。
- 插件通过 MyDouyin 的插件运行时访问网络，使用系统代理策略；只访问你配置的 Emby 服务器，以及你启用/配置的弹幕与 TMDB 服务。
- 已知第三方主机：`api.dandanplay.net`（弹幕）、`api.themoviedb.org` 与 `image.tmdb.org`（TMDB）；自定义弹幕源或其他地址需要由宿主 origin 授权流程放行。

## 兼容客户端名（默认关闭）

某些 Emby 服主会按客户端名称限制接入。开启此开关前请先确认服务器规则，部分严格风控的服务器可能因此对账号产生影响。

- **默认关闭**：请求头保持 `Client="MyDouyin"`、`Device="MyDouyin"`，并使用稳定的 DeviceId 与当前插件版本。
- **遇到 403 `CLIENT_BLOCKED`**：
  - 关闭时不会自动改报，也不会重试或悄悄记住；会抛出 `ClientBlockedError`，提示「该 Emby 服务器拦截了客户端名「MyDouyin」（HTTP 403 CLIENT_BLOCKED），可按需到 MyEmby 设置中手动开启「兼容客户端名」后重试」。
  - 开启后所有 Emby API 请求与交给播放器的响应头统一使用 `Client="Emby for Android"`；如果该名称也被拦截，会提示兼容客户端名同样被拦截并建议联系服务器管理员。
- **改动范围**：只改变 `Client`；`Device`、`DeviceId`、Token、密码与插件版本不变。
- **开关是插件级偏好**：断开连接不会重置，且不会按服务器隔离；如只为某一台服务器开启，切换服务器后请记得手动关闭。

> [!WARNING]
> 「兼容客户端名」不是绕过服主限制的默认行为，而是由你知情后手动开启的兼容选项。请仅在服务器管理员允许的前提下使用。

## 快速开始

### 1. 准备宿主 MyDouyin

MyEmby 已内置在 MyDouyin 的插件目录中（`internal/plugin/builtin/emby`）。上游 `main` 与本仓库 `main` 均已包含；发布包是否包含以对应版本为准。

使用本仓库运行宿主：

```sh
# 需要 Go 1.27.3+，平台依赖见上游 README
git clone https://github.com/xiangye277/MyDouyin-Emby.git
cd MyDouyin-Emby
go run .
```

### 2. 连接 Emby

1. 在 MyDouyin 的模式/插件入口打开 **MyEmby**（也可搜索 `emby` / `myemby`）。
2. 打开 MyEmby 设置，填写**服务器地址**：
   - 局域网：`http://192.168.1.10:8096`
   - 公网 / 反代：`https://emby.example.com`
   - 反代子路径：`https://example.com/emby`（会自动识别前缀）
3. 选择**认证方式**：
   - 账号密码：填写用户名与密码。
   - API 密钥：填写 API Key；可选填绑定用户（用户 ID 或用户名），留空自动选择。
4. 点击「**测试并保存连接**」。成功后进入「媒体库显示」，开启你想展示的媒体库。
5. 按需调整播放策略、最大码率、默认音轨/字幕语言、弹幕与 TMDB Key。
6. 如服务器返回 403 `CLIENT_BLOCKED`，先在设置中手动开启「兼容客户端名」后再测试连接。

## 设置项参考

| 设置项 | 字段 / 动作 | 默认值 | 说明 |
| --- | --- | --- | --- |
| 服务器地址 | `server_url` | 空 | Emby 地址；支持 IP、域名、反代子路径 |
| 认证方式 | `auth_mode` | 账号密码 | `password` 或 `apikey` |
| 用户名 / 密码 | `username` / `password` | 空 | 账号密码模式使用；密码存安全存储 |
| API 密钥 / 绑定用户 | `api_key` / `api_user_id` | 空 | API 密钥模式使用；绑定用户可留空自动选择 |
| 兼容客户端名 | `compat_client` | **关闭** | 开启后以 `Emby for Android` 作为 Client 访问 |
| 连接验证 | `test_and_save` | — | 探测服务器、验证凭证并读取媒体库后保存 |
| 退出连接 | `disconnect` | — | 清除已保存 Token、密码/API 密钥与服务器授权 |
| 已同步媒体库 | `libraries` | 全部启用 | 控制首页与侧栏是否显示该媒体库 |
| 播放策略 | `play_strategy` | 原片直连优先 | `direct_first` 或 `transcode_first` |
| 最大码率 | `max_bitrate` | 原画（`0`） | 可选 40 / 20 / 8 / 4 Mbps |
| 默认音轨语言 | `audio_lang` | 中文（`zh`） | 可选原声 / 日语 / 英语 |
| 默认字幕语言 | `sub_lang` | 简体中文 | 可选繁体中文 / 英语 / 关闭 |
| 启用弹幕匹配 | `danmu_enabled` | 开启 | 关闭后不请求弹幕服务 |
| 自定义弹幕源 | `danmu_api` | 空（弹弹play） | 可填自建 `danmu_api` 地址 |
| TMDB API 密钥 | `tmdb_key` | 空（不启用） | 可选；仅补全缺失的背景图、简介、演职员与评分 |

> 断开连接会清除当前连接与凭证，但不会重置播放偏好、弹幕、TMDB Key 或「兼容客户端名」开关。

## 常见问题

**Q：连接时提示 `无法识别 Emby 服务器（HTTP 403/404）`？**
先确认地址与反代路径是否正确、Emby 服务是否可从本机访问。若服务器返回 `ErrorCode: CLIENT_BLOCKED`，报错会直接提示客户端名被拦截；确认服主允许后，到 MyEmby 设置开启「兼容客户端名」再重试。其它 403/404 不会被自动重试。

**Q：登录成功但媒体库是空的？**
确认该 Emby 用户对相应媒体库有访问权限；进入 MyEmby 设置 →「已同步媒体库」刷新并开启需要的库。

**Q：详情页缺少背景图、简介、评分或演职员？**
在设置中填写 TMDB API Key。插件只补齐缺失项，不会覆盖 Emby 返回的已有元数据；没有 Key 时不会发送 TMDB 请求。

**Q：没有弹幕？**
确认「启用弹幕匹配」为开启状态，并确认条目在弹弹play 或自建 `danmu_api` 中能匹配；自建服务需兼容弹弹play v2 接口。

**Q：播放卡顿或某条线路无法播放？**
在播放线路中切换原片直连或 HLS 1080p/720p；也可在设置里切换「播放策略」或降低最大码率。

**Q：开启「兼容客户端名」后仍然 403？**
说明服务器同样拦截了 `Emby for Android`。按提示联系服务器管理员，插件不会继续尝试其他客户端名。

## Emby 插件版本记录

上游内置 MyEmby 的插件版本节点如下（人工整理的完整主线提交、相关 PR/issue 索引、上游 CHANGELOG 映射与本维护仓库记录见 [EMBY_CHANGELOG.md](EMBY_CHANGELOG.md)；由工作流定时刷新的上游最新快照见 [UPSTREAM_EMBY_LOG.md](UPSTREAM_EMBY_LOG.md)）：

| 插件版本 | 日期（UTC） | 上游提交 | 主要内容 |
| --- | --- | --- | --- |
| `0.1.0` | 2026-12-21 | [`c96ab17a`](https://github.com/margbug01/MyDouyin/commit/c96ab17a) | 官方内置 MyEmby 首发：全平台插件宿主、安全存储、媒体库/续播/转码回退/字幕/弹幕/进度同步（#1002） |
| `0.1.1` | 2026-12-22 | [`01bae8f1`](https://github.com/margbug01/MyDouyin/commit/01bae8f1) | 直连与 HLS 改用 `/Videos` 路径（#1356） |
| `0.1.2` | 2026-12-22 | [`b1406c28`](https://github.com/margbug01/MyDouyin/commit/b1406c28) | 集数/类型/线路命名、PGS 字幕、默认字幕语言等修复（#1351–#1356、#1358、#1362、#1363） |
| `0.1.3` | 2026-12-24 | [`164601d3`](https://github.com/margbug01/MyDouyin/commit/164601d3) | 修复转码线路续播时的双读冲突（#1441） |
| `0.1.4` | 2026-12-24 | [`fbef0cf6`](https://github.com/margbug01/MyDouyin/commit/fbef0cf6) | 保存密码按服务器隔离、720P 档位匹配（Emby / Jellyfin） |
| `0.1.5` | 2026-12-25 | [`b40c6026`](https://github.com/margbug01/MyDouyin/commit/b40c6026) | 统一插件图标、透明角与图标门禁 |
| `0.1.6` | 2026-12-28 | [`ddc5a5f3`](https://github.com/margbug01/MyDouyin/commit/ddc5a5f3) | 新增默认关闭的「兼容客户端名」开关与 `CLIENT_BLOCKED` 提示（#1641） |
| `0.1.6`（本维护仓库加固） | 2026-12-28 | [`65eade8`](https://github.com/xiangye277/MyDouyin-Emby/commit/65eade8) | 严格解析 `ErrorCode`、布尔类型校验、开关参数别名 |

## 开发与测试

### 目录结构

| 路径 | 内容 |
| --- | --- |
| `internal/plugin/builtin/emby/manifest.json` | 插件清单（id、版本、能力、网络策略、图标） |
| `internal/plugin/builtin/emby/api.ts` | Emby API 客户端、连接测试、凭证隔离、兼容客户端名与错误类型 |
| `internal/plugin/builtin/emby/plugin.ts` | 设置页、频道、首页、目录/搜索/详情、播放线路、字幕与进度上报 |
| `internal/plugin/builtin/emby/danmu.ts` | 弹弹play / 自建 `danmu_api` 弹幕匹配 |
| `internal/plugin/builtin/emby/tmdb.ts` | 可选的 TMDB 元数据补全 |
| `internal/plugin/builtin/emby/icon.svg`、`icon.png` | 插件图标 |
| `internal/plugin/emby_plugin_test.go` | 插件端到端、兼容开关等回归测试 |
| `internal/plugin/emby_cdn_1362_test.go`、`host_emby_upgrade_test.go` | Emby CDN 与宿主升级/权限测试 |
| `internal/app/plugin_emby_desktop_test.go`、`internal/core/mode_emby_core_test.go` | 桌面端与核心模式集成测试 |

### 测试命令

```sh
# 插件相关测试（-run 支持任意 Go 正则，可按需缩小范围）
go test -short ./internal/plugin -run 'Emby' -count=1

# 仅运行兼容开关与 manifest 测试
go test -short ./internal/plugin -run 'TestEmbyCompatClientIsOptIn|TestEmbyManifestBundleIconAndSeedMarket' -count=1 -v

# 静态检查
go vet ./internal/plugin
```

说明：在 Windows 文件系统上，`internal/plugin` 中部分安全存储文件权限断言（期望 `0600`，实际 `0666`）可能失败；改动前的基线同样存在，与 Emby 插件逻辑无关。

### 开发约定

- Emby 插件源码全部位于 `internal/plugin/builtin/emby/`；不要在此目录外混入其他模式的改动。
- 修改版本时同步更新 `manifest.json`、`api.ts` 中的 `PLUGIN_VERSION` 与测试断言。
- 文件保持 LF，避免无关格式化或无关重构；提交前运行 `gofmt`、`go vet` 与相关测试。
- 面向宿主主仓库的贡献流程遵循上游 [CONTRIBUTING.md](CONTRIBUTING.md)（先对齐 issue、一个 PR 只做一件事、填写 PR 模板）。

## 仓库维护说明

- 本仓库是 [xiangye277](https://github.com/xiangye277) 用于维护 MyEmby 插件的 fork；`main` 跟随上游 `main`，并保留本仓库对 Emby 插件的加固。
- 当前相对上游的差异见 [Compare: upstream main…fork main](https://github.com/margbug01/MyDouyin/compare/main...xiangye277:MyDouyin-Emby:main)：Emby 插件源码加固与这份 README。
- 上游提交、PR/issue 索引与各版本变更记录见 [EMBY_CHANGELOG.md](EMBY_CHANGELOG.md)；上游自动合并与机器记录由 [emby-upstream-sync.yml](.github/workflows/emby-upstream-sync.yml) 每 6 小时刷新到 [UPSTREAM_EMBY_LOG.md](UPSTREAM_EMBY_LOG.md)。
- 分支说明：
  - `fix/emby-client-blocked-403`：PR #1641 评审修订留档（显式手动开关、`ClientBlockedError`、回归测试）。
  - `archive/main-before-20261228-sync`：旧版 MyEmby 原型与早期文档的历史备份。
  - `feat/plugin-setup-form`：插件连接表单（`manifest.setup` + `host.setup/setupSave + connect`）实验分支。

### 自动化说明（GitHub 云端）

上游同步与 Emby 记录刷新全部由 **GitHub Actions 在云端** 完成，不依赖本地电脑、本地常驻脚本或本机 Git 凭据。

运行状态与最近结果见 [AUTOMATION_STATUS.md](AUTOMATION_STATUS.md)；工作流运行徽章已集中显示在页面顶部徽章面板。

| 项目 | 说明 |
| --- | --- |
| 工作流 | [emby-upstream-sync.yml](.github/workflows/emby-upstream-sync.yml)（`Emby upstream sync & records`） |
| 运行位置 | GitHub 托管的 `ubuntu-latest` runner |
| 触发方式 | 每 6 小时 `23 */6 * * *` UTC 定时运行；也可在 Actions 页面点击 **Run workflow**（`workflow_dispatch`） |
| 使用凭据 | GitHub 自动注入的临时 `GITHUB_TOKEN`（`contents: write`），不使用本机 PAT 或 Git 凭据 |
| 提交身份 | `github-actions[bot]`，自动提交并推送到本仓库 `main` |
| 自动生成文件 | [UPSTREAM_EMBY_LOG.md](UPSTREAM_EMBY_LOG.md)（由 [update_emby_records.mjs](.github/scripts/update_emby_records.mjs) 生成，请勿手改）与 [UPSTREAM_EMBY_METRICS.json](UPSTREAM_EMBY_METRICS.json)（供动态徽章/统计读取） |
| 人工维护内容 | [EMBY_CHANGELOG.md](EMBY_CHANGELOG.md)、README、Emby 源码加固等不会被自动化覆盖 |
| 运行摘要 | 每次运行写入 GitHub `GITHUB_STEP_SUMMARY`：触发方式、时间、结果、main 前后 SHA、上游记录版本与运行链接 |
| 运行状态文件 | [AUTOMATION_STATUS.md](AUTOMATION_STATUS.md)：独立的 `status` job 在每次运行（成功或失败）后刷新，记录最近运行结果与链接 |
| 失败通知 | 工作流失败时由 GitHub Actions 通知；另支持可选 Webhook（仓库 Secret `EMBY_SYNC_WEBHOOK_URL`），收到含 `text` / `content` / `result` / `run_url` 的 JSON |

自动化流程：

1. `git fetch` 上游 `margbug01/MyDouyin` 的 `main`；只有上游不在当前历史中时才执行 `git merge --no-ff`，保留本仓库的全部维护提交，**不使用 force push，不改写历史**。
2. 若冲突只涉及 `README.md`，保留维护版 README 并继续合并；若冲突涉及 Emby 源码或其它文件，立即 `git merge --abort`，本仓库 `main` 保持不变，工作流失败并列出冲突文件，等待人工处理。
3. 运行 [update_emby_records.mjs](.github/scripts/update_emby_records.mjs) 刷新 `UPSTREAM_EMBY_LOG.md`：上游插件版本历史、主线提交、目录外 Emby 相关提交、相关 PR/issue 状态与上游 CHANGELOG 命中；内容无变化时不产生新提交。
4. 若同步涉及代码或资源变化（`go.mod`、`go.sum`、`internal/`、`ios/`、`android/`、`tv/`、`resources/`、`cmd/`），先运行 `go test -short ./internal/plugin -count=1` 与 `go vet ./internal/plugin`，通过后才推送。
5. 推送前确认远端 `main` 仍等于本次运行开始时的提交，再普通快进推送 `git push origin HEAD:main`；如期间有维护提交进入 `main`，本次不推送，等待下一轮。
6. 无论同步成功或失败，`status` job 都会刷新 `AUTOMATION_STATUS.md` 并写入运行摘要；失败时不会合入失败的上游代码，只更新状态文件（如可推送）并发送可选 Webhook 通知。

需要立即同步时，在 GitHub Actions 页面手动触发，或执行：

```sh
gh workflow run emby-upstream-sync.yml -R xiangye277/MyDouyin-Emby --ref main
```

本地电脑关机不影响后续云端定时同步；GitHub 在高峰时可能延后定时任务，因此提供手动触发作为补充。

## 关于 MyEmby

- **定位**：MyEmby 是 MyDouyin 的内置 Emby 客户端插件，只负责通过 Emby HTTP API 访问用户自建 Emby 服务器上的媒体库；不是 Emby 官方客户端。
- **归属**：MyEmby 最初由 [xiangye277](https://github.com/xiangye277) 开发并贡献给 [MyDouyin](https://github.com/margbug01/MyDouyin)；PR #1641 的评审调整已由上游维护者合入 `main` 并保留 `Co-authored-by` 归属。本仓库用于继续维护 Emby 插件、保存相关加固，并记录上游版本历史。
- **仓库自动化**：本仓库通过 GitHub Actions 云端工作流 `Emby upstream sync & records` 定时同步上游 `main`，并自动刷新 [UPSTREAM_EMBY_LOG.md](UPSTREAM_EMBY_LOG.md)；人工维护记录见 [EMBY_CHANGELOG.md](EMBY_CHANGELOG.md)。自动化保留全部维护提交、不使用 force push，代码更新需通过 Emby 测试后才推送。
- **商标与关联**：Emby 是 Emby LLC 的商标；本项目与 Emby LLC 无关联。MyDouyin 由 `margbug01` 及贡献者维护。
- **开源许可**：本项目基于 [Apache License 2.0](LICENSE) 开源。
- **问题反馈**：插件问题请前往上游 [Issues](https://github.com/margbug01/MyDouyin/issues/new/choose) 提交，并注明 MyEmby / Emby 插件。

---

<div align="center">

<sub><strong>MyEmby</strong> · Native Emby client plugin for MyDouyin · Apache-2.0 · 与 Emby LLC 无关联</sub>
<br>
<sub>把自建媒体库，留在一个更顺手的窗口里。</sub>

</div>
