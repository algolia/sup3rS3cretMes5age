const assert = require('node:assert/strict');

module.exports = async ({ page }) => {
  await page.route('**/config', route => route.fulfill({ json: { maxFileBytes: 100 } }));
  let attempts = 0;
  let release;
  const pending = new Promise(resolve => { release = resolve; });
  let validPayload = false;
  await page.route('**/secret', async route => {
    attempts++;
    const body = route.request().postData() ?? '';
    validPayload = body.includes('name="msg"\r\n\r\nDisposable draft') &&
      body.includes('name="ttl"\r\n\r\n168h') && body.includes('name="file"; filename="fixture.bin"');
    if (attempts === 1) {
      await pending;
      await route.fulfill({ status: 500, body: 'Fixture failure' });
    } else {
      await route.fulfill({ json: { token: 'disposable' } });
    }
  });

  const message = page.getByLabel('Message', { exact: true });
  const file = page.locator('#file-input');
  const submit = page.getByRole('button', { name: 'Create secure link' });
  const remove = page.locator('#file-remove');
  const busy = page.locator('#create-status');
  await page.goto('/msg?lang=en');
  await submit.click();
  assert.equal(attempts, 0);
  assert.equal(await message.evaluate(input => input.validity.valueMissing), true);

  await message.fill('Disposable draft');
  await page.getByLabel('Expires in').selectOption('168h');
  await file.setInputFiles({
    name: 'a'.repeat(180) + '.bin', mimeType: 'application/octet-stream', buffer: Buffer.from([1])
  });
  assert.equal(await page.locator('.file-name').evaluate(element => element.scrollWidth <= element.clientWidth), true);
  await remove.press('Enter');
  assert.equal(await file.inputValue(), '');
  assert.equal(await file.evaluate(input => input === document.activeElement), true);
  await remove.waitFor({ state: 'hidden' });

  await file.setInputFiles({
    name: 'fixture.bin', mimeType: 'application/octet-stream', buffer: Buffer.from([1])
  });
  const first = page.waitForRequest('**/secret');
  await submit.press('Enter');
  try {
    await first;
    await busy.waitFor();
    assert.equal(await message.isDisabled(), true);
    assert.equal(await submit.isDisabled(), true);
    await page.locator('#secretform').evaluate(form => form.requestSubmit());
    assert.equal(attempts, 1);
  } finally {
    release();
  }

  await page.locator('#create-error').waitFor();
  assert.equal(await message.inputValue(), 'Disposable draft');
  assert.equal(await page.locator('.file-name').textContent(), 'fixture.bin');
  assert.equal(await page.locator('#ttl').inputValue(), '168h');
  await busy.waitFor({ state: 'hidden' });
  await submit.click();
  await page.locator('#url').waitFor();
  assert.equal(attempts, 2);
  assert.equal(validPayload, true);
  assert.equal(await message.inputValue(), '');
  assert.equal(await page.locator('#ttl').inputValue(), '48h');
};
