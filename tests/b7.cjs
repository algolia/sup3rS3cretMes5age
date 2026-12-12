const assert = require('node:assert/strict');

module.exports = async ({ page, context }) => {
  let config = { fragmentLinks: true };
  await page.route('**/config', route => config ? route.fulfill({ json: config }) : route.abort());

  const message = page.locator('#textarea1');
  const result = page.locator('#url');
  const filename = 'fixture + café.bin';
  const bytes = Buffer.from([0, 63, 255, 10]);
  const text = 'Disposable private link fixture';
  const makeLink = async (attachment = false) => {
    await page.goto('/msg?lang=en');
    await message.fill(text);
    if (attachment) {
      await page.locator('#file-input').setInputFiles({
        name: filename, mimeType: 'application/octet-stream', buffer: bytes
      });
    }
    await page.locator('button.encrypt').click();
    await result.waitFor();
    return new URL(await result.inputValue());
  };

  const privateLink = await makeLink(true);
  assert.equal(privateLink.search, '');
  const credentials = new URLSearchParams(privateLink.hash.slice(1));
  assert.ok(credentials.has('token') && credentials.has('filetoken'));
  assert.equal(credentials.get('filename'), filename);

  config = { fragmentLinks: false };
  const legacyLink = await makeLink();
  assert.equal(legacyLink.hash, '');
  assert.ok(legacyLink.searchParams.has('token'));

  const privateRequests = [];
  const inspect = request => {
    const url = new URL(request.url());
    privateRequests.push({
      path: url.pathname,
      method: request.method(),
      sensitive: ['token', 'filetoken', 'filename'].some(key => url.searchParams.has(key))
    });
  };
  page.on('request', inspect);
  await page.goto(privateLink.toString(), { waitUntil: 'networkidle' });
  assert.equal(privateRequests.filter(({ path }) => path.startsWith('/secret')).length, 0);
  const item = page.waitForEvent('download');
  await page.locator('#reveal-message').press('Enter');
  const download = await item;
  assert.equal(await message.inputValue(), text);
  assert.equal(download.suggestedFilename(), filename);
  const chunks = [];
  for await (const chunk of await download.createReadStream()) {
    chunks.push(chunk);
  }
  assert.ok(Buffer.concat(chunks).equals(bytes));
  assert.ok(privateRequests.some(({ path, method }) => path === '/getmsg' && method === 'GET'));
  assert.equal(privateRequests.filter(({ path, method }) => path === '/secret/redeem' && method === 'POST').length, 2);
  assert.ok(privateRequests.every(({ sensitive }) => !sensitive));
  page.off('request', inspect);

  const revealLegacy = async link => {
    await page.goto(link, { waitUntil: 'networkidle' });
    await page.locator('#reveal-message').press('Enter');
    await message.waitFor();
    assert.equal(await message.inputValue(), text);
  };
  await revealLegacy(legacyLink.toString());

  const response = await context.request.post('/secret', { multipart: { msg: text } });
  assert.equal(response.status(), 200);
  const { token } = await response.json();
  await revealLegacy('/getmsg?token=' + encodeURIComponent(token));

  config = null;
  const fallbackLink = await makeLink();
  assert.equal(fallbackLink.hash, '');
  assert.ok(fallbackLink.searchParams.has('token'));
};
