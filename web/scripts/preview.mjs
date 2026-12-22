// Isolated manual QA + documentation preview. Never reads the user's ~/.fly data.
import http from 'node:http';
import {readFile} from 'node:fs/promises';
import path from 'node:path';
import {fileURLToPath} from 'node:url';
const root=path.resolve(path.dirname(fileURLToPath(import.meta.url)),'../../internal/server/ui');
const args=process.argv.slice(2);
const port=Number(args[0]||7899);
const fresh=args.includes('--fresh');
let generation=1, userRules=fresh?[]:[
  { match:'domain_suffix',value:'internal.example.org',action:'direct' },
  { match:'domain',value:'mail.example.org',action:'proxy' },
  { match:'ip_cidr',value:'10.0.0.0/8',action:'direct' },
], job=null, latencies={}, sequence=0;
let nextId=2;
const profileMode = !args.includes('--legacy');
const extended = profileMode && !args.includes('--profiles-only');
const usage = (gb, total) => ({
  used: Math.round(gb * 1073741824), total: total * 1073741824,
  ...(extended && {dns_applied:false,groups:3,rules:3,providers:2}),
  expire: 1893456000, fetched_at: Math.floor(Date.now()/1000)-3600, nodes: 8,
});
function fixtureProfile(id, name, host, info) {
  return { id, name, host, info, imported:false, refresh_hours:24,
    url:'https://'+host+'/subscription/demo-only', download_proxy:'', current:id==='demo-1' };
}
const profiles = fresh ? [] : [
  fixtureProfile('demo-1', 'OneCat', 'example.com', usage(12.6, 100)),
  ...(profileMode ? [fixtureProfile('demo-2', 'NCloud', 'example.org', usage(9.23, 250))] : []),
];
const current = () => profiles.find(p => p.current);
function activate(profile) {
  for (const p of profiles) p.current = p === profile;
  selected='♻️ 自动选择';
  invalidate();
}
function putProfile(body, profile) {
  const imported = body.content !== undefined || (!body.url && profile?.imported);
  const host = imported ? '本地文件' : new URL(body.url).hostname;
  const next = profile || fixtureProfile('demo-' + (++nextId), '', 'example.com', usage(0, 100));
  Object.assign(next, {
    imported, host, url: imported ? '' : body.url, name: body.name?.trim() || next.name || host,
    download_proxy:body.download_proxy || '', refresh_hours:body.refresh_hours ?? next.refresh_hours,
    user_agent:body.user_agent ?? next.user_agent ?? '',insecure_tls:body.insecure_tls ?? next.insecure_tls ?? false,
    updated: Math.floor(Date.now()/1000),
  });
  if (!profile) { profiles.push(next); activate(next); }
  else if (next.current) invalidate();
}
const targets=[['Google','https://www.gstatic.com/generate_204'],['YouTube','https://www.youtube.com/robots.txt'],['GitHub','https://github.com/robots.txt'],['ChatGPT','https://chatgpt.com/'],['Bing','https://www.bing.com/robots.txt'],['百度','https://www.baidu.com/robots.txt']].map(([name,url])=>({name,url}));
const providerData={'国外网站':['+.google.com','+.youtube.com','+.github.com','+.chatgpt.com','+.openai.com','+.wikipedia.org'],'国内网站':['+.baidu.com','+.qq.com','+.bilibili.com','+.taobao.com']};
const invalidate=()=>{generation++;latencies={};if(job){job.stale=true;if(!job.done){job.done=true;job.cancel_reason='配置已变更，请重新测试';}}};
let selected='♻️ 自动选择', fallbackSelected=namesBeforeDeclaration();
function namesBeforeDeclaration(){return '香港 02';}
const names=['香港 01','香港 02','日本 01','日本 02','新加坡 01','新加坡 02','美国 01','德国 01'];
const proxies=()=>current()?{
 '🚀 Proxy':{now:selected,all:['♻️ 自动选择',...(extended ? ['故障转移'] : []),'DIRECT',...names]},
 '♻️ 自动选择':{type:'URLTest', all:names, now:names[0]},
 ...(extended && {'故障转移':{type:'Fallback',all:names,now:fallbackSelected}}),
 ...Object.fromEntries(names.map((name,index)=>[name,{history:index===6?[]:[{delay:index===7?0:38+index*39,time:new Date(Date.now()-60000).toISOString()}]}])),
}:{};
const started = Date.now();
const elapsed = () => Math.floor((Date.now() - started) / 1000);
const effectiveNode = () => selected === '♻️ 自动选择' ? names[0] : selected === '故障转移' ? fallbackSelected : selected;
const demoPrograms = [
  ['Chrome Helper',4312,'browser',['chatgpt.com','github.com','cdn.example.com','images.example.org','www.bing.com','developer.example.com','www.example.org','fonts.example.org','www.example.com']],
  ['opencode',52841,'other',['api.example.org','api.github.com','registry.example.org']],
  ['curl',61204,'other',['example.com']],
  ['fly',40691,'service',['assets.example.org']],
];
const recent = demoPrograms.map(([process,pid,kind,targets])=>({process,pid,kind,targets}));
const samples = recent.flatMap((app,index) => app.targets.map((target,i) => ({
  id:index+'-'+i, process:app.process, kind:app.kind, pid:app.pid,
  target:target+':443', rule:index<2?'RuleSet / 国外网站':index===2?'Match':'订阅下载',
  upload:Math.round(318124/(i+1)/(index+1)),download:Math.round(10952814/(i+2)/(index+1)),
  duration_seconds:Math.floor(722/(i+1)/(index+1)),direct:index===3,
})));
const closed = new Set();
function liveFlows() {
  const t=elapsed();
  return current() ? samples.filter(x=>!closed.has(x.id)).map(({direct,...flow})=>({
    ...flow, chain:direct?['DIRECT']:[current().name,effectiveNode()],
    duration_seconds:flow.duration_seconds+t, upload:flow.upload+12*t,download:flow.download+321*t,
  })) : [];
}
function demoEnvironment() {
  const other = liveFlows().some(item=>item.kind==='other');
  return {
    checked_at:new Date().toISOString(),
    checks:[
      {id:'system',title:'系统代理',status:'ok',detail:'系统代理未启用，浏览器可独立配置。'},
      {id:'dns',title:'检测到 Fake-IP DNS',status:'warning',detail:'示例节点解析到 198.18.0.29。若连接超时，请确认其他代理是否接管了 DNS。'},
      {id:'env',title:'代理环境变量',status:'ok',detail:'fly 进程没有设置 HTTP_PROXY 或 ALL_PROXY。'},
      {id:'ports',title:'端口监听',status:'ok',detail:'代理和管理端口均仅监听本机地址。'},
      {id:'processes',title:'非浏览器程序',status:other?'warning':'ok',detail:other?'有其他程序正在使用代理，可在「连接」页查看。':'没有检测到其他程序使用 fly。'},
    ],
  };
}
const server=http.createServer(async(req,res)=>{
 const url=new URL(req.url,'http://127.0.0.1');
 const json=(value,status=200)=>{res.writeHead(status,{'Content-Type':'application/json','Cache-Control':'no-store'});res.end(JSON.stringify(value));};
 if(url.pathname.startsWith('/api/')){
  const chunks=[];for await(const chunk of req)chunks.push(chunk);
  let body={};try{body=JSON.parse(Buffer.concat(chunks).toString()||'{}');}catch{return json({error:'bad request'},400);}
  if(url.pathname.startsWith('/api/rule-providers/')){
   const name=decodeURIComponent(url.pathname.slice('/api/rule-providers/'.length));const items=(providerData[name]||[]).filter(item=>item.toLowerCase().includes((url.searchParams.get('q')||'').toLowerCase()));const offset=Number(url.searchParams.get('offset')||0);return json({items:items.slice(offset,offset+100),total:items.length,offset,more:items.length>offset+100});
  }
  const active = current();
  const subscribed = !!active;
  if (extended && url.pathname === '/api/doctor') {
    const byId = Object.fromEntries(demoEnvironment().checks.map(c=>[c.id,c]));
    return json({findings:['system','env','dns'].map(id=>({check:id==='dns'?'fake-ip':id==='env'?'env-proxy':'system-proxy',level:byId[id].status,title:byId[id].title,detail:byId[id].detail}))});
  }
  if (extended && url.pathname === '/api/version/check') return json({up_to_date:true,latest:'0.1.0'});
  if (extended && (url.pathname === '/api/connections' || url.pathname.startsWith('/api/connections/'))) {
    if (req.method === 'DELETE') {
      if (url.pathname === '/api/connections') samples.forEach(row=>closed.add(row.id));
      else closed.add(decodeURIComponent(url.pathname.split('/')[3]));
      return json({ok:true});
    }
    const t=elapsed();
    return json({
      active:liveFlows().length, upload_total:49283072+12*t,download_total:1406601789+321*t,
      connections:liveFlows().map(row=>({id:row.id,process:row.process,browser:row.kind==='browser',destination:row.target,chain:[...row.chain].reverse(),rule:row.rule,upload:row.upload,download:row.download,start:new Date(Date.now()-row.duration_seconds*1000).toISOString()})),
      clients:t<600?recent.map(row=>{const active=liveFlows().filter(c=>c.process===row.process);return {process:row.process,browser:row.kind==='browser',connections:active.length,traffic:active.reduce((sum,c)=>sum+c.upload+c.download,0),hosts:row.targets.slice(0,3)};}):[],
    });
  }
  if (body.url?.includes('bad')) return json({error:'收到的是网页而非订阅，原配置已保留'},400);
  if (body.url) {
    try { new URL(body.url); } catch { return json({error:'订阅地址无效'},400); }
  }
  if (profileMode && url.pathname.startsWith('/api/profiles')) {
    if (url.pathname === '/api/profiles') {
      if (req.method === 'POST') {
        if (!body.url && !body.content) return json({error:'订阅内容不能为空'},400);
        putProfile(body);
        return json({ok:true,message:'订阅已验证并启用'});
      }
      return json({profiles,current:active,updating:false});
    }
    const parts=url.pathname.split('/');
    const item=profiles.find(p => p.id === (parts[3] === 'current' ? body.id : parts[3]));
    if (!item) return json({error:'订阅不存在'},404);
    if (req.method === 'PUT' && parts[3] === 'current') activate(item);
    else if (req.method === 'DELETE') {
      profiles.splice(profiles.indexOf(item),1);
      if (item.current) activate(profiles[0]);
    } else if (req.method === 'PATCH') {
      if (!body.url && !body.content && !item.imported) return json({error:'订阅地址无效'},400);
      putProfile(body,item);
    } else if (req.method === 'POST' && parts[4] === 'update') {
      item.updated=Math.floor(Date.now()/1000);
      item.info.fetched_at=item.updated;
    } else return json({error:'unknown operation'},400);
    return json({ok:true});
  }
  switch(url.pathname){
   case '/api/info':return json({
     demo:true,commit:'00d73e4',
     ...(extended && {capabilities:['profiles','connections','disconnect','doctor','version_check'],
       uptime_seconds:11520+elapsed(),built_at:'2026-12-22 08:27',source_dir:'~/git/fly'}),
     version:'0.1.0',proxy_port:7888,admin_addr:'127.0.0.1:7889',ready:subscribed,
     starting:false,updating:false,needs_subscription:!subscribed,nodes:subscribed?8:0,
     generation,imported:active?.imported,download_route:active?.imported?'本地文件':'直连',
     current:selected,auto_now:'香港 01',subscription:active?.info,
     profile:profileMode&&active?{id:active.id,name:active.name,host:active.host,imported:active.imported}:undefined,
   });
   case '/api/proxies':return json({proxies:proxies()});
   case '/api/rules':return json({
     ...(subscribed && extended && {config:{dns_applied:false,groups:3,source:'subscription',ignored:['tun','mixed-port','allow-lan','external-controller','secret']}}),
     rules:subscribed?[...userRules.map(r=>({type:{domain:'Domain',domain_suffix:'DomainSuffix',ip_cidr:'IPCIDR'}[r.match],payload:r.value,target:{direct:'DIRECT',reject:'REJECT',proxy:'🚀 Proxy'}[r.action]})),{type:'RuleSet',payload:'国外网站',target:'🚀 Proxy'},{type:'RuleSet',payload:'国内网站',target:'DIRECT'},{type:'Match',payload:'',target:'🚀 Proxy'}]:[],providers:subscribed?Object.entries(providerData).map(([name,items])=>({name,count:items.length})):[]});
   case '/api/subscription':
    if(req.method==='POST'){
      if(!body.url && !body.content)return json({error:'订阅内容不能为空'},400);
      putProfile(body,active);
      return json({ok:true});
    }
    return json({url:active?.url||'',download_proxy:active?.download_proxy||'',imported:!!active?.imported});
   case '/api/routing':
    if(req.method==='PUT'){if(body.user_rules?.some(r=>!r.value||r.value.includes(',')))return json({error:'规则目标无效'},400);userRules=body.user_rules;invalidate();return json({ok:true});}
    return json({user_rules:userRules,matched_index:userRules.findIndex(r=>{let host=url.searchParams.get('host')||'';try{host=new URL(host).hostname;}catch{}return host===r.value||r.match==='domain_suffix'&&host.endsWith('.'+r.value);})});
   case '/api/checks':
    if(req.method==='DELETE'){if(job&&!job.done){job.done=true;job.cancel_reason='用户取消，未完成项目不代表节点失败';job.results=job.results.map(r=>['pending','running'].includes(r.status)?{...r,status:'canceled'}:r);}return json({ok:true});}
    if(req.method==='POST'){
     if(job&&!job.done)return json({error:'已有测试正在进行'},409);
     const id=String(++sequence);const tests=body.mode==='latency'?names.map(name=>({name,url:targets[0].url})):targets;
     job={id,mode:body.mode,route:body.mode==='browser'?'browser':'node',node:body.mode==='browser'?'按当前规则分流（可能直连或自动切换）':effectiveNode(),generation,started_at:new Date().toISOString(),done:false,stale:false,completed:0,results:tests.map(t=>({...t,status:'pending'}))};
     tests.forEach((test,index)=>setTimeout(()=>{if(job.id!==id||job.done)return;const result={...test,status:body.mode==='latency'&&index===7?'timeout':body.mode!=='latency'&&test.name==='ChatGPT'?'restricted':'ok',http_status:body.mode!=='latency'&&test.name==='ChatGPT'?403:body.mode==='latency'||test.name==='Google'?204:200,delay:38+index*39,at:new Date().toISOString()};job.results[index]=result;job.completed++;if(body.mode==='latency')latencies[test.name]=result;if(job.completed===tests.length){job.done=true;job.finished_at=new Date().toISOString();}},600+index*600));
     return json({job});
    }
    return json({job,generation,latencies,targets,latency_url:targets[0].url});
   case '/api/select':if(body.group==='故障转移' && names.includes(body.name)){fallbackSelected=body.name;return json({ok:true});}if(!names.includes(body.name)&&body.name!=='♻️ 自动选择'&&!(extended && body.name==='故障转移'))return json({error:'unknown node'},400);selected=body.name;return json({ok:true});
   case '/api/update':if(active)active.info.fetched_at=Math.floor(Date.now()/1000);return json({ok:true});
   case '/api/test':return json(Object.fromEntries(names.map((name,index)=>[name,38+index*39])));
   default:return json({error:'not found'},404);
  }
 }
 const file=url.pathname==='/'?'index.html':url.pathname.slice(1);
 const resolved=path.resolve(root,file);
 if(!resolved.startsWith(root+path.sep)){res.writeHead(403);return res.end();}
 try{
  const content=await readFile(resolved);
  const types={'.html':'text/html; charset=utf-8','.js':'text/javascript','.css':'text/css','.txt':'text/plain','.svg':'image/svg+xml'};
  res.writeHead(200,{'Content-Type':types[path.extname(resolved)]||'application/octet-stream','Cache-Control':'no-store'});res.end(content);
 }catch{res.writeHead(404);res.end('Not found');}
});
server.listen(port,'127.0.0.1',()=>console.log(`Safe fixture preview http://127.0.0.1:${port} ${fresh?'(fresh install)':'(sample subscription)'}`));
