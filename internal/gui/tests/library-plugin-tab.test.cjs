// Run with Node's test runner and Playwright on the module path; see README.md.
// The Library's seventh tab is the Plugins page's own entry: seven tabs in
// every language, the tab opens the Plugins page with show("plugins"), and
// the duplicate header button is gone. The file/backup actions that used to
// crowd the header now sit under one More menu; each one keeps its name,
// title, disabled state and click. Chromium and WebKit, en/zh/zh-TW/ja/de.
// No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");
const { act, openAct } = require("./library-head-menu.cjs");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/lc";
const view = {
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [{ id: "claude", name: "Claude Code", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json` }],
  instructions: { agents: [], sets: [] }, servers: [], foundServers: [], skills: [], projects: [], foundSkills: [], problems: [], hooks: [], subagents: [],
  skillsDir: `${HOME}/.magpie/library/skills`, setsDir: `${HOME}/.magpie/library/instruction-sets`,
  exported: false,
};

function serve(lang, opened) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/library") return json(view);
    if (url.pathname === "/api/library/reveal") { opened.push(req.postDataJSON()); return json({}); }
    if (url.pathname === "/api/library/mcp/check") return json({ servers: {} });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const words = {
  en: { plugins: "Plugins", more: "More", folder: "Library folder", backups: "Backups", export: "Export folder", save: "Save as files", load: "Load from files" },
  zh: { plugins: "插件", more: "多", folder: "资源库文件夹", backups: "备份", export: "导出目录", save: "另存为文件", load: "从文件载入" },
  "zh-TW": { plugins: "外掛", more: "多", folder: "資源庫資料夾", backups: "備份", export: "匯出目錄", save: "另存為檔案", load: "從檔案載入" },
  ja: { plugins: "プラグイン", more: "多", folder: "ライブラリフォルダ", backups: "バックアップ", export: "書き出しフォルダー", save: "ファイルとして保存", load: "ファイルから読み込む" },
  de: { plugins: "Erweiterungen", more: "Mehr", folder: "Bibliotheksordner", backups: "Backups", export: "Exportordner", save: "Als Dateien speichern", load: "Aus Dateien laden" },
};

test("the seventh tab uses the window's Plugins word, not a library one", () => {
  const s = strings();
  const lib = s.plugins.find((p) => p.id === "library");
  assert.equal("Plugins" in lib.dict.zh, false, "the library does not re-say Plugins");
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the Plugins tab and the folded file menu", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());

    for (const lang of Object.keys(words)) {
      await t.test(lang, async () => {
        const w = words[lang];
        const libWords = strings().plugins.find((p) => p.id === "library").dict[lang] || {};
        const coreWords = strings().I18N[lang] || {};
        const word = (k) => coreWords[k] || libWords[k] || k;
        const ctx = await browser.newContext({ viewport: { width: 980, height: 620 }, reducedMotion: "reduce" });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "instructions"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], opened = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("http://magpie.test/**", serve(lang, opened));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        await page.locator("#view-library .lib-body:not(.lib-skel)").first().waitFor();

        // seven tabs, in order; the last is the Plugins entry
        const tabs = page.locator("#view-library .lib-tabs .opt");
        assert.equal(await tabs.count(), 7, "seven tabs");
        assert.equal((await tabs.last().textContent()).trim(), w.plugins);
        assert.equal(await page.locator("#view-library .lib-plugins").count(), 0, "no duplicate header button");

        // the Plugins tab opens the Plugins page and is not remembered
        await page.evaluate(() => { window.__shownViews = []; window.show = (v) => { window.__shownViews.push(v); return true; }; });
        await tabs.last().click();
        assert.deepEqual(await page.evaluate(() => window.__shownViews), ["plugins"]);
        assert.notEqual(await page.evaluate(() => localStorage.getItem("magpie.libTab")), "plugins");

        // one More button, the six actions under it, all named in the page's
        // language; a library with no export has the Export folder disabled
        const more = page.locator("#view-library .lib-headmore");
        assert.equal((await more.textContent()).trim(), word("More"));
        assert.equal(await more.getAttribute("aria-label"), word("More"));
        for (const [cls, key] of [["lib-more", "Library folder"], ["lib-backups", "Backups"], ["lib-exportdir", "Export folder"], ["lib-export", "Save as files"], ["lib-import", "Load from files"]]) {
          assert.equal((await act(page, "." + cls).getAttribute("aria-label")), word(key), cls + " names");
        }
        // the no-export folder's disabled reason is the page's own words
        const xp = act(page, ".lib-exportdir");
        assert.equal(await xp.isDisabled(), true);
        assert.ok((await xp.getAttribute("title")).length > 0);

        // a menu of the app's own, not a native select; opening it and
        // clicking Library folder reveals the library folder once
        const item = await openAct(page, ".lib-more");
        assert.equal(await page.locator(".row-menu .rm-item").count(), 6, "the actions are menu items");
        assert.equal(await page.locator("select").count(), 0);
        const top = await page.locator("#view-library").evaluate((e) => e.scrollTop);
        await Promise.all([
          page.waitForRequest((r) => r.url().endsWith("/api/library/reveal")),
          item.click(),
        ]);
        assert.deepEqual(opened, [{ path: view.dir }]);
        assert.equal(await page.locator("#view-library").evaluate((e) => e.scrollTop), top, "the click did not scroll the page");
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
