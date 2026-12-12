const assert = require('node:assert/strict');

module.exports = async ({page, mobile}) => {
  await page.route('**/config', route => route.fulfill({json: {maxFileBytes: 786432}}));
  if (mobile) await page.setViewportSize({width: 320, height: 640});
  for (const route of ['/msg', '/getmsg']) {
    await page.goto(route);
    const picker = page.locator('#language-select');
    if (route === '/msg') {
      await page.getByText('Maximum file size: 768 KB').waitFor();
      const ttl = await page.locator('#ttl').boundingBox();
      const create = await page.locator('button.encrypt').boundingBox();
      if (mobile) {
        assert.ok(create.y >= ttl.y + ttl.height);
        assert.equal(create.width, (await page.locator('#textarea1').boundingBox()).width);
      } else {
        assert.equal(ttl.y, create.y);
        assert.equal(ttl.height, create.height);
      }
    }
    await picker.selectOption(mobile ? 'ar' : 'de');
    await page.locator(mobile ? 'html[dir="rtl"]' : 'html[lang="de"]').waitFor();
    await page.evaluate(() => document.fonts.ready);
    const theme = await page.locator('#theme-select').boundingBox();
    const language = await picker.boundingBox();
    assert.equal(theme.y, language.y);
    assert.equal(theme.height, language.height);
    assert.equal(theme.width, language.width);
    assert.equal(Math.abs(theme.x - language.x) - theme.width, 8);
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
