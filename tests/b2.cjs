const assert = require('node:assert/strict');

module.exports = async ({ page }) => {
  let config = { maxFileBytes: 10 };
  let status = 200;
  let uploads = 0;
  await page.route('**/config', route => config ? route.fulfill({ json: config }) : route.abort());
  await page.route('**/secret', route => {
    uploads++;
    return route.fulfill({ status, json: { token: 'disposable' } });
  });

  const message = page.locator('#textarea1');
  const file = page.locator('#file-input');
  const name = page.locator('.file-name');
  const feedback = page.locator('#file-size');
  const error = page.locator('#create-error');
  const submit = page.locator('button.encrypt');
  const selectFile = size => file.setInputFiles({
    name: 'fixture.txt', mimeType: 'text/plain', buffer: Buffer.alloc(size, 65)
  });

  await page.goto('/msg?lang=en');
  await feedback.filter({ hasText: 'Maximum file size:' }).waitFor();
  await message.fill('Keep this draft');
  await selectFile(11);
  assert.match(await feedback.textContent(), /File size: 11/);
  await error.filter({ hasText: 'The file is too large' }).waitFor();
  await submit.click();
  assert.equal(uploads, 0);
  await page.locator('#language-select').selectOption('de');
  await error.filter({ hasText: 'Die Datei ist zu groß' }).waitFor();
  await selectFile(10);
  await error.waitFor({ state: 'hidden' });
  await submit.click();
  await page.locator('#url').waitFor();
  assert.equal(uploads, 1);

  config = { maxFileBytes: 0 };
  status = 413;
  await page.goto('/msg?lang=fr');
  await message.fill('Conserver ce brouillon');
  await selectFile(11);
  await feedback.filter({ hasText: 'Taille du fichier' }).waitFor();
  assert.doesNotMatch(await feedback.textContent(), /maximale/);
  await submit.click();
  await error.filter({ hasText: 'Le fichier est trop volumineux' }).waitFor();
  assert.equal(await message.inputValue(), 'Conserver ce brouillon');
  assert.equal(await name.textContent(), 'fixture.txt');
  assert.equal(uploads, 2);

  status = 200;
  await selectFile(3);
  await error.waitFor({ state: 'hidden' });
  await submit.click();
  await page.locator('#url').waitFor();
  assert.equal(uploads, 3);

  config = { maxFileBytes: 1048576 };
  await page.goto('/msg?lang=en');
  await feedback.filter({ hasText: 'Maximum file size: 1 MB' }).waitFor();
  await selectFile(1000);
  assert.match(await feedback.textContent(), /File size: 1,000 B/);

  config = null;
  await page.goto('/msg?lang=en');
  await message.fill('Config unavailable');
  await selectFile(20);
  await feedback.filter({ hasText: 'File size: 20' }).waitFor();
  assert.doesNotMatch(await feedback.textContent(), /Maximum/);
  await submit.click();
  await page.locator('#url').waitFor();
  assert.equal(uploads, 4);

  config = { maxFileBytes: 786432 };
  await page.goto('/msg?lang=en');
  await feedback.filter({ hasText: 'Maximum file size: 768 KB' }).waitFor();
  await selectFile(1536);
  assert.match(await feedback.textContent(), /File size: 1\.5 KB/);
  await selectFile(1572864);
  assert.match(await feedback.textContent(), /File size: 1\.5 MB/);
  assert.match(await feedback.textContent(), /Maximum file size: 768 KB/);
  await error.filter({ hasText: 'The file is too large' }).waitFor();
};
