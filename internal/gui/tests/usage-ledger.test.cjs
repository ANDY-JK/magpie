// Run with Node's test runner and Playwright on the module path; see README.md.
// The Usage page's Requests (Discord 范不着: a per-request ledger, as sub2api
// has, to set beside the vendors' bills): one row per request, newest first,
// with the model asked for, where it went, the model sent and the one the
// reply named — amber only when it is another model — the effort, the tokens,
// cache writes and reads, the cost, the time taken and the status, a failed
// one marked by a red dot and code. The agent, Failed and search filters and
// the pages ask the server for what they show; Export CSV posts the same
// filters. A click with the page scrolled moves nothing, and a narrow window
// scrolls the table in its box, never the page sideways. No left-border
// stripe. The Standings tab ranks the same log by provider and model, names
// a provider used long and still failing, and its Remove asks before it
// posts provider/delete. English and Chinese, light and dark; no backend,
// the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { click, inView } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const now = Date.now();

// 130 requests, newest first: a swapped one, one under a dated name, a
// failure (passed on by another computer's magpie), one from before Requested was kept, then plain ones
const ROWS = [
  { route_id: 123, t: new Date(now - 60e3).toISOString(), agent: "codex", agentName: "Codex", icon: "codex-color", provider: "relay", providerName: "Relay", host: "team", req: "sol", model: "gpt-6-sol", served: "gpt-6-luna", swapped: true, effort: "high", in: 12840, out: 912, cache_read: 8192, reasoning: 300, ms: 4210, ttft_ms: 820, status: 200, session: "019a2b", cost: 0.0421, priced: true, providerKeyName: "sk-team-1", providerAccount: "team@example.com" },
  { route_id: 999, t: new Date(now - 120e3).toISOString(), agent: "claude", agentName: "Claude Code", icon: "claudecode-color", provider: "anthropic", providerName: "Claude", host: "ann@example.com", req: "sonnet", model: "claude-sonnet-5", served: "claude-sonnet-5-20260801", effort: "", in: 3021, out: 440, cache_write: 2048, cache_read: 61000, ms: 2380, status: 200, cost: 0.0312, priced: true },
  { route_id: 123, t: new Date(now - 180e3).toISOString(), agent: "codex", agentName: "Codex", via: "office-mac", icon: "codex-color", provider: "relay", providerName: "Relay", host: "team", req: "sol", model: "gpt-6-sol", in: 0, out: 0, ms: 610, status: 429, cost: 0, priced: false, providerKeyName: "sk-team-2" },
  { t: new Date(now - 240e3).toISOString(), agent: "claude", agentName: "Claude Code", icon: "claudecode-color", provider: "deepseek", providerName: "DeepSeek", model: "deepseek-v4", in: 900, out: 120, ms: 1320, status: 200, cost: 0, priced: false },
];
for (let i = 0; i < 126; i++) {
  ROWS.push({ t: new Date(now - (300 + i * 60) * 1e3).toISOString(), agent: i % 2 ? "claude" : "codex", agentName: i % 2 ? "Claude Code" : "Codex", icon: i % 2 ? "claudecode-color" : "codex-color", provider: "relay", providerName: "Relay", host: "team", req: "sol", model: "gpt-6-sol", served: "gpt-6-sol", in: 1000 + i, out: 100, ms: 900, status: 200, cost: 0.001, priced: true });
}
ROWS.forEach((r, i) => { r.callerKeyId = i % 2 ? "server" : "laptop"; });

// The Standings tab's ranking: one provider used long and still failing
// (drop, removable), a good one, one too little used, one deleted. The
// numbers stand in for the real ones the backend ranks from the log; the
// page only says what they are given.
const RANK = {
  period: "today", since: new Date(now - 86400e3).toISOString(),
  tier: { needs: 5, days: 7, calls: 100, errors: 0.2, still: 7 },
  providers: [
    {
      id: "relay", name: "Relay", icon: "generic", rank: 1, score: 23, grade: "E",
      calls: 120, errors: 40, retried: 8, input: 90000, output: 9000, cache_read: 60000, cache_write: 30000, cost: 1.2, unpriced: 2,
      days: 9, first: new Date(now - 9 * 86400e3).toISOString(), last: new Date(now - 3600e3).toISOString(),
      recentCalls: 30, recentErrors: 12,
      causes: [{ key: "rate_limit", count: 25 }, { key: "credit", count: 9 }],
      parts: [{ key: "served", points: 10, most: 25 }, { key: "stood", points: 6, most: 25 }, { key: "fast", points: 4, most: 25 }, { key: "soon", points: 3, most: 25 }],
      tags: [{ key: "failing", tone: "warn" }, { key: "slow-start", tone: "info" }],
      models: [{ model: "gpt-6-sol", name: "Sol", at: "relay", score: 30, grade: "E", calls: 100, errors: 35, input: 80000, cache_read: 60000, cache_write: 4000, cost: 1.0, parts: [{ key: "served", points: 12, most: 25 }], tags: [{ key: "identity", tone: "warn" }] }],
      accounts: ["team"],
      removable: true, drop: true,
    },
    {
      id: "anthropic", name: "Claude", icon: "claude-color", rank: 2, score: 91, grade: "A",
      calls: 60, errors: 1, retried: 1, input: 40000, output: 5000, cost: 0.9,
      days: 4, first: new Date(now - 4 * 86400e3).toISOString(), last: new Date(now - 7200e3).toISOString(),
      recentCalls: 20, recentErrors: 0,
      parts: [{ key: "served", points: 24, most: 25 }, { key: "stood", points: 23, most: 25 }, { key: "fast", points: 22, most: 25 }, { key: "soon", points: 22, most: 25 }],
      tags: [{ key: "steady", tone: "good" }],
      removable: false,
    },
  ],
  thin: [{ id: "deepseek", name: "DeepSeek", icon: "generic" }],
  // the standings over the providers, by model: the same model two providers
  // served is one row here, its totals their sum
  models: [
    { model: "gpt-6-sol", name: "Sol", providers: ["relay", "anthropic"], score: 30, grade: "E", calls: 160, errors: 40, input: 130000, output: 12000, cache_read: 90000, cache_write: 6000, cost: 1.6, parts: [{ key: "served", points: 20, most: 25 }], tags: [{ key: "identity", tone: "warn" }] },
  ],
  gone: [{ id: "old-vendor", name: "Old Vendor", icon: "generic", deleted: new Date(now - 2 * 86400e3).toISOString() }],
};

function page(q) {
  let rows = ROWS;
  if (q.get("route")) rows = rows.filter((r) => r.route_id === Number(q.get("route")));
  if (q.get("callerKey")) rows = rows.filter((r) => r.callerKeyId === q.get("callerKey"));
  if (q.get("agent")) rows = rows.filter((r) => r.agent === q.get("agent"));
  if (q.get("failed") === "1") rows = rows.filter((r) => r.status >= 400);
  const s = (q.get("q") || "").toLowerCase();
  if (s) rows = rows.filter((r) => [r.req, r.model, r.served, r.provider, r.host, r.session, r.effort].some((v) => (v || "").toLowerCase().includes(s)));
  const offset = +q.get("offset") || 0, limit = +q.get("limit") || 100;
  const sum = (k) => rows.reduce((a, r) => a + (r[k] || 0), 0);
  return {
    period: q.get("period"), rows: rows.slice(offset, offset + limit), offset, total: rows.length,
    calls: rows.length, errors: rows.filter((r) => r.status >= 400).length,
    input: sum("in"), output: sum("out"), cache_read: sum("cache_read"), cache_write: sum("cache_write"), reasoning: sum("reasoning"),
    cost: sum("cost"), unpriced: rows.filter((r) => !r.priced && r.in).length,
    agents: [{ id: "claude", name: "Claude Code", icon: "claudecode-color" }, { id: "codex", name: "Codex", icon: "codex-color" }],
    callerKeys: [{ id: "laptop", name: "Laptop" }, { id: "server", name: "Server" }],
  };
}

// The heatmap's 53 weeks, for the test that folds the trend and it away; the
// other tests leave it out (the requests tab keeps its own height there).
function heat() {
  const iso = (d) => [d.getFullYear(), d.getMonth() + 1, d.getDate()].map((n) => String(n).padStart(2, "0")).join("-");
  const to = new Date(), from = new Date(to);
  from.setDate(from.getDate() - 370);
  const days = [];
  for (const d = new Date(from); d <= to; d.setDate(d.getDate() + 1)) days.push({ date: iso(d), calls: 3, tokens: 4000, cost: 0.1 });
  return { from: iso(from), to: iso(to), days };
}

function server(lang, theme, asked, deleted = new Set(), withHeat = false) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (withHeat && url.pathname === "/api/usage/heatmap") return json(heat());
    if (url.pathname === "/api/usage/rank") {
      return json({ ...RANK, providers: RANK.providers.filter((p) => !deleted.has(p.id)) });
    }
    if (url.pathname === "/api/provider/delete") {
      deleted.add(req.postDataJSON().id);
      return json({ ok: true });
    }
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/gateway/trace") {
      await new Promise((r) => setTimeout(r, 100));
      return json({ mine: false, seq: 0, routes: [], totals: { requests: 0, rerouted: 0, errors: 0 }, now: new Date().toISOString() });
    }
    if (url.pathname === "/api/gateway/history") return json({ days: [], routes: [], cut: false });
    if (url.pathname === "/api/gateway/route") {
      if (url.searchParams.get("id") !== "123") return route.fulfill({ status: 404, body: "not found" });
      return json({ id: 123, time: new Date(now - 86400e3).toISOString(), agent: "codex", model: "gpt-6-sol", provider: "relay",
        order: [{ id: "relay", provider: "relay", name: "Relay", model: "gpt-6-sol", kind: "provider", routing: "order" }],
        tries: [{ id: "relay", model: "gpt-6-sol", start: new Date(now - 86400e3).toISOString(), done: true, status: 200, ms: 50 }],
        done: true, status: 200, ms: 50 });
    }
    if (url.pathname === "/api/providers") return json({ providers: [{ id: "relay", name: "Relay", icon: "generic", chat: "https://example.invalid/v1", models: [{ id: "gpt-6-sol", name: "Sol", default: "gpt-6-sol", on: true }], agents: [], fallback: [], headers: {}, key: { set: true, masked: "fixture" }, routing: "" }], presets: [], excluded: [], models: [], gateway: { running: false } });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme }, fx: { rate: 7.2, at: new Date().toISOString() } });
    if (url.pathname === "/api/usage/requests") {
      asked.push(url.searchParams);
      return json(page(url.searchParams));
    }
    if (url.pathname === "/api/usage/requests/export") {
      asked.push(Object.assign(new URLSearchParams(url.searchParams), { method: req.method() }));
      return json({ path: "~/Downloads/magpie-requests-30d-2026-09-29.csv", rows: page(url.searchParams).total });
    }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") {
      return json({
        calls: 130, errors: 1, input: 160000, output: 14000, cache_read: 69000, cache_write: 2048, reasoning: 300, unpriced: 2, cost: 12.34, bucket: "day",
        series: [{ label: "Mon", input: 80000, output: 7000, calls: 65, cost: 6 }, { label: "Tue", input: 80000, output: 7000, calls: 65, cost: 6.34 }],
        agents: [{ name: "Codex", calls: 65, cost: 6 }], models: [{ name: "gpt-6-sol", calls: 65, cost: 6 }], path: "~/.config/magpie/usage.jsonl",
      });
    }
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const L = {
  en: {
    tabs: ["Overview", "Requests", "Sessions", "Context", "Standings"],
    cols: ["Time", "Agent", "Requested", "Provider · account", "Sent", "Served", "Effort", "In", "Out", "Cache write", "Cache read", "Cost", "TTFT", "Duration", "Speed", "Status"],
    sum: "130 requests", pager: "1–100 of 130", older: "Older", newer: "Newer", failed: "Failed", export: "Export CSV",
    why: "The vendor was asked for gpt-6-sol, but its reply says gpt-6-luna answered",saved: "Saved 130 requests to ~/Downloads/magpie-requests-30d-2026-09-29.csv",
    none: "No requests match these filters.", bad: "Failed: the agent was answered 429", via: "Codex · via office-mac",
    rankHead: "Relay",
    rankNeed: "Standings come from gateway calls in this period. A provider needs 5 requests; the four parts are answered, first try, writing pace and first token.",
    rankDropRule: "A provider is named for removal only after 7 days of use, 100 requests, and 20% failures both over the period and in its last 7 days.",
    rankAdvice: "Relay has been used for a long time and is still failing. Review its accounts, then remove it if you no longer need it.",
    rankRemoveBtn: "Remove this provider", rankAsk: "Remove Relay?", rankRemoved: "Relay removed",
    rankDropTag: "Think about removal", rankGoneTag: "Already gone",
    rankWhy: "Why it failed", rankRateLimit: "Rate limited · 25", rankCredit: "Out of credit · 9",
    rankLast: "Last 7 days: 30 requests, 12 failed",
    rankFoot: "Too little use: DeepSeek · Already gone: Old Vendor",
    rankEmpty: "No provider has enough gateway calls in this period.",
    rankModelBtn: "Sol", rankIdentity: "Names another model",
    byProv: "By provider", byModel: "By model",
    perCost: "Cost per request $0.010+", cacheHit: "Cache hit 33%", recent: "Failure rate, last 7 days 40%",
    modelPerCost: "Cost per request $0.010", modelCacheHit: "Cache hit 40%",
    modelAlias: "Sol", modelId: "gpt-6-sol",
    sentAlias: "Sol", badWhere: "Relay · team · sk-team-2", key: "Key", acct: "Account",
    trend: "Requests over time", heat: "Usage heatmap",
  },
  zh: {
    tabs: ["概览", "请求", "会话", "上下文", "排行榜"],
    cols: ["时间", "Agent", "请求模型", "供应商 · 账号", "发送模型", "实际模型", "推理强度", "输入", "输出", "缓存写入", "缓存读取", "费用", "首字耗时", "耗时", "速度", "状态"],
    sum: "130 个请求", pager: "第 1–100 条，共 130 条", older: "较早", newer: "较新", failed: "失败", export: "导出 CSV",
    why: null, saved: "已将 130 个请求保存到 ~/Downloads/magpie-requests-30d-2026-09-29.csv",
    none: "没有符合这些筛选条件的请求。", bad: "失败：Agent 收到的是 429", via: "Codex · 来自 office-mac",
    rankHead: "Relay",
    rankNeed: "排行只统计本时间段内经网关发出的请求。至少 5 次请求才参与；评分由成功应答、一次成功、输出速度、首字耗时四部分组成。",
    rankDropRule: "只有用满 7 天、累计 100 次请求，且整个时间段和最近 7 天失败率都不低于 20%，才会建议考虑移除。",
    rankAdvice: "Relay 用了很久，现在仍经常失败。先检查账号，不需要了就移除。",
    rankRemoveBtn: "移除此供应商", rankAsk: "移除 Relay？", rankRemoved: "已移除 Relay",
    rankDropTag: "考虑移除", rankGoneTag: "已经移除",
    rankWhy: "失败原因", rankRateLimit: "被限流时 · 25", rankCredit: "余额不足 · 9",
    rankLast: "最近 7 天：30 次请求，12 次失败",
    rankFoot: "用量太少：DeepSeek · 已经移除：Old Vendor",
    rankEmpty: "这个时间段还没有足够的网关请求可供排行。",
    rankModelBtn: "Sol", rankIdentity: "自报另一个模型",
    byProv: "按供应商", byModel: "按模型",
    perCost: "每请求成本 $0.010+", cacheHit: "缓存命中 33%", recent: "近 7 天失败率 40%",
    modelPerCost: "每请求成本 $0.010", modelCacheHit: "缓存命中 40%",
    modelAlias: "Sol", modelId: "gpt-6-sol",
    sentAlias: "Sol", badWhere: "Relay · team · sk-team-2", key: "密钥", acct: "账号",
    trend: "请求趋势", heat: "用量热力图",
  },
};

const scrolled = (page) => page.locator("#view-usage").evaluate((v) => v.scrollTop);
// the reader wheels a control out from under the header or the footer, as
// a reader would: the dashboard above the table leaves its first rows low
async function wheelTo(page, loc) {
  await page.mouse.move(600, 300);
  for (let i = 0; i < 50; i++) {
    const b = await loc.boundingBox(), v = await page.locator("#view-usage").boundingBox();
    if (b && b.y >= v.y && b.y + b.height < v.y + v.height - 40) return;
    await page.mouse.wheel(0, b && b.y < v.y ? -120 : 120);
    await page.waitForTimeout(30);
  }
  assert.fail("the row never came up");
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the Usage page's Requests", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const shots = process.env.ARTIFACT_DIR;
    if (shots) await fs.mkdir(shots, { recursive: true });

    const open = async (lang, theme, asked, deleted, width = 1180, height = 640, withHeat = false) => {
      const errors = [];
      const page = await (await browser.newContext({ viewport: { width, height }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, theme, asked, deleted, withHeat));
      await page.goto("http://magpie.test/");
      await page.locator('nav [data-view="usage"], [data-view="usage"]').first().click();
      await page.locator(":is(#usageTab .opt, .nav-s):visible").nth(1).click();
      await page.locator("#ledWrap .led tbody tr").first().waitFor();
      return { page, errors };
    };
    // the last ledger request, once it has come with want
    const lastAsked = async (page, asked, want) => {
      for (let i = 0; i < 60 && !(asked.length && want(asked.at(-1))); i++) await page.waitForTimeout(40);
      assert(asked.length && want(asked.at(-1)), "asked: " + (asked.at(-1) || ""));
      await page.waitForTimeout(150);
    };

    for (const lang of ["en", "zh"]) {
      const w = L[lang];
      for (const [key, name, removed, all] of [
        ["agent", "Claude Code", "claude", lang === "zh" ? "全部 Agent" : "All agents"],
        ["provider", "Relay", "relay", lang === "zh" ? "全部供应商" : "All providers"],
      ]) {
        await t.test(lang + ": changing period clears an unavailable " + key + " and reloads", async () => {
          const asked = [];
          const { page: tab, errors } = await open(lang, "light", asked);
          await tab.route("**/api/usage/requests?**", async (route) => {
            const q = new URL(route.request().url()).searchParams;
            asked.push(q);
            const data = page(q);
            const available = q.get("period") === "7d" ? ROWS.filter(r => r[key] !== removed) : ROWS;
            const rows = available.filter(r => !q.get(key) || r[key] === q.get(key));
            data.agents = data.agents.filter(a => available.some(r => r.agent === a.id));
            data.providers = [
              { id: "relay", name: "Relay" }, { id: "anthropic", name: "Claude" }, { id: "deepseek", name: "DeepSeek" },
            ].filter(p => available.some(r => r.provider === p.id));
            Object.assign(data, {
              rows: rows.slice(0, 100), offset: 0, total: rows.length, calls: rows.length,
              input: rows.reduce((n, r) => n + r.in, 0),
            });
            await route.fulfill({ json: data });
          });
          await tab.locator("#period .opt").nth(2).click();
          await lastAsked(tab, asked, q => q.get("period") === "30d");
          await tab.locator(key === "agent" ? "#ledAgent" : "#ledProvider").click();
          await tab.locator(".sess-menu .pm-item", { hasText: name }).click();
          await lastAsked(tab, asked, q => q.get(key) === removed);
          await tab.locator("#period .opt").nth(1).click();
          await lastAsked(tab, asked, q => q.get("period") === "7d" && !q.has(key) && q.get("offset") === "0");
          assert.equal(await tab.locator(key === "agent" ? "#ledAgent" : "#ledProvider").textContent(), all);
          assert.equal(await tab.locator(".led-row").count(), Math.min(100, ROWS.filter(r => r[key] !== removed).length));
          assert.deepEqual(errors, []);
          await tab.close();
        });
      }
      await t.test(lang + ": an unavailable caller filter is cleared", async () => {
        const asked = [];
        const { page: tab, errors } = await open(lang, "light", asked);
        await tab.locator("#ledKey").click();
        await tab.locator(".sess-menu .pm-item", { hasText: "Laptop" }).click();
        await lastAsked(tab, asked, q => q.get("callerKey") === "laptop");
        await tab.route("**/api/usage/requests?**", async (route) => {
          const q = new URL(route.request().url()).searchParams;
          asked.push(q);
          const data = page(q);
          data.callerKeys = [{ id: "server", name: "Server" }];
          data.rows = data.rows.filter(r => r.callerKeyId === "server");
          data.total = data.rows.length;
          await route.fulfill({ json: data });
        });
        await tab.locator("#usageReload").click();
        await lastAsked(tab, asked, q => !q.has("callerKey") && q.get("offset") === "0");
        assert.equal(await tab.locator("#ledKey").textContent(), lang === "zh" ? "全部网关密钥" : "All gateway keys");
        assert(await tab.locator(".led-row").count() > 0, "stale filtered empty data must be reloaded");
        assert.deepEqual(errors, []);
        await tab.close();
      });
      await t.test(lang, async () => {
        const asked = [];
        const { page, errors } = await open(lang, "light", asked);
        assert.deepEqual(await page.locator(":is(#usageTab .opt, .nav-s):visible").allTextContents(), w.tabs);
        assert.equal(asked.at(-1).get("period"), "today");
        assert.equal(asked.at(-1).get("offset"), "0");
        assert.deepEqual(await page.locator(".led thead th").allTextContents(), w.cols);
        assert.equal(await page.locator(".led tbody tr").count(), 100, "a page of 100");
        assert.equal(await page.locator("#ledSum").textContent().then((s) => s.split(" · ")[0]), w.sum);
        assert.equal((await page.locator("#ledPager > span").textContent()), w.pager);

        // the first row: asked for sol, sent gpt-6-sol under the user's name
        // for it (the id the log keeps on hover), served gpt-6-luna, amber
        const first = page.locator(".led tbody tr").first().locator("td");
        assert.equal(await first.nth(2).textContent(), "sol");
        assert.equal(await first.nth(3).textContent(), "Relay · team");
        // the names are read in on their own: the table draws again with them
        // (the Sent column itself is one a narrow window gives way, so the
        // wait is on the text, not on the cell in sight)
        await page.waitForFunction((alias) => document.querySelector(".led tbody tr:not(.led-detail) td:nth-child(5)")?.textContent === alias, w.sentAlias);
        assert.equal(await first.nth(4).textContent(), w.sentAlias);
        assert.equal(await first.nth(4).getAttribute("title"), w.modelId);
        assert.equal(await first.nth(6).textContent(), "high");
        assert.equal(await page.locator(".led .swap").count(), 1, "only the swapped row is marked");
        const swap = page.locator(".led tbody tr").first().locator(".swap");
        assert.equal(await swap.textContent(), "gpt-6-luna");
        if (w.why) assert((await swap.getAttribute("title")).startsWith(w.why));
        else assert(/gpt-6-luna/.test(await swap.getAttribute("title")));
        // the dated name: plain, not marked
        const second = page.locator(".led tbody tr").nth(1).locator("td");
        assert.equal(await second.nth(5).locator(".swap").count(), 0);
        assert.equal(await second.nth(5).textContent(), "claude-sonnet-5-20260801");
        assert.equal(await second.nth(3).textContent(), "Claude · ann@example.com");
        // the failure: its row, a red dot and code
        assert.equal(await page.locator(".led tr.bad").count(), 1);
        const bad = page.locator(".led tr.bad td").last();
        assert.equal((await bad.textContent()).trim(), "429");
        assert.equal(await bad.getAttribute("title"), w.bad);
        // its where column names the key the request went out on, at the end
        assert.equal(await page.locator(".led tr.bad td").nth(3).textContent(), w.badWhere);
        // its agent is on another computer, whose magpie passed it on (Jorben on Discord)
        assert.equal(await page.locator(".led tr.bad td").nth(1).textContent(), w.via);
        const [dotBad, dotOk] = await page.evaluate(() => [
          getComputedStyle(document.querySelector(".led tr.bad .st .dot")).backgroundColor,
          getComputedStyle(document.querySelector(".led tbody tr:not(.bad) .st .dot")).backgroundColor,
        ]);
        assert.notEqual(dotBad, dotOk, "a failure's dot is another colour");
        // a request from before Requested was kept
        assert.equal(await page.locator(".led tbody tr").nth(3).locator("td").nth(2).textContent(), "—");
        // the detail names the key and the account the request went out on
        const row0 = page.locator(".led tbody tr").first();
        await click(page, row0);
        await page.locator(".led-detail .led-dl").waitFor();
        const pair = async (name) => {
          for (const d of await page.locator(".led-detail .led-dl dt").all()) {
            if ((await d.textContent()) === name) return d.evaluate((e) => e.nextElementSibling.textContent);
          }
          return null;
        };
        assert.equal(await pair(w.key), "sk-team-1");
        assert.equal(await pair(w.acct), "team@example.com");
        await click(page, row0); // folded back
        await page.waitForTimeout(100);
        assert.equal(await page.locator(".led-detail").count(), 0);
        // no coloured stripe down the box's, a row's or a cell's left side
        const stripes = await page.evaluate(() => [...document.querySelectorAll("#ledWrap, #ledWrap tr, #ledWrap td")]
          .filter((e) => { const c = getComputedStyle(e); return parseFloat(c.borderLeftWidth) > 0 && (c.borderLeftWidth !== c.borderRightWidth || c.borderLeftColor !== c.borderRightColor); }).length);
        assert.equal(stripes, 0, "no left-border accents");

        if (shots) await page.screenshot({ path: path.join(shots, `${engine}-usage-ledger-${lang}-light.png`) });

        // scrolled to the pager: Older asks for the next page, a shorter
        // one, and the pager stays where it is on the screen (room kept at
        // the view's foot, not the page riding up); so does Newer
        const viewBox = await page.locator("#view-usage").boundingBox();
        await page.mouse.move(viewBox.x + 40, viewBox.y + viewBox.height / 2);
        for (let i = 0; i < 200 && !(await page.locator("#ledPager").evaluate((p) => { const r = p.getBoundingClientRect(); return r.bottom < document.querySelector("#view-usage").getBoundingClientRect().bottom - 10; })); i++) {
          await page.mouse.wheel(0, 120);
          await page.waitForTimeout(40);
        }
        await page.waitForTimeout(300);
        assert(await scrolled(page) > 0, "the page must be scrolled");
        const pagerAt = () => page.locator("#ledPager").evaluate((p) => Math.round(p.getBoundingClientRect().top));
        const at = await pagerAt();
        await click(page, page.locator("#ledPager button", { hasText: w.older }));
        await lastAsked(page, asked, (q) => q.get("offset") === "100");
        await page.waitForFunction(() => document.querySelectorAll(".led tbody tr").length === 30);
        await page.waitForTimeout(200);
        assert(Math.abs(await pagerAt() - at) <= 1, "Older leaves the pager where it was, within pixel rounding");
        assert.equal(await page.locator("#ledPager > span").textContent(), lang === "en" ? "101–130 of 130" : "第 101–130 条，共 130 条");
        await click(page, page.locator("#ledPager button", { hasText: w.newer }));
        await lastAsked(page, asked, (q) => q.get("offset") === "0");
        await page.waitForFunction(() => document.querySelectorAll(".led tbody tr").length === 100);
        await page.waitForTimeout(200);
        assert(Math.abs(await pagerAt() - at) <= 1, "Newer leaves the pager where it was, within pixel rounding");

        // back up: the filters ask the server
        for (let i = 0; i < 200 && (await scrolled(page)) > 0; i++) { await page.mouse.wheel(0, -400); await page.waitForTimeout(10); }
        await page.waitForTimeout(100);
        await click(page, page.locator("#ledStatus .opt", { hasText: w.failed }));
        await lastAsked(page, asked, (q) => q.get("failed") === "1" && q.get("offset") === "0");
        await page.waitForFunction(() => document.querySelectorAll(".led tbody tr").length === 1);
        assert.equal(await page.locator(".led tr.bad").count(), 1);
        assert(await page.locator("#ledPager").isHidden(), "one page: no pager");
        await click(page, page.locator("#ledStatus .opt").first());
        await lastAsked(page, asked, (q) => !q.has("failed"));

        await click(page, page.locator("#ledAgent"));
        await page.locator(".sess-menu .pm-item", { hasText: "Claude Code" }).click();
        await lastAsked(page, asked, (q) => q.get("agent") === "claude");
        await page.waitForFunction(() => [...document.querySelectorAll(".led tbody tr td:nth-child(2)")].every((c) => c.textContent === "Claude Code"));
        assert.equal(await page.locator("#ledAgent").textContent(), "Claude Code");

        await inView(page, page.locator("#ledQ"));
        await page.locator("#ledQ").fill("sonnet");
        await lastAsked(page, asked, (q) => q.get("q") === "sonnet" && q.get("agent") === "claude");
        await page.waitForFunction(() => document.querySelectorAll(".led tbody tr").length === 1);
        await page.locator("#ledQ").fill("nothing-like-it");
        await lastAsked(page, asked, (q) => q.get("q") === "nothing-like-it");
        await page.locator(".led-none").waitFor();
        assert.equal(await page.locator(".led-none").textContent(), w.none);
        assert(await page.locator("#ledExport").isDisabled(), "nothing to export");
        await page.locator("#ledQ").press("Escape");
        await lastAsked(page, asked, (q) => !q.has("q") && q.get("agent") === "claude");
        await click(page, page.locator("#ledAgent"));
        await page.locator(".sess-menu .pm-item").first().click();
        await lastAsked(page, asked, (q) => !q.has("agent"));
        await page.waitForFunction(() => document.querySelectorAll(".led tbody tr").length === 100);

        // the period: today, and the ledger asks again from the first page
        await click(page, page.locator("#period .opt").first());
        await lastAsked(page, asked, (q) => q.get("period") === "today" && q.get("offset") === "0");

        // Export CSV posts the filters shown, no page, and says where it went
        await click(page, page.locator("#ledExport"));
        await lastAsked(page, asked, (q) => q.method === "POST");
        const ex = asked.findLast((q) => q.method === "POST"); // a refresh may ask after it
        assert.equal(ex.get("period"), "today");
        assert.equal(asked.filter((q) => q.method === "POST").length, 1, "one export");
        assert(!ex.has("offset") && !ex.has("limit"), "every page is exported");
        await page.waitForFunction((s) => document.querySelector("#status").textContent === s, w.saved);
        assert.deepEqual(errors, []);
      });

      await t.test(lang + ": request routing links", async () => {
        const asked = [];
        const { page, errors } = await open(lang, "light", asked);
        const lookups = [];
        page.on("request", req => { if (req.url().includes("/api/gateway/route?")) lookups.push(new URL(req.url())); });
        const originalPeriod = asked.at(-1).get("period");
        const routeTitle = lang === "en" ? "View routing" : "查看路由";
        const usageTitle = lang === "en" ? "View usage" : "查看用量";
        assert.equal(await page.locator(".led tbody tr").nth(3).locator("button").count(), 0, "old rows have no route link");
        // the dashboard above the table can leave its first row below the fold:
        // bring it up first, and the return must come back to where it was
        const link = page.locator(".led tbody tr").first().getByTitle(routeTitle);
        await wheelTo(page, link);
        const left = await scrolled(page);
        await link.click();
        await page.locator("#view-routing").waitFor({ state: "visible" });
        await page.locator(".rt-log-head").getByText(usageTitle, { exact: true }).waitFor();
        assert.match(await page.locator(".rt-steps").textContent(), /gpt-6-sol/);
        assert.equal(lookups[0].searchParams.get("day"), ROWS[0].t.slice(0,10));
        // History stays usable even when another process serves the gateway.
        await page.waitForTimeout(5200);
        assert(await page.locator(".rt-off").isHidden());
        assert.equal(await page.locator("#status").textContent(), "", "navigation reports no error");
        if (shots) await page.screenshot({ path: path.join(shots, `${engine}-route-link-${lang}.png`) });
        await page.locator(".rt-log-head").getByText(usageTitle, { exact: true }).click();
        await lastAsked(page, asked, (q) => q.get("route") === "123" && q.get("period") === "all");
        await page.waitForFunction(() => document.querySelectorAll(".led tbody tr").length === 2);
        assert(await page.locator("#ledRoute").isVisible());
        assert.match(await page.locator("#ledRouteLabel").textContent(), /^(Request: |请求：).*gpt-6-sol/);
        assert(!await page.locator("#ledRouteLabel").textContent().then(text=>text.includes("#123")));
        // the shorter page can't hold it all: the most it holds, then
        await page.waitForFunction((left) => { const v = document.querySelector("#view-usage");
          return v.scrollTop === Math.min(left, v.scrollHeight - v.clientHeight); }, left)
          .catch(async () => assert.fail(`return keeps the Usage view position: left at ${left}, back at ${await scrolled(page)}, room ${await page.locator("#view-usage").evaluate((v) => v.scrollHeight - v.clientHeight)}`));
        await wheelTo(page, page.locator("#ledExport"));
        await page.locator("#ledExport").click();
        await lastAsked(page, asked, (q) => q.method === "POST" && q.get("route") === "123");
        await page.locator("#ledRouteClear").click();
        await lastAsked(page, asked, (q) => !q.has("route") && q.get("period") === originalPeriod);
        await page.waitForFunction(() => document.querySelectorAll(".led tbody tr").length === 100);
        // A pruned request stays in Usage and explains why its route cannot open.
        const pruned = page.locator(".led tbody tr").nth(1).getByTitle(routeTitle);
        await wheelTo(page, pruned);
        await pruned.click();
        await page.waitForFunction((msg) => document.querySelector("#status").textContent === msg,
          lang === "en" ? "Routing history for this request is no longer available." : "此请求的路由历史已不可用。");
        assert(await page.locator("#view-usage").isVisible());
        assert.deepEqual(errors, []);
        await page.close();
      });

      await t.test(lang + ": the trend and the heatmap fold away", async () => {
        const asked = [];
        const { page, errors } = await open(lang, "light", asked, new Set(), 1180, 640, true);
        const shown = (sel) => page.locator(sel).evaluate((e) => !!e.getClientRects().length);
        const w = L[lang];
        // both stand above the table, as they were
        assert.equal(await shown("#ledBar"), true, "the trend's switches");
        assert.equal(await shown("#ledBody"), true, "the trend's chart");
        assert.equal(await shown("#ledHeatBody"), true, "the heatmap's days");
        const rowAt = () => page.evaluate(() => {
          const v = document.querySelector("#view-usage"), r = document.querySelector(".led tbody tr");
          return Math.round(r.getBoundingClientRect().top - v.getBoundingClientRect().top + v.scrollTop);
        });
        const before = await rowAt();
        const trend = page.locator('#ledDash .fold[data-fold="trend"]');
        const heatBtn = page.locator('#ledHeat .fold[data-fold="heat"]');
        // the heatmap's heading is its title and the days it counts, on two lines
        assert.equal((await page.locator('#ledHeat .fold .heat-title b').textContent()).trim(), w.heat);
        assert.equal((await trend.textContent()).trim(), w.trend);
        assert.equal(await trend.getAttribute("aria-expanded"), "true");
        // folded: the switches, the chart and the days go, the headings stay,
        // and the table comes up the height they took
        await click(page, trend);
        await page.waitForTimeout(250);
        assert.equal(await shown("#ledBar"), false, "the trend's switches go");
        assert.equal(await shown("#ledBody"), false, "the trend's chart goes");
        assert.equal(await trend.isVisible(), true, "its heading stays, to open it again");
        assert.equal(await trend.getAttribute("aria-expanded"), "false");
        assert.equal(await page.locator("#ledBar").evaluate((e) => e.classList.contains("folded")), true, "the folded box says so");
        assert.equal(await page.locator("#ledBody").evaluate((e) => e.classList.contains("folded")), true);
        assert.equal(await heatBtn.isVisible(), true, "the heatmap's heading stands");
        await click(page, heatBtn);
        await page.waitForTimeout(250);
        assert.equal(await shown("#ledHeatBody"), false, "the heatmap's days go");
        assert.equal(await heatBtn.getAttribute("aria-expanded"), "false");
        assert.equal(await page.locator("#ledHeatBody").evaluate((e) => e.classList.contains("folded")), true);
        const after = await rowAt();
        assert(before - after > 300, `the table came up ${before - after}px`);
        // remembered: a reload comes back folded, and a press opens it again
        await page.reload();
        await page.locator("#ledWrap .led tbody tr").first().waitFor();
        await page.waitForTimeout(400);
        assert.equal(await page.locator("#ledBar").evaluate((e) => e.classList.contains("folded")), true, "the trend is still folded");
        assert.equal(await page.locator("#ledHeatBody").evaluate((e) => e.classList.contains("folded")), true, "the heatmap is still folded");
        assert.equal(await page.locator('#ledDash .fold[data-fold="trend"]').getAttribute("aria-expanded"), "false");
        await click(page, page.locator('#ledDash .fold[data-fold="trend"]'));
        await page.waitForTimeout(250);
        assert.equal(await shown("#ledBody"), true, "a press opens it again");
        assert.equal(await page.locator("#ledBar").evaluate((e) => e.classList.contains("folded")), false);
        assert.deepEqual(errors, []);
        await page.close();
      });

      await t.test(lang + ": clearing the route restores prior filters", async () => {
        const asked = [];
        const { page, errors } = await open(lang, "light", asked);
        await page.evaluate(() => {
          period = "7d"; ledAgent = "codex"; ledCallerKey = "server"; ledFailed = true; ledQuery = "sol"; ledOffset = 100;
          window.openUsageRoute({ id: 123, time: new Date().toISOString(), model: "gpt-6-sol" });
        });
        await lastAsked(page, asked, q=>q.get("route") === "123" && !q.has("callerKey"));
        assert.equal(await page.locator(".led tbody tr").count(), 2, "the previous caller filter must not hide this route");
        await page.locator("#ledKey").click();
        await page.locator(".sess-menu .pm-item", { hasText: "Laptop" }).click();
        await lastAsked(page, asked, q=>q.get("route") === "123" && q.get("callerKey") === "laptop");
        await page.locator("#ledExport").click();
        await lastAsked(page, asked, q=>q.method === "POST" && q.get("route") === "123" && q.get("callerKey") === "laptop" && !q.has("offset") && !q.has("limit"));
        await page.locator("#ledRouteClear").click();
        await lastAsked(page, asked, q=>!q.has("route") && q.get("period") === "7d" && q.get("agent") === "codex" && q.get("callerKey") === "server" && q.get("failed") === "1" && q.get("q") === "sol" && q.get("offset") === "100");
        assert.equal(await page.locator("#ledQ").inputValue(), "sol");
        assert.deepEqual(errors, []);
        await page.close();
      });
      await t.test(lang + ": the Standings tab ranks and removes", async () => {
        const asked = [];
        const deleted = new Set();
        const { page, errors } = await open(lang, "light", asked, deleted);
        const w = L[lang];
        const tab = page.locator(":is(#usageTab .opt, .nav-s):visible").nth(4);
        await click(page, tab);
        await page.locator(".rank-card").first().waitFor();
        // the two intro lines name the tier the period holds providers to
        const notes = await page.locator(".rank-intro .usage-note").allTextContents();
        assert.equal(notes[0], w.rankNeed);
        assert.equal(notes[1], w.rankDropRule);
        // the ranked cards, best first: Relay named for removal
        const cards = page.locator(".rank-card");
        assert.equal(await cards.count(), 2);
        assert.equal(await cards.nth(0).locator(".rank-name").textContent(), w.rankHead);
        assert.equal(await cards.nth(0).locator(".rank-head .grade").textContent(), "E");
        assert.equal(await cards.nth(0).locator(".badge", { hasText: w.rankDropTag }).count(), 1);
        assert.equal(await cards.nth(1).locator(".rank-name").textContent(), "Claude");
        assert.equal(await cards.nth(1).locator(".rank-head .grade").textContent(), "A");
        // its details: the failure kinds, the advice, the button, and the
        // three columns: what one request cost, the cache's share of the
        // prompt, and the share of the last days that failed (the days on hover)
        const first = cards.nth(0);
        assert.equal(await first.locator(".rank-causes .rank-label").textContent(), w.rankWhy);
        const causes = await first.locator(".rank-causes .badge").allTextContents();
        assert.deepEqual(causes, [w.rankRateLimit, w.rankCredit]);
        assert(await first.locator(".rank-metric", { hasText: w.perCost }).count() === 1);
        assert(await first.locator(".rank-metric", { hasText: w.cacheHit }).count() === 1);
        const recent = first.locator(".rank-metric", { hasText: w.recent });
        assert(await recent.count() === 1);
        assert.equal(await recent.getAttribute("title"), w.rankLast);
        assert.equal(await first.locator(".rank-advice").textContent(), w.rankAdvice);
        assert.equal(await first.locator("button", { hasText: w.rankRemoveBtn }).count(), 1);
        // Claude is not removable here (hidden, not deleted) and has no advice
        assert.equal(await cards.nth(1).locator(".rank-advice").count(), 0);
        assert.equal(await cards.nth(1).locator("button", { hasText: w.rankRemoveBtn }).count(), 0);
        // the model under the provider, ranked on its own: the user's name
        // for it, the id the log keeps on hover
        await click(page, first.locator("summary", { hasText: w.rankModelBtn }));
        assert(await first.locator(".rank-model .rank-details").isVisible());
        assert.equal(await first.locator(".rank-model-name").getAttribute("title"), w.modelId);
        assert.equal(await first.locator(".rank-model .rank-tags .badge").textContent(), w.rankIdentity, "the model whose self-report names another is marked");
        // the foot line: the too-little-used and the deleted, by name
        assert.equal(await page.locator(".rank-foot").textContent(), w.rankFoot);

        // the standings also rank the models over the providers: a sub-switch
        // of the tab's own, not a tab of the page's
        const by = page.locator("#rankPane .segs .opt");
        assert.equal(await by.count(), 2);
        assert.equal(await by.nth(0).textContent(), w.byProv);
        assert.equal(await by.nth(1).textContent(), w.byModel);
        await click(page, by.nth(1));
        const board = page.locator(".rank-list > .rank-model");
        await board.first().waitFor();
        assert.equal(await board.count(), 1, "the same model two providers served is one row");
        assert.equal(await board.first().locator(".rank-model-name").textContent(), w.modelAlias);
        assert.equal(await board.first().locator(".rank-model-name").getAttribute("title"), w.modelId);
        assert.equal(await board.first().locator(".rank-tags .badge").textContent(), w.rankIdentity, "the standing whose self-report names another is marked");
        assert(await board.first().locator(".rank-metric", { hasText: w.modelPerCost }).count() === 1);
        assert(await board.first().locator(".rank-metric", { hasText: w.modelCacheHit }).count() === 1);
        // back to the providers for the removal below
        await click(page, by.nth(0));
        await page.locator(".rank-card").first().waitFor();

        // Remove asks first; the answer takes the provider off the list
        page.once("dialog", () => assert.fail("confirmAction is a dialog element, not window.confirm"));
        await click(page, first.locator("button", { hasText: w.rankRemoveBtn }));
        const dialog = page.locator("dialog.action-confirm");
        await dialog.waitFor();
        assert(await dialog.locator("h2", { hasText: w.rankAsk }).isVisible());
        // no request yet
        assert(!deleted.size, "removing asks before it posts");
        await click(page, dialog.locator("button", { hasText: lang === "zh" ? "移除" : "Remove" }));
        await page.waitForFunction((s) => document.querySelector("#status").textContent === s, w.rankRemoved);
        assert.deepEqual([...deleted], ["relay"], "provider/delete carries the provider");
        // the list is read again without it
        await page.locator(".rank-card").first().waitFor();
        assert.equal(await page.locator(".rank-card").count(), 1);
        assert.equal(await page.locator(".rank-card .rank-name").textContent(), "Claude");
        // the status line clears itself: the next tab opens on nothing left over
        await page.waitForFunction(() => document.querySelector("#status").textContent === "");
        assert.deepEqual(errors, []);
        await page.close();
      });

      await t.test(lang + ": the Standings tab with nothing ranked", async () => {
        const asked = [];
        const deleted = new Set();
        const { page, errors } = await open(lang, "light", asked, deleted);
        await page.route("**/api/usage/rank**", (route) => route.fulfill({ json: { period: "today", since: new Date().toISOString(), tier: { needs: 5, days: 7, calls: 100, errors: 0.2, still: 7 }, providers: [] } }));
        await click(page, page.locator(":is(#usageTab .opt, .nav-s):visible").nth(4));
        await page.locator(".rank-empty").waitFor();
        assert.equal(await page.locator(".rank-empty").textContent(), L[lang].rankEmpty);
        assert.deepEqual(errors, []);
        await page.close();
      });

      // The page's quiet read (the timer, and the window coming back) asks
      // the log's version first and reads the standings again only when it
      // moved; the reader's own Refresh reads them whatever the version
      // says (P1-8, perf-1).
      await t.test(lang + ": the Standings quiet read asks the log version first", async () => {
        const asked = [];
        const { page, errors } = await open(lang, "light", asked);
        await page.evaluate(() => { usageEvery = 0; }); // the timer's 5 s is the test's own
        const reads = { get: 0, head: 0 };
        let version = "7";
        await page.route("**/api/usage/rank**", (route) => {
          const req = route.request();
          if (req.method() === "HEAD") {
            reads.head++;
            return route.fulfill({ status: 204, headers: { "X-Magpie-Log-Version": version } });
          }
          reads.get++;
          return route.fulfill({ json: { ...RANK, logVersion: Number(version) }, headers: { "X-Magpie-Log-Version": version } });
        });
        await click(page, page.locator(":is(#usageTab .opt, .nav-s):visible").nth(4));
        await page.locator(".rank-card").first().waitFor();
        // whatever the tab's own opening asked has landed; a quiet read
        // from here on is the timer's
        await page.waitForTimeout(400);
        const opened = reads.get;
        assert(opened >= 1, "the tab read no standings");
        // a quiet read asks the version and keeps the standings it read
        await page.evaluate(() => refreshUsage());
        assert(reads.head >= 1, "a quiet read asked no log version");
        assert.equal(reads.get, opened, "an unchanged log read the standings again");
        // a log that moved is read again
        version = "8";
        await page.evaluate(() => refreshUsage());
        assert.equal(reads.get, opened + 1, "the standings were not read after the log moved");
        // the reader's own Refresh reads them whether the log moved or not
        await page.evaluate(() => refreshUsage(true));
        assert.equal(reads.get, opened + 2, "the reader's refresh kept the standings");
        assert.deepEqual(errors, []);
        await page.close();
      });

      await t.test(lang + ": newest live route needs no return-to-live button", async () => {
        const asked = [];
        const { page, errors } = await open(lang, "light", asked);
        await page.route("**/api/gateway/trace?*", async route => {
          await page.waitForTimeout(100);
          await route.fulfill({json:{mine:true, seq:1, routes:[{id:123,time:ROWS[0].t,agent:"codex",model:"gpt-6-sol",provider:"relay",order:[],tries:[],done:true,status:200}],totals:{requests:1,rerouted:0,errors:0},now:new Date().toISOString()}}).catch(()=>{});
        });
        await page.waitForTimeout(5500);
        const link = page.locator(".led tbody tr").first().getByTitle(lang === "en" ? "View routing" : "查看路由");
        await wheelTo(page, link);
        await link.click();
        await page.locator("#view-routing").waitFor({state:"visible"});
        assert.equal(await page.locator(".rt-log-head").getByText(lang === "en" ? "Back to live" : "回到实时", {exact:true}).count(), 0);
        assert.deepEqual(errors, []);
        await page.close();
      });

      await t.test(lang + ": dark, and narrow", async () => {
        const { page, errors } = await open(lang, "dark", []);
        await page.waitForTimeout(200);
        if (shots) await page.screenshot({ path: path.join(shots, `${engine}-usage-ledger-${lang}-dark.png`) });
        // the window at its narrowest (MinWidth in app.go)
        await page.setViewportSize({ width: 560, height: 700 });
        await page.waitForTimeout(200);
        // the table scrolls in its box, and its scrollbar in its own; the page never sideways
        const sideways = () => page.evaluate(() => {
          const v = document.querySelector("#view-usage"), w = document.querySelector("#ledWrap");
          const wide = [...v.querySelectorAll("*")].filter((e) => !w.contains(e) && e.parentElement?.id !== "ledHScroll" && e.offsetParent && e.getBoundingClientRect().right > v.getBoundingClientRect().right + 1).map((e) => e.id || e.className).slice(0, 8);
          return [document.documentElement.scrollWidth > document.documentElement.clientWidth || v.scrollWidth > v.clientWidth, wide, [w.scrollWidth, w.clientWidth]];
        });
        const [wider, wide, wrap] = await sideways();
        // the sum in the head whole, the words after it given way
        assert(await page.locator("#usageCost").evaluate((c) => c.scrollWidth <= c.clientWidth && c.querySelector("b").getBoundingClientRect().right <= c.getBoundingClientRect().right + 0.5), "the cost is not cut");
        assert(!wider && !wide.length, `the page does not scroll sideways: ${wide}`);
        assert(wrap[0] > wrap[1], `the table scrolls in its box: ${wrap}`);
        if (shots) await page.screenshot({ path: path.join(shots, `${engine}-usage-ledger-${lang}-narrow-dark.png`) });
        // nor with the tab bar's other tabs, the ranking among them
        for (const i of [0, 2, 4]) {
          await page.locator(":is(#usageTab .opt, .nav-s):visible").nth(i).click();
          await page.waitForTimeout(300);
          const [wider, wide] = await sideways();
          assert(!wider && !wide.length, `tab ${i}: the page does not scroll sideways: ${wide}`);
        }
        assert.deepEqual(errors, []);
      });
    }
  });
}
