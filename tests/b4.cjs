const assert = require('node:assert/strict');

module.exports = async ({ page }) => {
  let createStatus = 500;
  const fixture = 'Disposable test message';
  await page.route(url => ['/secret', '/secret/redeem'].includes(url.pathname), route => {
    const request = route.request();
    if (request.method() === 'POST' && new URL(request.url()).pathname === '/secret') {
      return route.fulfill({ status: createStatus, json: { token: 'disposable' } });
    }
    return route.fulfill({ json: { msg: fixture } });
  });

  const message = page.locator('#textarea1');
  const file = page.locator('#file-input');
  const name = page.locator('.file-name');
  const setDraft = async () => {
    await message.fill(fixture);
    await file.setInputFiles({
      name: 'fixture.txt', mimeType: 'text/plain', buffer: Buffer.from('disposable test attachment')
    });
  };

  await page.goto('/msg?lang=en');
  await setDraft();
  await page.locator('button.encrypt').click();
  await page.locator('#create-error').waitFor();
  assert.equal(await message.inputValue(), fixture);
  assert.equal(await name.textContent(), 'fixture.txt');

  createStatus = 200;
  await page.locator('button.encrypt').click();
  await page.locator('#url').waitFor();
  assert.equal(await message.inputValue(), '');
  assert.equal(await file.inputValue(), '');
  assert.equal(await name.textContent(), 'No file chosen');

  await page.goto('/msg?lang=en');
  await setDraft();
  await page.goto('/msg?lang=es');
  await page.goBack();
  assert.equal(await message.inputValue(), '');
  assert.equal(await file.inputValue(), '');

  const open = async () => {
    await page.goto('/getmsg?token=disposable&lang=en');
    await page.locator('#reveal-message').press('Enter');
    await message.waitFor();
    assert.equal(await message.inputValue(), fixture);
  };
  await open();
  await page.locator('#clear-message').press('Enter');
  assert.equal(await message.inputValue(), '');
  await message.waitFor({ state: 'hidden' });
  await page.locator('.clipboard').waitFor({ state: 'hidden' });
  assert.equal(await page.locator('[name="newMsg"]').evaluate(button => button === document.activeElement), true);

  await open();
  await page.locator('[name="newMsg"]').click();
  await page.waitForURL(url => url.pathname === '/msg');
  await page.goBack();
  assert.equal(await message.inputValue(), '');
  await message.waitFor({ state: 'hidden' });

  await open();
  await page.evaluate(() => {
    window.dispatchEvent(new PageTransitionEvent('pageshow', { persisted: true }));
  });
  assert.equal(await message.inputValue(), '');
  await message.waitFor({ state: 'hidden' });
};
