// Real production UI with simulated mailbox responses. Transport/execution is
// covered separately by Go's real-PG two-Core acceptance, never by these mocks.
const fs = require('node:fs');
const path = require('node:path');
const { chromium } = require('playwright');
const root = process.env.FREEAGENT_UI_TEST_ROOT;
if (!root) throw new Error('Use scripts/test-frontend.py with an isolated Core.');
(async () => {
  const info = JSON.parse(fs.readFileSync(path.join(root, 'data/engine.json'), 'utf8'));
  const key = fs.readFileSync(path.join(root, 'data/chat.secret'), 'utf8').trim();
  const browser = await chromium.launch({ headless: true, ...(process.env.FREEAGENT_BROWSER_CHANNEL ? { channel: process.env.FREEAGENT_BROWSER_CHANNEL } : {}) });
  const page = await browser.newPage({ viewport: { width: 1440, height: 1000 } });
  const errors = []; page.on('pageerror', e => errors.push(e.message));
  let calls = [];
  let summary;
  const outgoing = [{ request_key: 'fixture-request', target: 'fixture-core-b', state: 'failed', delivered: true, started: true, muted: false, task: { instructions: '核对测试报告中的失败用例' }, result: { state: 'failed', reason: 'mailbox_interrupted', text: '任务中断；保留已取得的部分证据。', evidence: [{ path: 'report.txt', line: 12, text: 'case 12: FAILED' }] } }];
  await page.route('**/api/environment', async route => { const response = await route.fetch(); const value = await response.json(); value.mailbox_paired = true; await route.fulfill({ response, json: value }); });
  await page.route('**/api/attach/mailbox', async route => {
    const input = route.request().postDataJSON(); calls.push(input.action);
    if (input.action === 'summarize_plan') summary = input;
    if (input.action === 'status') return route.fulfill({ json: { settings: { enabled: false, space_id: '', directory: '', sample: '' }, members: [{ core_id: 'fixture-core-b', model_source: 'local' }], outgoing, bindings: [] } });
    if (input.action === 'redelegate') return route.fulfill({ json: { target: 'fixture-core-b', model_source: 'local', hash: 'fixture-hash', task: { request_key: 'new-request', instructions: '核对测试报告中的失败用例', materials: '人工选中的材料', version: '1' } } });
    return route.fulfill({ json: { saved: true } });
  });
  await page.route('**/api/attach/coordination',route=>{
    const input=route.request().postDataJSON();
    return route.fulfill({json:input.action==='settings'?{revision:0,enabled:true,rooms:false,writes:false,space_id:''}:input.action==='document.list'?[{id:'shared-report',owner:'fixture-core-b',revision:1,body:{title:'已发布的测试报告',text:'case 12: FAILED'}}]:[]});
  });
  try {
    await page.goto(info.origin + '/#key=' + key);
    await page.getByRole('textbox', { name: '消息', exact: true }).fill('Mailbox UI fixture');
    await page.getByRole('button', { name: '发送消息', exact: true }).click();
    await page.getByText('失败 · 已中断', { exact: true }).waitFor();
    if (await page.getByRole('button', { name: '重新寄出', exact: true }).count()) throw new Error('Terminal interruption exposed resend');
    await page.getByRole('button', { name: '重新委派', exact: true }).click();
    await page.getByRole('heading', { name: '确认外发材料', exact: true }).waitFor();
    if (calls.includes('send') || calls.includes('summarize')) throw new Error('Preview dispatched work');
    await page.screenshot({ path: path.join(process.env.FREEAGENT_UI_ARTIFACTS, 'mailbox-preview-desktop.png') });
    await page.keyboard.press('Escape');
    await page.getByText('共享资料、自动调度与讨论室',{exact:true}).click();
    await page.getByText('已发布的测试报告',{exact:true}).waitFor();
    await page.locator('.coordination-panel').screenshot({path:path.join(process.env.FREEAGENT_UI_ARTIFACTS,'coordination-panel.png')});
    await page.screenshot({path:path.join(process.env.FREEAGENT_UI_ARTIFACTS,'coordination-desktop.png')});
    outgoing[0].plan_id = 'review';
    outgoing.push({plan_id:'review',request_key:'review-c',target:'fixture-core-c',task:{instructions:'检查日志'},state:'running',started:true,delivered:true});
    const plan = page.locator('.mailbox-plan');
    await plan.getByText('并行核对 · 已收 1/2').waitFor({timeout:10000});
    await plan.getByRole('button',{name:'汇总已收结果'}).click();
    if (summary?.plan_id !== 'review' || summary.received.join() !== 'fixture-request') throw new Error('Wrong summary selection');
    await page.locator('.mailbox-assignment').first().screenshot({path:path.join(process.env.FREEAGENT_UI_ARTIFACTS,'plan-desktop.png')});
    await page.setViewportSize({ width: 390, height: 844 });
    await page.locator('.mailbox-assignment').first().screenshot({path:path.join(process.env.FREEAGENT_UI_ARTIFACTS,'plan-mobile.png')});
	await page.getByRole('region', { name: 'Core 委派' }).scrollIntoViewIfNeeded();
    await page.screenshot({ path: path.join(process.env.FREEAGENT_UI_ARTIFACTS, 'mailbox-card-mobile.png') });
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth > innerWidth);
    if (overflow || errors.length) throw new Error(JSON.stringify({ overflow, errors }));
    console.log(JSON.stringify({ simulated_mailbox_ui: true, terminal_buttons: true, preview_requires_confirmation: true, desktop_mobile: true, errors }));
  } finally { await browser.close(); }
})().catch(error => { console.error(error.message); process.exitCode = 1; });
