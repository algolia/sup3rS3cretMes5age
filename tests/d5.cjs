const assert = require('node:assert/strict');

module.exports = async ({ page }) => {
  await page.addInitScript(() => {
    window.copyLog = [];
    window.copyMode = 'native';
    Object.defineProperty(navigator, 'clipboard', {
      value: {
        async writeText(value) {
          window.copyLog.push(['native', value]);
          if (window.copyMode !== 'native') throw new DOMException('Fixture denial', 'NotAllowedError');
        }
      }
    });
    document.execCommand = command => {
      if (command !== 'copy') return false;
      window.copyLog.push(['fallback', document.activeElement.value]);
      return window.copyMode === 'fallback';
    };
  });
  const text = '  Disposable clipboard fixture 日本語\nSecond line  ';
  await page.route(url => ['/secret', '/secret/redeem'].includes(url.pathname), route => {
    const { pathname } = new URL(route.request().url());
    return route.fulfill({
      json: pathname === '/secret/redeem' ? { msg: text } : { token: 'disposable' }
    });
  });

  await page.goto('/msg?lang=en');
  assert.equal(await page.evaluate(() => window.isSecureContext), true);
  await page.locator('#textarea1').fill('Disposable draft');
  await page.locator('button.encrypt').click();
  const link = page.locator('#url');
  await link.waitFor();
  const expectedLink = await link.inputValue();
  await page.getByRole('button', { name: 'Copy link' }).press('Enter');
  await page.locator('#copy-complete').waitFor();
  assert.ok(await page.evaluate(expected => window.copyLog.length === 1 &&
    window.copyLog[0][0] === 'native' && window.copyLog[0][1] === expected, expectedLink));

  await page.goto('/getmsg?token=disposable&lang=en');
  await page.locator('#reveal-message').press('Enter');
  const copy = page.locator('button.clipboard');
  await copy.waitFor();
  await page.evaluate(() => { window.copyMode = 'fallback'; });
  await copy.press('Enter');
  await page.locator('#message-copied').waitFor();
  assert.ok(await page.evaluate(expected => window.copyLog.length === 2 &&
    window.copyLog[0][0] === 'native' && window.copyLog[1][0] === 'fallback' &&
    window.copyLog.every(([, value]) => value === expected), text));

  await page.evaluate(() => { window.copyMode = 'manual'; });
  await copy.press('Enter');
  await page.locator('#message-copy-fallback').waitFor();
  assert.ok(await page.locator('#textarea1').evaluate(input =>
    input === document.activeElement && input.selectionStart === 0 && input.selectionEnd === input.value.length
  ));
};
