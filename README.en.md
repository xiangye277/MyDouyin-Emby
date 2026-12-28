<div align="center">

<img src="internal/plugin/builtin/emby/icon.png" width="120" height="120" alt="MyEmby icon">

<h1>MyEmby</h1>

<p><strong>Bring your self-hosted Emby library into MyDouyin's native playback experience.</strong></p>

<p>A native Emby client plugin · Direct play first · Subtitles · Audio tracks · Danmaku · TMDB</p>

<p><a href="README.md">简体中文</a> · <strong>English</strong></p>

<p>
  <a href="https://github.com/xiangye277/MyDouyin-Emby/tree/emby-v0.1.6"><img src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fraw.githubusercontent.com%2Fxiangye277%2FMyDouyin-Emby%2Fmain%2FUPSTREAM_EMBY_METRICS.json&amp;query=%24.plugin_version&amp;label=version&amp;color=52B54B&amp;labelColor=0B0F19&amp;style=for-the-badge" alt="version"></a>
  <a href="UPSTREAM_EMBY_LOG.md"><img src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fraw.githubusercontent.com%2Fxiangye277%2FMyDouyin-Emby%2Fmain%2FUPSTREAM_EMBY_METRICS.json&amp;query=%24.version_releases&amp;label=releases&amp;color=6E56CF&amp;labelColor=0B0F19&amp;style=for-the-badge" alt="version releases"></a>
  <a href="UPSTREAM_EMBY_LOG.md"><img src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fraw.githubusercontent.com%2Fxiangye277%2FMyDouyin-Emby%2Fmain%2FUPSTREAM_EMBY_METRICS.json&amp;query=%24.plugin_commits&amp;label=upstream%20commits&amp;color=0EA5E9&amp;labelColor=0B0F19&amp;style=for-the-badge" alt="upstream commits"></a>
  <a href="UPSTREAM_EMBY_LOG.md"><img src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fraw.githubusercontent.com%2Fxiangye277%2FMyDouyin-Emby%2Fmain%2FUPSTREAM_EMBY_METRICS.json&amp;query=%24.related_prs&amp;label=related%20PRs&amp;color=F59E0B&amp;labelColor=0B0F19&amp;style=for-the-badge" alt="related PRs"></a>
  <a href="UPSTREAM_EMBY_LOG.md"><img src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fraw.githubusercontent.com%2Fxiangye277%2FMyDouyin-Emby%2Fmain%2FUPSTREAM_EMBY_METRICS.json&amp;query=%24.related_issues&amp;label=related%20issues&amp;color=10B981&amp;labelColor=0B0F19&amp;style=for-the-badge" alt="related issues"></a>
  <a href="UPSTREAM_EMBY_LOG.md"><img src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fraw.githubusercontent.com%2Fxiangye277%2FMyDouyin-Emby%2Fmain%2FUPSTREAM_EMBY_METRICS.json&amp;query=%24.changelog_hits&amp;label=changelog%20hits&amp;color=E879F9&amp;labelColor=0B0F19&amp;style=for-the-badge" alt="changelog hits"></a>
  <a href="UPSTREAM_EMBY_LOG.md"><img src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fraw.githubusercontent.com%2Fxiangye277%2FMyDouyin-Emby%2Fmain%2FUPSTREAM_EMBY_METRICS.json&amp;query=%24.upstream_date&amp;label=upstream%20date&amp;color=6B7280&amp;labelColor=0B0F19&amp;style=for-the-badge" alt="upstream date"></a>
</p>

<p>
  <a href="https://github.com/xiangye277/MyDouyin-Emby/actions/workflows/emby-upstream-sync.yml"><img src="https://github.com/xiangye277/MyDouyin-Emby/actions/workflows/emby-upstream-sync.yml/badge.svg?branch=main" alt="Emby upstream sync"></a>
  <a href="https://github.com/margbug01/MyDouyin"><img src="https://img.shields.io/badge/host-MyDouyin-111827?style=flat-square&amp;labelColor=0B0F19" alt="host MyDouyin"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache--2.0-2563EB?style=flat-square&amp;labelColor=0B0F19" alt="license Apache-2.0"></a>
  <a href="internal/plugin/builtin/emby/plugin.ts"><img src="https://img.shields.io/badge/source-plugin.ts-0EA5E9?style=flat-square&amp;labelColor=0B0F19" alt="plugin source"></a>
</p>

<sub><a href="#quick-start">Quick start</a> · <a href="#project-data--stats">Data &amp; stats</a> · <a href="#highlights">Highlights</a> · <a href="EMBY_CHANGELOG.md">Version history</a> · <a href="README.md#界面预览">界面预览（中文）</a> · <a href="https://github.com/margbug01/MyDouyin/issues/new/choose">Feedback</a></sub>

</div>

> [!NOTE]
> `xiangye277/MyDouyin-Emby` is a maintenance fork for the **MyEmby** plugin. The host application (MyDouyin), its other modes, and release notes live in upstream [margbug01/MyDouyin](https://github.com/margbug01/MyDouyin). This fork follows upstream `main` while keeping Emby-specific hardening and records.

## Overview

MyEmby is the built-in Emby client plugin for MyDouyin (`id: emby`, aliases `emby` / `myemby`). It reuses MyDouyin's native player, subtitle, danmaku, detail, and settings surfaces to talk directly to your own Emby server over HTTP. Playback is direct-play first, with HLS 1080p / 720p server-transcode fallbacks, audio-track switching, and subtitle track selection.

It is not a standalone app and does not embed a browser. For the complete Chinese documentation, see [README.md](README.md).

## Highlights

| Native integration | Playback pipeline | Discovery & library | Privacy |
| --- | --- | --- | --- |
| Reuses MyDouyin's window, player, and settings; no browser shell or separate client | Direct play first; HLS 1080p / 720p fallback; audio and subtitle tracks chosen by language preference | Continue Watching, Next Up, Recently Added; multi-filter library browsing; search hints; details and box sets | Credentials stored in the host's secure storage and scoped by origin; no telemetry; compatibility client name is off by default |

## Project data & stats

> Snapshot: 2026-12-28. Live upstream data is refreshed by GitHub Actions in [UPSTREAM_EMBY_LOG.md](UPSTREAM_EMBY_LOG.md); the latest run status is in [AUTOMATION_STATUS.md](AUTOMATION_STATUS.md).

| Metric | Value | Source |
| --- | --- | --- |
| Plugin version | `0.1.6` | `manifest.json` / `PLUGIN_VERSION` |
| Version releases | `7` (`0.1.0` → `0.1.6`) | Auto-generated upstream log |
| Upstream plugin commits | `13` | Auto-generated upstream log |
| Related PRs / issues | `6` PRs / `8` issues | Automatic GitHub search (may include indirectly related items) |
| Automatic sync | Every 6 hours UTC + manual dispatch | `emby-upstream-sync.yml` |

Live badges are grouped in the single panel above and read from [UPSTREAM_EMBY_METRICS.json](UPSTREAM_EMBY_METRICS.json); the table is a 2026-12-28 snapshot with source notes.

### Why are there no install / usage counts?

MyEmby is a **built-in plugin** shipped with MyDouyin. Neither upstream nor the plugin contains telemetry, and GitHub does not expose per-plugin install or runtime analytics. This repository therefore cannot report trustworthy upstream plugin installs or usage counts and does not substitute host download numbers for them:

- Upstream release downloads count the whole MyDouyin host application across platforms and assets, not plugin installs or usage.
- What this repository can publish reliably is maintenance data: version releases, upstream plugin commits, related PRs/issues, automatic sync status, and record freshness.
- If real usage analytics are ever needed, the upstream maintainer would need to add **opt-in, default-off, anonymized** metrics with a dedicated backend and clear privacy documentation. Until then, the project stays telemetry-free.

## Compatibility client name (default off)

Some Emby server owners restrict client names. Confirm the server rules before enabling this option; strict server policies may create account risk.

- **Off by default**: requests use `Client="MyDouyin"`, `Device="MyDouyin"`, a stable random DeviceId, and the current plugin version.
- **On 403 `CLIENT_BLOCKED`**:
  - While off, the plugin does not silently retry, rename the client, or remember anything; it throws `ClientBlockedError` and points to the manual setting.
  - When enabled, all Emby API requests and playback headers use `Client="Emby for Android"`. If that name is also blocked, the error says so and suggests contacting the server administrator.
- **Scope**: only the `Client` field changes; `Device`, `DeviceId`, token, password, and plugin version are untouched.
- **Persistence**: this is a plugin-level preference. It survives disconnect and is not scoped per server, so turn it off if you no longer need it.

> [!WARNING]
> Enabling this option is an informed manual compatibility choice, not silent bypassing of server restrictions. Use it only when the server administrator allows it.

## Quick start

MyEmby is bundled in MyDouyin at `internal/plugin/builtin/emby` and is included in both upstream `main` and this fork's `main`.

```sh
# Requires Go 1.27.3+; platform dependencies are documented in upstream README
git clone https://github.com/xiangye277/MyDouyin-Emby.git
cd MyDouyin-Emby
go run .
```

1. Open **MyEmby** from the mode/plugin entry (search `emby` / `myemby`).
2. In MyEmby settings enter your **server URL** (`http://192.168.1.10:8096`, `https://emby.example.com`, or a reverse-proxy subpath such as `https://example.com/emby`). The `/emby` prefix is probed automatically.
3. Choose **Password** or **API key** authentication (API key mode can optionally bind a user ID/name; leave it empty to select an admin or the first available user).
4. Click **Test and save connection**. On success, enable or hide libraries under **Synced libraries**.
5. Optionally configure playback strategy, max bitrate, default audio/subtitle languages, danmaku, and a TMDB API key.
6. If a server returns 403 `CLIENT_BLOCKED`, confirm the owner allows it, then manually enable **Compatibility client name** and test again.

## Automation & records

- All upstream sync and record updates run **in GitHub Actions on GitHub-hosted `ubuntu-latest` runners**, without depending on any local machine or local Git credentials.
- Scheduled every 6 hours (`23 */6 * * *` UTC) and available via **Run workflow** (`workflow_dispatch`).
- Uses the temporary GitHub `GITHUB_TOKEN` (`contents: write`) and commits as `github-actions[bot]`. It never force-pushes and never rewrites history.
- If an upstream merge conflicts only on `README.md`, the fork's README is kept; conflicts in Emby source or other files abort the merge and leave `main` unchanged.
- If code/resources change, `go test -short ./internal/plugin -count=1` and `go vet ./internal/plugin` must pass before pushing.
- Records and observability:
  - [EMBY_CHANGELOG.md](EMBY_CHANGELOG.md): human-curated versions, PR/issue index, and maintenance log.
  - [UPSTREAM_EMBY_LOG.md](UPSTREAM_EMBY_LOG.md): auto-generated upstream snapshot.
  - [UPSTREAM_EMBY_METRICS.json](UPSTREAM_EMBY_METRICS.json): machine-readable metrics for badges.
  - [AUTOMATION_STATUS.md](AUTOMATION_STATUS.md): latest run result and link.
  - `GITHUB_STEP_SUMMARY` on every run; optional failure webhook via repository secret `EMBY_SYNC_WEBHOOK_URL`.

Manual trigger:

```sh
gh workflow run emby-upstream-sync.yml -R xiangye277/MyDouyin-Emby --ref main
```

## Development

| Path | Purpose |
| --- | --- |
| `internal/plugin/builtin/emby/manifest.json` | Plugin manifest (id, version, capabilities, network rules, icon) |
| `internal/plugin/builtin/emby/api.ts` | Emby API client, connection test, credential scoping, compatibility client name |
| `internal/plugin/builtin/emby/plugin.ts` | Settings, channels, home, browse/search/detail, playback lines, subtitles, progress |
| `internal/plugin/builtin/emby/danmu.ts` | Dandanplay / self-hosted `danmu_api` matching |
| `internal/plugin/builtin/emby/tmdb.ts` | Optional TMDB metadata enrichment |
| `internal/plugin/emby_plugin_test.go` | End-to-end plugin and compatibility-switch tests |

```sh
go test -short ./internal/plugin -run 'Emby' -count=1
go test -short ./internal/plugin -run 'TestEmbyCompatClientIsOptIn|TestEmbyManifestBundleIconAndSeedMarket' -count=1 -v
go vet ./internal/plugin
```

Keep files LF and update `manifest.json`, `PLUGIN_VERSION`, and related test assertions together when bumping the version. Follow upstream [CONTRIBUTING.md](CONTRIBUTING.md) for host-repo contributions.

## About MyEmby

- **Positioning**: a built-in Emby client plugin for MyDouyin that talks to user-owned Emby servers over the Emby HTTP API; not an official Emby client.
- **Credits**: created and contributed to [MyDouyin](https://github.com/margbug01/MyDouyin) by [xiangye277](https://github.com/xiangye277); the reviewed revision from PR #1641 was merged upstream with `Co-authored-by` attribution. This fork continues Emby plugin maintenance, hardening, and upstream version records.
- **Trademarks**: Emby is a trademark of Emby LLC. This project is not affiliated with Emby LLC. MyDouyin is maintained by `margbug01` and contributors.
- **License**: [Apache License 2.0](LICENSE).
- **Feedback**: please use upstream [Issues](https://github.com/margbug01/MyDouyin/issues/new/choose) and mention MyEmby / the Emby plugin.
