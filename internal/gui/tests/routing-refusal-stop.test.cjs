// Run with Node's test runner and Playwright on the module path; see README.md.
// A refusal that ends the request leaves the seats behind it untried, and
// the gateway says why on their rows (Weighed.RefusalStop): the Routing
// page's story tells why each never got a try, and the seat's row says it
// short. A Claude subscription account refused a conversation too big to
// retell is its own reason, apart from the RefusalRetries cap's.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = new Date();
const day = [now.getFullYear(), now.getMonth() + 1, now.getDate()].map((n) => String(n).padStart(2, "0")).join("-");
const at = (i) => new Date(now.getTime() - (i + 1) * 60e3).toISOString();
const k1 = { id: "relay#1", provider: "relay", name: "Relay", kind: "key", who: "key one", model: "claude-sonnet-4-6" };
const k2 = { id: "relay#2", provider: "relay", name: "Relay", kind: "key", who: "key two", model: "claude-sonnet-4-6", refusalStop: "retries" };
const spare = { id: "claude@spare@example.com", provider: "claude", name: "Claude", kind: "account", who: "spare@example.com", model: "claude-sonnet-4-6", refusalStop: "retell" };
const error = "Relay: claude-sonnet-4-6 refused this request (safety filter: refusal (category cyber)) via Relay";
// as the gateway traces it: the first key refused, the RefusalRetries cap
// leaving the second key untried, and a Claude subscription's spare
// abandoned by the retell rule beside it
const routes = [{
  id: 100, seq: 100, time: at(0), agent: "claude", model: "relay/claude-sonnet-4-6", provider: "relay",
  order: [k1, k2, spare],
  tries: [{ id: k1.id, model: k1.model, start: at(0), done: true, status: 400, ms: 90, fail: "refused", error }],
  done: true, status: 400, ms: 90, error,
}];

function serve(lang) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/settings.json", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") {
      const d = url.searchParams.get("day");
      return json({ cut: false, days: [{ day, requests: routes.length }], routes: d ? routes : [] });
    }
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// story: why each abandoned seat wasn't tried; row: the seat's short one;
// triedRow: the refused try's row says the fail word (the FAIL words are
// the page's English in every language, as they are); triedStory: the
// tried seat's line in the page's language
const want = {
  en: { story: ["key two wasn't tried: the refusals before it used up Ask-again-after-a-refusal, so the last refusal is what Claude Code got", "spare@example.com wasn't tried: a Claude account refused this conversation, and the subscription's other Claude accounts aren't told it again"], row: ["refusals used up · not tried", "not retold after a refusal · not tried"], triedRow: "refused (safety filter)", triedStory: "safety filter refused the request before saying anything" },
  zh: { story: ["key two 未被尝试：它之前的拒答已用完「被拒答后再问」的次数，最后一次拒答就是 Claude Code 收到的回复", "spare@example.com 未被尝试：一个 Claude 账号拒绝了这个对话，订阅的其他 Claude 账号不会再收到它"], row: ["拒答次数用完 · 未尝试", "拒答后不再转述 · 未尝试"], triedRow: "被安全过滤拒绝", triedStory: "的安全过滤在输出任何内容前拒绝了此请求" },
  "zh-TW": { story: ["key two 未被嘗試：它之前的拒答已用完「被拒答後再問」的次數，最後一次拒答就是 Claude Code 收到的回覆", "spare@example.com 未被嘗試：一個 Claude 帳號拒絕了這個對話，訂閱的其他 Claude 帳號不會再收到它"], row: ["拒答次數用完 · 未嘗試", "拒答後不再轉述 · 未嘗試"], triedRow: "被安全過濾拒絕", triedStory: "的安全過濾在輸出任何內容前拒絕了此請求" },
  ja: { story: ["key two は試されていません: その前の拒否で「拒否のあと聞き直す」の回数を使い切り、最後の拒否が Claude Code の受け取ったものです", "spare@example.com は試されていません: ある Claude アカウントがこの会話を拒否し、サブスクリプションの他の Claude アカウントには再度渡されません"], row: ["拒否で回数を使い切り · 未試行", "拒否のあと再告知なし · 未試行"], triedRow: "拒否（安全フィルター）", triedStory: "の安全フィルターが何も出力する前にリクエストを拒否" },
  de: { story: ["key two wurde nicht versucht: die Ablehnungen davor haben „Nach einer Ablehnung erneut fragen“ aufgebraucht, die letzte Ablehnung ist das, was Claude Code erhalten hat", "spare@example.com wurde nicht versucht: ein Claude-Konto hat diese Unterhaltung abgelehnt, und den anderen Claude-Konten des Abos wird sie nicht erneut erzählt"], row: ["Ablehnungen aufgebraucht · nicht versucht", "nach einer Ablehnung nicht erneut erzählt · nicht versucht"], triedRow: "abgelehnt (Sicherheitsfilter)", triedStory: "hat die Anfrage abgelehnt, bevor etwas gesagt wurde" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(want)) {
    test(`${engine} ${lang}: a seat a refusal abandoned says why it wasn't tried`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const context = await browser.newContext({ viewport: { width: 1100, height: 760 }, reducedMotion: "reduce" });
      const page = await context.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang));
      t.after(async () => {
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-refusal-stop.png`), fullPage: true });
        }
        await browser.close();
      });
      await page.goto("http://magpie.test/?view=routing");
      await page.locator(".rt-days .rt-day").nth(1).click();
      await page.locator(".rt-req").nth(routes.length - 1).waitFor();
      const w = want[lang];

      // the story first, the stage having settled: why each was never
      // tried, and the tried one's refusal
      await page.locator(".rt-req").nth(0).dispatchEvent("click");
      await page.waitForTimeout(300);
      const steps = await page.locator(".rt-steps li").allTextContents();
      for (const s of w.story) assert(steps.some((x) => x.includes(s)), JSON.stringify(steps));
      assert(steps.some((x) => x.includes("key one (") && x.includes(w.triedStory)), JSON.stringify(steps));

      // the seats' rows: the abandoned ones short, the tried one its refusal
      const rowOf = async (name) => {
        const row = page.locator(".rt-accts li").filter({ hasText: name }).first();
        await row.waitFor();
        return row.locator("em").first().textContent();
      };
      assert((await rowOf("key two")).includes(w.row[0]), await rowOf("key two"));
      assert((await rowOf("spare@example.com")).includes(w.row[1]), await rowOf("spare@example.com"));
      assert((await rowOf("key one")).includes(w.triedRow), await rowOf("key one"));
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "the page scrolls sideways");
      assert.deepEqual(errors, []);
    });
  }
}
