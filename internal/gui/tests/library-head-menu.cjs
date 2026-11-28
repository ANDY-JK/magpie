// The Library's file/backup actions live under one More button now. The
// original buttons stay in the DOM (hidden) with their names, titles and
// disabled states; the app's own row menu shows a menu item for each. These
// helpers let a regression reach either without depending on Playwright's
// visibility rules. No API calls here: the fixtures in each test fake them.
const assert = require("node:assert/strict");

// The hidden action button, for assertions on its own name, title or state.
function act(page, cls) {
  return page.locator("#view-library .lib-headmenu " + cls);
}

// Open More and return the menu item for cls. The menu item's name comes
// from the action's aria-label, so it is translated with the page.
async function openAct(page, cls) {
  const b = act(page, cls);
  const name = await b.getAttribute("aria-label");
  assert.ok(name, "the action " + cls + " is named");
  await page.locator("#view-library .lib-headmore").click();
  return page.locator(".row-menu .rm-item").filter({ has: page.locator(".rm-name", { hasText: name }) }).first();
}

module.exports = { act, openAct };
