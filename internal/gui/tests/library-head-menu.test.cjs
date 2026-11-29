// Run with Node's test runner and Playwright on the module path; see README.md.
// The Library's eight tabs, and the file/backup actions that used to crowd the
// header now under one More menu: each keeps its name, title, disabled state
// and click. Chromium and WebKit, en/zh/zh-TW/ja/de. No backend: the API is
// faked here.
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
  // the agent applications' own plugins, as internal/library/plugins.go reads
  // them: read-only, and not magpie's (those are the Plugins page)
  plugins: [
    { name: "ecc", version: "1.2.0", agent: "claude", agentName: "Claude Code", path: `${HOME}/.claude/plugins/ecc` },
    { name: "everything-claude-code", version: "", agent: "claude", agentName: "Claude Code", path: `${HOME}/.claude/plugins/marketplaces/ecc/plugins/everything-claude-code` },
  ],
};

function serve(lang, opened, revealed) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/library") return json(view);
    if (url.pathname === "/api/library/reveal") { opened.push(req.postDataJSON()); revealed?.(); return json({}); }
    if (url.pathname === "/api/library/mcp/check") return json({ servers: {} });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const words = {
  en: { more: "More", folder: "Library folder", backups: "Backups", export: "Export folder", save: "Save as files", load: "Load from files" },
  zh: { more: "多", folder: "资源库文件夹", backups: "备份", export: "导出目录", save: "另存为文件", load: "从文件载入" },
  "zh-TW": { more: "多", folder: "資源庫資料夾", backups: "備份", export: "匯出目錄", save: "另存為檔案", load: "從檔案載入" },
  ja: { more: "多", folder: "ライブラリフォルダ", backups: "バックアップ", export: "書き出しフォルダー", save: "ファイルとして保存", load: "ファイルから読み込む" },
  de: { more: "Mehr", folder: "Bibliotheksordner", backups: "Backups", export: "Exportordner", save: "Als Dateien speichern", load: "Aus Dateien laden" },
};


for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the eight tabs and the folded file menu", async (t) => {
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
        let revealed;
        const revealOnce = new Promise((r) => { revealed = r; });
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("http://magpie.test/**", serve(lang, opened, revealed));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        await page.locator("#view-library .lib-body:not(.lib-skel)").first().waitFor();

        // eight tabs, in order; the last is Plugins, the label the core word
        const tabs = page.locator("#view-library .lib-tabs .opt");
        assert.equal(await tabs.count(), 8, "eight tabs");
        assert.equal((await tabs.first().textContent()).trim(), word("Instructions"));
        assert.equal((await tabs.nth(5).textContent()).trim(), word("Servers"));
        assert.equal((await tabs.nth(6).textContent()).trim(), "RTK");
        assert.equal((await tabs.last().textContent()).trim(), word("Plugins"));

        // the Plugins tab lists the agents' own plugins, not magpie's:
        // each agent named, each plugin with its version and path
        await tabs.last().click();
        const pane = page.locator("#view-library .lib-body:not(.lib-skel)").first();
        await pane.locator(".lib-row .name").first().waitFor();
        assert.equal(await pane.locator(".lib-row").count(), 2, "the two plugins");
        const names = (await pane.locator(".lib-row .name").allTextContents()).map((x) => x.trim());
        assert.deepEqual(names, ["ecc", "everything-claude-code"]);
        assert.ok((await pane.locator(".lib-row .sub").first().textContent()).includes("1.2.0"), "the version");
        assert.ok((await pane.locator(".lib-row .sub").first().textContent()).includes("~/.claude/plugins/ecc"), "the path, ~ for home");
        assert.equal(await page.evaluate(() => localStorage.getItem("magpie.libTab")), "plugins", "the tab is remembered");
        // and no duplicate header entry to magpie's own Plugins page
        assert.equal(await page.locator("#view-library .lib-plugins").count(), 0, "no header entry");

        // back on Instructions, where the More menu lives
        await tabs.first().click();
        await page.locator("#view-library .lib-body:not(.lib-skel)").first().waitFor();

        // one More button, its name its own text; each folded action's
        // aria-label is its own visible label, in the page's language
        const more = page.locator("#view-library .lib-headmore");
        assert.equal((await more.textContent()).trim(), word("More"));
        assert.equal(await more.getAttribute("aria-label"), (await more.textContent()).trim());
        // the menu is the tab's own: on Instructions its instruction-sets
        // folder stands in for the library's, never beside it
        assert.equal(await act(page, ".lib-more").count(), 0, "no library folder beside the tab's own");
        assert.equal(await act(page, ".lib-setsdir").count(), 1, "the tab's own folder is in the menu");
        for (const cls of [".lib-setsdir", ".lib-backups", ".lib-exportdir", ".lib-export", ".lib-import"]) {
          const b = act(page, cls);
          const label = await b.locator("span:not(.lib-mini)").textContent();
          assert.ok(label && label.trim().length > 0, cls + " is named");
          assert.equal(await b.getAttribute("aria-label"), label.trim(), cls + " aria-label is its label");
        }
        // the no-export folder's disabled reason is the page's own words
        const xp = act(page, ".lib-exportdir");
        assert.equal(await xp.isDisabled(), true);
        assert.ok((await xp.getAttribute("title")).length > 0);

        // a menu of the app's own, not a native select; opening it and
        // clicking the tab's folder reveals it once
        const item = await openAct(page, ".lib-setsdir");
        assert.equal(await page.locator(".row-menu .rm-item").count(), 5, "the actions are menu items");
        assert.equal(await page.locator("select").count(), 0);
        const top = await page.locator("#view-library").evaluate((e) => e.scrollTop);
        await item.click();
        // wait on what the faked server recorded, not on a request racing
        // the click (the old waitForRequest could miss it)
        await revealOnce;
        assert.deepEqual(opened, [{ path: view.setsDir }]);
        assert.equal(await page.locator("#view-library").evaluate((e) => e.scrollTop), top, "the click did not scroll the page");
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}