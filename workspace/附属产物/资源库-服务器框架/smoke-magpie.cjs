const { chromium, webkit } = require("playwright");
const { pathToFileURL } = require("url");
const path = require("path");
const base = pathToFileURL(path.resolve(__dirname, "index.html")).href;

const shots = [
  ["list-compact", "?view=list&size=compact", 1000, 860],
  ["list-roomy", "?view=list&size=roomy", 1300, 900],
  ["detail-compact", "?view=detail&size=compact&id=oracle", 1000, 860],
  ["detail-roomy", "?view=detail&size=roomy&id=oracle", 1300, 900],
  ["matrix-roomy", "?view=matrix&size=roomy", 1300, 900],
  ["flows-roomy", "?view=flows&size=roomy", 1300, 900],
  ["fields-roomy", "?view=fields&size=roomy", 1300, 900],
  ["list-compact-dark", "?view=list&size=compact&theme=dark", 1000, 860],
  ["list-roomy-annot", "?view=list&size=roomy&annot=1", 1300, 900],
];

(async () => {
  for (const [engineName, engine] of [["chromium", chromium], ["webkit", webkit]]) {
    const browser = await engine.launch({ headless: true });
    for (const [name, qs, w, h] of shots) {
      const page = await browser.newPage({ viewport: { width: w, height: h } });
      const errors = [];
      page.on("pageerror", (e) => errors.push("pageerror: " + e.message));
      page.on("console", (m) => { if (m.type() === "error") errors.push("console: " + m.text()); });
      await page.goto(base + qs, { waitUntil: "load" });
      await page.waitForTimeout(300);
      const data = await page.evaluate(() => {
        const win = document.querySelector(".win");
        const sc = document.querySelector(".scrollable");
        return {
          view: window.__proto?.S?.view,
          size: window.__proto?.S?.size,
          rows: document.querySelectorAll(".asset").length,
          sects: document.querySelectorAll(".sect").length,
          tabs: document.querySelectorAll(".pages button").length,
          h: document.querySelector(".annexhead h2")?.textContent || "",
          winW: win ? Math.round(win.getBoundingClientRect().width) : 0,
          overflowX: sc ? sc.scrollWidth - sc.clientWidth : null,
        };
      });
      await page.locator(".win").screenshot({ path: path.resolve(__dirname, "shots-magpie", engineName + "-" + name + ".png") });
      console.log(JSON.stringify({ engine: engineName, name, errors, ...data }));
      await page.close();
    }
    await browser.close();
  }
})();
