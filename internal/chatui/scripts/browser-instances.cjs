// Real local Owner, real instance API and managed PG; no intercepted HTTP.
const {chromium}=require('playwright');
const fs=require('fs'),path=require('path'),assert=require('node:assert/strict');
(async()=>{
 const root=process.env.FREEAGENT_UI_TEST_ROOT;if(!root)throw Error('isolated fixture required');
 const data=path.join(root,'data'),info=JSON.parse(fs.readFileSync(path.join(data,'engine.json'),'utf8'));
 const secret=fs.readFileSync(path.join(data,'chat.secret'),'utf8').trim();
 const out=process.env.FREEAGENT_UI_ARTIFACTS;fs.mkdirSync(out,{recursive:true});
 const browser=await chromium.launch({channel:process.env.FREEAGENT_BROWSER_CHANNEL||undefined,headless:true});
 const errors=[],checks={};
 const page=await browser.newPage({viewport:{width:1280,height:850}});
 page.on('pageerror',e=>errors.push(e.message));page.setDefaultTimeout(60000);
 const button=name=>page.getByRole('button',{name,exact:true});
 try{
  await page.goto(info.origin+'/?view=cores#key='+encodeURIComponent(secret));
  await page.getByRole('heading',{name:'多 Core',exact:true}).waitFor();
  await button('主机设置').click();
  await page.getByLabel('新实例工作区根目录',{exact:true}).fill(path.join(root,'workspaces'));
  await button('保存设置').click();
  await button('协作邮箱').click();await page.getByText('尚未创建协作邮箱。',{exact:true}).waitFor();
  await button('创建邮箱').click();await page.getByRole('textbox',{name:'邮箱名称',exact:true}).fill('review');
  await button('预览操作').click();await button('确认执行').click();
  await button('启动邮箱').click();await button('预览操作').click();await button('确认执行').click();
  await button('选择要配对的 Core').waitFor();checks.web_mailbox_bootstrap=true;
  await page.reload();await button('协作邮箱').click();await button('选择要配对的 Core').click();
  // Keep exercising the legacy create-only action used by public proposals.
  // The new local wizard has its own browser-multicore-v4 acceptance.
  const host=async body=>{
   const response=await page.request.post(info.origin+'/api/instances',{
    headers:{'X-FreeAgent-Key':secret,Origin:info.origin},data:body});
   assert.equal(response.status(),200);
   return response.json();
  };
  const create=await host({action:'preview',operation:'create',request_key:'legacy-review-create',target:'review'});
  assert.equal((await host({action:'submit',id:create.id,hash:create.hash,revision:create.revision})).status,'done');
  await page.reload();
  await page.getByRole('button',{name:'review 独立实例'}).click();
  await page.getByRole('button',{name:'review 独立实例'}).waitFor();checks.real_create=true;
  await button('启动').click();await button('预览操作').click();await button('确认执行').click();
  await button('配置模型').waitFor();checks.real_start=true;
  await button('协作接入').click();
  await page.getByRole('combobox',{name:'此 Core 的模型来源',exact:true}).click();
  await page.getByRole('option',{name:'官方',exact:true}).click();
  await button('预览操作').click();await button('确认执行').click();
  await page.getByText('已配对',{exact:true}).waitFor();checks.real_pair=true;
  const first=await page.request.get(info.origin+'/api/instances',{headers:{'X-FreeAgent-Key':secret}});
  const snapshot=await first.json();assert.equal(snapshot.instances.length,2);
  assert.equal(snapshot.instances.find(x=>x.current).name,'default');
  assert(!JSON.stringify(snapshot).includes('key='));
  checks.list_no_launch_secret=true;
  await page.screenshot({path:path.join(out,'instances-desktop.png')});
  await button('配置模型').click();
  await page.waitForURL(u=>u.searchParams.get('view')==='settings');
  const target=page.url();assert.notEqual(new URL(target).origin,info.origin);checks.target_own_ui=true;
  await page.goto(info.origin+'/?view=cores#key='+encodeURIComponent(secret));
  await page.getByRole('button',{name:'review 独立实例'}).click();
  await button('停止').click();await button('预览操作').click();await button('确认执行').click();
  await button('启动').waitFor();checks.real_stop=true;
  await page.setViewportSize({width:390,height:844});
  await page.getByRole('button',{name:'打开导航',exact:true}).click();
  await page.getByRole('dialog').getByRole('button',{name:'多 Core',exact:true}).click();
  assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  await page.screenshot({path:path.join(out,'instances-mobile.png')});
  checks.mobile_navigation=true;
  await button('管理请求').click();await page.getByText('已完成',{exact:false}).first().waitFor();checks.persisted_requests=true;
  assert.deepEqual(errors,[]);
  fs.writeFileSync(path.join(out,'results.json'),JSON.stringify({checks,errors},null,2));
  console.log(JSON.stringify({checks,errors}));
 }finally{await browser.close()}
})().catch(e=>{console.error(e.message);process.exitCode=1});
