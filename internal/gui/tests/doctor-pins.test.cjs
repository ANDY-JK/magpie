// Run with Node's test runner and Playwright on the module path; see README.md.
// An agent set to one provider's model has no other provider to fall back on:
// when that provider can't answer (switched off, resting, or its model list
// refused) the Doctor says so in words, in the verdict, and offers nothing to
// click there — the change belongs to the agent's own page.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

const providers = [
  {
    id: "dead", name: "Dead Relay", icon: "generic", chat: "", responses: "", anthropic: "", catalog: "",
    models: [], agents: [], fallback: [], headers: {}, key: { set: false }, keyList: [], off: true,
    account: { logins: [] }, caps: {}, capProbe: { models: {} }, balanceToken: { takes: false, set: false }, proxy: "",
  },
];

const state = {
  agents: [
    {
      id: "vscode", name: "VS Code", icon: "vscode", path: "",
      fields: [{ key: "model", label: "Model", value: "dead/deepseek-v4.1-flash", options: [] }],
    },
    {
      id: "claude", name: "Claude Code", icon: "claude", path: "",
      fields: [{ key: "model", label: "Model", value: "group/never-stuck", options: [] }],
    },
  ],
  profiles: [],
  settings: {},
};

function server(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json({ providers, presets: [], excluded: [], gateway: { running: true }, unmoved: [] });
    if (url.pathname === "/api/usage/rank") return json({ period: "30d", providers: [] });
    if (url.pathname === "/api/usage/requests") return json({ rows: [], total: 0, offset: 0 });
    if (url.pathname === "/api/usage/hourly") return json({ hours: 24, points: [] });
    if (url.pathname === "/api/doctor/availability") return json({ day: "today", turns: 3, recovered: 0, lost: 0 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const type = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType: type }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: an agent pinned to a provider that can't answer is named, with nothing to click`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 1000, height: 900 }, reducedMotion: "reduce", locale: lang === "zh" ? "zh-CN" : "en-US" })).newPage();
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("http://magpie.test/**", server(lang));
      await page.goto("http://magpie.test/");
      await page.locator('[data-view="doctor"]').click();
      await page.locator("#view-doctor").waitFor();
      await page.waitForFunction(() => !document.querySelector("#drPinSec")?.hidden, null, { timeout: 15000 });

      const head = (await page.locator("#drPinHead").textContent()).trim();
      assert(head === (lang === "zh" ? "只用一个供应商的 agent" : "Agents with only one provider"), `the section's name: ${head}`);
      const line = (await page.locator("#drPins .row").first().textContent()).trim();
      assert(line.includes("VS Code"), `the pinned agent: ${line}`);
      assert(line.includes("Dead Relay"), `its provider: ${line}`);
      if (lang === "zh") assert(line.includes("供应商已停用"), `why, in Chinese: ${line}`);
      else assert(/provider is off/i.test(line), `why: ${line}`);
      // the group-pinned agent is no pin, and the section has no button: the
      // page reports, the agent's own page makes the change
      assert.equal(await page.locator("#drPins .row").count(), 1, "only the pinned agent is listed");
      assert.equal(await page.locator("#drPins button").count(), 0, "the section offers nothing to click");
      assert.deepEqual(errors, []);
    });
  }
}
