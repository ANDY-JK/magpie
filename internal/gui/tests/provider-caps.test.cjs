// Run with Node's test runner and Playwright on the module path; see README.md.
// The owner (11-10): 测试模型时顺便测试模型能力并列出. A model's capabilities
// are asked from its chip's right-click (Test its capabilities; the
// background probes ask the rest by themselves): one small request more
// asks it to call a tool, to read a 1×1 picture and to stream, and the chip
// then says T, V and S — green for the endpoint's yes, red for its no,
// nothing where it said nothing — with the words on hover, and the footer
// says what the run settled. What it settled is posted to the provider's
// caps action, so the letters are kept with the provider (providers.json)
// and the agent pickers' rows and the Routing page's members say them
// after a restart too; a model the run settled nothing of is sent none,
// and keeps what was kept of it. English and Chinese, both engines; no
// backend, the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const CAPS = {
  m1: { tools: "yes", vision: "no", stream: "yes" },
  m2: { tools: "no", vision: "yes" },
};
const relay = {
  id: "caps", name: "Caps Relay", icon: "generic", chat: "https://caps.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [
    { id: "m1", name: "m1", on: true, context: 128000, output: 16384, efforts: ["high"] },
    { id: "m2", name: "m2", on: true, context: 32000, output: 8192, images: true },
  ],
  agents: [], fallback: [], headers: {}, key: { set: true, masked: "sk-…caps" }, keyList: [],
  balanceToken: { takes: false, set: false }, proxy: "",
};

function serve(lang, tests, capsPosts) {
  const providers = { providers: [relay], presets: [], excluded: [], gateway: { running: true, window: true } };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/provider/test") {
      const body = route.request().postDataJSON();
      tests.push(body);
      return json({ results: body.test.map((id) => ({ protocol: "chat", ok: true, ms: 12, model: id, ...(body.caps ? { caps: CAPS[id] } : {}) })) });
    }
    if (url.pathname === "/api/provider/caps") {
      capsPosts.push(route.request().postDataJSON());
      return json({});
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const L = {
  en: {
    menu: "Test its capabilities",
    tools: "Tools: it called the tool it was asked to", noTools: "Tools: it didn't call a tool",
    vision: "Vision: it took an image", noVision: "Vision: it turned an image down",
    stream: "Streaming: it answered as a stream", legend: "T tools · V vision · S streaming — ✓ it answered, ✗ it refused",
    took: "12 ms",
  },
  zh: {
    menu: "测试它的能力",
    tools: "工具：它按请求调用了工具", noTools: "工具：它没有调用工具",
    vision: "视觉：它接收了图片", noVision: "视觉：它拒绝了图片",
    stream: "流式：它用流式回答", legend: "T 工具 · V 视觉 · S 流式 — ✓ 已应答，✗ 被拒绝",
    took: "12 毫秒",
  },
};
const KEYS = ["Test its capabilities",
  "Tools: it called the tool it was asked to", "Tools: it didn't call a tool", "Vision: it took an image",
  "Vision: it turned an image down", "Streaming: it answered as a stream", "Streaming: it didn't stream",
  "T tools · V vision · S streaming — ✓ it answered, ✗ it refused"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    const w = L[lang];
    test(`${engine} ${lang}: a model's capabilities are tested and listed`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const page = await (await browser.newContext({ viewport: { width: 980, height: 820 }, reducedMotion: "reduce", locale: lang === "zh" ? "zh-CN" : "en-US" })).newPage();
      t.after(() => browser.close());
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], tests = [], capsPosts = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, tests, capsPosts));
      await page.goto("http://magpie.test/?view=providers");
      await page.locator(".row.provider", { hasText: "Caps Relay" }).click();
      const ed = page.locator(".editor");
      await ed.locator(".mchips .mchip").first().waitFor();
      const chip = (id) => ed.locator(".mchips .mchip.pick", { hasText: id });
      const wait = async (n) => { for (let i = 0; i < 80 && tests.length < n; i++) await page.waitForTimeout(50); };
      const capsWait = async (n) => { for (let i = 0; i < 80 && capsPosts.length < n; i++) await page.waitForTimeout(50); };
      const badges = async (id) => chip(id).locator(".badge.cap").evaluateAll((bs) => bs.map((b) => ({ text: b.textContent, cls: b.className, title: b.title })));

      // a model's capabilities, from its right-click
      const press = async (id, n) => {
        const c = chip(id);
        await c.scrollIntoViewIfNeeded();
        await page.waitForTimeout(150);
        await c.click({ button: "right" });
        const menu = page.locator(".pop.row-menu");
        await menu.waitFor();
        await menu.getByRole("menuitem", { name: w.menu }).click();
        await wait(n);
      };
      await press("m1", 1);
      assert.deepEqual({ id: tests[0].id, test: tests[0].test, caps: tests[0].caps }, { id: "caps", test: ["m1"], caps: true });
      await page.waitForFunction(() => (document.querySelector("#status")?.textContent || "").includes("T✓ V✗ S✓"));
      // what the run settled goes to the provider, to be kept in
      // providers.json: the model's word whole, none for one the run
      // settled nothing of
      await capsWait(1);
      assert.deepEqual(capsPosts[0], { id: "caps", capsResults: { m1: CAPS.m1 } });
      // T, V and S, green for yes and red for no, the words on hover
      assert.deepEqual(await badges("m1"), [
        { text: "T", cls: "badge cap ok", title: w.tools },
        { text: "V", cls: "badge cap bad", title: w.noVision },
        { text: "S", cls: "badge cap ok", title: w.stream },
      ]);
      // one model's capabilities alone: its word alone is posted, and what
      // was kept of the others stands
      await press("m2", 2);
      assert.deepEqual({ id: tests.at(-1).id, test: tests.at(-1).test, caps: tests.at(-1).caps }, { id: "caps", test: ["m2"], caps: true });
      await capsWait(2);
      assert.deepEqual(capsPosts[1], { id: "caps", capsResults: { m2: CAPS.m2 } }, "the run of one model keeps what was kept of the others");
      assert.deepEqual(await badges("m2"), [
        { text: "T", cls: "badge cap bad", title: w.noTools },
        { text: "V", cls: "badge cap ok", title: w.vision },
      ], "a capability the answer didn't settle has no letter");
      // the legend says what the letters are, and the facts stay in the hover
      assert.equal((await ed.locator(".cap-legend").textContent()).trim(), w.legend);
      assert(await ed.locator(".cap-legend").isVisible());
      assert((await chip("m1").getAttribute("title")).includes(w.took), "the test's answer is in the hover beside the facts");
      assert((await page.locator("#status").textContent()).includes("T✗ V✓"), await page.locator("#status").textContent());
      const missing = KEYS.filter((k) => !require("./strings.cjs").strings().I18N.zh[k]);
      assert.deepEqual(missing, [], "every new word has its Chinese");
      assert.deepEqual(errors, []);
    });
  }
}
