// Run with Node's test runner and Playwright on the module path; see README.md.
// A save that moves a provider to another host clears the key saved for the
// old one (providers.go's keyCleared). The editor stays open with a
// dismissible notice saying why and where the new address's key goes; a save
// that doesn't clear a key closes the editor as it always did. English,
// Chinese, Traditional Chinese, Japanese and German; Chromium and WebKit;
// no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const NOTICE = "The address changed, so the old key was cleared; fill in a key for the new address.";

const words = {
  en: { save: "Save", notice: NOTICE, got: "Got it" },
  zh: { save: "保存", notice: "已换地址，旧 key 已清空；请给新地址填 key", got: "知道了" },
  "zh-TW": { save: "儲存", notice: "已換位址，舊 key 已清空；請給新位址填 key", got: "知道了" },
  ja: { save: "保存", notice: "アドレスが変わったため、以前のキーは消去されました。新しいアドレスのキーを入力してください。", got: "了解" },
  de: { save: "Speichern", notice: "Die Adresse wurde geändert, daher wurde der alte Schlüssel gelöscht; geben Sie einen Schlüssel für die neue Adresse ein.", got: "Verstanden" },
};

function serve(lang, saves) {
  const models = [{ id: "m", name: "m", on: true }];
  const base = { icon: "generic", chat: "https://old.example/v1", responses: "", anthropic: "", models, agents: [], key: { set: true, masked: "sk-…1234" }, ready: true };
  let providers = {
    providers: [{ ...base, id: "plain", name: "Plain" }, { ...base, id: "relay", name: "Relay" }],
    presets: [], excluded: [], gateway: { running: true, window: true },
  };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/provider/save") {
      const body = req.postDataJSON();
      saves.push(body);
      const at = body.chat || body.responses || body.anthropic || base.chat;
      const next = {
        ...providers,
        providers: providers.providers.map((p) => p.id === body.id
          ? { ...p, chat: at, key: body.id === "relay" ? { set: false, masked: "" } : p.key }
          : p),
      };
      // the one save that took the old host's key away says so; the plain
      // save leaves the field out, as the server does
      if (body.id === "relay") next.keyCleared = true; else delete next.keyCleared;
      providers = next;
      return json(next);
    }
    if (url.pathname === "/api/settings") return json({ theme: "light", lang, tray: "panel", currency: "usd", version: "0.1.1080", lanURLs: [], redactWords: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    try {
      await route.fulfill({ body: await fs.readFile(file), contentType: { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)] });
    } catch {
      await route.fulfill({ status: 404, body: "" });
    }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    const w = words[lang];
    test(`${engine} ${lang}: a save that cleared the old key says so and keeps the editor open`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
      const page = await (await browser.newContext({ viewport: { width: 900, height: 760 }, reducedMotion: "reduce" })).newPage();
      t.after(() => browser.close());
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], saves = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, saves));
      await page.goto("http://magpie.test/?view=providers");

      const editor = page.locator(".editor");
      const open = async (id) => {
        if (await editor.count()) { await page.keyboard.press("Escape"); await editor.waitFor({ state: "detached" }); }
        await page.locator(`#providers .row[data-id="${id}"]`).click();
        await editor.locator(".base-url").waitFor();
      };
      const save = () => editor.locator(":scope > .bar").getByRole("button", { name: w.save, exact: true }).click();

      // a save that keeps the key closes the editor, with no notice anywhere
      await open("plain");
      await editor.locator(".base-url").fill("https://old.example/v2");
      await save();
      await editor.waitFor({ state: "detached" });
      assert.equal(await page.locator(".warnbox").count(), 0, "a plain save says nothing about a key");
      assert.equal(saves.at(-1).chat, "https://old.example/v2");

      // a save that moved the host clears the old key: the editor stays,
      // with the notice, until its Got it is pressed
      await open("relay");
      await editor.locator(".base-url").fill("https://new.example/v1");
      await save();
      const note = page.locator(".editor .warnbox");
      await note.waitFor();
      assert.equal((await note.locator("span").first().textContent()).trim(), w.notice);
      assert.equal(await page.locator(".editor").count(), 1, "the editor stays open for the new key");
      assert.equal(await page.locator(".editor .base-url").inputValue(), "https://new.example/v1");
      const got = note.getByRole("button", { name: w.got, exact: true });
      assert.equal(await got.count(), 1);
      await got.click();
      await note.waitFor({ state: "detached" });
      assert.equal(await page.locator(".editor").count(), 1, "dismissing the notice keeps the editor");

      assert.deepEqual(errors, []);
    });
  }
}
