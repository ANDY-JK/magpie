// Run with Node's test runner and Playwright on the module path; see README.md.
// The Doctor page's Models and Ranking tabs, added after the Exceptions page
// was reviewed: the Models tab says each provider's models, their settled
// capability letters and last automatic check, and sends provider/test with
// Stop via provider/teststop without saving anything; the Ranking tab shows
// Usage's standings read-only from the shared rank-view.js renderer, with the
// period and the reader's time zone on the read and no Remove button. Five
// languages, Chromium and WebKit; every API answer is a fixture.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

const PROVIDERS = [
  {
    id: "relay", name: "Relay", models: [
      { id: "model-text", name: "Text", on: true },
      { id: "model-vision", name: "Vision", on: true },
      { id: "model-off", name: "Off", on: false },
    ],
    caps: { "model-text": { tools: "yes", stream: "no" }, "model-vision": { vision: "yes" } },
    capProbe: { models: {
      "model-text": { at: new Date(Date.now() - 60e3).toISOString(), ok: true, interval: 7 * 86400000 },
      "model-vision": { at: new Date(Date.now() - 120e3).toISOString(), ok: false, interval: 7 * 86400000 },
    } },
    keyList: [],
  },
  {
    id: "clf", name: "Classifier", modelTest: "decide", decide: true, deciders: ["jev-classify"],
    models: [{ id: "jev-classify", name: "Jev", on: true }], keyList: [],
  },
];
const RANK = {
  period: "today",
  tier: { needs: 5, days: 7, calls: 100, errors: 0.2, still: 9 },
  providers: [{
    id: "relay", name: "Relay", rank: 1, grade: "A", score: 92,
    tags: [{ key: "served", tone: "good" }],
    calls: 400, errors: 20, retried: 3, timed: 100, ttft_ms: 250, decode_ms: 1000, decode_out: 8000,
    cost: 2.5, input: 100000, cache_read: 50000, cache_write: 10000,
    recentCalls: 30, recentErrors: 12, drop: false,
    parts: [{ key: "served", points: 23, most: 25 }, { key: "stood", points: 22, most: 25 }, { key: "fast", points: 20, most: 25 }, { key: "soon", points: 21, most: 25 }],
    models: [{ model: "model-text", name: "Text", grade: "A", score: 60, calls: 200, errors: 8, parts: [{ key: "served", points: 23, most: 25 }] }],
  }],
  models: [{ model: "model-text", name: "Text", grade: "A", score: 60, calls: 200, errors: 8, parts: [{ key: "served", points: 23, most: 25 }] }],
};

function server(state, opts = {}) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${opts.lang || "en"}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang: opts.lang || "en", theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: state.emptyProviders ? [] : PROVIDERS, presets: [], excluded: [], gateway: { running: true } });
    if (url.pathname === "/api/usage/requests") return json({ rows: [], total: 0, offset: 0 });
    if (url.pathname === "/api/doctor/model-catalogs") return json({ catalogs: state.catalogs || [] });
    if (url.pathname === "/api/usage/rank") {
      state.rankReads.push(url.searchParams.toString());
      return json(state.emptyRank ? { period: "today", tier: RANK.tier, providers: [] } : RANK);
    }
    if (url.pathname === "/api/provider/test") {
      const b = req.postDataJSON();
      state.tests.push(b);
      if (state.holdTest) await new Promise((go) => state.release = go);
      if (b.caps) return json({ results: [{ model: "model-vision", caps: { tools: "yes", vision: "no", stream: "yes" } }] });
      return json({ results: [{ model: "model-text" }] });
    }
    if (url.pathname === "/api/provider/teststop") { state.stops.push(req.postDataJSON()); return json({ stopped: true }); }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const W = {
  en: { models: "Doctor tab: Models", rank: "Doctor tab: Ranking", sub: "Each provider's models, their answers and capabilities; test buttons send real requests.",
    none: "No provider has models to show.", testM: "Test models", testC: "Test capabilities", stop: "Stop",
    why: "A classifier's models aren't sent test requests: Test under Endpoints asks Jev's endpoint for them.",
    settled: "Probe answered, no detail", failed: "failed", every: "checked every 7 day(s)", capT: "T — tools answered yes", capV: "V — vision answered yes", capS: "S — streaming answered no" },
  zh: { models: "模型", rank: "排名", sub: "每个供应商的模型、应答与能力；测试按钮会发送真实请求。",
    none: "没有可展示模型的供应商。", testM: "Test models", testC: "Test capabilities", stop: "Stop",
    why: "分类器模型不单独发测试请求：「端点」下的「测试」会向 Jev 端点检测它们。",
    settled: "已探明", failed: "失败", every: "每 7 天检查一次", capT: "T — 工具调用成功", capV: "V — 图片识别成功", capS: "S — 流式应答失败" },
  "zh-TW": { models: "模型", rank: "排名", sub: "每個供應商的模型、應答與能力；測試按鈕會傳送真實請求。",
    settled: "已探明", failed: "失敗", every: "每 7 天檢查一次", capT: "T — 工具呼叫成功", capV: "V — 圖片辨識成功", capS: "S — 串流應答失敗" },
  ja: { models: "モデル", rank: "ランキング", sub: "各プロバイダーのモデル、応答と能力。テストボタンは実際のリクエストを送信します。",
    settled: "確認済み", failed: "失敗", every: "7 日ごとに確認", capT: "T — ツール呼び出し成功", capV: "V — 画像認識成功", capS: "S — ストリーミング応答失敗" },
  de: { models: "Modelle", rank: "Rangliste", sub: "Modelle, Antworten und Fähigkeiten jedes Anbieters; die Testknöpfe senden echte Anfragen.",
    settled: "Geprüft", failed: "fehlgeschlagen", every: "Alle 7 Tage geprüft", capT: "T — Werkzeugaufruf erfolgreich", capV: "V — Bilderkennung erfolgreich", capS: "S — Streaming-Antwort fehlgeschlagen" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: the Doctor Models tab shows models, caps and capProbe`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) await t.test(lang, async () => {
      const w = W[lang];
      const state = { tests: [], stops: [], rankReads: [] };
      const page = await (await browser.newContext({ viewport: { width: 1000, height: 900 }, reducedMotion: "reduce", locale: lang })).newPage();
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("http://magpie.test/**", server(state, { lang }));
      await page.goto("http://magpie.test/");
      await page.locator('[data-view="doctor"]').click();
      await page.locator('#drTabs button[data-dr="models"]').click();
      await page.waitForFunction(() => document.querySelectorAll("#drModelList .dr-model-card").length === 2);
      assert.equal((await page.locator("#drTabs button[data-dr='models']").textContent()).trim(), w.models);
      assert.equal((await page.locator("#drModelTitle").textContent()).trim(), w.models);
      assert.equal((await page.locator("#drModelSub").textContent()).trim(), w.sub);
      const cards = page.locator("#drModelList .dr-model-card");
      assert.equal((await cards.nth(0).locator(".dr-model-row").count()), 3, "every model, on or off");
      assert.deepEqual(await cards.nth(0).locator(".dr-model-row > .who > .name").allTextContents(), ["Text", "Vision", "Off"]);
      // saved caps as T/V/S badges with doctor-owned hover words
      const titles = await cards.nth(0).locator(".dr-model-row").nth(0).locator(".badge.cap").evaluateAll((els) => els.map((e) => e.textContent + "|" + e.title));
      assert.deepEqual(titles, ["T|" + w.capT, "S|" + w.capS]);
      // capProbe's shared line: said, date and the interval in the page's language
      const probe = cards.nth(0).locator(".dr-model-row").nth(0).locator(".dr-rest");
      assert.equal((await probe.locator(".sub").textContent()).trim(), w.settled);
      assert.equal((await probe.locator(".hint").textContent()).trim(), w.every);
      assert.equal((await cards.nth(0).locator(".dr-model-row").nth(1).locator(".dr-rest .sub").textContent()).trim(), w.failed);
      // the classifier says why instead of offering a test
      assert.equal((await cards.nth(1).locator(".dr-model-why").count()), 1);
      if (w.why) assert.equal((await cards.nth(1).locator(".dr-model-why").textContent()).trim(), w.why);
      if (lang === "en") {
        // Test models and Test capabilities post the same provider/test the
        // editor uses, but nothing is saved (no provider/caps, no storage)
        const acts = cards.nth(0).locator(".dr-model-acts button");
        assert.deepEqual(await acts.allTextContents(), [w.testM, w.testC]);
        await acts.nth(0).click();
        for (let i = 0; i < 60 && !state.tests.length; i++) await page.waitForTimeout(50);
        assert.equal(state.tests[0].id, "relay");
        assert.deepEqual(state.tests[0].test, ["model-text", "model-vision"]);
        assert.equal(state.tests[0].caps, undefined);
        assert.ok(state.tests[0].run);
        for (let i = 0; i < 200 && (await acts.nth(1).isDisabled()); i++) await page.waitForTimeout(50);
        await acts.nth(1).click();
        for (let i = 0; i < 60 && state.tests.length < 2; i++) await page.waitForTimeout(50);
        assert.equal(state.tests[1].caps, true);
        // the caps result changes only this tab's row, not a saved config
        for (let i = 0; i < 200; i++) {
          if (await page.evaluate(() => [...document.querySelectorAll(".dr-model-row")]
            .some((r) => r.querySelector(".badge.cap")?.title.includes("V — vision answered no")))) break;
          await page.waitForTimeout(50);
        }
        const gotCaps = await page.locator(".dr-model-row .badge.cap").evaluateAll((els) => els.map((x) => x.textContent + "|" + x.title));
        assert.equal(gotCaps.some((x) => x.includes("V — vision answered no")), true, "caps result updates only this tab's row: " + JSON.stringify({ gotCaps, tests: state.tests }));
        assert.equal(await page.evaluate(() => localStorage.getItem("magpie.rankBy")), null);
        // Stop aborts and posts teststop; its failure is swallowed. Hold the
        // answer so the run is still in flight when Stop is pressed.
        for (let i = 0; i < 200 && (await acts.nth(1).isDisabled()); i++) await page.waitForTimeout(50);
        const beforeStop = state.tests.length;
        state.holdTest = true;
        await acts.nth(1).click();
        for (let i = 0; i < 200 && state.tests.length <= beforeStop; i++) await page.waitForTimeout(50);
        for (let i = 0; i < 200 && (await acts.nth(1).textContent()).trim() !== "Stop"; i++) await page.waitForTimeout(50);
        await acts.nth(1).click();
        for (let i = 0; i < 60 && !state.stops.length; i++) await page.waitForTimeout(50);
        assert.equal(state.stops[0].run, state.tests[beforeStop].run, "stop uses the run it just started");
        state.release?.();
      }
      assert.deepEqual(errors, []);
      await page.context().close();
    });
  });

  // the Models tab's search, and the local catalog's models that magpie
  // doesn't list: a provider with no models at all still says what its
  // desktop app has, and a search narrows rows and cards without writing
  test(`${engine}: the Doctor Models tab searches and names a local list's missing models`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const state = {
      tests: [], stops: [], rankReads: [],
      catalogs: [{ app: "DuMate", provider: "relay", source: "C:/opencode.json",
        models: [{ id: "model-text" }, { id: "model-local-only" }] }],
    };
    const page = await (await browser.newContext({ viewport: { width: 1000, height: 900 }, reducedMotion: "reduce", locale: "en-US" })).newPage();
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("http://magpie.test/**", server(state, { lang: "en" }));
    await page.goto("http://magpie.test/");
    await page.locator('[data-view="doctor"]').click();
    await page.locator('#drTabs button[data-dr="models"]').click();
    await page.waitForFunction(() => document.querySelectorAll("#drModelList .dr-model-card").length === 2);
    const cards = page.locator("#drModelList .dr-model-card");
    assert.equal((await cards.nth(0).locator(".dr-cat-miss").textContent()).trim(),
      "On DuMate's list, not here: model-local-only");
    // search narrows the rows and the cards
    await page.locator("#drModelSearch").fill("vision");
    await page.waitForFunction(() => document.querySelectorAll("#drModelList .dr-model-card").length === 1);
    assert.deepEqual(await page.locator("#drModelList .dr-model-row > .who > .name").allTextContents(), ["Vision"]);
    // a provider whose own name matches keeps all its models
    await page.locator("#drModelSearch").fill("classifier");
    await page.waitForFunction(() => document.querySelectorAll("#drModelList .dr-model-card").length === 1
      && document.querySelector("#drModelList .dr-model-card .dr-head b")?.textContent === "Classifier");
    assert.equal((await page.locator("#drModelList .dr-model-row").count()), 1);
    // nothing matching says so, and no saved words are written
    await page.locator("#drModelSearch").fill("nothing-here");
    await page.waitForFunction(() => !document.querySelector("#drNoModelMatch")?.hidden);
    assert.equal((await page.locator("#drNoModelMatch").textContent()).trim(), "No model matches “nothing-here”.");
    assert.equal(await page.evaluate(() => localStorage.getItem("magpie.period")), null);
    assert.deepEqual(errors, []);
    await page.close();
  });

  test(`${engine}: the Doctor Rank tab reads Usage's standings read-only`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const state = { tests: [], stops: [], rankReads: [] };
    const page = await (await browser.newContext({ viewport: { width: 1000, height: 900 }, reducedMotion: "reduce", locale: "en" })).newPage();
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("http://magpie.test/**", server(state, { lang: "en" }));
    await page.goto("http://magpie.test/");
    await page.locator('[data-view="doctor"]').click();
    await page.locator('#drTabs button[data-dr="rank"]').click();
    await page.locator("#drRankPane .rank-card").waitFor();
    assert.equal((await page.locator("#drRankTitle").textContent()).trim(), "Doctor tab: Ranking");
    assert.deepEqual(await page.locator("#drRankPeriod button").allTextContents(), ["Today", "7 days", "30 days", "All"]);
    assert.equal((await page.locator("#drRankPane .rank-card .rank-name").textContent()).trim(), "Relay");
    assert.equal((await page.locator("#drRankPane .rank-score").textContent()).trim(), "92 points");
    assert.equal((await page.locator("#drRankPane .rank-card > .rank-details .rank-part").count()), 4);
    // the tier's "still" days reach the failure-rate tooltip (9, not 7)
    const rate = page.locator("#drRankPane .rank-card > .rank-details .rank-metric").filter({ hasText: "Failure rate" });
    assert.equal(await rate.getAttribute("title"), "Last 9 days: 30 requests, 12 failed");
    // no Remove button: the Doctor's standings are read-only
    assert.equal(await page.locator("#drRankPane button.danger-fill").count(), 0);
    // the shared sub-switch flips provider <-> model, without writing storage
    assert.equal(await page.locator("#drRankPane .rank-card .rank-model").count(), 1, "the provider card lists its models");
    await page.locator("#drRankPane .dr-rank-by button", { hasText: "Rank by model" }).click();
    assert.equal(await page.locator("#drRankPane > .rank-list > .rank-model").count(), 1);
    assert.equal(await page.locator("#drRankPane > .rank-list > .rank-card").count(), 0);
    assert.equal(await page.evaluate(() => localStorage.getItem("magpie.rankBy")), null);
    // the read carries the period and the reader's tz, as Usage's does
    const tz = await page.evaluate(() => Intl.DateTimeFormat().resolvedOptions().timeZone);
    assert.equal(state.rankReads[0], "period=today" + (tz ? "&tz=" + encodeURIComponent(tz) : ""));
    await page.locator("#drRankPeriod button", { hasText: "7 days" }).click();
    for (let i = 0; i < 60 && state.rankReads.length < 2; i++) await page.waitForTimeout(50);
    assert.equal(state.rankReads[1], "period=7d" + (tz ? "&tz=" + encodeURIComponent(tz) : ""));
    await page.locator("#drRankPeriod button", { hasText: "All" }).click();
    for (let i = 0; i < 60 && state.rankReads.length < 3; i++) await page.waitForTimeout(50);
    assert.equal(state.rankReads[2], "period=all" + (tz ? "&tz=" + encodeURIComponent(tz) : ""));
    // switching away cancels nothing that redraws a hidden tab
    await page.locator('#drTabs button[data-dr="unrest"]').click();
    assert.equal(await page.locator("#drPart-rank").isVisible(), false);
    assert.deepEqual(errors, []);
    await page.close();

    // empty states: no providers with models, no standings
    const emptyState = { tests: [], stops: [], rankReads: [], emptyProviders: true, emptyRank: true };
    const p2 = await (await browser.newContext({ viewport: { width: 1000, height: 900 }, reducedMotion: "reduce", locale: "en" })).newPage();
    await p2.route("http://magpie.test/**", server(emptyState, { lang: "en" }));
    await p2.goto("http://magpie.test/");
    await p2.locator('[data-view="doctor"]').click();
    await p2.locator('#drTabs button[data-dr="models"]').click();
    await p2.waitForFunction(() => !document.querySelector("#drNoProviders")?.hidden);
    assert.equal((await p2.locator("#drNoProviders").textContent()).trim(), W.en.none);
    await p2.locator('#drTabs button[data-dr="rank"]').click();
    await p2.locator("#drRankPane .rank-empty").waitFor();
    assert.equal((await p2.locator("#drRankPane .rank-empty").textContent()).trim(), "No provider has enough gateway calls here in this period.");
    assert.equal(await p2.locator("#drRankPane button.danger-fill").count(), 0);
    await p2.close();
  });
}
