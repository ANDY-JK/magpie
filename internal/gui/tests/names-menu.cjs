// Run with Node's test runner and Playwright on the module path; see README.md.
// The provider editor keeps its footer to adding and fetching models: the
// names and reasoning levels of the models open from a model chip's
// right-click menu, where the model's own settings live too.
const NAMES = { en: "Names & levels", zh: "名称与推理档位", "zh-TW": "名稱與推理檔位", ja: "名前と推論レベル", de: "Namen & Stufen" };

// openNames opens the editor's Names & levels and gives the open pane.
async function openNames(page, lang) {
  const chip = page.locator(".editor .mchips .mchip").first();
  await chip.scrollIntoViewIfNeeded();
  await page.waitForTimeout(150);
  await chip.click({ button: "right" });
  await page.locator(".pop.row-menu").getByRole("menuitem", { name: NAMES[lang] }).click();
  return page.locator(".mnames:not([hidden])");
}

module.exports = { openNames, NAMES };
