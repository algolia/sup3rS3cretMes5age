const assert = require('node:assert/strict');

module.exports = async ({ page }) => {
  const message = page.locator('#textarea1');
  const revealButton = page.locator('#reveal-message');
  const fixture = 'Disposable test message';
  const filename = 'notes & café + 100%.txt';
  const bytes = Buffer.from([0, 120, 255, 10]);
  const requests = [];
  let mode = 'success';
  let holdRequest;
  let requestStarted;
  await page.route(url => ['/secret', '/secret/redeem'].includes(url.pathname), async route => {
    const request = route.request();
    const url = new URL(request.url());
    const data = request.postData();
    const body = data && request.headers()['content-type'] === 'application/json'
      ? JSON.parse(data)
      : null;
    requests.push({
      properRequest: url.pathname === '/secret/redeem' && !url.search && request.method() === 'POST',
      body
    });

    if (mode === 'hold') {
      requestStarted();
      await holdRequest;
      await route.fulfill({ json: { msg: fixture } }).catch(() => {});
    } else if (mode === 'redirect') {
      await route.fulfill({ status: 307, headers: { location: '/secret' } });
    } else {
      await route.fulfill({
        json: { msg: body?.token === 'disposable-file' ? bytes.toString('base64') : fixture }
      });
    }
  });

  const assertScrubbed = async lang => {
    await page.waitForURL(url => url.pathname === '/getmsg' && url.search === '?lang=' + lang && !url.hash);
  };
  const open = async (source, lang = 'en') => {
    await page.goto(source);
    await assertScrubbed(lang);
    await page.waitForLoadState('networkidle');
    assert.equal(requests.length, 0);
    await message.waitFor({ state: 'hidden' });
  };
  const verifyRequests = tokens => {
    assert.equal(requests.length, tokens.length);
    assert.ok(requests.every(({ properRequest, body }, i) =>
      properRequest && Object.keys(body ?? {}).length === 1 && body.token === tokens.at(i)
    ));
    requests.length = 0;
  };

  await open('/getmsg?token=disposable-text&lang=en');
  await revealButton.evaluate(button => button.click());
  assert.equal(requests.length, 0);
  await revealButton.press('Enter');
  await message.waitFor();
  assert.equal(await message.inputValue(), fixture);
  verifyRequests(['disposable-text']);

  await open('/getmsg?lang=en#token=disposable-text&filetoken=disposable-file&filename=' + encodeURIComponent(filename));
  await page.locator('#language-select').selectOption('de');
  await assertScrubbed('de');
  assert.equal(requests.length, 0);
  const downloadPromise = page.waitForEvent('download');
  await revealButton.press('Enter');
  const download = await downloadPromise;
  assert.equal(await message.inputValue(), fixture);
  assert.equal(download.suggestedFilename(), filename);
  const chunks = [];
  for await (const chunk of await download.createReadStream()) {
    chunks.push(chunk);
  }
  assert.ok(Buffer.concat(chunks).equals(bytes));
  verifyRequests(['disposable-text', 'disposable-file']);

  await open('/getmsg?token=disposable-text&lang=en#token=other');
  await revealButton.press('Enter');
  await page.locator('#message-unavailable').waitFor();
  await message.waitFor({ state: 'hidden' });
  verifyRequests([]);

  await open('/getmsg?token=disposable-text&token=other&lang=en');
  await revealButton.press('Enter');
  await page.locator('#message-unavailable').waitFor();
  await message.waitFor({ state: 'hidden' });
  verifyRequests([]);

  await open('/getmsg?lang=en#token=disposable-text');
  await page.reload();
  await revealButton.press('Enter');
  await page.locator('#message-unavailable').waitFor();
  await message.waitFor({ state: 'hidden' });
  verifyRequests([]);

  mode = 'redirect';
  await open('/getmsg?token=disposable-text&lang=en');
  await revealButton.press('Enter');
  await page.locator('#reveal-network-error').waitFor();
  await message.waitFor({ state: 'hidden' });
  verifyRequests(['disposable-text']);

  mode = 'hold';
  let releaseRequest;
  holdRequest = new Promise(resolve => { releaseRequest = resolve; });
  const started = new Promise(resolve => { requestStarted = resolve; });
  await open('/getmsg?lang=en#token=disposable-text');
  try {
    await revealButton.press('Enter');
    await started;
    assert.equal(await revealButton.isDisabled(), true);
    await page.keyboard.press('Enter');
    assert.equal(requests.length, 1);
    await page.evaluate(() => {
      window.dispatchEvent(new PageTransitionEvent('pagehide', { persisted: true }));
    });
  } finally {
    releaseRequest();
  }
  await page.waitForLoadState('networkidle');
  assert.equal(await message.inputValue(), '');
  await message.waitFor({ state: 'hidden' });
  verifyRequests(['disposable-text']);
};
