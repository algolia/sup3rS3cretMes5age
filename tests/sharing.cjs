const assert = require('node:assert/strict');
const { readFile } = require('node:fs/promises');
const { execFileSync } = require('node:child_process');

module.exports = async ({ page, baseURL, mobile }) => {
  const text = 'One-time sample ✓';
  const bytes = Buffer.from([0, 1, 2, 255]);
  let reads = 0;
  page.on('request', request => {
    const path = new URL(request.url()).pathname;
    if ((path === '/secret' && request.method() === 'GET') || path === '/secret/redeem') reads++;
  });
  const reveal = async () => {
    const button = page.getByRole('button', { name: 'Reveal message' });
    assert.equal(await button.getAttribute('aria-describedby'), 'reveal-warning');
    if (mobile) await button.tap();
    else {
      await button.focus();
      await page.keyboard.press('Enter');
    }
  };
  for (const mode of ['text', 'file', 'cli']) {
    let link;
    if (mode === 'cli') {
      const body = execFileSync('curl', ['-fsS', '-F', 'msg=<-', baseURL + '/secret'], { input: text });
      link = baseURL + '/getmsg?token=' + encodeURIComponent(JSON.parse(body).token);
    } else {
      await page.goto('/msg');
      await page.locator('#textarea1').fill(text);
      if (mode === 'file') {
        await page.locator('#file-input').setInputFiles({
          name: 'test + data.bin', mimeType: 'application/octet-stream', buffer: bytes
        });
      }
      await page.locator('button.encrypt').click();
      await page.locator('#url').waitFor();
      link = await page.locator('#url').inputValue();
    }
    const initial = reads;
    await page.goto(link, { waitUntil: 'networkidle' });
    assert.equal(reads, initial);
    const download = mode === 'file' && page.waitForEvent('download');
    await reveal();
    await page.locator('#textarea1').waitFor();
    assert.equal(await page.locator('#textarea1').inputValue(), text);
    if (download) {
      const item = await download;
      assert.equal(item.suggestedFilename(), 'test + data.bin');
      assert.deepEqual(await readFile(await item.path()), bytes);
    }
    assert.equal(reads - initial, mode === 'file' ? 2 : 1);
    await page.goto(link, { waitUntil: 'networkidle' });
    const replay = page.waitForResponse(r => r.status() === 404 && new URL(r.url()).pathname.startsWith('/secret'));
    await reveal();
    await replay;
    await page.locator('#message-unavailable').waitFor();
    await page.locator('.clipboard').waitFor({ state: 'hidden' });
  }
};
