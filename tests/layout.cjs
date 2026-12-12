const assert = require('node:assert/strict');

module.exports = async ({page, mobile}) => {
  if (mobile) await page.setViewportSize({width: 320, height: 640});
  for (const route of ['/msg', '/getmsg']) {
    await page.goto(route);
    const picker = page.locator('#language-select');
    await picker.selectOption(mobile ? 'ar' : 'de');
    await page.locator(mobile ? 'html[dir="rtl"]' : 'html[lang="de"]').waitFor();
    await page.evaluate(() => document.fonts.ready);
    assert.ok(await page.evaluate(() => {
      const {clientWidth, scrollWidth} = document.documentElement;
      const header = document.querySelector('header').getBoundingClientRect();
      const panel = document.querySelector('.container').getBoundingClientRect();
      const footer = document.querySelector('footer').getBoundingClientRect();
      return scrollWidth <= clientWidth && header.bottom <= panel.top && panel.bottom <= footer.top;
    }));
    await picker.press('Tab');
    assert.ok(await page.locator(':focus-visible').count());
  }
};
