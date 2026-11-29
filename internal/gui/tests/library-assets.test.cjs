// Run with Node's test runner and Playwright on the module path; see README.md.
// The Library's Servers tab: the ledger of the servers, keys and credits the
// user owns (/api/assets), read and written apart from library.json. The
// page lists them, opens a row into a three-column summary, edits one through
// app menus (never a <select>), records a snapshot by hand, archives and
// restores, and deletes only after saying what still names it. Nothing here
// probes a vendor or signs in: the fake API answers, and the test checks the
// bodies the page posts. Chromium and WebKit, en/zh/zh-TW/ja/de, at 440 and
// 1100 wide.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/10215";
const agent = (id, name) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json` });
const lib = {
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [agent("claude", "Claude Code")],
  instructions: { agents: [], sets: [] }, servers: [], skills: [], hooks: [], subagents: [],
  foundServers: [], projects: [], foundSkills: [], problems: [], hookAgents: [],
  skillsDir: `${HOME}/.magpie/library/skills`, setsDir: `${HOME}/.magpie/library/instruction-sets`,
};

const baseAsset = (id, name, more = {}) => ({
  schema: 1, id, name, kind: "cloud", vendor: "Oracle", region: "Frankfurt", status: "active",
  statusNote: "", desc: "A cloud box", access: { auth: "apikey", keyRef: `keychain:${id}`, account: "me@example.com", showLogin: true },
  specs: { cpu: "4", memoryGB: 16, diskGB: 100, os: "Ubuntu", runtime: "Ollama", models: ["llama3"] },
  billing: { charge: "metered", term: "fixed", price: "12.50", currency: "USD", unit: "hour", expiresAt: "2027-01-31T00:00:00+01:00", balance: "8.20", balanceUnit: "USD", keepalive: "ping" },
  purposes: [], links: { agentIDs: ["claude"] }, tags: [], local: false,
  createdAt: "2026-01-01T00:00:00Z", updatedAt: "2026-01-01T00:00:00Z", ...more,
});

let I18N;
async function loadI18N() { I18N = strings().I18N; }
function tr(lang, key, vars = {}) {
  let s = key;
  if (lang !== "en") {
    assert.equal(typeof I18N[lang][key], "string", `${lang} has no ${JSON.stringify(key)}`);
    s = I18N[lang][key];
  }
  return s.replace(/\{(\w+)\}/g, (m, k) => (k in vars ? String(vars[k]) : m));
}

function view(state) {
  return { assets: state.assets.map((a) => JSON.parse(JSON.stringify(a))), health: { ...state.health }, unread: state.unread || "" };
}

function server(lang, state, posts, revealed) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/library") return json(lib);
    if (url.pathname === "/api/assets" && req.method() === "GET") return json(view(state));
    if (url.pathname === "/api/assets/snapshots") {
      const id = url.searchParams.get("id") || "";
      return json({ snapshots: [...(state.snaps[id] || [])] });
    }
    if (url.pathname.startsWith("/api/assets/") && req.method() === "POST") {
      const body = req.postDataJSON(), what = url.pathname.replace("/api/assets/", "");
      posts.push({ what, body });
      if (what === "save") {
        const at = state.assets.findIndex((a) => a.id === (body.old || body.asset.id));
        if (at >= 0) state.assets[at] = body.asset; else state.assets.push(body.asset);
        return json(view(state));
      }
      if (what === "archive") {
        const a = state.assets.find((x) => x.id === body.id);
        if (a) { a.status = body.restore ? "active" : "archived"; a.updatedAt = "2026-02-01T00:00:00Z"; }
        return json(view(state));
      }
      if (what === "snapshot") {
        const health = body.health || "unknown";
        state.health[body.id] = health;
        (state.snaps[body.id] ||= []).push({ day: "2026-11-29", source: "manual", balance: body.balance, expiresAt: body.expiresAt, health, note: body.note });
        return json({ ...view(state), recorded: 1 });
      }
      if (what === "delete") {
        if (!body.confirm) return json({ links: ["Agent Claude Code"], deleted: false });
        state.assets = state.assets.filter((a) => a.id !== body.id);
        return json({ links: [], deleted: true });
      }
      return json(view(state));
    }
    if (url.pathname === "/api/library/reveal") { revealed?.(); return json({}); }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// a click where the button is, as the reader's, and what was clicked stays
// where it was on the screen while the click redraws around it
const press = async (page, loc) => {
  await page.waitForFunction(() => !document.querySelector("#view-library").getAnimations({ subtree: true }).some((a) => a.effect?.getComputedTiming().endTime !== Infinity));
  const b = await loc.boundingBox();
  const sel = String(loc);
  await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
  await page.waitForTimeout(250);
  if (!(await loc.count())) return;
  const a = await loc.boundingBox();
  if (a && a.width) assert(Math.abs(a.y - b.y) <= 1, `${sel} moved on the screen from ${Math.round(b.y)} to ${Math.round(a.y)}`);
};
const settled = (page) => page.waitForFunction(() => !document.querySelector("#modal").getAnimations({ subtree: true }).length);
const sideways = (page) => page.evaluate(() => {
  const over = [], w = document.documentElement.clientWidth;
  if (document.documentElement.scrollWidth > w) over.push("page " + document.documentElement.scrollWidth);
  const v = document.querySelector("#view-library");
  if (v.scrollWidth > v.clientWidth + 1) over.push("library " + v.scrollWidth + ">" + v.clientWidth);
  const sel = "#view-library .lib-asset, #view-library .lib-assethead, #view-library .lib-assetsum *, #modal .lib-assetedit *, #modal .lib-assetsnapform *, #modal .lib-assetdetail *";
  for (const e of document.querySelectorAll(sel)) {
    const r = e.getBoundingClientRect();
    if (r.width && (r.right > w + 0.5 || r.left < -0.5)) over.push((e.className || e.tagName) + " " + Math.round(r.left) + "–" + Math.round(r.right));
  }
  return over;
});

async function open(browser, lang, state, posts, errors, width = 440, height = 900) {
  const ctx = await browser.newContext({ viewport: { width, height }, reducedMotion: "reduce" });
  await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "servers"); } catch {} });
  const page = await ctx.newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  page.on("pageerror", (e) => errors.push(e.message));
  page.on("dialog", (d) => { errors.push("a browser dialog: " + d.message()); d.dismiss(); });
  await page.route("**/*", server(lang, state, posts));
  await page.goto("http://magpie.test/");
  await page.locator('button[data-view="library"]').click();
  return { ctx, page };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the Library's Servers tab", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    await loadI18N();
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());

    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      await t.test(lang, async () => {
        const w = (key, vars) => tr(lang, key, vars);
        const state = { assets: [], health: {}, snaps: {}, unread: "" };
        const posts = [], errors = [];
        const { ctx, page } = await open(browser, lang, state, posts, errors);
        const v = page.locator("#view-library");
        await v.locator(".lib-assethead, .lib-empty").first().waitFor();

        // the tab, in its place after Subagents, with the label the core word
        const tabs = v.locator(".lib-tabs .opt");
        assert.equal((await tabs.nth(5).textContent()).trim(), w("Servers"));
        await v.locator(".lib-empty").filter({ hasText: w("No servers in the ledger yet") }).waitFor();
        assert.deepEqual(await sideways(page), [], "sideways scroll before a server");

        // Add: every field the ledger keeps; app menus, never a <select>
        await press(page, v.locator(".lib-empty button"));
        const ed = page.locator("#modal .lib-assetedit");
        await ed.waitFor();
        await settled(page);
        assert.equal(await page.locator("#modal select").count(), 0, "a native <select>");
        assert.equal((await ed.locator(".ehead b").textContent()).trim(), w("New server"));
        const fill = async (label, value) => { const i = ed.getByLabel(w(label), { exact: true }); await i.fill(value); };
        await fill("Name", "Oracle Cloud");
        await fill("Vendor", "Oracle");
        await fill("Region", "Frankfurt");
        await fill("Description", "A cloud box");
        await fill("Status note", "renews monthly");
        const menu = page.locator(".proto-menu");
        const choose = async (cls, key) => {
          // the editor is tall: scroll the field into sight before opening
          // its menu, so the scroll doesn't close the menu as it opens
          await ed.locator(cls).scrollIntoViewIfNeeded();
          await page.waitForTimeout(100);
          await ed.locator(cls).click();
          await menu.waitFor();
          await page.waitForTimeout(50);
          await menu.locator(".pm-item").filter({ hasText: w(key) }).click();
          await menu.waitFor({ state: "detached" });
        };
        await choose(".lib-assetkind", "Kind: cloud");
        await choose(".lib-assetstatus", "Status: active");
        await choose(".lib-assetauth", "Auth: API key");
        await fill("Key reference (where the key lives, never the key)", "keychain:oracle");
        await fill("Account (masked, as you may show it)", "me@example.com");
        await choose(".lib-assetcharge", "Charge: metered");
        await choose(".lib-assetterm", "Term: fixed");
        await choose(".lib-assetkeepalive", "Keepalive: ping");
        await fill("Price (decimal, as 5.00)", "12.50");
        await fill("Currency", "USD");
        await fill("Expires at (with time zone)", "2027-01-31T00:00:00+01:00");
        await fill("Balance", "8.20");
        await fill("Balance unit", "USD");
        await fill("CPU (cores)", "4");
        await fill("GPU", "RTX 4090");
        await fill("Operating system", "Ubuntu");
        await fill("Runtime", "Ollama");
        await fill("Memory (GB)", "16");
        await fill("Disk (GB)", "100");
        await fill("Models, comma separated", "llama3, qwen3");
        await fill("Concurrency", "4");
        assert.deepEqual(await sideways(page), [], "sideways scroll in the editor at 440");
        await ed.locator(".bar button.primary").click();
        await ed.waitFor({ state: "detached" });
        const save = posts.find((p) => p.what === "save");
        assert.ok(save, "a save was posted");
        assert.equal(save.body.old, "");
        const a = save.body.asset;
        assert.equal(a.id, "oracle-cloud");
        assert.equal(a.name, "Oracle Cloud");
        assert.equal(a.vendor, "Oracle");
        assert.equal(a.kind, "cloud");
        assert.equal(a.status, "active");
        assert.equal(a.access.auth, "apikey");
        assert.equal(a.access.keyRef, "keychain:oracle");
        assert.ok(!("key" in a.access) && !("secret" in a.access), "the ledger got a key itself");
        assert.equal(a.billing.charge, "metered");
        assert.equal(a.billing.term, "fixed");
        assert.equal(a.billing.price, "12.50");
        assert.equal(a.billing.keepalive, "ping");
        assert.deepEqual(a.specs.models, ["llama3", "qwen3"]);

        // the row: name, vendor · kind, the billing line, status and keepalive
        const row = v.locator(".lib-asset").filter({ has: page.locator(".name", { hasText: /^Oracle Cloud$/ }) });
        await row.waitFor();
        assert.equal((await tabs.nth(5).textContent()).trim(), w("Servers") + " · 1");
        assert.ok((await row.locator(".lib-adot").getAttribute("class")).includes("status-active"));
        assert.ok((await row.textContent()).includes(w("Kind: cloud")), "the kind is in the row");
        assert.ok((await row.textContent()).includes(w("Keepalive: ping")), "the keepalive badge");
        assert.ok((await row.textContent()).includes(w("Term: fixed")), "the billing line");

        // opening a row keeps its place and the focus, and shows three columns
        await row.focus();
        await row.press("Enter");
        await page.waitForTimeout(250);
        const sum = v.locator(".lib-assetsum");
        await sum.waitFor();
        assert.equal(await page.evaluate(() => document.activeElement?.dataset?.asset), "oracle-cloud", "the row lost the focus");
        const labels = (await sum.locator(".lib-lab").allTextContents()).map((x) => x.trim());
        assert.deepEqual(labels.slice(0, 3), [w("Billing profile"), w("Access and key"), w("Specifications")]);
        assert.ok((await sum.textContent()).includes("keychain:oracle"), "the key reference is shown");
        assert.deepEqual(await sideways(page), [], "sideways scroll with the summary");

        // a snapshot is what the user saw: health defaults to unknown, and
        // the form has no <select>
        await press(page, sum.locator("button", { hasText: w("Record a snapshot") }));
        const sf = page.locator("#modal .lib-assetsnapform");
        await sf.waitFor();
        await settled(page);
        assert.equal(await page.locator("#modal select").count(), 0, "a native <select> in the snapshot form");
        assert.equal((await sf.locator(".lib-assetsnaphealth").textContent()).trim(), w("Unknown"));
        await sf.getByLabel(w("Balance"), { exact: true }).fill("7.00");
        await sf.getByLabel(w("Snapshot note"), { exact: true }).fill("saw it answer");
        assert.deepEqual(await sideways(page), [], "sideways scroll in the snapshot form at 440");
        await sf.locator(".bar button.primary").click();
        await sf.waitFor({ state: "detached" });
        const snap = posts.find((p) => p.what === "snapshot");
        assert.deepEqual({ id: snap.body.id, balance: snap.body.balance, health: snap.body.health, note: snap.body.note },
          { id: "oracle-cloud", balance: "7.00", health: "unknown", note: "saw it answer" });
        await v.locator(".lib-asset .lib-ahealth").filter({ hasText: w("Unknown") }).waitFor();

        // archive hides it; Show archived brings it back; Restore returns it
        await press(page, v.locator(".lib-assetsum button", { hasText: w("Archive") }));
        assert.deepEqual(posts.at(-1), { what: "archive", body: { id: "oracle-cloud", restore: false } });
        await v.locator(".lib-none").filter({ hasText: w("Archived servers are hidden") }).waitFor();
        assert.equal(await v.locator(".lib-asset").count(), 0);
        await press(page, v.locator(".lib-showarch"));
        const archived = v.locator(".lib-asset");
        await archived.waitFor();
        assert.ok((await archived.locator(".lib-adot").getAttribute("class")).includes("status-archived"));
        await press(page, archived);
        await press(page, v.locator(".lib-assetsum button", { hasText: w("Restore") }));
        assert.deepEqual(posts.at(-1), { what: "archive", body: { id: "oracle-cloud", restore: true } });
        await v.locator(".lib-adot.status-active").waitFor();

        // details: the six sections, the snapshot, and a delete that says
        // what still names it before anything is removed
        await press(page, v.locator(".lib-asset"));
        await v.locator(".lib-assetsum").waitFor();
        await press(page, v.locator(".lib-assetsum button", { hasText: w("Details") }));
        const det = page.locator("#modal .lib-assetdetail");
        await det.waitFor();
        await settled(page);
        await det.locator(".lib-assetsnap").first().waitFor();
        assert.equal(await page.locator("#modal select").count(), 0, "a native <select> in the details");
        assert.deepEqual(await sideways(page), [], "sideways scroll in the details at 440");
        const before = posts.length;
        await det.locator("button", { hasText: w("Delete record") }).click();
        const confirm = page.locator("dialog.action-confirm");
        await confirm.waitFor();
        assert.equal((await confirm.locator("h2").textContent()).trim(), w("Delete the record?"));
        assert.ok((await confirm.locator("p").textContent()).includes("Agent Claude Code"), "the links are named");
        await confirm.locator("button", { hasText: w("Cancel") }).click();
        await confirm.waitFor({ state: "detached" });
        await page.waitForTimeout(150);
        assert.equal(posts.length, before + 1, "Cancel posted anything but the links read");
        assert.deepEqual(posts.at(-1), { what: "delete", body: { id: "oracle-cloud" } });
        await det.locator(".bar button", { hasText: w("Close") }).click();

        assert.deepEqual(posts.map((p) => p.what), ["save", "snapshot", "archive", "archive", "delete"]);
        assert.deepEqual(errors, []);
        await ctx.close();

        // 1100 wide: ten rows scroll, an open row keeps the place, nothing
        // is wider than the window
        const wideState = { assets: Array.from({ length: 10 }, (_, i) => baseAsset("s" + i, "Server " + i)), health: {}, snaps: {}, unread: "" };
        const wp = [], we = [];
        const wide = await open(browser, lang, wideState, wp, we, 1100, 500);
        const wv = wide.page.locator("#view-library");
        await wv.locator(".lib-asset").first().waitFor();
        // set the place and open the row in one go: the redraw reads and
        // puts back the page's own scrollTop
        const scrolled = await wv.evaluate((e) => {
          e.scrollTop = 180;
          const before = e.scrollTop;
          document.querySelectorAll(".lib-asset")[3].onclick();
          return { before, after: e.scrollTop };
        });
        assert.ok(scrolled.before > 0, "the list didn't scroll");
        await wv.locator(".lib-assetsum").waitFor();
        assert.equal(scrolled.after, scrolled.before, "opening a row moved the page");
        assert.deepEqual(await sideways(wide.page), [], "sideways scroll at 1100");
        assert.deepEqual(we, []);
        await wide.ctx.close();

        // a ledger that can't be read is unknown, not empty
        const bad = [], be = [];
        const broken = await open(browser, lang, { assets: [], health: {}, snaps: {}, unread: `${HOME}/.magpie/assets.json: bad JSON` }, bad, be);
        const bv = broken.page.locator("#view-library");
        await bv.locator(".lib-assetunread").filter({ hasText: w("The server ledger is unknown") }).waitFor();
        assert.ok((await bv.textContent()).includes(w("magpie couldn't read {why}", { why: `${HOME}/.magpie/assets.json: bad JSON` })));
        assert.equal(await bv.locator(".lib-asset").count(), 0);
        assert.deepEqual(be, []);
        await broken.ctx.close();
      });
    }
  });
}