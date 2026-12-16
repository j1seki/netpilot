// Run through routing.sh --ui. Everything, including Chromium, lives in the
// disposable network namespace. The page uses the compiled release frontend
// and a real NetPilot daemon. No requests are mocked.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const http = require('node:http');
const https = require('node:https');
const path = require('node:path');
const { execFileSync } = require('node:child_process');
const { createRequire } = require('node:module');
const { setTimeout: delay } = require('node:timers/promises');

const frontend = path.resolve(__dirname, '../../frontend');
const { chromium } = createRequire(path.join(frontend, 'package.json'))('playwright');
const dist = path.join(frontend, 'dist');
const probe = '198.51.100.8:8000';
const daemon = '127.0.0.1:4545';
const calls = new Map();

// Emulate only the embedded asset server and its trusted Wails origin.
function serve(req, res) {
  const url = new URL(req.url, 'http://127.0.0.1');
  if (url.pathname.startsWith('/api/')) {
    const key = req.method + ' ' + url.pathname;
    calls.set(key, (calls.get(key) || 0) + 1);
    const proxy = http.request('http://' + daemon + req.url, {
      method: req.method, headers: { ...req.headers, host: daemon, origin: 'wails://wails' },
    }, response => {
      res.writeHead(response.statusCode, response.headers);
      response.pipe(res);
    });
    proxy.on('error', () => res.destroy());
    res.on('close', () => proxy.destroy());
    req.pipe(proxy);
    return;
  }
  const file = path.resolve(dist, '.' + (url.pathname === '/' ? '/index.html' : url.pathname));
  if (!file.startsWith(dist + '/') || !fs.existsSync(file) || !fs.statSync(file).isFile()) {
    res.writeHead(404).end();
    return;
  }
  const types = { '.js': 'text/javascript', '.css': 'text/css', '.woff2': 'font/woff2', '.html': 'text/html' };
  res.writeHead(200, { 'Content-Type': types[path.extname(file)] || 'application/octet-stream' });
  fs.createReadStream(file).pipe(res);
}

async function api(endpoint) {
  const result = await fetch('http://' + daemon + '/api/' + endpoint, { headers: { Origin: 'wails://wails' } });
  assert(result.ok, endpoint + ' returned ' + result.status);
  return result.json();
}

async function source() {
  // A fresh connection from this test's own PID must follow the saved policy.
  const response = await fetch('http://' + probe, { headers: { Connection: 'close' }, signal: AbortSignal.timeout(5000) });
  return response.text();
}

async function until(check) {
  for (let i = 0; i < 80; i++) {
    if (await check()) return;
    await delay(150);
  }
  throw new Error('Timed out waiting for ' + check.toString());
}

async function exercise(page, base) {
  const button = name => page.getByRole('button', { name, exact: true });
  const click = name => button(name).click();
  const label = name => page.getByLabel(name, { exact: true });
  const status = () => api('netmerge/status');
  const onStatus = check => until(async () => check(await status()));
  const dialog = page.getByRole('dialog');

  await page.goto(base);
  await page.waitForSelector('.simple-chart');
  await delay(2500);
  assert.equal(calls.get('GET /api/events'), 1);
  assert(!calls.has('GET /api/telemetry'), 'Healthy event stream should not need polling');
  await click('Advanced');
  await click('Mobile');
  const initial = (await status()).config;
  await click('Hotspot (IPv4 only)');
  assert.equal(await label('Tunnel MTU').inputValue(), '1420');
  await label('Phone hotspot adapter').selectOption('link2');
  await label('IPv4 reachability probes').fill(probe);
  await page.getByText('Connection profiles', { exact: true }).click();
  await page.getByPlaceholder('Profile name').fill('Lab');
  await click('Save profile');
  await page.getByText('Profile saved.', { exact: false }).waitFor();
  assert.deepEqual((await status()).config, initial);
  assert(await button('Apply connection profile').isDisabled());
  await click('Apply changes');
  await page.getByText('Mobile settings saved.', { exact: true }).waitFor();
  assert.deepEqual((await api('hotspot')).status.adapters, ['link2']);
  await click('Restore previous');
  await page.getByText(/Previous Mobile settings restored/).waitFor();
  assert.deepEqual((await status()).config, initial);
  await click('Load Mobile values into draft');
  assert.equal(await label('Tunnel MTU').inputValue(), '1420');
  assert.deepEqual((await status()).config, initial);
  await click('Discard edits');
  await click('Apply connection profile');
  await page.getByText(/Lab applied/).waitFor();
  await click('Delete');
  await click('Cancel');
  await click('Delete');
  await click('Delete profile');
  await page.getByText('Profile deleted.').waitFor();
  assert(!(await api('profiles')).some(p => p.name === 'Lab'));
  console.log('PASS  Single stream, Mobile draft, apply, restore, save and delete');

  await click('Net-Merge');
  async function change(action, check) {
    await action();
    await onStatus(check);
    await page.waitForFunction(() => !document.querySelector('[aria-label="Virtual Adapter MTU"]').disabled);
  }
  await change(() => click('Use Backup'), s => s.routingMode === 'backup');
  await change(() => label('Primary Adapter').selectOption('link1'), s => s.config.primaryAdapter === 'link1');
  await change(() => label('Secondary / Backup Adapter').selectOption('link2'), s => s.config.secondaryAdapter === 'link2');
  await change(() => click('Start Net-Merge'), s => s.isRunning && s.nics.filter(n => n.State === 'up').length === 2);
  assert.equal(await source(), '192.0.1.2');
  await change(() => click('Swap adapters'), s => s.activeUplink === 'link2');
  assert.equal(await source(), '192.0.2.2');
  await click('Systems');
  await page.getByText('Primary Active').waitFor();
  assert.match(await page.getByText('Primary Active').locator('xpath=ancestor::tr').innerText(), /link2/);
  await click('Net-Merge');
  await change(() => click('Use Speed'), s => s.routingMode === 'speed');
  await change(() => click('Use Backup'), s => s.routingMode === 'backup');
  await change(() => click('Swap adapters'), s => s.activeUplink === 'link1');
  await label('Virtual Adapter MTU').fill('1310');
  await change(() => click('Save Parameters'), s => s.config.mtu === 1310);
  assert.equal((await status()).runningMtu, 1420);
  assert.deepEqual((await status()).config.probeTargetsV4, [probe]);
  assert.equal(calls.get('PATCH /api/netmerge/config'), 1);
  await label('Speed cap for link2').fill('7');
  await change(() => click('Apply speed cap for link2'), s => s.limits.link2 === 7);
  await label('SOCKS5 listen address').fill('127.0.0.1:0');
  await change(() => click('Start SOCKS5'), s => s.socksRunning);
  assert.notEqual((await status()).socksAddress, '127.0.0.1:0');
  await change(() => click('Stop SOCKS5'), s => !s.socksRunning);
  console.log('PASS  Live switching, selected primary, MTU, manual cap and local SOCKS5');

  const node = (await api('applications')).find(app => app.pid === process.pid);
  assert(node?.executable);
  await click('Rules');
  await click('New Routing Policy');
  const primary = page.getByRole('combobox', { name: 'Preferred adapter' });
  const fallback = page.getByRole('combobox', { name: 'Fallback adapter' });
  const links = await primary.locator('option').evaluateAll(options => options.map(o => o.value));
  assert.deepEqual(links.sort(), ['', 'link1', 'link2']);
  await primary.selectOption('link1');
  await fallback.selectOption('link2');
  assert(await button('Save policy').isDisabled());
  await primary.selectOption('link2');
  assert.equal(await fallback.inputValue(), 'link1');
  await page.getByRole('combobox', { name: 'Running app' }).selectOption(String(process.pid));
  await label('Data quota (MiB)').fill('5');
  await label('Custom DNS server IP').fill('198.51.100.8:5353');
  await click('Save policy');
  await button('Edit policy').waitFor();
  const policy = async () => (await api('rules')).find(rule => rule.appPath === node.executable);
  assert((await policy()).enabled);
  assert.equal(await source(), '192.0.2.2');
  await until(async () => (await policy()).dataUsedMb > 0);
  await click('Open Active Processes');
  const inspect = button('Inspect ' + node.name + ' (PID ' + node.pid + ')').first();
  await inspect.waitFor();
  assert(!(await page.locator('.process-table').innerText()).includes(node.executable));
  await inspect.click();
  await click('Routing rules');
  await label('Destination (optional)').fill(probe);
  await click('Preview match');
  await page.getByText('Match preview for 198.51.100.8', { exact: true }).waitFor();
  await click('Test live route');
  assert.match(await page.locator('.inspection-rule-evidence').innerText(), /through link2 using source IP 192\.0\.2\.2/);
  // The test connection is separate from traffic attributed to the selected process.
  assert.equal(await source(), '192.0.2.2');
  await click('Forwarded activity');
  await dialog.getByText(probe).first().waitFor();
  await click('Close inspection');
  await click('Rules');
  await click('Edit policy');
  await primary.selectOption('link1');
  await label('Enable rule').uncheck();
  await click('Save policy');
  await button('Enable policy').waitFor();
  assert.equal(await source(), '192.0.1.2');
  await click('Enable policy');
  await button('Disable policy').waitFor();
  await click('Reset rule usage');
  await dialog.getByRole('button', { name: 'Reset rule usage' }).click();
  await until(async () => (await policy()).dataUsedMb === 0);
  await click('Simple');
  await button('Edit ' + path.basename(node.executable)).click();
  await primary.selectOption('link2');
  await click('Save policy');
  await dialog.waitFor({ state: 'hidden' });
  assert.equal(await source(), '192.0.2.2');
  await click('Advanced');
  await click('Rules');
  await click('Delete policy');
  await click('Cancel');
  assert(await policy());
  await click('Delete policy');
  await dialog.getByRole('button', { name: 'Delete policy' }).click();
  await until(async () => !await policy());
  assert.equal(await source(), '192.0.1.2');
  await click('Net-Merge');
  await change(() => click('Stop Net-Merge'), s => !s.isRunning);
  console.log('PASS  Per-process routing, Inspect, quota reset and edits across both views');

  await click('Tools');
  await label('DNS host').fill('bad name');
  await click('Resolve');
  await page.getByText(/invalid host/).waitFor();
  await label('DNS host').fill('localhost');
  await click('Resolve');
  await page.locator('.tools-page').getByText('127.0.0.1', { exact: true }).first().waitFor();
  await label('Ping host').fill('127.0.0.1');
  await label('Ping count').selectOption('1');
  await label('Ping timeout').selectOption('500');
  await click('Ping');
  await page.getByText('1/1 reply').waitFor();
  await label('TCP host').fill('198.51.100.8');
  await label('TCP port').fill('8000');
  await click('Check');
  await page.getByText(/198.51.100.8:8000 is open/).waitFor();
  await label('TCP port').fill('0');
  assert(await button('Check').isDisabled());
  assert.equal(await page.getByText(/is open/).count(), 0);
  await label('TCP port').fill('1');
  await click('Check');
  await page.getByText(/198.51.100.8:1 is unreachable/).waitFor();

  const listener = require('node:dgram').createSocket('udp4');
  await new Promise(resolve => listener.bind(0, '127.0.0.1', resolve));
  try {
    const mac = '02:11:22:33:44:55';
    await label('Target MAC address').fill(mac);
    await label('Wake-on-LAN broadcast address').fill('127.0.0.1');
    await label('Wake-on-LAN port').fill(String(listener.address().port));
    let packet;
    listener.once('message', bytes => { packet = bytes; });
    await click('Send');
    await until(() => packet);
    assert.equal(packet.toString('hex'), 'ff'.repeat(6) + mac.replaceAll(':', '').repeat(16));
  } finally {
    listener.close();
  }

  await label('Friendly name for link1').fill('Home Fiber');
  await click('Save friendly name for link1');
  await page.locator('.tools-page').getByText('Home Fiber', { exact: true }).waitFor();
  await click('Simple');
  await page.locator('.simple-adapters').getByText('Home Fiber', { exact: true }).waitFor();
  await click('Advanced');
  await click('Clear friendly name for link1');
  await until(async () => await label('Friendly name for link1').inputValue() === '');
  console.log('PASS  Invalid DNS recovery, ICMP, TCP, loopback Wake-on-LAN and adapter labels');

  async function download(name) {
    const pending = page.waitForEvent('download');
    await click(name);
    const file = await pending;
    const contents = fs.readFileSync(await file.path(), 'utf8');
    await file.delete();
    return contents;
  }

  await click('Settings');
  const bundled = (await api('netmerge/binary')).bundledVersion;
  if (bundled) {
    async function selectEngine(engine) {
      await label('Engine source').selectOption(engine);
      await click('Use this engine');
      await onStatus(s => s.config.engineSource === engine && s.binary?.isValid);
      await page.getByText(/selected for the next start/).waitFor();
    }
    await selectEngine('bundled');
    const selected = await status();
    assert.equal(selected.binary.releaseTag, bundled);
    assert.equal(selected.routingMode, 'speed');
    await click('Net-Merge');
    assert(await button('Requires NetPilot engine').isDisabled());
    assert(await button('Start SOCKS5').isDisabled());
    await change(() => click('Start Net-Merge'), s => s.isRunning && s.runningSource === 'bundled'
      && s.nics.filter(n => n.State === 'up').length === 2);
    const running = await status();
    assert.equal(running.runningVersion, selected.binary.version);
    assert(!running.systemAppRules);
    const sources = new Set();
    for (let i = 0; i < 12 && sources.size < 2; i++) sources.add(await source());
    assert.deepEqual(sources, new Set(['192.0.1.2', '192.0.2.2']));
    await click('Settings');
    assert(await button('Use this engine').isDisabled());
    await click('Net-Merge');
    await change(() => click('Stop Net-Merge'), s => !s.isRunning);
    await click('Settings');
    await selectEngine('builtin');
    console.log('PASS  Bundled engine selection, live version, both Speed links, stop and switch back');
  }
  await click('Quit NetPilot');
  await onStatus(s => s.config.closeAction === 'close');
  const bundle = JSON.parse(await download('Export Configuration'));
  assert.equal(bundle.netMerge.closeAction, 'close');
  assert.equal(bundle.speedLimits.link2, 7);
  assert.deepEqual(bundle.netMerge.probeTargetsV4, [probe]);
  await click('Minimize to System Tray');
  await onStatus(s => s.config.closeAction === 'minimize');
  const preview = page.getByRole('region', { name: 'Review configuration' });
  async function chooseBundle(contents) {
    const file = page.waitForEvent('filechooser');
    await click('Import Configuration');
    await (await file).setFiles({ name: 'private.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(contents)) });
  }
  await chooseBundle({ ...bundle, speedLimits: { link2: -1 } });
  await page.getByText(/invalid speed cap/).waitFor();
  assert(!await preview.isVisible());
  assert.equal((await status()).limits.link2, 7);
  await chooseBundle(bundle);
  await preview.waitFor();
  assert.equal((await status()).config.closeAction, 'minimize');
  await preview.getByRole('button', { name: 'Cancel' }).click();
  assert.equal((await status()).config.closeAction, 'minimize');
  await chooseBundle(bundle);
  await click('Confirm import');
  await preview.waitFor({ state: 'hidden' });
  await onStatus(s => s.config.closeAction === 'close' && s.limits.link2 === 7);
  await click('Minimize to System Tray');
  await onStatus(s => s.config.closeAction === 'minimize');
  const desktop = label('Also show desktop banners');
  await desktop.uncheck();
  await until(async () => (await api('notifications')).preferences.desktop === false);
  await click('Send test');
  await page.getByText(/In-app test delivered. Desktop banners are off/).waitFor();
  await click('Dismiss notification');
  console.log('PASS  Configuration download, validation, cancel, restore, window preference and test notification');

  await click('Metrics');
  await label('Traffic volume').selectOption('MiB');
  await label('Transfer rate').selectOption('MB/s');
  await click('Today');
  await until(async () => await button('Export CSV').isEnabled());
  const csv = await download('Export CSV');
  assert.match(csv, /^Period,Interface,Application,BytesIn,BytesOut,Rx \(MiB\)/);
  assert.match(csv, /,link[12],/);
  const resets = calls.get('POST /api/usage/reset') || 0;
  page.once('dialog', d => d.dismiss());
  await click('Clear History');
  assert.equal(calls.get('POST /api/usage/reset') || 0, resets);
  page.once('dialog', d => d.accept());
  await click('Reset Counters');
  await until(() => calls.get('POST /api/usage/reset') === resets + 1);
  assert.equal(await page.evaluate(() => localStorage.getItem('netpilot.metrics.volume')), 'MiB');
  assert.equal(await page.evaluate(() => localStorage.getItem('netpilot.metrics.rate')), 'MB/s');
  console.log('PASS  Metrics units, CSV contents, cancelled history deletion and confirmed counter reset');

  await click('Diagnostics');
  await page.getByText('Mobile link test (optional)', { exact: true }).click();
  await label('Hotspot adapter').selectOption('link2');
  await click('Skip disruptive tests');
  const pending = page.waitForResponse(r => r.url().endsWith('/api/testrunner/run-all'), { timeout: 60000 });
  await click('Run all tests');
  const report = await (await pending).json();
  await button('Export test results').waitFor();
  assert.equal(report.safeMode, false);
  const checks = report.suites.flatMap(suite => suite.cases);
  assert.equal(report.failed, 0, JSON.stringify(checks.filter(c => c.status === 'FAIL')));
  for (const name of ['Live link failover and recovery', 'Speed mode over live adapters', 'Hotspot adapter IPv4 connectivity']) {
    const check = checks.find(c => c.name === name);
    assert.equal(check.status, 'PASS', name + ' ' + check.reason);
    assert(check.output.includes('link2'));
  }
  console.log('PASS  Diagnostics with two TCP uplinks, selected mobile link, Speed and recovery');

  await click('MCP');
  await click('Start MCP server');
  await button('Stop MCP server').waitFor();
  const local = await api('diagnostics/mcp');
  assert.equal(local.endpoint, 'http://127.0.0.1:4546/mcp');
  assert.equal(await label('Bearer token').getAttribute('type'), 'password');
  assert.equal((await sendMCP(local, 'status', 'invalid')).status, 401);
  assert.equal((await sendMCP(local, 'status')).result.forwarding, false);
  const safe = (await sendMCP(local, 'run_diagnostics')).result;
  assert.equal(safe.safeMode, true);
  assert.equal(safe.failed, 0);
  await click('Stop MCP server');
  await button('Start MCP server').waitFor();
  await assert.rejects(sendMCP(local, 'status'), { code: 'ECONNREFUSED' });
  const lanAddress = ['10.77.0.2/24', 'dev', 'link2'];
  execFileSync('ip', ['addr', 'add', ...lanAddress]);
  try {
    await click('Refresh addresses');
    await label('Listen on').selectOption('10.77.0.2');
    await click('Start MCP server');
    await button('Stop MCP server').waitFor();
    const lan = await api('diagnostics/mcp');
    assert.equal(lan.endpoint, 'https://10.77.0.2:4546/mcp');
    assert(lan.certificate && lan.token !== local.token);
    assert.equal((await sendMCP(lan, 'status', local.token)).status, 401);
    assert((await sendMCP(lan, 'adapters')).result.adapters.some(a => a.name === 'link2'));
    await click('Test suite');
    await click('MCP');
    await button('Stop MCP server').waitFor();
    assert.equal(await label('Listen on').inputValue(), '10.77.0.2');
    await click('Stop MCP server');
    await button('Start MCP server').waitFor();
    await assert.rejects(sendMCP(lan, 'status'), { code: 'ECONNREFUSED' });
  } finally {
    execFileSync('ip', ['addr', 'del', ...lanAddress]);
  }
  console.log('PASS  MCP local and LAN authentication, TLS pinning, safe checks and shutdown');

  await click('Settings');
  await click('Dry-Run Inspection');
  await page.locator('.app-brand-status').getByText('Dry-Run').waitFor();
  await click('Tools');
  assert(await button('Send').isDisabled());
  await click('Net-Merge');
  for (const name of ['Start Net-Merge', 'Start SOCKS5', 'Emergency Route Cleanup']) {
    assert(await button(name).isDisabled(), name);
  }
  await click('Simple');
  assert(await button('Start Net-Merge').isDisabled());
  await page.route('**/api/events', route => route.abort());
  const snapshots = calls.get('GET /api/telemetry') ?? 0;
  await page.reload();
  await until(() => calls.get('GET /api/telemetry') >= snapshots + 2);
  await page.locator('.app-brand-status').getByText('Dry-Run').waitFor();
  console.log('PASS  Dry-Run guards and telemetry fallback');
}

function sendMCP(status, name, token = status.token) {
  return new Promise((resolve, reject) => {
    const client = status.certificate ? https : http;
    const req = client.request(status.endpoint, {
      ca: status.certificate, method: 'POST', agent: false, timeout: 60000,
      headers: { 'Content-Type': 'application/json', Accept: 'application/json, text/event-stream', Authorization: 'Bearer ' + token },
    }, res => {
      let body = '';
      res.setEncoding('utf8');
      res.on('data', text => { body += text; });
      res.on('end', () => {
        try {
          const result = res.statusCode === 200 ? JSON.parse(body).result.structuredContent : null;
          resolve({ status: res.statusCode, result });
        } catch (err) {
          reject(err);
        }
      });
    });
    req.on('error', reject);
    req.on('timeout', () => req.destroy(new Error('MCP timed out')));
    req.end(JSON.stringify({ jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name, arguments: {} } }));
  });
}

async function main() {
  assert(process.env.ORIGINAL_NET_NS && fs.readlinkSync('/proc/self/ns/net') !== process.env.ORIGINAL_NET_NS,
    'Run this test via tests/linux/routing.sh --ui');
  const server = http.createServer(serve);
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
  let browser;
  try {
    browser = await chromium.launch({ headless: true });
    const page = await browser.newPage({ viewport: { width: 1320, height: 860 } });
    page.setDefaultTimeout(10000);
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    await exercise(page, 'http://127.0.0.1:' + server.address().port);
    assert.deepEqual(errors, []);
  } finally {
    await browser?.close();
    server.close();
    server.closeAllConnections();
  }
}

main().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
