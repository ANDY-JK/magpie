// The Doctor page's Models tab: rows carry health (grade+score from the
// period's model stats, "—" when the period held too few calls to rank),
// context/output, calls, success/fail and first token/speed; a facts line
// under each row has the score parts, failure causes, the upstream model name
// and the specs; the provider's dropdown opens its turned-off models; one
// "Test all" asks each used model's answer + T·V·S + self-report, ticking each
// row. Five languages, Chromium and WebKit; every API answer is a fixture.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const ago = (m) => new Date(Date.now() - m * 60000).toISOString();

const PROVIDERS = [
  {
    id: "relay", name: "Relay", models: [
      { id: "model-text", name: "Text", on: true, context: 131072, output: 8192, inputs: ["text", "image"], outputs: ["text"], efforts: ["low", "high"], released: "2025-01-01", api: "openai", wire: "text-upstream" },
      { id: "model-vision", name: "Vision", on: true },
      { id: "model-off", name: "Off", on: false },
    ],
    caps: { "model-text": { tools: "yes", stream: "no" }, "model-vision": { vision: "yes" } },
    capProbe: { models: { "model-text": { at: ago(60), ok: true, interval: 7 * 86400000, identity: "I am glm-4-flash-air", identityMatch: "different" } } },
    keyList: [],
  },
  {
    id: "clf", name: "Classifier", modelTest: "decide", decide: true, deciders: ["jev-classify"],
    models: [{ id: "jev-classify", name: "Jev", on: true }], keyList: [],
  },
];
const PART = [["served", 23], ["stood", 25], ["fast", 22], ["soon", 22]].map(([key, points]) => ({ key, points, most: 25 }));
// /api/model-stats answers by "provider/model", as periodModelStats builds it.
// model-vision has calls and a timed speed but no score: the ranking left it
// under its gate, and the page must still show its numbers.
const STATS = {
  "relay/model-text": { calls: 10, errors: 1, timed: 9, ttft: 400, tps: 50, score: 92, grade: "A", parts: [...PART, { key: "fresh", points: 12, most: 15 }], causes: [{ key: "rate_limit", count: 1 }, { key: "notice", count: 2 }] },
  "relay/model-vision": { calls: 20, errors: 0, timed: 18, ttft: 500, tps: 33 },
  "clf/jev-classify": { calls: 3, errors: 0, timed: 0 },
};

function server(state, opts = {}) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (d) => route.fulfill({ json: d });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: 'window.bootPrefs = {lang:"' + (opts.lang || "en") + '",theme:"light",web:true};' });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang: opts.lang || "en", theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: state.emptyProviders ? [] : PROVIDERS, presets: [], excluded: [], gateway: { running: true } });
    if (url.pathname === "/api/model-stats") { state.statsPeriods.push(url.searchParams.get("period")); return json(state.stats || STATS); }
    if (url.pathname === "/api/doctor/model-catalogs") return json({ catalogs: state.catalogs || [] });
    if (url.pathname === "/api/provider/test") {
      const b = req.postDataJSON();
      state.tests.push(b);
      if (state.holdTest) await new Promise((go) => (state.releases ||= []).push(go));
      const byModel = new Map();
      for (const m of b.test || []) byModel.set(m, { model: m });
      if (b.caps) for (const [m, r] of byModel) r.caps = m === "model-vision" ? { tools: "yes", vision: "no", stream: "yes" } : { tools: "yes", stream: "yes" };
      if (b.identity) for (const [m, r] of byModel) {
        r.identity = m === "model-vision" ? "I am glm-4-flash-air" : "I am " + m;
        r.identityMatch = m === "model-vision" || m === "model-text" ? "different" : "same";
      }
      if (state.failVision && byModel.has("model-vision")) {
        const r = byModel.get("model-vision");
        delete r.caps;
        delete r.identity;
        delete r.identityMatch;
        r.error = "rate limited";
      }
      return json({ results: [...byModel.values()] });
    }
    if (url.pathname === "/api/provider/caps") { state.capsPosts.push(req.postDataJSON()); return json({}); }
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

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: the Doctor Models tab wraps a row's numbers and facts`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) await t.test(lang, async () => {
      const state = { tests: [], stops: [], statsPeriods: [], releases: [], capsPosts: [], failVision: false };
      const page = await (await browser.newContext({ viewport: { width: 1000, height: 900 }, reducedMotion: "reduce", locale: lang })).newPage();
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("http://magpie.test/**", server(state, { lang }));
      await page.goto("http://magpie.test/");
      await page.locator('[data-view="doctor"]').click();
      await page.locator('#drTabs button[data-dr="models"]').click();
      await page.waitForFunction(() => document.querySelectorAll("#drModelList .dr-model-card").length === 2);
      await page.waitForFunction(() => document.querySelector("#drModelList .dr-mrow[data-dr-model='model-text'] .dr-hcell")?.textContent.includes("92"));
      const cards = page.locator("#drModelList .dr-model-card");
      // the button says how many models it would ask, in every language
      const TEST_LABEL = { en: "Test 2 models", zh: "测试 2 个模型", "zh-TW": "測試 2 個模型", ja: "2 件のモデルをテスト", de: "2 Modelle testen" };
      assert.equal((await cards.nth(0).locator(".dr-testbtn").textContent()).trim(), TEST_LABEL[lang], "the count on the button in " + lang);
      // the used models only; the turned-off one waits behind the dropdown
      assert.equal(await cards.nth(0).locator(".dr-mblock:not(.dr-off)").count(), 2);
      assert.deepEqual(await cards.nth(0).locator(".dr-mrow:not(.dr-mhead) .dr-mname .name").allTextContents(), ["Text", "Vision"]);
      assert.equal(await cards.nth(1).locator(".dr-mrow:not(.dr-mhead)").count(), 1);

      if (lang === "en") {
        const row = cards.nth(0).locator(".dr-mrow[data-dr-model='model-text']");
        assert((await row.locator(".dr-hcell").textContent()).includes("92"), "health grade+score");
        assert.equal((await row.locator(".dr-ctx").textContent()).trim(), "131k / 8k");
        assert.equal((await row.locator(".dr-calls").textContent()).trim(), "10");
        assert.equal((await row.locator(".dr-rate").textContent()).trim(), "90% / 1");
        assert.equal((await row.locator(".dr-speed").textContent()).trim(), "400ms / 50t/s");
        const facts = await cards.nth(0).locator(".dr-mblock:not(.dr-off)").first().locator(".dr-facts").textContent();
        for (const need of ["served 23", "fresh 12", "rate_limit 1", "Vendor updating 2", "text/image", "openai", "text-upstream"]) assert(facts.includes(need), "facts have " + need + ": " + facts);
        // the self-report names another model: the ≠ flag beside the grade,
        // and the warning in the facts line
        assert.equal(await row.locator(".dr-mismatch").count(), 1, "the mismatch flag shows");
        assert(facts.includes("names another model"), "facts warn of the mismatch: " + facts);
        // 10 calls this period: the score is shown but marked a thin sample
        assert.equal(await row.locator(".dr-thin").count(), 1, "the small-sample marker shows");
        // the upstream name shows even when it is the model's own id
        const vrow = cards.nth(0).locator(".dr-mrow[data-dr-model='model-vision']");
        assert.equal((await vrow.locator(".dr-hcell").textContent()).trim(), "—", "unranked health is a dash");
        assert.equal((await vrow.locator(".dr-calls").textContent()).trim(), "20", "unranked calls still show");
        assert.equal((await vrow.locator(".dr-rate").textContent()).trim(), "100% / 0");
        assert.equal((await vrow.locator(".dr-speed").textContent()).trim(), "500ms / 33t/s");
        const vfacts = await cards.nth(0).locator(".dr-mblock:not(.dr-off)").nth(1).locator(".dr-facts").textContent();
        assert(vfacts.includes("Upstream model name") && vfacts.includes("model-vision"), "upstream name always shown: " + vfacts);
        // T·V·S badges (T yes, S no on Text)
        const titles = await row.locator(".badge.cap").evaluateAll((els) => els.map((e) => e.textContent + "|" + e.title));
        assert.deepEqual(titles, ["T|T — tools answered yes", "S|S — streaming answered no"]);

        // the provider's dropdown opens the turned-off models
        const drop = cards.nth(0).locator(".dr-drop");
        assert.equal(await drop.count(), 1);
        await drop.click();
        await page.waitForFunction(() => document.querySelectorAll("#drModelList .dr-mtable-off .dr-mrow:not(.dr-mhead)").length === 1);
        assert.deepEqual(await cards.nth(0).locator(".dr-mtable-off .dr-mrow:not(.dr-mhead) .dr-mname .name").allTextContents(), ["Off"]);
        await cards.nth(0).locator(".dr-drop").click();
        await page.waitForFunction(() => document.querySelectorAll("#drModelList .dr-mtable-off").length === 0);

        // the period selector re-reads the model stats for a calendar range (quarter)
        const before = state.statsPeriods.length;
        await page.locator('#drModelPeriod button[data-dp="quarter"]').click();
        for (let i = 0; i < 80 && state.statsPeriods.length <= before; i++) await page.waitForTimeout(50);
        assert(state.statsPeriods.some((p) => p && p.includes("..")), "the quarter asks a date range: " + JSON.stringify(state.statsPeriods));
        await page.waitForFunction(() => document.querySelectorAll("#drModelList .dr-model-card").length === 2);

        // one button for all: its count, a confirmation naming the real
        // requests and what they may cost, then the run
        const tb = cards.nth(0).locator(".dr-testbtn");
        assert.deepEqual(await tb.allTextContents(), ["Test 2 models"]);
        await tb.click();
        const dlg = page.locator("dialog.action-confirm");
        await dlg.waitFor({ state: "visible" });
        const asked = await dlg.textContent();
        assert(asked.includes("Test 2 models?"), "the count is confirmed: " + asked);
        for (const need of ["5 real requests", "billed", "rate limit"]) assert(asked.includes(need), "the cost is said: " + need + " in " + asked);
        await dlg.locator("button.primary").click();
        for (let i = 0; i < 120 && state.tests.length < 1; i++) await page.waitForTimeout(50);
        assert.equal(state.tests.length, 1, "one request for every model");
        const askedTest = state.tests[0];
        assert.equal(askedTest.id, "relay");
        assert.equal(askedTest.caps, true);
        assert.equal(askedTest.identity, true);
        assert.ok(askedTest.run);
        assert.deepEqual(askedTest.test, ["model-text", "model-vision"], "the one request asks every used model");
        for (let i = 0; i < 200; i++) {
          const ok = await page.evaluate(() => document.querySelectorAll("#drModelList .dr-mrow.dr-done").length >= 2
            && [...document.querySelectorAll(".dr-mrow")].some((r) => r.querySelector(".badge.cap")?.title.includes("V — vision answered no")));
          if (ok) break;
          await page.waitForTimeout(50);
        }
        assert.deepEqual(await page.locator("#drModelList .dr-mrow.dr-done .dr-tick").evaluateAll((e) => e.map((x) => x.textContent)), ["✓", "✓"]);
        assert((await page.evaluate(() => localStorage.getItem("magpie.doctor.caps") || "")).includes("vision"), "T·V·S kept");
        assert((await page.evaluate(() => localStorage.getItem("magpie.doctor.ident") || "")).includes("I am model-text"), "self-report kept");
        // the self-report and its Go verdict go with the provider too, not
        // only to the browser's own store
        for (let i = 0; i < 200 && state.capsPosts.length < 1; i++) await page.waitForTimeout(50);
        assert.equal(state.capsPosts.length, 1, "one caps post for every model");
        const posted = state.capsPosts[0].capsResults || {};
        assert(posted["model-text"] && posted["model-text"].identity === "I am model-text" && posted["model-text"].tools === "yes", "model-text kept: " + JSON.stringify(posted));
        assert(posted["model-vision"] && posted["model-vision"].identity === "I am glm-4-flash-air", "model-vision kept: " + JSON.stringify(posted));
        // the Go verdict on the model's answer, not a window guess, marks
        // the row as soon as the answer lands
        assert.equal(await cards.nth(0).locator(".dr-mrow[data-dr-model='model-vision'] .dr-mismatch").count(), 1, "the manual mismatch shows");

        // the run's summary stays, with the failed model and its reason,
        // instead of being overwritten by the read time
        let summary = "";
        for (let i = 0; i < 200; i++) {
          summary = await page.locator("#drModelList .dr-model-result").first().textContent();
          if (/passed|failed|Read/.test(summary)) break;
          await page.waitForTimeout(50);
        }
        assert(summary.includes("2 passed, 0 failed"), "the run's summary stays: " + summary);
        assert(!summary.includes("Read"), "the result isn't overwritten by the read time: " + summary);
        // the tab's own redraw (a search, the 45-second read) keeps it too
        await page.locator("#drModelSearch").fill("model");
        await page.locator("#drModelSearch").fill("");
        let kept = "";
        for (let i = 0; i < 200; i++) {
          kept = await page.locator("#drModelList .dr-model-result").first().textContent();
          if (kept.includes("passed")) break;
          await page.waitForTimeout(50);
        }
        assert(kept.includes("2 passed, 0 failed"), "the summary survives a redraw: " + kept);

        // a failed model is counted and named, with what it failed with
        state.failVision = true;
        await tb.click();
        const dlgFail = page.locator("dialog.action-confirm");
        await dlgFail.waitFor({ state: "visible" });
        await dlgFail.locator("button.primary").click();
        for (let i = 0; i < 200 && state.tests.length < 2; i++) await page.waitForTimeout(50);
        assert.equal(state.tests.length, 2, "the second run asks the models again");
        assert.deepEqual(state.tests[1].test, ["model-text", "model-vision"], "again in one request");
        let failed = "";
        for (let i = 0; i < 200; i++) {
          failed = await page.locator("#drModelList .dr-model-result").first().textContent();
          if (/passed|failed|Read/.test(failed)) break;
          await page.waitForTimeout(50);
        }
        assert(failed.includes("1 passed, 1 failed"), "the run's counts stay: " + failed);
        assert(failed.includes("model-vision") && failed.includes("rate limited"), "the failed model and why: " + failed);
        assert(!failed.includes("Read"), "the failure summary isn't overwritten: " + failed);
        assert.equal((await cards.nth(0).locator(".dr-mrow[data-dr-model='model-vision'] .dr-tick").textContent()).trim(), "✗");
        // a redraw keeps the failure counts and reasons too
        await page.locator("#drModelSearch").fill("model");
        await page.locator("#drModelSearch").fill("");
        let keptFail = "";
        for (let i = 0; i < 200; i++) {
          keptFail = await page.locator("#drModelList .dr-model-result").first().textContent();
          if (keptFail.includes("failed")) break;
          await page.waitForTimeout(50);
        }
        assert(keptFail.includes("1 passed, 1 failed") && keptFail.includes("model-vision") && keptFail.includes("rate limited"), "the failure summary survives a redraw: " + keptFail);
        state.failVision = false;

        // Stop aborts and posts teststop
        for (let i = 0; i < 200 && (await tb.isDisabled()); i++) await page.waitForTimeout(50);
        const pre = state.tests.length;
        state.holdTest = true;
        await tb.click();
        const dlgStop = page.locator("dialog.action-confirm");
        await dlgStop.waitFor({ state: "visible" });
        await dlgStop.locator("button.primary").click();
        for (let i = 0; i < 200 && state.tests.length <= pre; i++) await page.waitForTimeout(50);
        for (let i = 0; i < 200 && (await tb.textContent()).trim() !== "Stop"; i++) await page.waitForTimeout(50);
        await tb.click();
        for (let i = 0; i < 60 && !state.stops.length; i++) await page.waitForTimeout(50);
        assert.equal(state.stops.length, 1, "stop posts one teststop");
        assert.equal(state.stops[0].run, state.tests[pre].run, "the stop names the held run");
        (state.releases || []).forEach((r) => r());
        state.releases = [];
        state.holdTest = false;
      }
      assert.deepEqual(errors, []);
      await page.context().close();
    });
  });

  // the models a desktop app lists and magpie does not, and the search
  test(`${engine}: the Doctor Models tab searches and names a local list's missing models`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const state = { tests: [], stops: [], statsPeriods: [], capsPosts: [], catalogs: [{ app: "DuMate", provider: "relay", source: "C:/opencode.json", models: [{ id: "model-text" }, { id: "model-local-only" }] }] };
    const page = await (await browser.newContext({ viewport: { width: 1000, height: 900 }, reducedMotion: "reduce", locale: "en-US" })).newPage();
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("http://magpie.test/**", server(state, { lang: "en" }));
    await page.goto("http://magpie.test/");
    await page.locator('[data-view="doctor"]').click();
    await page.locator('#drTabs button[data-dr="models"]').click();
    await page.waitForFunction(() => document.querySelectorAll("#drModelList .dr-model-card").length === 2);
    const cards = page.locator("#drModelList .dr-model-card");
    await page.waitForFunction(() => !!document.querySelector("#drModelList .dr-cat-miss"));
    assert.equal((await cards.nth(0).locator(".dr-cat-miss").textContent()).trim(), "On DuMate's list, not here: model-local-only");
    await page.locator("#drModelSearch").fill("vision");
    await page.waitForFunction(() => document.querySelectorAll("#drModelList .dr-model-card").length === 1);
    assert.deepEqual(await page.locator("#drModelList .dr-mrow:not(.dr-mhead) .dr-mname .name").allTextContents(), ["Vision"]);
    await page.locator("#drModelSearch").fill("classifier");
    await page.waitForFunction(() => document.querySelectorAll("#drModelList .dr-model-card").length === 1
      && document.querySelector("#drModelList .dr-model-card .dr-head b")?.textContent === "Classifier");
    assert.equal((await page.locator("#drModelList .dr-mrow:not(.dr-mhead)").count()), 1);
    await page.locator("#drModelSearch").fill("nothing-here");
    await page.waitForFunction(() => !document.querySelector("#drNoModelMatch")?.hidden);
    assert.equal((await page.locator("#drNoModelMatch").textContent()).trim(), "No model matches “nothing-here”.");
    assert.deepEqual(errors, []);
    await page.close();
  });
}