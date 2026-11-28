// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings' nine parts were tabs in the warm-ups' look (.warm-tabs), the
// same 22px uppercase 11px labels and soft pill as the third level's
// Allowances tabs, so a second level looked like a third. They are now the
// page's own segmented control, .segs with an .opt each and a .thumb
// sliding to the pick, as Usage, Library and Plugins have; .set-tabs only
// wraps them. The warm-ups keep their small capitals. Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

function settingsPayload() {
  return {
    theme: "light", lang: "en", tray: "panel", quotaLeft: false, currency: "usd", textSize: 100,
    dock: false, dockWindow: false, proxy: "", redact: false, redactPersonal: false, redactWords: [],
    codexWarmup: "", claudeWarmup: "", codexWarmAt: "", claudeWarmAt: "", workbuddyCheckin: false, noStats: false,
    trayUsage: "", trayUsageEvery: 3, vision: "", imageGen: "",
    version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425",
    proxyNow: "none", proxySource: "none", login: false,
    visionModels: [], imageGenModels: [], workbuddyCheckins: [], lanURLs: [],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
  };
}

function server(lang) {
  const cur = { ...settingsPayload(), lang };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false,textSize:100};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", textSize: 100 }, fx: cur.fx });
    if (url.pathname === "/api/settings") return json(cur);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const pickLanded = (page, id) => page.waitForFunction((id) => {
  const tabs = document.querySelector("#setTabs"), on = document.querySelector(`#setTab-${id}`), th = tabs.querySelector(":scope > .thumb");
  if (!on.getClientRects().length || !th?.getClientRects().length) return false;
  const a = on.getBoundingClientRect(), b = th.getBoundingClientRect();
  return Math.abs(a.left - b.left) < 1.5 && Math.abs(a.width - b.width) < 1.5;
}, id, { timeout: 3000 });

const look = (page) => page.evaluate(() => {
  const tabs = document.querySelector("#setTabs");
  const onTab = tabs.querySelector(":scope > .opt.on") || tabs.querySelector(":scope > .on");
  const th = tabs.querySelector(":scope > .thumb");
  const warm = document.querySelector("#warmTabs"), warmTab = warm.querySelector("button");
  const allowance = document.querySelector("#usageTabs"), allowanceTab = allowance.querySelector("button");
  const cs = onTab ? getComputedStyle(onTab) : {};
  const bs = getComputedStyle(tabs), ws = getComputedStyle(warmTab), as = getComputedStyle(allowanceTab);
  const a = onTab?.getBoundingClientRect() || { left: 0, width: 0 };
  const b = th?.getBoundingClientRect() || { left: -99, width: 0 };
  return {
    classes: [...tabs.classList], opts: tabs.querySelectorAll(":scope > button.opt").length,
    buttons: tabs.querySelectorAll(":scope > button").length,
    on: onTab?.dataset.set || "", selected: onTab?.getAttribute("aria-selected") || "",
    height: cs.height || "", font: cs.fontSize || "", transform: cs.textTransform || "", spacing: cs.letterSpacing || "",
    bg: bs.backgroundColor, pad: bs.paddingTop + " " + bs.paddingRight, radius: bs.borderRadius,
    thumb: !!th && Math.abs(a.left - b.left) < 1.5 && Math.abs(a.width - b.width) < 1.5,
    warmCls: warm.className, warmOpts: warm.querySelectorAll(".opt").length,
    warmHeight: ws.height, warmFont: ws.fontSize, warmTransform: ws.textTransform, warmSpacing: parseFloat(ws.letterSpacing),
    allowanceCls: allowance.className, allowanceOpts: allowance.querySelectorAll(":scope > button.opt").length,
    allowanceHeight: as.height, allowanceFont: as.fontSize, allowanceTransform: as.textTransform, allowanceSpacing: parseFloat(as.letterSpacing),
  };
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Settings' parts are the page's segmented tabs", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const ctx = await browser.newContext({ viewport: { width: 900, height: 600 }, reducedMotion: "reduce" });
    t.after(() => ctx.close());
    const page = await ctx.newPage();
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", server("en"));
    await page.goto("http://magpie.test/?view=settings");
    await page.locator("#setPage-general").waitFor();
    await pickLanded(page, "general");
    const h = await look(page), at = JSON.stringify(h);
    assert.ok(h.classes.includes("segs"), "the parts are not the app's .segs at " + at);
    assert.ok(h.classes.includes("set-tabs"), "the parts' wrapper is not .set-tabs at " + at);
    assert.ok(!h.classes.includes("warm-tabs"), "the parts still take the third level's look at " + at);
    assert.equal(h.opts, h.buttons, "every part is an .opt at " + at);
    assert.equal(h.buttons, 9, "nine parts at " + at);
    assert.deepEqual([h.on, h.selected], ["general", "true"], "General is picked, and says so at " + at);
    assert.equal(h.height, "22px", ".opt's height at " + at);
    assert.equal(h.font, "12px", ".opt's label at " + at);
    assert.equal(h.transform, "none", "no capitals at " + at);
    assert.equal(h.spacing, "normal", "no tracked letters at " + at);
    assert.equal(h.pad, "2px 2px", ".segs' padding at " + at);
    assert.equal(h.radius, "7px", ".segs' radius at " + at);
    assert.notEqual(h.bg, "rgba(0, 0, 0, 0)", "the strip's ground at " + at);
    assert.ok(h.thumb, "the thumb under the pick at " + at);
    assert.match(h.warmCls, /\bwarm-tabs\b/);
    assert.doesNotMatch(h.warmCls, /\bsegs\b/);
    assert.equal(h.warmOpts, 0, "the warm-ups are no segmented control at " + at);
    assert.equal(h.warmHeight, "22px", "the warm-ups' height at " + at);
    assert.equal(h.warmFont, "11px", "the warm-ups' small capitals at " + at);
    assert.equal(h.warmTransform, "uppercase", "the warm-ups' case at " + at);
    assert.ok(h.warmSpacing > 0, "the warm-ups' tracked letters at " + at);
    assert.ok(h.allowanceCls.split(" ").includes("warm-tabs"), "the allowance groups lost their look at " + at);
    assert.doesNotMatch(h.allowanceCls, /\bset-tabs\b/);
    assert.equal(h.allowanceOpts, 4, "Allowances' groups at " + at);
    assert.equal(h.allowanceHeight, "22px", "the third level's height at " + at);
    assert.equal(h.allowanceFont, "11px", "the third level's small capitals at " + at);
    assert.equal(h.allowanceTransform, "uppercase", "the third level's case at " + at);
    assert.ok(h.allowanceSpacing > 0, "the third level's tracked letters at " + at);

    await page.locator("#setTab-usage").click();
    await pickLanded(page, "usage");
    assert.equal(await page.locator("#setTab-usage").getAttribute("aria-selected"), "true");
    assert.ok(await page.locator("#warmTabs").isVisible(), "the third level under Allowances");
    assert.deepEqual(errors, []);
  });
}
