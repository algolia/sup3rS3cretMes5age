const assert = require('node:assert/strict');

module.exports = async ({ page, context }) => {
  const reveal = page.locator('#reveal-message');
  const message = page.locator('#textarea1');
  const copy = page.locator('.clipboard');
  const attachment = page.locator('#attachment-unavailable');
  const fixture = 'Disposable message remains readable';
  let status = 404;
  let invalidAttachment = false;
  let malformed = false;
  const reads = [];
  let downloads = 0;
  page.on('download', () => downloads++);
  await page.route('**/secret/redeem', route => {
    const { token } = route.request().postDataJSON();
    reads.push(token);
    if (status === 'offline') return route.abort('internetdisconnected');
    if (malformed) {
      return route.fulfill({ status: 200, contentType: 'application/json', body: 'not json' });
    }
    if (token === 'fixture-file' && invalidAttachment) {
      return route.fulfill({ json: { msg: '<invalid attachment>' } });
    }
    if (token === 'fixture-file' || status !== 200) {
      return route.fulfill({ status: token === 'fixture-file' ? 404 : status, json: { message: 'Private error fixture' } });
    }
    return route.fulfill({ json: { msg: fixture } });
  });

  const open = async (withFile = false, lang = 'en') => {
    reads.length = 0;
    const fragment = withFile ? '#token=fixture-text&filetoken=fixture-file&filename=fixture.bin' : '#token=fixture-text';
    await page.goto(`/getmsg?lang=${lang}` + fragment, { waitUntil: 'networkidle' });
    assert.equal(reads.length, 0);
  };
  const assertTextUnavailable = async selector => {
    await reveal.press('Enter');
    const error = page.locator(selector);
    await error.waitFor();
    assert.ok(!(await error.textContent()).includes('Private error fixture'));
    assert.equal(await error.evaluate(element => element === document.activeElement), true);
    await message.waitFor({ state: 'hidden' });
    assert.equal(await message.inputValue(), '');
    await copy.waitFor({ state: 'hidden' });
    await page.locator('[name="newMsg"]').waitFor();
    await page.waitForLoadState('networkidle');
    assert.deepEqual(reads, ['fixture-text']);
  };

  for (const [response, selector] of [[404, '#message-unavailable'], [400, '#message-unavailable'], [500, '#reveal-service-error']]) {
    status = response;
    await open(true);
    await assertTextUnavailable(selector);
  }

  // A malformed 2xx body is a service failure, not a connection problem.
  status = 200;
  malformed = true;
  await open();
  await assertTextUnavailable('#reveal-service-error');
  malformed = false;

  // A rate limit rejects the request before the token is consumed: the
  // captured link must survive so the recipient can retry.
  status = 429;
  await open();
  await reveal.press('Enter');
  const rateLimited = page.locator('#reveal-rate-limited');
  await rateLimited.waitFor();
  assert.equal(await reveal.isEnabled(), true);
  assert.equal(await page.locator('#reveal-panel').isVisible(), true);
  await message.waitFor({ state: 'hidden' });
  assert.deepEqual(reads, ['fixture-text']);
  status = 200;
  await reveal.press('Enter');
  await message.waitFor();
  assert.equal(await message.inputValue(), fixture);
  await rateLimited.waitFor({ state: 'hidden' });
  await copy.waitFor();
  assert.deepEqual(reads, ['fixture-text', 'fixture-text']);

  await page.locator('#language-select').selectOption('de');
  await page.waitForFunction(() => document.documentElement.lang === 'de');
  assert.match(await rateLimited.textContent(), /^Zu viele Anfragen/);

  status = 'offline';
  await open();
  await context.setOffline(true);
  try {
    assert.equal(await page.evaluate(() => navigator.onLine), false);
    await assertTextUnavailable('#reveal-network-error');
  } finally {
    await context.setOffline(false);
  }

  status = 200;
  for (const invalid of [false, true]) {
    invalidAttachment = invalid;
    await open(true, 'de');
    await reveal.press('Enter');
    await attachment.waitFor();
    assert.match(await attachment.textContent(), /Anhang/);
    assert.equal(await message.inputValue(), fixture);
    await copy.waitFor();
    await page.waitForLoadState('networkidle');
    assert.equal(downloads, 0);
    assert.deepEqual(reads, ['fixture-text', 'fixture-file']);
    await page.locator('#clear-message').press('Enter');
    await attachment.waitFor({ state: 'hidden' });
    await message.waitFor({ state: 'hidden' });
    await copy.waitFor({ state: 'hidden' });
  }
};
