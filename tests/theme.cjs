const assert = require('node:assert/strict');

module.exports = async ({ page, mobile }) => {
  const picker = page.locator('#theme-select');
  const theme = value => page.locator('html[data-theme="' + value + '"]').waitFor();
  const system = mobile ? 'dark' : 'light';
  const override = mobile ? 'light' : 'dark';
  await page.emulateMedia({colorScheme: system});
  await page.goto('/msg');
  await theme(system);
  await picker.selectOption(override);
  await theme(override);
  await page.route('**/secret', route => route.fulfill({json: {token: 'demo'}}));
  await page.fill('#textarea1', 'Disposable');
  await page.click('button.encrypt');
  await page.locator('#link-ready').waitFor();
  assert.deepEqual(await page.evaluate(() => ({...localStorage})), {'secret-message-theme': override});

  await page.route('**/secret/redeem', route => route.fulfill({status: 404, json: {}}));
  await page.goto('/getmsg#token=demo');
  await theme(override);
  assert.equal(await picker.inputValue(), override);
  await page.click('#reveal-message');
  await page.locator('#message-unavailable').waitFor();
  await picker.selectOption('system');
  await theme(system);
  await page.emulateMedia({colorScheme: override});
  await theme(override);
  assert.equal(await page.evaluate(() => localStorage.length), 0);

  await page.addInitScript(() => {
    Object.defineProperty(window, 'localStorage', {get() { throw new Error('disabled'); }});
  });
  await page.goto('/msg');
  await picker.selectOption(system);
  await theme(system);
};
