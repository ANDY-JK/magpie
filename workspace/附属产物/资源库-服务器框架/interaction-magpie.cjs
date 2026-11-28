const { chromium, webkit } = require("playwright");
const { pathToFileURL } = require("url");
const path = require("path");
const base = pathToFileURL(path.resolve(__dirname, "index.html")).href;
(async () => {
  for (const [name, engine] of [["chromium", chromium], ["webkit", webkit]]) {
    const b = await engine.launch({ headless: true });
    const p = await b.newPage({ viewport: { width: 1280, height: 900 } });
    const errors = [];
    p.on("pageerror", (e) => errors.push(e.message));
    p.on("console", (m) => { if (m.type() === "error") errors.push(m.text()); });
    await p.goto(base + "?view=list&size=roomy", { waitUntil: "load" });
    await p.waitForTimeout(250);

    // click Oracle row (needs keepalive) -> expanded
    const oracle = p.locator('.asset[data-act="row:oracle"]');
    await oracle.click();
    await p.waitForTimeout(200);
    const expanded = await p.locator(".asset-edit").count();
    const keepBar = await p.locator(".exp-keep").count();
    await p.locator(".win").screenshot({ path: path.resolve(__dirname, "shots-magpie", name + "-expanded-oracle.png") });

    // hit "立即保活" inside the expanded row
    const keepBtn = p.locator('.asset-edit [data-act="keepalive:oracle"]').first();
    const before = await p.evaluate(() => window.__proto.ASSET.find(a => a.id === "oracle").history.length);
    await keepBtn.click();
    await p.waitForTimeout(200);
    const after = await p.evaluate(() => window.__proto.ASSET.find(a => a.id === "oracle").history.length);
    const alert = await p.evaluate(() => window.__proto.ASSET.find(a => a.id === "oracle").alert);
    await p.locator(".win").screenshot({ path: path.resolve(__dirname, "shots-magpie", name + "-expanded-kept.png") });

    // toggle global keepalive
    await p.locator('[data-act="toggle-keepalive"]').click();
    await p.waitForTimeout(150);
    const keepOn = await p.evaluate(() => window.__proto.S.keepaliveOn);

    console.log(JSON.stringify({ engine: name, expanded, keepBar, historyBefore: before, historyAfter: after, alertAfter: alert || "", keepOnAfterToggle: keepOn, errors }));
    await b.close();
  }
})();
