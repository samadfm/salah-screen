// Responsive screenshots and horizontal overflow checks for the admin and display.
// Run with Node.js and Playwright installed: node tests/ui/screens.js
'use strict';

const { spawn, execFileSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { chromium } = require('playwright');

const root = path.resolve(__dirname, '../..');
const outDir = path.join(__dirname, 'out');
const dataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'salah-screen-ui-'));
const port = Number(process.env.SALAH_UI_PORT || (20000 + Math.floor(Math.random() * 30000)));
const baseURL = `http://127.0.0.1:${port}`;
const widths = [360, 390, 768, 1024, 1366, 1920, 2560];

function waitForServer(proc) {
  return new Promise((resolve, reject) => {
    let output = '';
    const timer = setTimeout(() => reject(new Error(`Server did not start: ${output}`)), 30000);
    proc.stdout.on('data', chunk => { output += chunk.toString(); });
    proc.stderr.on('data', chunk => { output += chunk.toString(); });
    const poll = async () => {
      if (proc.exitCode !== null) { clearTimeout(timer); reject(new Error(`Server exited: ${output}`)); return; }
      try {
        const response = await fetch(`${baseURL}/display/`);
        if (response.ok) { clearTimeout(timer); resolve(); return; }
      } catch (_) { /* server is still starting */ }
      setTimeout(poll, 200);
    };
    poll();
  });
}

async function main() {
  fs.mkdirSync(outDir, { recursive: true });
  // Build first and run the binary directly, so stopping it really stops the server.
  const bin = path.join(dataDir, process.platform === 'win32' ? 'salah-screen-ui.exe' : 'salah-screen-ui');
  execFileSync('go', ['build', '-o', bin, '.'], { cwd: root, stdio: 'inherit' });
  const server = spawn(bin, ['-listen', `127.0.0.1:${port}`, '-data', dataDir], {
    cwd: root, stdio: ['ignore', 'pipe', 'pipe'], windowsHide: true
  });
  let browser;
  try {
    await waitForServer(server);
    browser = await chromium.launch({ headless: true });
    const admin = await browser.newPage({ viewport: { width: 360, height: 760 }, deviceScaleFactor: 1 });
    const adminFailures = [];
    await admin.addInitScript(() => {
      window.__cspViolations = [];
      document.addEventListener('securitypolicyviolation', event => {
        window.__cspViolations.push(`${event.violatedDirective}: ${event.blockedURI}`);
      });
    });
    // Errors from outside services (weather, GitHub) are not failures of this app; same origin HTTP errors are checked below.
    admin.on('console', message => { if (message.type() === 'error' && !message.text().startsWith('Failed to load resource')) adminFailures.push(message.text()); });
    admin.on('response', response => { if (response.url().startsWith(baseURL) && response.status() >= 400 && ![401, 304].includes(response.status())) adminFailures.push(response.url() + ': HTTP ' + response.status()); });
    admin.on('pageerror', error => adminFailures.push(error.message));
    admin.on('requestfailed', request => {
      if (request.failure()?.errorText?.includes('CSP')) adminFailures.push(request.url() + ': ' + request.failure().errorText);
    });
    await admin.goto(`${baseURL}/admin/`, { waitUntil: 'networkidle' });
    const setupCode = fs.readFileSync(path.join(dataDir, 'setup-code.txt'), 'utf8').trim();
    const password = 'SalahScreenTest2026!';
    await admin.locator('#setupCode').fill(setupCode);
    await admin.locator('#pw').fill(password);
    await admin.locator('#pw2').fill(password);
    await admin.locator('#authBtn').click();
    await admin.locator('#siteBar').waitFor({ state: 'visible', timeout: 30000 });
    await admin.locator('#logoutBtn').click();
    await admin.locator('#authTitle').waitFor({ state: 'visible' });
    await admin.locator('#pw').fill(password);
    await admin.locator('#authBtn').click();
    await admin.locator('#siteBar').waitFor({ state: 'visible', timeout: 30000 });
    await admin.waitForFunction(() => !document.querySelector('#familyTabBtn').hasAttribute('hidden'));
    const sections = ['general', 'location', 'times', 'iqamah', 'display', 'slides', 'family', 'tracker', 'security', 'sites'];
    for (const width of widths) {
      const height = Math.max(700, Math.round(width * 0.72));
      await admin.setViewportSize({ width, height });
      if (width < 900) {
        await admin.locator('#sectionMenuBtn').click();
        await admin.keyboard.press('Escape');
        if (await admin.locator('#sectionMenuBtn').getAttribute('aria-expanded') !== 'false') throw new Error(`Escape did not close menu at ${width}px`);
        await admin.locator('#sectionMenuBtn').click();
        await admin.locator('#siteBar').click();
        if (await admin.locator('#sectionMenuBtn').getAttribute('aria-expanded') !== 'false') throw new Error(`Outside click did not close menu at ${width}px`);
      }
      for (const section of sections) {
        if (width < 900) {
          await admin.locator('#sectionMenuBtn').click();
          if (await admin.locator('#sectionMenuBtn').getAttribute('aria-expanded') !== 'true') throw new Error(`Menu did not open at ${width}px`);
        }
        await admin.locator(`#tabs [data-tab="${section}"]`).click();
        await admin.waitForTimeout(100);
        const label = await admin.locator('#currentSection').textContent();
        const selected = await admin.locator(`#tabs [data-tab="${section}"]`).textContent();
        if (label !== selected) adminFailures.push(`Section label mismatch at ${width}px: ${label} != ${selected}`);
        if (width < 900 && await admin.locator('#sectionMenuBtn').getAttribute('aria-expanded') !== 'false') adminFailures.push(`Menu remained open at ${width}px`);
        const dimensions = await admin.evaluate(() => ({
          windowWidth: window.innerWidth,
          documentWidth: document.documentElement.scrollWidth,
          bodyWidth: document.body.scrollWidth,
          cspViolations: window.__cspViolations
        }));
        if (dimensions.documentWidth > dimensions.windowWidth || dimensions.bodyWidth > dimensions.windowWidth) {
          adminFailures.push(`Horizontal overflow: ${JSON.stringify(dimensions)}`);
        }
        if (dimensions.cspViolations.length) adminFailures.push(`CSP violations: ${dimensions.cspViolations.join(', ')}`);
        await admin.screenshot({ path: path.join(outDir, `admin-${section}-${width}.png`), fullPage: true });
      }
      if (adminFailures.length) throw new Error(`admin ${width}px:\n${adminFailures.join('\n')}`);
    }
    await admin.locator('#tabs [data-tab="family"]').click();
    await admin.locator('#homeFamily form input').first().fill('Ari');
    let childPIN = '';
    admin.once('dialog', async dialog => { childPIN = (dialog.message().match(/\d{6}/) || [])[0] || ''; await dialog.accept(); });
    await admin.locator('#homeFamily form button', { hasText: 'Add child' }).click();
    await admin.waitForFunction(() => document.querySelectorAll('#homeFamily article.adm-row').length >= 1, null, { timeout: 5000 }).catch(async () => {
      const details = await admin.locator('#homeFamily form').evaluate(form => ({ value: form.querySelector('input')?.value, type: form.querySelector('button')?.type, disabled: form.querySelector('button')?.disabled, handler: String(form.querySelector('button')?.onclick), text: form.querySelector('button')?.textContent }));
      throw new Error('Add child did not finish: ' + JSON.stringify({ details, message: await admin.locator('#saveMsg').textContent(), failures: adminFailures }));
    });
    if (!childPIN) throw new Error('Add child did not show its six digit PIN once');
    const familySeed = await admin.evaluate(async () => {
      const response = await fetch('/api/admin/family?site=main');
      const data = await response.json(); if (!response.ok) throw new Error(data.error || 'Could not read home family'); return data;
    });
    const familySettings = await admin.evaluate(async () => {
      const response = await fetch('/api/admin/family/settings?site=main', { method: 'PUT', headers: { 'Content-Type': 'application/json', 'X-Salah-Screen': '1' }, body: JSON.stringify({ showHome: true, showScore: true, newScreenKey: true }) });
      const data = await response.json(); if (!response.ok) throw new Error(data.error || 'Could not enable family screen'); return data;
    });
    const familyPage = await browser.newPage({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 1 });
    const familyFailures = [];
    await familyPage.addInitScript(() => { window.__cspViolations = []; document.addEventListener('securitypolicyviolation', event => window.__cspViolations.push(`${event.violatedDirective}: ${event.blockedURI}`)); });
    familyPage.on('console', message => { if (message.type() === 'error' && !message.text().startsWith('Failed to load resource')) familyFailures.push(message.text()); });
    familyPage.on('response', response => { if (response.url().startsWith(baseURL) && response.status() >= 400 && ![401, 304].includes(response.status())) familyFailures.push(response.url() + ': HTTP ' + response.status()); });
    familyPage.on('pageerror', error => familyFailures.push(error.message));
    await familyPage.goto(`${baseURL}/family/`, { waitUntil: 'networkidle' });
    await familyPage.locator('text=Family tracking is managed in the admin console.').waitFor();
    const familyInfo = familySeed;
    const familyCode = familyInfo.code;
    const firstChild = familyInfo.children[0];
    const childPage = await browser.newPage({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 1 });
    const childFailures = [];
    await childPage.addInitScript(() => { window.__cspViolations = []; document.addEventListener('securitypolicyviolation', event => window.__cspViolations.push(`${event.violatedDirective}: ${event.blockedURI}`)); });
    childPage.on('console', message => { if (message.type() === 'error' && !message.text().startsWith('Failed to load resource')) childFailures.push(message.text()); });
    childPage.on('response', response => { if (response.url().startsWith(baseURL) && response.status() >= 400 && ![401, 304].includes(response.status())) childFailures.push(response.url() + ': HTTP ' + response.status()); });
    childPage.on('pageerror', error => childFailures.push(error.message));
    await childPage.goto(`${baseURL}/track/?site=main`, { waitUntil: 'networkidle' });
    await childPage.locator('#code').fill(familyCode);
    await childPage.locator('#name').fill(firstChild.name);
    await childPage.locator('#pin').fill(childPIN);
    await childPage.locator('#login button').click();
    await childPage.locator('#today').waitFor({ state: 'visible', timeout: 30000 });
    const qazaButtons = childPage.locator('article.prayer button:not(:disabled)', { hasText: 'Make up (Qaza)' });
    const startedPrayerCount = await qazaButtons.count();
    if (startedPrayerCount === 0) throw new Error('No started prayers were available to log');
    for (let index = 0; index < startedPrayerCount; index++) await qazaButtons.nth(index).click();
    await childPage.waitForTimeout(300);
    const screenURL = `${baseURL}/display/?site=main&family=${encodeURIComponent(familySettings.screenKey)}`;
    const familyDisplay = await browser.newPage({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 1 });
    const displayFailures = [];
    await familyDisplay.addInitScript(() => { window.__cspViolations = []; document.addEventListener('securitypolicyviolation', event => window.__cspViolations.push(`${event.violatedDirective}: ${event.blockedURI}`)); });
    familyDisplay.on('console', message => { if (message.type() === 'error' && !message.text().startsWith('Failed to load resource')) displayFailures.push(message.text()); });
    familyDisplay.on('response', response => { if (response.url().startsWith(baseURL) && response.status() >= 400 && ![401, 304].includes(response.status())) displayFailures.push(response.url() + ': HTTP ' + response.status()); });
    familyDisplay.on('pageerror', error => displayFailures.push(error.message));
    await familyDisplay.goto(screenURL, { waitUntil: 'networkidle' });
    await familyDisplay.locator('.family-stars').waitFor({ state: 'visible', timeout: 30000 });
    // The server machine (loopback) sees the panel without any key.
    const keylessDisplay = await browser.newPage({ viewport: { width: 1280, height: 720 } });
    await keylessDisplay.goto(`${baseURL}/display/?site=main`, { waitUntil: 'networkidle' });
    await keylessDisplay.locator('.family-stars').waitFor({ state: 'attached', timeout: 30000 });
    await keylessDisplay.close();
    // The admin Family section shows the child link, a QR code and 3 steps.
    await admin.locator('#homeFamily .child-box svg.qr-code').waitFor({ state: 'attached' });
    if (await admin.locator('#homeFamily .child-steps li').count() !== 3) throw new Error('Child box does not list 3 steps');
    const qrCheck = await admin.evaluate(() => {
      const m = window.SalahScreen.qrMatrix('http://192.168.1.50:8080/track/?site=main');
      const n = m.length;
      const hasFinder = (ox, oy) => {
        for (let y = 0; y < 7; y++) for (let x = 0; x < 7; x++) {
          const want = x === 0 || x === 6 || y === 0 || y === 6 || (x >= 2 && x <= 4 && y >= 2 && y <= 4);
          if (m[oy + y][ox + x] !== want) return false;
        }
        return true;
      };
      return { n, ok: n === 29 && hasFinder(0, 0) && hasFinder(n - 7, 0) && hasFinder(0, n - 7) };
    });
    if (!qrCheck.ok) throw new Error(`Child QR matrix check failed: ${JSON.stringify(qrCheck)}`);
    // Child menu and routes.
    await childPage.locator('#menuBtn').click();
    await childPage.locator('#menu [data-route="history"]').click();
    await childPage.locator('#history table.att').waitFor({ state: 'visible' });
    await childPage.goBack();
    await childPage.locator('#today').waitFor({ state: 'visible' });
    if (await childPage.locator('a[href*="family"]').count()) throw new Error('Child page still links to the family page');
    for (const width of [390, 1920]) {
      for (const [page, failures, filename] of [[familyPage, familyFailures, 'parent'], [childPage, childFailures, 'child'], [familyDisplay, displayFailures, 'display-family']]) {
        await page.setViewportSize({ width, height: width === 1920 ? 1080 : 844 });
        const dimensions = await page.evaluate(() => ({ windowWidth: innerWidth, documentWidth: document.documentElement.scrollWidth, bodyWidth: document.body.scrollWidth, cspViolations: window.__cspViolations }));
        if (dimensions.documentWidth > width || dimensions.bodyWidth > width) failures.push(`Horizontal overflow at ${width}px: ${JSON.stringify(dimensions)}`);
        if (dimensions.cspViolations.length) failures.push(`CSP violations: ${dimensions.cspViolations.join(', ')}`);
        await page.screenshot({ path: path.join(outDir, `${filename}-${width}.png`), fullPage: true });
      }
    }
    for (const [label, failures] of [['family dashboard', familyFailures], ['child view', childFailures], ['family display', displayFailures]]) if (failures.length) throw new Error(`${label}:\n${failures.join('\n')}`);
    await familyPage.close(); await childPage.close(); await familyDisplay.close();
    await admin.close();
    for (const pageName of ['display', 'family', 'track']) {
      for (const width of widths) {
        for (const orientation of ['portrait', 'landscape']) {
          const height = orientation === 'portrait' ? Math.max(640, Math.round(width * 1.65)) : Math.max(320, Math.round(width * 0.5625));
          const page = await browser.newPage({ viewport: { width, height }, deviceScaleFactor: 1 });
          const failures = [];
          await page.addInitScript(() => {
            window.__cspViolations = [];
            document.addEventListener('securitypolicyviolation', event => {
              window.__cspViolations.push(`${event.violatedDirective}: ${event.blockedURI}`);
            });
          });
          page.on('console', message => { if (message.type() === 'error' && !message.text().startsWith('Failed to load resource')) failures.push(message.text()); });
          page.on('response', response => { if (response.url().startsWith(baseURL) && response.status() >= 400 && ![401, 304].includes(response.status())) failures.push(response.url() + ': HTTP ' + response.status()); });
          page.on('pageerror', error => failures.push(error.message));
          page.on('requestfailed', request => {
            if (request.failure()?.errorText?.includes('CSP')) failures.push(request.url() + ': ' + request.failure().errorText);
          });
          await page.goto(`${baseURL}/${pageName}/`, { waitUntil: 'networkidle' });
          await page.waitForTimeout(400);
          const dimensions = await page.evaluate(() => ({
            windowWidth: window.innerWidth,
            documentWidth: document.documentElement.scrollWidth,
            bodyWidth: document.body.scrollWidth,
            cspViolations: window.__cspViolations
          }));
          if (dimensions.documentWidth > dimensions.windowWidth || dimensions.bodyWidth > dimensions.windowWidth) {
            failures.push(`Horizontal overflow: ${JSON.stringify(dimensions)}`);
          }
          if (dimensions.cspViolations.length) failures.push(`CSP violations: ${dimensions.cspViolations.join(', ')}`);
          if (failures.length) throw new Error(`${pageName} ${width}px ${orientation}:\n${failures.join('\n')}`);
          await page.screenshot({ path: path.join(outDir, `${pageName}-${width}-${orientation}.png`), fullPage: false });
          await page.close();
        }
      }
    }
    process.stdout.write(`Screenshots saved to ${outDir}\n`);
  } finally {
    if (browser) await browser.close();
    if (server.exitCode === null) {
      const stopped = new Promise(resolve => server.once('exit', resolve));
      server.kill();
      await stopped;
    }
    fs.rmSync(dataDir, { recursive: true, force: true });
  }
}

main().catch(error => { console.error(error); process.exitCode = 1; });
