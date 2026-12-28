#!/usr/bin/env node
// Generate UPSTREAM_EMBY_LOG.md from upstream git history and GitHub metadata.
// No third-party dependencies; runs on GitHub Actions ubuntu-latest (Node 22+).

import { execFileSync } from "node:child_process";
import { readFileSync, writeFileSync } from "node:fs";

const MANIFEST = "internal/plugin/builtin/emby/manifest.json";
const PLUGIN_DIR = "internal/plugin/builtin/emby";
const LOG_FORMAT = "--format=%H%x1f%aI%x1f%an%x1f%B%x1e";

function argValue(name, fallback) {
  const i = process.argv.indexOf(`--${name}`);
  return i >= 0 && i + 1 < process.argv.length ? process.argv[i + 1] : fallback;
}

const upstreamRef = argValue("upstream-ref", "upstream/main");
const outputPath = argValue("output", "UPSTREAM_EMBY_LOG.md");
const metricsOutputPath = argValue("metrics-output", "UPSTREAM_EMBY_METRICS.json");
const upstreamRepo = argValue("upstream-repo", "margbug01/MyDouyin");
const apiSince = argValue("since", "2026-12-18T00:00:00Z");
const skipApi = process.argv.includes("--skip-api");
const token = process.env.GH_TOKEN || process.env.GITHUB_TOKEN || "";

function git(args, allowFailure = false) {
  try {
    return execFileSync("git", args, {
      encoding: "utf8",
      maxBuffer: 128 * 1024 * 1024,
      stdio: ["ignore", "pipe", "pipe"],
    });
  } catch (e) {
    if (allowFailure) return "";
    const stderr = e && e.stderr ? String(e.stderr).trim() : "";
    throw new Error(`git ${args.join(" ")} failed${stderr ? `: ${stderr}` : `: ${e.message}`}`);
  }
}

function trimGit(args, allowFailure = false) {
  return git(args, allowFailure).replace(/\r\n/g, "\n").trim();
}

function parseLog(raw) {
  const out = [];
  for (const chunk of raw.split("\x1e")) {
    const rec = chunk.replace(/^\n+/, "").replace(/\n+$/, "");
    if (!rec) continue;
    const [sha, date, author, ...rest] = rec.split("\x1f");
    const body = rest.join("\x1f").trim();
    const subject = (body.split("\n")[0] || "").trim();
    out.push({ sha, date, author, subject, body });
  }
  return out;
}

function gitLog({ path, grep, since } = {}) {
  const args = ["log", "--reverse", LOG_FORMAT];
  if (grep) args.push("--regexp-ignore-case", `--grep=${grep}`);
  if (since) args.push(`--since=${since}`);
  args.push(upstreamSha);
  if (path) args.push("--", path);
  return parseLog(git(args));
}

function showFile(sha, path) {
  return git(["show", `${sha}:${path}`], true);
}

const versionCache = new Map();
function manifestVersion(sha) {
  if (versionCache.has(sha)) return versionCache.get(sha);
  let version = "?";
  try {
    version = JSON.parse(showFile(sha, MANIFEST)).version || "?";
  } catch {
    version = "?";
  }
  versionCache.set(sha, version);
  return version;
}

const cell = (value) => String(value ?? "").replace(/\|/g, "\\|").replace(/\r?\n/g, " ").trim();
const clip = (value, max) => (value.length > max ? `${value.slice(0, max - 1)}…` : value);
const dateOnly = (iso) => {
  const d = new Date(iso || "");
  return Number.isNaN(d.getTime()) ? String(iso || "").slice(0, 10) : d.toISOString().slice(0, 10);
};
const utcStamp = (iso) => {
  const d = new Date(iso || "");
  return Number.isNaN(d.getTime()) ? String(iso || "") : d.toISOString().replace(".000Z", "Z");
};
const commitUrl = (sha) => `https://github.com/${upstreamRepo}/commit/${sha}`;

function refs(text) {
  const numbers = [...new Set([...String(text || "").matchAll(/(?:#|GH-)(\d+)/gi)].map((m) => m[1]))];
  if (numbers.length === 0) return "—";
  return numbers.map((n) => `[#${n}](https://github.com/${upstreamRepo}/issues/${n})`).join(" ");
}

function changedFiles(sha) {
  let text = trimGit(["show", "--first-parent", "--name-only", "--format=", sha], true);
  if (!text) {
    text = trimGit(["diff-tree", "--no-commit-id", "--name-only", "-r", "-m", "--first-parent", sha], true);
  }
  return [...new Set(text.split("\n").map((s) => s.trim()).filter(Boolean))];
}

const upstreamSha = trimGit(["rev-parse", "--verify", `${upstreamRef}^{commit}`]);
const headParts = trimGit(["show", "-s", "--format=%H%x1f%aI%x1f%an%x1f%s", upstreamSha]).split("\x1f");
const head = { sha: headParts[0], date: headParts[1], author: headParts[2], subject: headParts[3] || "" };
const currentVersion = manifestVersion(upstreamSha);

// 1. Version history from manifest.json changes.
const manifestCommits = gitLog({ path: MANIFEST, since: apiSince });
const versionRows = [];
let lastVersion = "";
for (const c of manifestCommits) {
  const v = manifestVersion(c.sha);
  if (v === lastVersion) continue;
  lastVersion = v;
  versionRows.push(
    `| \`${cell(v)}\` | ${dateOnly(c.date)} | [\`${c.sha.slice(0, 8)}\`](${commitUrl(c.sha)}) | ${cell(c.subject)} | ${refs(c.body)} |`,
  );
}

// 2. Every upstream main commit touching the Emby plugin directory.
const dirCommits = gitLog({ path: PLUGIN_DIR, since: apiSince });
const dirShaSet = new Set(dirCommits.map((c) => c.sha));
const dirRows = dirCommits.map((c) => {
  const v = manifestVersion(c.sha);
  return `| ${dateOnly(c.date)} | [\`${c.sha.slice(0, 8)}\`](${commitUrl(c.sha)}) | ${cell(c.author)} | \`${cell(v)}\` | ${cell(c.subject)} | ${refs(c.body)} |`;
});

// 3. Emby keyword-matching commits outside the plugin directory.
const otherCommits = gitLog({ grep: "emby", since: apiSince }).filter((c) => !dirShaSet.has(c.sha));
const otherRows = otherCommits.map((c) => {
  const files = changedFiles(c.sha);
  const shown = files.slice(0, 4).map((f) => `\`${cell(f)}\``).join(", ") + (files.length > 4 ? " …" : "");
  return `| ${dateOnly(c.date)} | [\`${c.sha.slice(0, 8)}\`](${commitUrl(c.sha)}) | ${cell(c.author)} | ${shown || "—"} | ${cell(c.subject)} | ${refs(c.body)} |`;
});

// 4. Emby keyword hits in upstream CHANGELOG.md.
const changelogRows = [];
let release = "";
for (const line of showFile(upstreamSha, "CHANGELOG.md").replace(/\r\n/g, "\n").split("\n")) {
  const heading = line.match(/^##\s+(.+?)\s*$/);
  if (heading) {
    release = heading[1];
    continue;
  }
  if (/^-\s/.test(line) && /(emby|myemby)/i.test(line)) {
    changelogRows.push(`| \`${cell(release || "—")}\` | ${cell(clip(line.trim(), 280))} |`);
  }
}

// 5. PR and issue status via GitHub search API (optional; works without token too).
async function getJson(url, useToken) {
  const headers = {
    Accept: "application/vnd.github+json",
    "X-GitHub-Api-Version": "2022-11-28",
    "User-Agent": "myemby-upstream-records",
  };
  if (useToken && token) headers.Authorization = `Bearer ${token}`;
  const res = await fetch(url, { headers });
  if (!res.ok) {
    const err = new Error(`HTTP ${res.status}`);
    err.status = res.status;
    throw err;
  }
  return res.json();
}

async function getGitHub(url) {
  try {
    return await getJson(url, Boolean(token));
  } catch (e) {
    if (token && [401, 403, 404].includes(e.status)) return await getJson(url, false);
    throw e;
  }
}

let prIssueRows = [];
let prIssueError = "";
let prCount = 0;
let issueCount = 0;
if (!skipApi) {
  try {
    const items = [];
    const queries = [
      `repo:${upstreamRepo} is:pr emby`,
      `repo:${upstreamRepo} is:issue emby in:title`,
      `repo:${upstreamRepo} is:issue MyEmby in:title`,
    ];
    for (const rawQuery of queries) {
      const q = encodeURIComponent(rawQuery);
      const seenInQuery = new Set();
      for (let page = 1; page <= 5; page++) {
        const data = await getGitHub(
          `https://api.github.com/search/issues?q=${q}&per_page=100&page=${page}&sort=updated&order=desc`,
        );
        const pageItems = Array.isArray(data.items) ? data.items : [];
        for (const item of pageItems) {
          if (seenInQuery.has(item.number)) continue;
          seenInQuery.add(item.number);
          items.push(item);
        }
        if (seenInQuery.size >= data.total_count || pageItems.length < 100) break;
      }
    }
    const seen = new Set();
    for (const item of items) {
      if (seen.has(item.number)) continue;
      seen.add(item.number);
      const isPr = Boolean(item.pull_request);
      if (isPr) prCount++;
      else issueCount++;
      const link = `https://github.com/${upstreamRepo}/${isPr ? "pull" : "issues"}/${item.number}`;
      let status = item.state || "?";
      if (isPr) {
        const mergedAt = item.pull_request && item.pull_request.merged_at;
        if (mergedAt) status = `merged (${dateOnly(mergedAt)})`;
      }
      const updated = dateOnly((item.pull_request && item.pull_request.merged_at) || item.closed_at || item.updated_at || item.created_at);
      prIssueRows.push(
        `| [#${item.number}](${link}) | ${isPr ? "PR" : "Issue"} | ${cell(status)} | ${cell(item.user && item.user.login)} | ${cell(item.title)} | ${updated} |`,
      );
    }
    prIssueRows.sort((a, b) => Number(b.match(/#(\d+)/)[1]) - Number(a.match(/#(\d+)/)[1]));
  } catch (e) {
    prIssueError = String(e.message || e);
  }
}

const apiOk = !skipApi && !prIssueError;
let relatedPrs = apiOk ? prCount : null;
let relatedIssues = apiOk ? issueCount : null;
if (relatedPrs === null || relatedIssues === null) {
  try {
    const prev = JSON.parse(readFileSync(metricsOutputPath, "utf8"));
    if (relatedPrs === null && Number.isFinite(prev.related_prs)) relatedPrs = prev.related_prs;
    if (relatedIssues === null && Number.isFinite(prev.related_issues)) relatedIssues = prev.related_issues;
  } catch {
    // No previous metrics file: keep null so the badge can signal unavailable data.
  }
}

const metrics = {
  schema: 1,
  plugin_version: currentVersion,
  upstream_main: upstreamSha.slice(0, 8),
  upstream_date: dateOnly(head.date),
  version_releases: versionRows.length,
  plugin_commits: dirCommits.length,
  related_commits: otherCommits.length,
  related_prs: relatedPrs,
  related_issues: relatedIssues,
  changelog_hits: changelogRows.length,
};

const lines = [];
lines.push("# MyEmby 上游自动记录");
lines.push("");
lines.push("> 本文件由 `.github/scripts/update_emby_records.mjs` 自动生成，请勿手工编辑；人工整理的说明、完整索引与维护记录见 [EMBY_CHANGELOG.md](EMBY_CHANGELOG.md)。");
lines.push(`> 上游仓库：[${upstreamRepo}](https://github.com/${upstreamRepo})；数据基于上游 \`main\` 提交 [\`${upstreamSha.slice(0, 8)}\`](${commitUrl(upstreamSha)})（${dateOnly(head.date)}），插件目录 \`${PLUGIN_DIR}/\`。`);
lines.push("");
lines.push("## 当前状态");
lines.push("");
lines.push("| 项目 | 值 |");
lines.push("| --- | --- |");
lines.push(`| 上游 \`main\` | [\`${upstreamSha.slice(0, 8)}\`](${commitUrl(upstreamSha)}) |`);
lines.push(`| 上游 \`main\` 提交时间（UTC） | ${cell(utcStamp(head.date))} |`);
lines.push(`| 上游 \`main\` 最新提交 | ${cell(head.subject)} |`);
lines.push(`| 当前插件版本 | \`${cell(currentVersion)}\` |`);
lines.push(`| 插件目录 | \`${PLUGIN_DIR}/\` |`);
lines.push("");
lines.push("## 一、插件版本历史（自动）");
lines.push("");
lines.push("| 插件版本 | 日期（UTC） | 上游提交 | 内容 | 关联引用 |");
lines.push("| --- | --- | --- | --- | --- |");
lines.push(...versionRows);
lines.push("");
lines.push("## 二、上游主线提交（修改插件目录，自动）");
lines.push("");
lines.push(`共 ${dirCommits.length} 个提交。`);
lines.push("");
lines.push("| 日期（UTC） | 提交 | 作者 | 提交后版本 | 摘要 | 关联引用 |");
lines.push("| --- | --- | --- | --- | --- | --- |");
lines.push(...dirRows);
lines.push("");
lines.push("## 三、插件目录外的 Emby 关键词命中提交（自动）");
lines.push("");
lines.push("以下为上游 `main` 中提交信息包含 `emby`（忽略大小写）、但未修改 `internal/plugin/builtin/emby/` 的提交；可能包含直接相关或间接提及，供人工核对。");
lines.push("");
lines.push("| 日期（UTC） | 提交 | 作者 | 涉及文件 | 摘要 | 关联引用 |");
lines.push("| --- | --- | --- | --- | --- | --- |");
if (otherRows.length > 0) lines.push(...otherRows);
else lines.push("| — | — | — | — | 无命中 | — |");
lines.push("");
lines.push("## 四、上游 Emby 相关 PR / issue（GitHub 搜索自动）");
lines.push("");
lines.push("搜索条件：PR 使用 `is:pr emby`；Issue 使用 `is:issue emby in:title` 与 `is:issue MyEmby in:title`。PR 搜索可能包含间接相关项（例如媒体层的 #1370），请以链接内容与人工索引为准。");
lines.push("");
if (prIssueError) {
  lines.push(`> 本次自动获取 PR / issue 状态失败：${cell(prIssueError)}。其余记录不受影响，下一次运行会重试。`);
  lines.push("");
} else if (!skipApi) {
  lines.push("| 编号 | 类型 | 状态 | 作者 | 标题 | 最近更新 |");
  lines.push("| --- | --- | --- | --- | --- | --- |");
  if (prIssueRows.length > 0) lines.push(...prIssueRows);
  else lines.push("| — | — | — | — | 无命中 | — |");
  lines.push("");
} else {
  lines.push("> 本次测试运行以 `--skip-api` 跳过了 PR / issue 状态查询。");
  lines.push("");
}
lines.push("## 五、上游 CHANGELOG 中的 Emby 关键词命中（自动）");
lines.push("");
lines.push("按上游 `CHANGELOG.md` 的 `##` 版本段落聚合；一条发布说明可能同时包含多个主题。");
lines.push("");
lines.push("| 上游版本段落 | 命中内容 |");
lines.push("| --- | --- |");
if (changelogRows.length > 0) lines.push(...changelogRows);
else lines.push("| — | 无命中 |");
lines.push("");
  lines.push("## 数据说明");
  lines.push("");
  lines.push("- 本文件只包含自动可推导的记录；上游主线提交、版本节点、PR/issue 的详细解释与人工索引见 [EMBY_CHANGELOG.md](EMBY_CHANGELOG.md)。");
  lines.push("- 机器可读指标见 [UPSTREAM_EMBY_METRICS.json](UPSTREAM_EMBY_METRICS.json)，用于 README 动态徽章与统计。");
  lines.push("- 生成脚本：`.github/scripts/update_emby_records.mjs`；工作流：`.github/workflows/emby-upstream-sync.yml`（定时 + `workflow_dispatch`）。");
  lines.push("- 文件无运行时间戳；只有上游内容、PR/issue 状态或脚本输出变化时，工作流才会产生新的记录提交。");

writeFileSync(outputPath, `${lines.join("\n")}\n`, "utf8");
writeFileSync(metricsOutputPath, `${JSON.stringify(metrics, null, 2)}\n`, "utf8");
console.log(
  `updated ${outputPath} and ${metricsOutputPath}: upstream=${upstreamSha.slice(0, 8)} version=${currentVersion} versions=${versionRows.length} dir_commits=${dirRows.length} other_commits=${otherRows.length} changelog_hits=${changelogRows.length} pr_issues=${prIssueRows.length}${prIssueError ? ` api_error=${prIssueError}` : ""}`,
);
