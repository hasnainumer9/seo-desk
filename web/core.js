'use strict';
const $=(s,e=document)=>e.querySelector(s), $$=(s,e=document)=>[...e.querySelectorAll(s)];
const esc=s=>String(s??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const num=n=>typeof n==='string'&&!/^-?[\d.]+$/.test(n)?n:Number(n||0).toLocaleString('en',{maximumFractionDigits:1});
const pad=n=>String(n).padStart(2,'0');
const today=(d=0)=>{const x=new Date(Date.now()+d*864e5);return `${x.getFullYear()}-${pad(x.getMonth()+1)}-${pad(x.getDate())}`};
const day=s=>s?new Date(s.length===10?s+'T00:00':s).toLocaleDateString('en-GB',{day:'numeric',month:'short',year:Math.abs(new Date(s)-Date.now())<200*864e5?undefined:'numeric'}):'';
const when=d=>new Date(d).toLocaleString('en-GB',{day:'numeric',month:'short',year:'numeric',hour:'2-digit',minute:'2-digit'});
const kb=b=>b>=1048576?(b/1048576).toFixed(1)+' MB':Math.round(b/1024)+' KB';
const cap=s=>s?s[0].toUpperCase()+s.slice(1):'';
const uid=()=>[...crypto.getRandomValues(new Uint8Array(6))].map(b=>b.toString(16).padStart(2,'0')).join('');
const ic=(n,c='')=>`<svg class="i ${c}" aria-hidden="true"><use href="#i-${n}"/></svg>`;
const isURL=s=>/^https?:\/\/[^\s]+$/i.test(s||'');
// Addresses are compared as plain paths, so /a, /a/ and https://site/a/ are the same page.
const path=s=>{s=String(s||'').trim();if(!s)return'';try{if(isURL(s))s=new URL(s).pathname+new URL(s).search}catch{}s=s.replace(/^[a-z0-9.-]+\.[a-z]{2,}(?=\/|$)/i,'');return '/'+s.replace(/^\/+|\/+$/g,'').toLowerCase()};
const main=$('#main');
let SET={people:[],skills:[]}, WS=[], SITES=[], RULES={}, W=null, D=null, V={tab:'sites',ws:'',site:'',q:'',sort:null,sub:'',audit:''};
const site=()=>SITES.find(s=>s.id===V.site), wsSites=()=>SITES.filter(s=>s.workspace===V.ws);
const isWS=t=>!!TABS[t]?.ws, doc=t=>isWS(t)?W:D, rows=t=>doc(t)?.tabs[t]||[];
const data=(k,dflt)=>D?.data[k]??dflt;
const tabInfo=t=>TABS[t]||data('custom',[]).find(c=>c.id===t);
const colsOf=t=>tabInfo(t)?.cols||[];

let VER='',NOW='';
async function api(p,method='GET',body){
  let r;try{r=await fetch('/api'+p,{method,headers:method==='GET'?{}:{'X-SEO-Desk':'1'},body:body===undefined?undefined:JSON.stringify(body)})}
  catch{throw new Error('SEO Desk is not running. Open the app again.')}
  NOW=r.headers.get('X-SEO-Desk')||NOW;VER||=NOW;
  const j=await r.json().catch(()=>null);if(!r.ok)throw new Error(j?.error||'Something went wrong.');return j;
}
function toast(t){const e=$('#toast');e.textContent=t;e.classList.add('on');clearTimeout(e.t);e.t=setTimeout(()=>e.classList.remove('on'),3800)}
const fail=e=>toast(cap(e.message));
async function copy(t,msg='Copied'){try{await navigator.clipboard.writeText(t);toast(msg)}catch{toast('Could not copy. Select the text and press Ctrl+C.')}}
function save(name,text,type='text/plain'){const a=document.createElement('a');a.href=URL.createObjectURL(new Blob([text],{type}));a.download=name;a.click();setTimeout(()=>URL.revokeObjectURL(a.href),4000)}

// ---- changes, undo and saving ----
const undo=[], redo=[];let queue=Promise.resolve(), waiting=0;
function applyTo(d,ops){for(const o of ops){
  if(o.op==='data'){if(o.value===null||o.value===undefined)delete d.data[o.key];else d.data[o.key]=o.value;continue}
  const r=d.tabs[o.tab]||=[];const i=r.findIndex(x=>x.id===(o.id??o.row?.id));
  if(o.op==='add'){o.at>=0&&o.at<r.length?r.splice(o.at,0,{...o.row}):r.push({...o.row})}
  if(o.op==='del'&&i>=0)r.splice(i,1);
  if(o.op==='set'&&i>=0)for(const[k,v]of Object.entries(o.vals)){if(v===null||v==='')delete r[i][k];else r[i][k]=v}
}}
function inverse(d,ops){const out=[],sh={tabs:structuredClone(d.tabs),data:{...d.data}};for(const o of ops){
  if(o.op==='data')out.unshift({op:'data',key:o.key,value:sh.data[o.key]===undefined?null:structuredClone(sh.data[o.key])});
  else{const r=sh.tabs[o.tab]||[],i=r.findIndex(x=>x.id===(o.id??o.row?.id));
    if(o.op==='add'){if(o.tab!=='ailog')out.unshift({op:'del',tab:o.tab,id:o.row.id})}
    else if(i<0)continue;
    else if(o.op==='del')out.unshift({op:'add',tab:o.tab,at:i,row:{...r[i]}});
    else out.unshift({op:'set',tab:o.tab,id:o.id,vals:Object.fromEntries(Object.keys(o.vals).map(k=>[k,r[i][k]??null]))})}
  applyTo(sh,[o]);}
  return out}
function change(ops,{ws=false,track=true}={}){
  ops=[ops].flat();if(!ops.length)return;const d=ws?W:D,id=ws?V.ws:V.site;
  if(track){const inv=inverse(d,ops);if(inv.length){undo.push({id,ws,inv,ops});if(undo.length>200)undo.shift();redo.length=0}}
  applyTo(d,ops);send(d,id,ops);drawBar();
}
function send(d,id,ops){waiting++;queue=queue.then(()=>api('/docs/'+id,'POST',ops)).then(rev=>{d.rev=rev}).catch(async e=>{fail(new Error('Not saved. '+e.message));const n=await api('/docs/'+id).catch(()=>null);if(n){if(id===V.ws)W=n;if(id===V.site)D=n;render()}}).finally(()=>{waiting--;const l=$('#live');if(l&&!waiting)l.textContent='Saved'});const l=$('#live');if(l)l.textContent='Saving'}
function step(from,to,key){const x=from.pop();if(!x)return;const d=x.ws?W:D;
  if(x.id!==(x.ws?V.ws:V.site)){from.push(x);toast('That change was made on another site. Open that site first.');return}
  applyTo(d,x[key]);send(d,x.id,x[key]);to.push(x);render();toast(key==='inv'?'Undone':'Redone')}
const add=(t,vals={},at)=>{const row={id:uid(),...vals};for(const k in row)if(row[k]===''||row[k]==null)delete row[k];return{op:'add',tab:t,row,...(at>=0?{at}:{})}};
const set=(t,id,vals)=>({op:'set',tab:t,id,vals});
const setData=(key,value,o)=>change({op:'data',key,value},o);

// ---- dialogs ----
function dialog(title,html,{side,wide,onOpen,foot}={}){
  const d=document.createElement('dialog');d.className=(side?'side ':'')+(wide?'wide':'');d.setAttribute('aria-label',title);
  d.innerHTML=`<div class="dh"><h2>${esc(title)}</h2><button class="ib" data-close aria-label="Close">${ic('x')}</button></div><div class="db">${html}</div>${foot?`<div class="df">${foot}</div>`:''}`;
  document.body.append(d);d.addEventListener('close',()=>d.remove());
  d.addEventListener('mousedown',e=>{if(e.target===d)d.close()});
  d.addEventListener('click',e=>{if(e.target.closest('[data-close]'))d.close()});
  d.showModal();onOpen?.(d);return d;
}

// ---- navigation ----
const go=(t,s=V.site,a='')=>{const h=isWS(t)?`#/${t}/${V.ws}`:`#/${t}/${s}${a?'/'+a:''}`;if(location.hash===h)route();else location.hash=h};
async function loadSites(){[WS,SITES]=await Promise.all([api('/workspaces'),api('/sites')])}
async function route(){
  const[,t='',id='',a='']=location.hash.split('/');$$('dialog').forEach(d=>d.close());
  try{
    await loadSites();const s0=SITES.find(s=>s.id===id);
    let tab=t;if(s0)V.ws=s0.workspace;else if(WS.some(w=>w.id===id))V.ws=id;
    if(!WS.some(w=>w.id===V.ws))V.ws=WS[0].id;
    let sid=s0?.id||(SITES.find(s=>s.id===V.site&&s.workspace===V.ws)||wsSites()[0])?.id||'';
    if(tab!==V.tab||sid!==V.site)Object.assign(V,{q:'',sort:null,sub:'',limit:0,level:'',open:new Set()});
    if(sid!==V.site||!D){D=sid?await api('/docs/'+sid):null;undo.splice(0,undo.length,...undo.filter(x=>x.ws));redo.length=0;AU.cache={};FX.list=[];FX.site='';FX.last=null}
    const moved=V.site!==sid;V.site=sid;if(!W||W.ws!==V.ws){W=await api('/docs/'+V.ws);W.ws=V.ws}
    if(!isWS(tab)&&!(D&&tabInfo(tab)&&!TABS[tab]?.hide))tab='sites';
    V.tab=tab;V.audit=a;clearTimeout(AU.timer);
    render();main.scrollTop=0;if(moved&&sid)Promise.all([loadFixes(),loadCN()]).then(drawSide).catch(()=>{});
  }catch(e){main.innerHTML=`<div class="msg err">${esc(cap(e.message))}</div>`}
}
function render(){drawSide();drawBar();const k=$('.keep',main)?.scrollTop,kx=$('.keep',main)?.scrollLeft;
  const t=tabInfo(V.tab);document.title=`${t.t} · SEO Desk`;
  (VIEW[V.tab]||(()=>tableView(V.tab)))();const e=$('.keep',main);if(e&&k!==undefined){e.scrollTop=k;e.scrollLeft=kx}}
const VIEW={};

function drawSide(){
  const el=$('#side'),y=$('#nav')?.scrollTop||0,shut=JSON.parse(localStorage.shut||'[]');
  const n={sites:wsSites().length,budget:(W?.tabs.budgetrows||[]).length||'',links:linkRows().length,groups:D?groupList().length:0,write:(D?.tabs.articles||[]).length,gsc:(D?.tabs.gscq||[]).length,bing:(D?.tabs.bingq||[]).length,planner:count(D?.tabs.notes||[],x=>x.lane!=='done'),fixes:waitingFixes().length,start:'',connect:'',ga:''};
  const item=(k,t,icon)=>`<button class="nv" data-go="${k}" ${V.tab===k?'aria-current="page"':''}>${ic(icon)}<span>${esc(t)}</span><b>${k==='audit'?(site()?.run?.running?'…':site()?.audits?.[0]?.score??''):(n[k]??(D?.tabs[k]||[]).length)||''}</b></button>`;
  const g={};for(const[k,t]of Object.entries(TABS))if(!t.hide)(g[t.g]||=[]).push(D||t.ws?item(k,t.t,k):'');
  for(const c of data('custom',[]))g['Off-page'].push(item(c.id,c.t,'custom'));
  g['Off-page'].push(`<button class="nv dim" id="newtab">${ic('plus')}<span>New tab</span></button>`);
  if(!D){delete g.Research;delete g.Content;delete g['Off-page']}
  el.innerHTML=`<div class="brand"><img src="icon.svg" alt="" width="34" height="34"><span>SEO Desk<small>MetaTag Studio · ${esc(VER)}</small></span></div>
  <div class="picks"><div><select id="pws" aria-label="Workspace">${WS.map(w=>`<option value="${w.id}" ${w.id===V.ws?'selected':''}>${esc(w.name)}</option>`).join('')}</select><button class="ib" id="nws" aria-label="New workspace" title="New workspace">${ic('plus')}</button></div>
  <div><select id="pst" class="dom" aria-label="Site" ${D?'':'disabled'}>${wsSites().map(s=>`<option value="${s.id}" ${s.id===V.site?'selected':''}>${esc(s.name)}</option>`).join('')||'<option>No sites yet</option>'}</select><button class="ib" id="nst" aria-label="Add a site" title="Add a site">${ic('plus')}</button></div></div>
  <nav id="nav" aria-label="Tabs">${Object.entries(g).map(([k,v])=>`<button class="grp" data-grp="${k}" aria-expanded="${!shut.includes(k)}">${k}${ic('chev')}</button>${shut.includes(k)?'':v.join('')}`).join('')}</nav>
  <button class="me" id="me" aria-haspopup="menu"><i>${esc((SET.name||'You')[0].toUpperCase())}</i><span>${esc(SET.name||'You')}</span>${ic('dots')}</button>`;
  $('#nav').scrollTop=y;
  $$('[data-go]',el).forEach(b=>b.onclick=()=>go(b.dataset.go));
  $$('[data-grp]',el).forEach(b=>b.onclick=()=>{const k=b.dataset.grp;localStorage.shut=JSON.stringify(shut.includes(k)?shut.filter(x=>x!==k):[...shut,k]);drawSide()});
  $('#pws').onchange=e=>{V.ws=e.target.value;location.hash='#/sites/'+V.ws};$('#pst').onchange=e=>go(isWS(V.tab)||!TABS[V.tab]?'start':V.tab,e.target.value);
  $('#nst').onclick=newSite;$('#nws').onclick=()=>nameWorkspace();$('#me').onclick=e=>accountMenu(e.currentTarget);if($('#newtab'))$('#newtab').onclick=()=>customTab();
}
function drawBar(){
  const t=tabInfo(V.tab),tbl=!!t?.cols,s=site();
  const act=document.activeElement?.id==='q';if(act)return updateUndo();
  $('#bar').innerHTML=`<h1>${esc(t?.t||'')}</h1>${isWS(V.tab)?`<span class="sub">${esc(WS.find(w=>w.id===V.ws)?.name||'')}</span>`:`<span class="sub dom">${esc(s?.name||'')}</span>`}
  <span class="sr">${ic('search')}<input type="search" id="q" placeholder="Search this tab" aria-label="Search this tab" value="${esc(V.q)}"><kbd>/</kbd></span><span class="sp"></span><span id="live" class="sub">${waiting?'Saving':'Saved'}</span>
  ${D&&!isWS(V.tab)?`<button class="btn alt" id="claude" aria-haspopup="menu">${ic('spark')}Claude</button>`:''}
  <button class="ib" id="un" aria-label="Undo" title="Undo (Ctrl+Z)">${ic('undo')}</button><button class="ib" id="re" aria-label="Redo" title="Redo (Ctrl+Y)">${ic('redo')}</button>
  ${tbl?`<button class="btn alt" id="imp">Import</button>`:''}${tbl||['gsc','bing','budget','links'].includes(V.tab)?`<button class="btn alt" id="exp">Export</button>`:''}
  ${tbl?`<button class="btn" id="addr">${ic('plus')}Add ${esc(t.one||'row')}</button>`:''}`;
  updateUndo();$('#un').onclick=()=>step(undo,redo,'inv');$('#re').onclick=()=>step(redo,undo,'ops');
  $('#q').oninput=e=>{V.q=e.target.value;V.limit=0;render()};
  if($('#claude'))$('#claude').onclick=e=>claudeMenu(e.currentTarget);
  if($('#imp'))$('#imp').onclick=()=>importBox(V.tab);if($('#exp'))$('#exp').onclick=()=>exportTab();if($('#addr'))$('#addr').onclick=()=>addRow(V.tab);
}
function updateUndo(){if($('#un')){$('#un').disabled=!undo.length;$('#re').disabled=!redo.length}}
function menu(btn,items){const old=$('.menu');if(old){old.remove();if(old.btn===btn)return}
  const m=document.createElement('div');m.className='menu';m.btn=btn;m.setAttribute('role','menu');
  m.innerHTML=items.map((x,i)=>x==='-'?'<hr>':x.note?`<p>${esc(x.note)}</p>`:`<button role="menuitem" data-i="${i}" class="${x.bad?'bad':''}">${x.icon?ic(x.icon):''}<span>${esc(x.t)}${x.d?`<small>${esc(x.d)}</small>`:''}</span></button>`).join('');
  document.body.append(m);const r=btn.getBoundingClientRect(),h=m.offsetHeight,w=m.offsetWidth;
  m.style.left=Math.max(8,Math.min(r.left,innerWidth-w-8))+'px';m.style.top=(r.bottom+h+6>innerHeight?Math.max(8,r.top-h-6):r.bottom+6)+'px';
  const shut=(f=true)=>{m.remove();removeEventListener('mousedown',out);if(f&&btn.isConnected)btn.focus()},out=e=>{if(!m.contains(e.target)&&!btn.contains(e.target))shut(false)};
  addEventListener('mousedown',out);const bs=$$('button',m);bs[0]?.focus();
  m.onkeydown=e=>{const i=bs.indexOf(document.activeElement);if(e.key==='ArrowDown'){e.preventDefault();bs[(i+1)%bs.length].focus()}if(e.key==='ArrowUp'){e.preventDefault();bs.at(i-1).focus()}if(e.key==='Escape'||e.key==='Tab'){e.preventDefault();shut()}};
  bs.forEach(b=>b.onclick=()=>{shut();items[+b.dataset.i].f()});
}
const statRow=s=>`<div class="stats">${s.map(([n,l,c])=>`<div><b class="${c?'c-'+c:''}">${typeof n==='number'?num(n):esc(n)}</b><span>${esc(l)}</span></div>`).join('')}</div>`;
const emptyBox=(h,p,b='')=>`<div class="empty"><h2>${esc(h)}</h2><p>${esc(p)}</p>${b?`<div class="row mid">${b}</div>`:''}</div>`;
const seg=(id,opts,cur)=>`<div class="seg" id="${id}" role="group">${opts.map(([k,t])=>`<button data-v="${k}" aria-pressed="${k===cur}">${esc(t)}</button>`).join('')}</div>`;
const onSeg=(id,f)=>$$(`#${id} button`).forEach(b=>b.onclick=()=>f(b.dataset.v));
const hit=(...s)=>!V.q.trim()||s.join(' ').toLowerCase().includes(V.q.trim().toLowerCase());
const stageOf=slug=>{const p=path(slug);return slug?(rows('map').find(r=>path(r.slug)===p)?.stage||rows('tasks').find(r=>path(r.slug)===p)?.stage||'planned'):'planned'};
const people=()=>[...new Set([...(SET.people||[]),SET.name,'Claude'].filter(Boolean))];
const LINKTABS=()=>[...Object.keys(TABS).filter(k=>TABS[k].link),'gp'];
const linkRows=()=>D?LINKTABS().flatMap(t=>rows(t).filter(r=>r.link).map(r=>({...r,src:TABS[t].t,tab:t,platform:r.platform||r.website}))):[];
