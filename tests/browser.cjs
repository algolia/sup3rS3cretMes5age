const { chromium } = require('playwright-core');
const { readdirSync } = require('node:fs');

async function run() {
  const baseURL = process.argv[2];
  const browser = await chromium.launch({ channel: 'chrome' });
  try {
    const specs = readdirSync(__dirname).filter(f => f.endsWith('.cjs') && f !== 'browser.cjs');
    // Real application limits include static assets. Pace the suite without
    // weakening the limiter or mistaking throttled requests for UI failures.
    let next = 0;
    for (const spec of specs.sort()) {
      for (const mobile of [false, true]) {
        const context = await browser.newContext({
          baseURL, locale: 'en-US', isMobile: mobile, hasTouch: mobile,
          viewport: mobile ? { width: 390, height: 844 } : { width: 1366, height: 768 }
        });
        try {
          const page = await context.newPage();
          page.setDefaultTimeout(10000);
          await context.route('**/*', async route => {
            if (new URL(route.request().url()).origin !== baseURL) return route.abort();
            const delay = Math.max(0, next - Date.now());
            next = Date.now() + delay + 105;
            if (delay) await new Promise(resolve => setTimeout(resolve, delay));
            await route.continue();
          });
          console.log(spec, mobile ? 'mobile' : 'desktop');
          await require('./' + spec)({ page, context, baseURL, mobile });
        } finally {
          await context.close();
        }
      }
    }
  } finally {
    await browser.close();
  }
}

run().catch(error => {
  // Playwright errors can contain full URLs, DOM values or response bodies.
  console.error(error.name, error.stack?.split('\n').find(line => line.includes(__dirname) && line.includes(' at ')));
  process.exitCode = 1;
});
