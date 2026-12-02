// Run with Node's test runner and Playwright on the module path; see README.md.
// The Doctor page's Models tab: each provider's models, their settled
// capability letters and last automatic check, the models a desktop app on
// this computer lists and magpie does not, a search that narrows the rows,
// and Test models / Test capabilities sending provider/test with Stop via
// provider/teststop without saving anything. Five languages, Chromium and
// WebKit; every API answer is a fixture.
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
    if (url.pathname === "/api/provider/test") {
      const b = req.postDataJSON();
      state.tests.push(b);
      if (state.holdTest) await new Promise((go) => (state.release = go));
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
  en: { models: "Doctor tab: Models", sub: "Each provider's models, their answers and capabilities; test buttons send real requests.",
    none: "No provider has models to show.", testM: "Test models", testC: "Test capabilities", stop: "Stop",
    why: "A classifier's models aren't sent test requests: Test under Endpoints asks Jev's endpoint for them.",
    settled: "Probe answered, no detail", failed: "failed", every: "checked every 7 day(s)", capT: "T — tools answered yes", capV: "V — vision answered yes", capS: "S — streaming answered no",
    catMiss: "On DuMate's list, not here: model-local-only", noMatch: "No model matches “nothing-here”." },
  zh: { models: "模型", sub: "每个供应商的模型、应答与能力；测试按钮会发送真实请求。",
    none: "没有可展示模型的供应商。", testM: "Test models", testC: "Test capabilities", stop: "Stop",
    why: "分类器模型不单独发测试请求：「端点」下的「测试」会向 Jev 端点检测它们。",
    settled: "已探明", failed: "失败", every: "每 7 天检查一次", capT: "T — 工具调用成功", capV: "V — 图片识别成功", capS: "S — 流式应答失败",
    catMiss: "DuMate 的清单里有、这里没有：model-local-only", noMatch: "没有匹配“nothing-here”的模型。" },
  "zh-TW": { models: "模型", sub: "每個供應商的模型、應答與能力；測試按鈕會傳送真實請求。",
    settled: "已探明", failed: "失敗", every: "每 7 天檢查一次", capT: "T — 工具呼叫成功", capV: "V — 圖片辨識成功", capS: "S — 串流應答失敗",
    catMiss: "DuMate 的清單裡有、這裡沒有：model-local-only", noMatch: "沒有符合「nothing-here」的模型。" },
  ja: { models: "モデル", sub: "各プロバイダーのモデル、応答と能力。テストボタンは実際のリクエストを送信します。",
    settled: "確認済み", failed: "失敗", every: "7 日ごとに確認", capT: "T — ツール呼び出し成功", capV: "V — 画像認識成功", capS: "S — ストリーミング応答失敗",
    catMiss: "DuMate の一覧にあり、ここにはありません：model-local-only", noMatch: "「nothing-here」に一致するモデルはありません。" },
  de: { models: "Modelle", sub: "Modelle, Antworten und Fähigkeiten jedes Anbieters; die Testknöpfe senden echte Anfragen.",
    settled: "Geprüft", failed: "fehlgeschlagen", every: "Alle 7 Tage geprüft", capT: "T — Werkzeugaufruf erfolgreich", capV: "V — Bilderkennung erfolgreich", capS: "S — Streaming-Antwort fehlgeschlagen",
    catMiss: "In DuMates Liste, hier nicht: model-local-only", noMatch: "Kein Modell passt zu „nothing-here“." },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: the Doctor Models tab shows models, caps and capProbe`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) await t.test(lang, async () => {
      const w = W[lang];
      const state = { tests: [], stops: [] };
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
      assert.equal((await cards.nth(0).locator(".dr-mrow:not(.dr-mhead)").count()), 3, "every model, on or off");
      assert.deepEqual(await cards.nth(0).locator(".dr-mrow:not(.dr-mhead) .dr-mname .name").allTextContents(), ["Text", "Vision", "Off"]);
      // saved caps as T/V/S badges with doctor-owned hover words
      const titles = await cards.nth(0).locator(".dr-mrow:not(.dr-mhead)").nth(0).locator(".badge.cap").evaluateAll((els) => els.map((e) => e.textContent + "|" + e.title));
      assert.deepEqual(titles, ["T|" + w.capT, "S|" + w.capS]);
      // capProbe's shared line: said, date and the interval in the page's language
      const okCheck = (await cards.nth(0).locator(".dr-mrow:not(.dr-mhead)").nth(0).locator(".dr-mcheck").textContent()).trim();
      assert(okCheck.includes(w.every), okCheck);
      assert(!okCheck.startsWith(w.failed), okCheck);
      const badCheck = (await cards.nth(0).locator(".dr-mrow:not(.dr-mhead)").nth(1).locator(".dr-mcheck").textContent()).trim();
      assert(badCheck.startsWith(w.failed) && badCheck.includes(w.every), badCheck);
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
          if (await page.evaluate(() => [...document.querySelectorAll(".dr-mrow")]
            .some((r) => r.querySelector(".badge.cap")?.title.includes("V — vision answered no")))) break;
          await page.waitForTimeout(50);
        }
        const gotCaps = await page.locator(".dr-mrow .badge.cap").evaluateAll((els) => els.map((x) => x.textContent + "|" + x.title));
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

  // the models a desktop app on this computer lists and magpie does not, and
  // the search that narrows the rows: the models tab without the whole page
  test(`${engine}: the Doctor Models tab searches and names a local list's missing models`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const state = {
      tests: [], stops: [],
      catalogs: [{ app: "DuMate", provider: "relay", source: "C:/opencode.json", models: [{ id: "model-text" }, { id: "model-local-only" }] }],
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
    await page.waitForFunction(() => !!document.querySelector("#drModelList .dr-cat-miss"));
    assert.equal((await cards.nth(0).locator(".dr-cat-miss").textContent()).trim(), W.en.catMiss);
    // search narrows the rows and the cards
    await page.locator("#drModelSearch").fill("vision");
    await page.waitForFunction(() => document.querySelectorAll("#drModelList .dr-model-card").length === 1);
    assert.deepEqual(await page.locator("#drModelList .dr-mrow:not(.dr-mhead) .dr-mname .name").allTextContents(), ["Vision"]);
    // a provider whose own name matches keeps all its models
    await page.locator("#drModelSearch").fill("classifier");
    await page.waitForFunction(() => document.querySelectorAll("#drModelList .dr-model-card").length === 1
      && document.querySelector("#drModelList .dr-model-card .dr-head b")?.textContent === "Classifier");
    assert.equal((await page.locator("#drModelList .dr-mrow:not(.dr-mhead)").count()), 1);
    // nothing matching says so
    await page.locator("#drModelSearch").fill("nothing-here");
    await page.waitForFunction(() => !document.querySelector("#drNoModelMatch")?.hidden);
    assert.equal((await page.locator("#drNoModelMatch").textContent()).trim(), W.en.noMatch);
    assert.deepEqual(errors, []);
    await page.close();
  });
}
