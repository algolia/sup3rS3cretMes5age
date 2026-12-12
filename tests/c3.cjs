const assert = require('node:assert/strict');

module.exports = async ({ page, mobile }) => {
  await page.addInitScript(() => {
    Object.defineProperty(navigator, 'clipboard', { value: undefined });
    document.execCommand = action => {
      if (action !== 'copy' || window.copyBlocked) return false;
      window.copiedFixture = document.activeElement.value;
      return true;
    };
  });
  await page.route('**/config', route => route.fulfill({ json: {} }));
  // Delay the creation response: expiry must be measured from the moment
  // the server answers (token mint time), not from the submit click.
  await page.route('**/secret', async route => {
    await new Promise(resolve => setTimeout(resolve, 3000));
    await route.fulfill({ json: { token: 'disposable-share' } });
  });

  await page.goto('/msg?lang=en');
  const message = page.locator('#textarea1');
  await message.fill('Disposable draft');
  await page.locator('#ttl').selectOption('24h');
  const submittedAt = Date.now();
  await page.locator('button.encrypt').click();
  await page.getByRole('heading', { name: 'Link ready' }).waitFor();
  const expiry = page.locator('#link-expiry');
  assert.match(await expiry.textContent(), /^Expires /);
  const deadline = new Date(await expiry.getAttribute('datetime')).getTime();
  const dayMs = 24 * 60 * 60 * 1000;
  assert.ok(deadline >= submittedAt + dayMs + 2500);
  assert.ok(deadline < submittedAt + dayMs + 5000);

  const shareLink = page.locator('#url');
  const value = await shareLink.inputValue();
  assert.equal(await shareLink.getAttribute('type'), 'password');
  assert.ok(value.endsWith('/getmsg?token=disposable-share'));
  const show = page.getByRole('button', { name: 'Show link' });
  const hide = page.getByRole('button', { name: 'Hide link' });
  if (mobile) await show.tap();
  else await show.press('Enter');
  assert.equal(await shareLink.getAttribute('type'), 'text');
  assert.ok(await shareLink.inputValue() === value);
  await hide.press('Space');
  assert.equal(await shareLink.getAttribute('type'), 'password');
  await show.click();

  const copy = page.getByRole('button', { name: 'Copy link' });
  await copy.press('Enter');
  await page.getByText('Link copied.').waitFor();
  assert.equal(await shareLink.getAttribute('type'), 'password');
  await show.waitFor();
  assert.ok(await page.evaluate(expected => window.copiedFixture === expected, value));

  await page.evaluate(() => { window.copyBlocked = true; });
  await copy.press('Enter');
  await page.getByText('Select and copy the link.').waitFor();
  assert.equal(await shareLink.getAttribute('type'), 'text');
  assert.ok(await shareLink.evaluate(input =>
    input === document.activeElement && input.selectionStart === 0 && input.selectionEnd === input.value.length
  ));

  await page.locator('#language-select').selectOption('he');
  await expiry.filter({ hasText: 'בתוקף עד' }).waitFor();
  await page.getByRole('button', { name: 'הסתרת הקישור' }).click();
  assert.equal(await shareLink.getAttribute('type'), 'password');
  assert.ok(await page.locator('#copy-fallback').isHidden());
  await page.getByRole('button', { name: 'הצגת הקישור' }).click();
  await page.locator('#create-another').press('Enter');
  assert.equal(await shareLink.getAttribute('type'), 'password');
  await message.waitFor();
  assert.equal(await message.inputValue(), '');
  assert.equal(await page.locator('#file-input').inputValue(), '');
  assert.equal(await page.locator('#ttl').inputValue(), '48h');
  assert.equal(await shareLink.inputValue(), '');
  await shareLink.waitFor({ state: 'hidden' });
  assert.ok(await message.evaluate(input => input === document.activeElement));
};
