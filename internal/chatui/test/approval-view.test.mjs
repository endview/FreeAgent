import test from 'node:test';
import assert from 'node:assert/strict';
import {createRequire} from 'node:module';
import {fileURLToPath} from 'node:url';
import {createElement} from 'react';
import {renderToStaticMarkup} from 'react-dom/server';

// Exercise the production React component, not just the legacy HTML helper.
const require = createRequire(import.meta.url);
const {buildSync} = createRequire(require.resolve('vite/package.json'))('esbuild');
const {outputFiles} = buildSync({
  entryPoints: [fileURLToPath(new URL('../frontend/components/ApprovalView.tsx', import.meta.url))],
  tsconfig: fileURLToPath(new URL('../tsconfig.json', import.meta.url)),
  bundle: true, platform: 'node', format: 'cjs', write: false,
  external: ['react', 'react/jsx-runtime', 'react-dom'],
});
const module = {exports:{}};
new Function('module','exports','require',outputFiles[0].text)(module,module.exports,require);
const {ApprovalView} = module.exports;
const preview = {run_id:'synthetic',attempt_id:'pending',digest:'exact',tool:'file_create',preview:'Synthetic file'};
const render = (value) => renderToStaticMarkup(createElement(ApprovalView,{
  preview:value,onDecide:()=>{},onEnd:()=>{},
}));

test('production approval view routes Telegram tool decisions back to the requester', () => {
  const html = render({...preview,required_entry:'telegram_requester'});
  assert.match(html,/原请求人在 Telegram 原卡确认/);
  assert.match(html,/结束任务/);
  assert.doesNotMatch(html,/>批准并继续<|>拒绝</);
});

test('production approval view keeps local tool and settings decisions available', () => {
  assert.match(render(preview),/>批准并继续</);
  assert.match(render({...preview,control_operation_id:'setting',required_entry:'telegram_requester'}),/确认产品设置变更/);
  assert.match(render({...preview,control_operation_id:'setting',required_entry:'telegram_requester'}),/>批准并继续</);
});
