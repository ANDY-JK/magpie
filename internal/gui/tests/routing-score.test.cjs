// Run with Node's test runner and Playwright on the module path; see README.md.
// A pool or a group saved with the score routing (routes.Score) reads as it
// is everywhere on the Routing page: the pool's routing says Score first,
// the group's card names it, the group's editor offers it with its own
// hint. None falls back to Smart (modeOf's last resort, what a routing
// nothing says falls to), and none says the "no plugin serves this
// routing" line jsRoutings gives a saved one nothing serves — rotation
// (Essential) serves score like the other ten. The provider editor's
// window offers score too, and its ROUTINGS data doesn't read a saved one
// as unserved. English and Chinese.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const models = [
  { id: "a/sol", name: "sol", providerName: "A", icon: "generic" },
  { id: "b/flash", name: "flash", providerName: "B", icon: "generic" },
];
const info = [{ id: "a/sol", ready: true }, { id: "b/flash", ready: true }];
const base = { members: ["a/sol", "b/flash"], ready: true, memberInfo: info, offers: [], shared: [] };
const pools = [{ provider: "a", name: "A", kind: "account", who: ["u@a.test"], routing: "score", affinity: "", sink: false }];
const groups = () => ({ models, pools, groups: [
  { ...base, id: "scored", name: "Scored", routing: "score" },
  { ...base, id: "plain", name: "Plain", routing: "" },
] });

const words = {
  en: { edit: "Edit", routing: "Routing", smart: "Smart", score: "Score first",
    hint: "Score first: the member scoring best of late goes first — how steadily it has answered weighs most, then its first token and how fast it writes and what it has left; one about to lose what it has at a reset goes first, one at 90% or more waits until the others can't answer, and one that failed or rests goes behind those that answered.",
    noServe: "No plugin serves this routing now" },
  zh: { edit: "编辑", routing: "路由", smart: "智能", score: "评分优先",
    hint: "评分优先：近期得分最高的成员先上——答得稳不稳分量最重，其次是首字时间、输出速度和余量多少；即将在重置时损失余量的最先，用到 90% 以上的等别人都答不上再上，上次之后失败过或正在休息的排在答上过的后面。",
    noServe: "No plugin serves this routing now" },
};

function serve(lang) {
  const state = { agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    const w = words[lang];
    test(`${engine} ${lang}: a pool or group routed by score reads as it is, not Smart`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 1100, height: 700 } })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang));
      await page.goto("http://magpie.test/?view=routing");

      // the provider editor's own data: score is among the window's
      // routings and the rotation plugin's, and jsRoutings doesn't read a
      // saved score as a routing nothing serves
      const own = await page.evaluate(() => ({
        offered: ROUTINGS.some(([id]) => id === "score"),
        rotation: ROTATION.has("score"),
        unserved: jsRoutings("score").some(([id]) => id === "score"),
      }));
      assert.deepEqual(own, { offered: true, rotation: true, unserved: false });
      await page.waitForFunction((s) => !document.documentElement.innerText.includes(s), w.noServe);

      // the pool row: score selected, by its name (the Routing segs are
      // the row's first, before Stays and Rate limited)
      const pool = page.locator(".rt-pool", { hasText: "A" });
      await pool.waitFor();
      assert.equal(await pool.locator(".segs").first().locator(".opt.on").textContent(), w.score);

      // the group card: the score routing named, Smart's only on a Smart group
      const card = page.locator(".rt-group", { hasText: "Scored" });
      await card.waitFor();
      assert.equal(await card.locator(".tag").first().textContent(), w.score);
      assert.equal(await page.locator(".rt-group", { hasText: "Plain" }).locator(".tag").first().textContent(), w.smart);

      // the editor: score among the routings, picked, with its own hint —
      // Smart's hint is another one, so the fallback isn't speaking for score
      await card.locator("button", { hasText: w.edit }).click();
      const ed = page.locator(".rt-gedit");
      const row = ed.locator("label", { hasText: new RegExp(`^${w.routing}$`) }).locator("xpath=following-sibling::div[1]");
      assert.equal(await row.locator(".segs .opt.on").textContent(), w.score);
      assert.equal(await row.locator(".hint").first().textContent(), w.hint);
      await row.locator(".segs .opt", { hasText: w.smart }).click();
      assert.notEqual(await row.locator(".hint").first().textContent(), w.hint);
      await row.locator(".segs .opt", { hasText: w.score }).click();
      assert.equal(await row.locator(".hint").first().textContent(), w.hint);
      assert.deepEqual(errors, []);
    });
  }
}
