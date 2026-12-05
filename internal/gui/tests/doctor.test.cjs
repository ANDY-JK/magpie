// Run with Node's test runner and Playwright on the module path; see README.md.
// The Doctor page after the rework: five second-level tabs (verdict,
// security, performance, host, models), one job each, and a page that only
// reports — every change is made in the page that owns it, so the page has
// no button that writes (no gateway/unrest, no provider edits).
//
// What it checks: the tabs and that only one panel shows at a time; the
// verdict's counts, health line and "worth doing first" (a rest first, its
// own label per destination, the cap line at the end); the security tab's
// entry points (the proxy from the settings), resting keys (read-only, the
// reason in a facts line), the unmoved built-in, the masking summary, the
// plugin numbers (counts in the right column) and the caller keys; the
// performance tab's numbers, its period strip in the page head, one busy
// row, and the failures by cause (bad, last seen in a facts line); the
// host tab's numbers, its process identity line and what is not collected;
// and Copy diagnosis. English and Chinese, Chromium and WebKit; no
// backend, the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const soon = (mins) => new Date(Date.now() + mins * 60000).toISOString();

const PROVIDERS = [
  {
    id: "relay", name: "Relay", icon: "generic", chat: "", responses: "", anthropic: "", catalog: "",
    models: [], agents: [], fallback: [], headers: {}, key: { set: true, masked: "sk-…one" },
    keyList: [
      { id: "k1", name: "Main", masked: "sk-…1", on: true },
      { id: "k2", name: "Backup", masked: "sk-…2", on: true, rest: { why: "auth", status: 401, until: soon(600), key: "relay#k2", probed: true } },
      { id: "k3", name: "Spare", masked: "sk-…3", on: false },
    ],
    account: { logins: [] }, caps: {}, capProbe: { models: {} }, balanceToken: { takes: false, set: false }, proxy: "",
  },
  {
    id: "acct", name: "Account", icon: "generic", chat: "", responses: "", anthropic: "", catalog: "",
    models: [], agents: [], fallback: [], headers: {}, key: { set: false },
    keyList: [],
    account: { logins: [{ user: "me@example.com", alias: "Work", plan: "PLUS", active: true, on: true }] },
    caps: {}, capProbe: { models: {} }, balanceToken: { takes: false, set: false }, proxy: "",
  },
];
const GATEWAY = {
  url: "http://127.0.0.1:8787", lan: true, lanURLs: ["http://192.168.1.20:8787"],
  lanPublic: [], onNetwork: false, running: true, mine: true, window: true,
};
const UNMOVED = [{ id: "zed", name: "Zed", package: "@magpie-community/opencode-zed-auth", accounts: 2 }];
const ROWS = [
  { t: new Date(Date.now() - 60e3).toISOString(), provider: "relay", providerName: "Relay", providerKeyName: "Main", model: "gpt-6", status: 429, err_type: "rate_limit", err: "slow down" },
  { t: new Date(Date.now() - 120e3).toISOString(), provider: "relay", providerName: "Relay", providerKeyName: "Main", model: "gpt-6", status: 429, err_type: "rate_limit", err: "slow down" },
  { t: new Date(Date.now() - 180e3).toISOString(), provider: "acct", providerName: "Account", providerAccount: "me@example.com", model: "gpt-6", status: 401, err_type: "auth_error", err: "bad key" },
];
const RANK = {
  period: "30d",
  tier: { needs: 5, days: 7, calls: 100, errors: 0.2, still: 9 },
  providers: [{
    id: "relay", name: "Relay", rank: 1, grade: "A", score: 92,
    calls: 100, errors: 3, retried: 5, timed: 80, ttft_ms: 80000, decode_ms: 8000, decode_out: 400,
    tags: [], parts: [], models: [],
  }],
};

function server(lang, state) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") {
      state.reads++;
      return json({ providers: PROVIDERS, presets: [], excluded: [], gateway: GATEWAY, unmoved: UNMOVED });
    }
    if (url.pathname === "/api/settings") return json({});
    if (url.pathname === "/api/usage/rank") {
      state.rankReads.push(url.searchParams.toString());
      return json(RANK);
    }
    if (url.pathname === "/api/usage/requests") {
      state.ledgerReads.push(url.search);
      return json({ rows: ROWS, total: ROWS.length, offset: 0 });
    }
    if (url.pathname === "/api/usage/hourly") return json({ hours: 24, points: [{ calls: 10, errors: 1 }, { calls: 5, errors: 0 }] });
    if (url.pathname === "/api/doctor/availability") return json({ day: "today", turns: 17, recovered: 4, lost: 1, causes: { notice: 1 } });
    if (url.pathname === "/api/masking/summary") return json({ requests: 20, n: 33, distinct: 5, warned: 2, blocked: 1, by: { API_KEY: 21, COOKIE: 9 }, kinds: [], agents: [], providers: [], values: [], hours: [] });
    if (url.pathname === "/api/caller-keys") return json({ keys: [{ Name: "laptop", Limit: 1000, Used: { tokens: 250 } }], accountNames: [] });
    if (url.pathname === "/api/plugins") {
      return json({
        plugins: [
          { id: "a", name: "A", spec: "npm:@x/a", on: true, version: "1.0.0", latest: "1.1.0", signedIn: true },
          { id: "b", name: "B", spec: "npm:@x/b", on: false, error: "load failed" },
        ],
        bun: false, registry: { url: "https://registry.npmjs.org" }, mirror: false, picker: false,
      });
    }
    if (url.pathname === "/api/busy") return json({ owner: true, busy: { requests: 7, waiting: 3, tools: 2 }, active: [{ id: "a" }, { id: "b" }] });
    if (url.pathname === "/api/process") return json({ pid: 1, program: "magpie", uptime: "2h", heapAlloc: 186 * 1048576, goroutines: 42, cpuKnown: true, cpuTotal: 12.5, numCPU: 8, usageDrops: 0 });
    if (url.pathname === "/api/model-speeds") return json({});
    if (url.pathname === "/api/doctor/model-catalogs") return json({ catalogs: [] });
    if (url.pathname === "/api/copy") {
      state.copies.push(req.postDataJSON());
      return json({ ok: true });
    }
    if (url.pathname === "/api/plugins/listings") return json({});
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const L = {
  en: {
    rest: "Resting now", idle: "Not in use", mask: "Sensitive data and masking", plug: "Plugin safety",
    keys: "Allow list and callers", entry: "Entry points", busy: "At this moment", fail: "Failed lately",
    top: "Worth doing first", gateway: "Gateway", running: "running", plugFailed: "A plugin didn't load", today: "Today",
    cards: ["Providers in use", "Resting keys & accounts", "Failed requests · 30 days", "Not in use"],
    period30: "30 days",
  },
  zh: {
    rest: "正在休息", idle: "未在使用", mask: "敏感信息与脱敏", plug: "插件安全",
    keys: "白名单与调用方", entry: "入口", busy: "此刻", fail: "最近的失败",
    top: "最该先处理的事", gateway: "网关", running: "运行中", plugFailed: "加载失败", today: "今天",
    cards: ["供应商在用", "休息中的 key 与账号", "失败请求 · 30 天", "未在使用"],
    period30: "30 天",
  },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    const w = L[lang];
    test(`${engine} ${lang}: the Doctor page reports, and each tab owns its own subject`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const state = { reads: 0, copies: [], rankReads: [], ledgerReads: [] };
      const page = await (await browser.newContext({ viewport: { width: 1000, height: 900 }, reducedMotion: "reduce", locale: lang === "zh" ? "zh-CN" : "en-US" })).newPage();
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("http://magpie.test/**", server(lang, state));
      await page.goto("http://magpie.test/");
      await page.locator('[data-view="doctor"]').click();
      await page.locator("#view-doctor").waitFor();

      // five tabs, and one panel at a time
      const tabs = await page.$$eval("#drTabs [data-dr]", (els) => els.map((e) => e.dataset.dr));
      assert.deepEqual(tabs, ["verdict", "security", "performance", "host", "models"]);
      const shown = async () => page.$$eval(".dr-part", (els) => els.filter((e) => !e.hidden).map((e) => e.dataset.drPart));
      assert.deepEqual(await shown(), ["verdict"]);

      // the verdict: counts, the gateway's state, and what to do first
      await page.waitForFunction(() => (document.querySelector("#drHealth")?.textContent || "").length > 0);
      const health = (await page.locator("#drHealth").textContent()).trim();
      assert(health.includes(w.gateway) && health.includes(w.running), health);
      assert(health.includes("15") && health.includes("1"), health);
      assert(health.includes("17") && health.includes("4"), "the availability fold names turns and recoveries: " + health);
      const cards = await page.$$eval("#drCards .dr-card b", (els) => els.map((e) => e.textContent.trim()));
      assert.deepEqual(cards, ["2", "1", "3", "2"], "providers on, resting, failed, not in use");
      // the cards name themselves, and the failed one names its period
      const cardWords = await page.$$eval("#drCards .dr-card span", (els) => els.map((e) => e.textContent.trim()));
      assert.deepEqual(cardWords, w.cards, cardWords.join(" | "));
      assert(cardWords[2].includes(w.period30), cardWords[2]);
      assert.equal((await page.locator("#drTopHead").textContent()).trim(), w.top);
      const top = await page.locator("#drTop .row").first().textContent();
      assert(top.includes("Relay") && top.includes("Backup"), top);
      // a bad rest is coloured, and its button names where it goes
      assert(await page.locator("#drTop .row").first().evaluate((e) => e.classList.contains("dr-bad")), "the bad rest is bad");
      assert((await page.locator("#drTop .row button").first().textContent()).includes(lang === "zh" ? "供应商" : "provider"));

      // the security tab: who can reach it, what rests, what is masked, plugins
      await page.click('#drTabs [data-dr="security"]');
      await page.waitForFunction(() => document.querySelectorAll("#drEntry .row").length > 0);
      assert.deepEqual(await shown(), ["security"]);
      assert.equal((await page.locator("#drEntryHead").textContent()).trim(), w.entry);
      const rests = page.locator("#drRests .row");
      assert.equal(await rests.count(), 1);
      const rest = await rests.first().textContent();
      assert(rest.includes("Relay") && rest.includes("401"), rest);
      // the page only reports: nothing here ends a rest
      assert.equal(await page.locator("#drRests .dr-try").count(), 0);
      assert.equal(await page.locator("#drRests button[data-confirm]").count(), 0);
      // the retired built-in nothing serves
      const idle = await page.locator("#drIdle .row").allTextContents();
      assert(idle.some((x) => x.includes("Zed")), idle.join(" | "));
      // the masking summary and the plugins
      assert.equal((await page.locator("#drMaskHead").textContent()).trim(), w.mask);
      const mask = await page.locator("#drMask").textContent();
      assert(mask.includes("33") && mask.includes("20") && mask.includes("API_KEY"), mask);
      assert.equal((await page.locator("#drPlugHead").textContent()).trim(), w.plug);
      const plug = await page.locator("#drPlug").textContent();
      assert(plug.includes("2") && plug.includes(w.plugFailed), plug);
      assert.equal((await page.locator("#drKeysHead").textContent()).trim(), w.keys);
      const keys = await page.locator("#drKeys").textContent();
      assert(keys.includes("laptop") && keys.includes("1000"), keys);

      // the performance tab: the period's numbers, the queue, the failures
      await page.click('#drTabs [data-dr="performance"]');
      await page.waitForFunction(() => document.querySelectorAll("#drPerfStats .dr-stat").length === 4);
      assert.deepEqual(await shown(), ["performance"]);
      const stats = await page.$$eval("#drPerfStats .dr-stat b", (els) => els.map((e) => e.textContent.trim()));
      assert.deepEqual(stats, ["97.0%", "1000 ms", "50 tok/s", "95.0%"], stats.join(" | "));
      assert.equal((await page.locator("#drBusyHead").textContent()).trim(), w.busy);
      const busy = await page.locator("#drBusy").textContent();
      assert(busy.includes("7"), busy);
      // the queue is one row: both the running and the in-flight numbers in it
      assert.equal(await page.locator("#drBusy .row").count(), 1);
      assert(busy.includes("2"), busy);
      assert.equal((await page.locator("#drFailHead").textContent()).trim(), w.fail);
      const fails = await page.$$eval("#drFails .row .right", (els) => els.map((e) => e.textContent.trim()));
      assert.deepEqual(fails, ["2×", "1×"], fails.join(" | "));
      // a failure is coloured, and its facts line says when it was last seen
      const failRow = page.locator("#drFails .row").first();
      assert(await failRow.evaluate((e) => e.classList.contains("dr-bad")));
      assert(await failRow.locator(".dr-facts").textContent().then((s) => s.length > 0));
      // the period strip asks for another period
      assert(state.ledgerReads.every((q) => q.includes("period=30d")), JSON.stringify(state.ledgerReads));
      await page.click(`#drPeriod button:has-text("${w.today}")`);
      for (let i = 0; i < 60 && !state.ledgerReads.some((q) => q.includes("period=today")); i++) await page.waitForTimeout(50);
      assert(state.ledgerReads.some((q) => q.includes("period=today")), JSON.stringify(state.ledgerReads));

      // the host tab: this process, and what is not collected
      await page.click('#drTabs [data-dr="host"]');
      await page.waitForFunction(() => document.querySelectorAll("#drHostStats .dr-stat").length === 4);
      assert.deepEqual(await shown(), ["host"]);
      const host = await page.locator("#drHostStats").textContent();
      assert(host.includes("186 MB") && host.includes("42"), host);
      const proc = await page.locator("#drProc").textContent();
      assert(proc.includes("agent"), proc);
      // the process behind the page is named over its numbers
      const procId = await page.locator("#drProcId").textContent();
      assert(procId.includes("magpie"), procId);

      // Copy diagnosis: what the page says, as text
      await page.click('#drTabs [data-dr="verdict"]');
      await page.locator("#drCopyDiag").click();
      for (let i = 0; i < 60 && !state.copies.length; i++) await page.waitForTimeout(50);
      assert.equal(state.copies.length, 1, "one copy, from the /api/copy the page posts to");
      assert(state.copies[0].text.includes(w.gateway), state.copies[0].text);

      assert.deepEqual(errors, []);
      await page.close();
    });
  }
}
