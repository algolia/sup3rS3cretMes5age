const assert = require('node:assert/strict');

module.exports = async ({ page, context }) => {
  const select = page.locator('#language-select');
  const waitForLanguage = lang =>
    page.waitForFunction(lang => document.documentElement.lang === lang, lang);

  // The server preloads the manifest and selected locale; the client must
  // reuse those responses instead of issuing duplicate requests.
  const initialRequests = [];
  const recordInitial = request => initialRequests.push(new URL(request.url()).pathname);
  page.on('request', recordInitial);
  await page.goto('/msg?lang=de', { waitUntil: 'networkidle' });
  await waitForLanguage('de');
  page.off('request', recordInitial);
  assert.equal(initialRequests.filter(path => path === '/static/locales-manifest.json').length, 1);
  assert.equal(initialRequests.filter(path => path === '/static/locales/de.json').length, 1);

  const missingLocale = '**/static/locales/es.json';
  await context.route(missingLocale, route => route.fulfill({ status: 404 }));
  await page.goto('/msg?lang=es', { waitUntil: 'networkidle' });
  await waitForLanguage('en');
  assert.equal(await select.inputValue(), 'en');
  await context.unroute(missingLocale);

  const slowLocale = '**/static/locales/de.json';
  let releaseGerman;
  const german = new Promise(resolve => { releaseGerman = resolve; });
  await context.route(slowLocale, async route => {
    await german;
    await route.fallback();
  });
  try {
    const request = page.waitForRequest(request => new URL(request.url()).pathname === '/static/locales/de.json');
    await select.selectOption('de');
    await request;
    await select.selectOption('fr');
    await waitForLanguage('fr');
    const response = page.waitForResponse(response => new URL(response.url()).pathname === '/static/locales/de.json');
    releaseGerman();

    // Wait through the late German response and verify that it cannot
    // overwrite the selected locale, including late-rendered error copy.
    await (await response).finished();
    await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
    assert.equal(await select.inputValue(), 'fr');
    const message = await page.evaluate(async () => {
      const { translate, whenLanguageReady } = await import('/static/utils.js');
      await whenLanguageReady();
      return translate('invalid_token', 'Invalid or missing token');
    });
    assert.equal(message, 'Jeton invalide ou manquant');
  } finally {
    releaseGerman();
    await context.unroute(slowLocale);
  }
};
