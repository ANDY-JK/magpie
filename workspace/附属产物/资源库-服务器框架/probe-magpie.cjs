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
    await p.waitForTimeout(200);
    const before = await p.evaluate(() => window.__proto.ASSET.length);
    await p.locator('[data-act="add"]').click();
    await p.waitForTimeout(120);
    await p.fill('#add-url', 'https://free-tier.example.oracle.com');
    await p.selectOption('#add-kind', 'vm');
    await p.locator('[data-act="probe"]').click();
    await p.waitForTimeout(150);
    const probeText = await p.locator('.sheet').innerText();
    await p.locator('.win').screenshot({ path: path.resolve(__dirname, "shots-magpie", name + "-probe-result.png") });
    await p.locator('[data-act="confirm-add"]').click();
    await p.waitForTimeout(200);
    const after = await p.evaluate(() => window.__proto.ASSET.length);
    const newest = await p.evaluate(() => window.__proto.ASSET[window.__proto.ASSET.length - 1]);
    await p.locator('.win').screenshot({ path: path.resolve(__dirname, "shots-magpie", name + "-probe-added.png") });
    // run keepalive on the new one if it has one
    let keepOk = null;
    if (newest.billing.keepalive !== '无') {
      await p.locator('.asset-edit [data-act="keepalive:' + newest.id + '"]').first().click();
      await p.waitForTimeout(120);
      keepOk = await p.evaluate((id) => window.__proto.ASSET.find(a => a.id === id).history.some(h => h.f === '保活'), newest.id);
    }
    console.log(JSON.stringify({ engine: name, before, after, keepalive: newest.billing.keepalive, keepMethodSeen: /保活（防回收）/.test(probeText), evidenceSeen: /探测证据/.test(probeText), keepOk, errors }));
    await b.close();
  }
})();
