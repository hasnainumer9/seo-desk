'use strict';
const shownCols=t=>{const h=data('hidden',{})[t]||[];return colsOf(t).filter(c=>!h.includes(c[0]))};
const PILL={published:'ok',update:'vio',review:'warn',writing:'blue',brief:'cy',planned:'note',live:'ok',done:'ok',high:'ok',waiting:'warn',contacted:'warn',agreed:'blue',no:'note',small:'ok',skip:'note',main:'blue',fix:'warn'};
function show(c,v){const ty=c[2];
  if(ty==='check')return v?`<span class="pill ok">${ic('check')}Yes</span>`:'';
  if(v===undefined||v===null||v==='')return'';
  if(ty==='num')return esc(num(v));
  if(ty==='date')return esc(day(v));
  if(ty==='pick')return`<span class="pill ${PILL[v]||'note'}">${esc(c[0]==='stage'?STAGE_NAME[v]||v:cap(String(v)))}</span>`;
  if(ty==='person')return`<span class="who">${face(v)}${esc(v)}</span>`;
  if(isURL(v))return`<a href="${esc(v)}" target="_blank" rel="noopener noreferrer">${esc(v.replace(/^https?:\/\/(www\.)?/,''))}</a>`;
  return`<span class="clip">${esc(v)}</span>`}
const face=n=>`<i class="face ${/claude/i.test(n)?'cl':''}" style="--h:${[...String(n)].reduce((s,c)=>s+c.charCodeAt(0)*37,0)%360}">${/claude/i.test(n)?ic('spark'):esc(String(n)[0]?.toUpperCase()||'?')}</i>`;
function parse(c,v){v=typeof v==='string'?v.trim():v;if(v===''||v==null)return null;
  if(c[2]==='num'){const n=Number(String(v).replace(/[,%$£€\s]/g,''));return Number.isFinite(n)?n:String(v)}
  if(c[2]==='check')return v===true||/^(1|true|yes|y|ok|x)$/i.test(v)||null;
  if(c[2]==='pick'&&c[4]){const m=c[4].find(o=>o.toLowerCase()===String(v).toLowerCase()||(STAGE_NAME[o]||'').toLowerCase()===String(v).toLowerCase());return m||String(v)}
  if(c[2]==='date'){const m=String(v).match(/^\d{4}-\d\d-\d\d/);if(m)return m[0];const d=new Date(v);return isNaN(d)?String(v):`${d.getFullYear()}-${pad(d.getMonth()+1)}-${pad(d.getDate())}`}
  return String(v)}
function input(c,v,at=''){const L=`aria-label="${esc(c[1])}" data-k="${c[0]}" ${at}`;
  if(c[2]==='pick'){const o=[...c[4]];if(v&&!o.includes(String(v)))o.push(String(v));return`<select ${L}><option value=""></option>${o.map(x=>`<option value="${esc(x)}" ${String(v)===x?'selected':''}>${esc(c[0]==='stage'?STAGE_NAME[x]||x:cap(x))}</option>`).join('')}</select>`}
  if(c[2]==='long')return`<textarea rows="${Math.min(12,Math.max(3,String(v??'').split('\n').length+1))}" ${L}>${esc(v)}</textarea>`;
  if(c[2]==='check')return`<input type="checkbox" ${L} ${v?'checked':''}>`;
  if(c[2]==='person')return`<input type="text" list="ppl" ${L} value="${esc(v)}"><datalist id="ppl">${people().map(p=>`<option value="${esc(p)}">`).join('')}</datalist>`;
  return`<input type="${c[2]==='date'?'date':'text'}" ${c[2]==='num'?'inputmode="decimal"':''} ${L} value="${esc(v)}">`}
const val=e=>e.type==='checkbox'?e.checked:e.value;

function sorted(rs,cols){const s=V.sort;if(!s)return rs;const c=cols.find(x=>x[0]===s.k);if(!c)return rs;
  return[...rs].sort((a,b)=>{const x=a[s.k],y=b[s.k];if(x==null||x==='')return y==null||y===''?0:1;if(y==null||y==='')return-1;return(c[2]==='num'?(+x||0)-(+y||0):String(x).localeCompare(String(y),undefined,{numeric:true}))*s.d})}
// grid draws an editable table into el. o: ro (read only), filter, below.
function grid(el,t,rs,cols,o={}){
  const lim=V.limit||200,all=sorted(rs.filter(r=>hit(...cols.map(c=>r[c[0]]))),cols),one=tabInfo(t)?.one||'row',ro=o.ro;
  el.innerHTML=`<div class="card keep scroll"><table class="tbl ${ro?'':'ed'}"><thead><tr><th class="rn">#</th>${cols.map(c=>`<th style="min-width:${c[3]||150}px" class="${c[2]==='num'?'n':''}" ${V.sort?.k===c[0]?`aria-sort="${V.sort.d>0?'ascending':'descending'}"`:''}><button data-s="${c[0]}">${esc(c[1])}${V.sort?.k===c[0]?(V.sort.d>0?' ↑':' ↓'):''}</button></th>`).join('')}</tr></thead>
  <tbody>${all.slice(0,lim).map((r,i)=>`<tr data-id="${esc(r.id)}" class="${o.mark?.(r)?'mark':''}"><td class="rn">${ro?i+1:`<button class="open" title="Open this ${one}" aria-label="Open ${one} ${i+1}">${i+1}</button>`}</td>${cols.map(c=>`<td class="${c[2]==='num'?'n':''}" ${ro?'':`tabindex="0" data-k="${c[0]}"`}>${show(c,r[c[0]])}</td>`).join('')}</tr>`).join('')}</tbody></table>
  ${ro?'':`<button class="addline" id="addline">${ic('plus')}Add ${esc(one)}</button>`}</div>${all.length>lim?`<p class="more"><button class="btn alt" id="more">Show more</button> ${num(lim)} of ${num(all.length)} shown</p>`:V.q&&!all.length?'<p class="more">Nothing matches your search.</p>':''}`;
  $$('[data-s]',el).forEach(b=>b.onclick=()=>{const k=b.dataset.s,num=cols.find(c=>c[0]===k)[2]==='num';V.sort=V.sort?.k!==k?{k,d:num?-1:1}:V.sort.d===(num?-1:1)?{k,d:-V.sort.d}:null;render()});
  if($('#more',el))$('#more',el).onclick=()=>{V.limit=lim+500;render()};if(ro)return;
  $('#addline',el).onclick=()=>addRow(t);
  const body=$('tbody',el);
  body.onclick=e=>{const tr=e.target.closest('tr');if(!tr||e.target.closest('a'))return;if(e.target.closest('.open'))return rowBox(t,tr.dataset.id);const td=e.target.closest('td[data-k]');if(td&&!td.classList.contains('on'))edit(td,t,cols)};
  body.onkeydown=e=>{const td=e.target;if(td.tagName==='TD'&&(e.key==='Enter'||e.key==='F2')){e.preventDefault();edit(td,t,cols)}
    if(td.tagName==='TD'&&e.key==='Delete'){change(set(t,td.parentNode.dataset.id,{[td.dataset.k]:null}),{ws:isWS(t)});render()}
    const mv={ArrowRight:[0,1],ArrowLeft:[0,-1],ArrowDown:[1,0],ArrowUp:[-1,0]}[e.key];if(td.tagName==='TD'&&mv){const tr=td.parentNode,i=[...tr.children].indexOf(td)+mv[1],r=mv[0]?(mv[0]>0?tr.nextElementSibling:tr.previousElementSibling):tr;const n=r?.children[i];if(n?.dataset.k){e.preventDefault();n.focus()}}};
}
function edit(td,t,cols){
  const id=td.parentNode.dataset.id,k=td.dataset.k,c=cols.find(x=>x[0]===k),r=rows(t).find(x=>x.id===id);if(!r)return;
  if(c[2]==='check'){change(set(t,id,{[k]:r[k]?null:true}),{ws:isWS(t)});afterEdit(id,k);return}
  td.classList.add('on');td.innerHTML=input(c,r[k]);const e=$('input,select,textarea',td);e.focus();e.select?.();let over=false;
  const end=(keep,mv)=>{if(over)return;over=true;const v=parse(c,val(e));if(keep&&String(v??'')!==String(r[k]??''))change(set(t,id,{[k]:v}),{ws:isWS(t)});let n=td;if(mv){const s=$$('td[data-k]',td.parentNode),i=s.indexOf(td)+mv;n=s[i]||td}afterEdit(id,n.dataset.k,mv&&n!==td?cols:null,t)};
  e.onblur=()=>end(true,0);if(c[2]==='pick')e.onchange=()=>end(true,0);
  e.onkeydown=x=>{x.stopPropagation();if(x.key==='Escape'){x.preventDefault();end(false,0)}if(x.key==='Enter'&&!(c[2]==='long'&&x.shiftKey)){x.preventDefault();end(true,0)}if(x.key==='Tab'){x.preventDefault();end(true,x.shiftKey?-1:1)}};
}
function afterEdit(id,k,cols,t){const other=document.activeElement&&!main.contains(document.activeElement)&&document.activeElement!==document.body;render();if(other)return;const td=$(`tr[data-id="${id}"] td[data-k="${k}"]`,main);if(!td)return;td.focus({preventScroll:!cols});if(cols&&!['check','pick'].includes(cols.find(c=>c[0]===k)?.[2]))edit(td,t,cols)}
function addRow(t,vals={}){const d={ailog:{date:today(),who:SET.name||'Me'},map:{stage:'planned'},tasks:{stage:'planned'},plan:{week:Math.max(1,...rows('plan').map(r=>+r.week||1))},budgetrows:{billing:'monthly'}}[t]||{};const o=add(t,{...d,...vals});change(o,{ws:isWS(t)});V.q='';V.sort=null;render();rowBox(t,o.row.id,true);return o.row}

// rowBox is the side panel with every field of one row.
function rowBox(t,id,fresh){
  const r=rows(t).find(x=>x.id===id);if(!r)return;const info=tabInfo(t),ws=isWS(t),cols=colsOf(t),name=r[cols[0][0]]||r.task||r.keyword||`New ${info.one||'row'}`;
  const isT=t==='tasks',nx=isT?STAGES[STAGES.indexOf(r.stage||'planned')+1]:'';
  const d=dialog(String(name),`${isT?`<div class="row tight">${nx?`<button class="btn" data-st="${nx}">${ic('arrow')}${STAGE_NAME[nx]}</button>`:''}${r.stage!=='published'?`<button class="btn alt" data-st="published">${ic('check')}Published</button>`:''}<button class="btn alt" id="ask">${ic('spark')}Copy for Claude</button>${/claude/i.test(r.who||'')?'':'<button class="btn alt" id="give">Give to Claude</button>'}</div>`:''}
    <div class="form">${cols.map(c=>`<label class="${c[2]==='check'?'ckl':''}"><span>${esc(c[1])}</span>${input(c,r[c[0]])}</label>`).join('')}</div>${related(t,r)}`,
    {side:1,foot:info.keep?'<span class="sub">Work log entries are kept for good.</span>':`<button class="btn bad" id="del">${ic('trash')}Delete</button>`,onOpen:d=>{
      $$('.form [data-k]',d).forEach(e=>e.onchange=()=>{const c=cols.find(x=>x[0]===e.dataset.k);change(set(t,id,{[c[0]]:parse(c,val(e))}),{ws});if(c===cols[0])$('h2',d).textContent=e.value||name;render()});
      if($('#del',d))$('#del',d).onclick=()=>{change({op:'del',tab:t,id},{ws});d.close();render();toast('Deleted. Press Undo to bring it back.')};
      $$('[data-st]',d).forEach(b=>b.onclick=()=>{moveTask(id,b.dataset.st);d.close()});
      if($('#give',d))$('#give',d).onclick=()=>{change(set(t,id,{who:'Claude'}));d.close();render();toast('Added to Claude’s queue')};
      if($('#ask',d))$('#ask',d).onclick=()=>copy(taskPrompt(rows('tasks').find(x=>x.id===id)),'Copied. Paste it into a Claude chat.');
      $$('[data-jump]',d).forEach(b=>b.onclick=()=>{const[jt,ji]=b.dataset.jump.split(':');d.close();rowBox(jt,ji)});
      $$('[data-mk]',d).forEach(b=>b.onclick=()=>{d.close();makeFor(b.dataset.mk,rows(t).find(x=>x.id===id))});
      const f=$('.form input,.form select,.form textarea',d);if(fresh)f?.focus();
    }});
}
// related shows what other tabs know about the same page.
function related(t,r){
  if(!['map','tasks','briefs'].includes(t)||!r.slug)return'';const p=path(r.slug),m=rows('map').find(x=>path(x.slug)===p),b=rows('briefs').find(x=>path(x.slug)===p),k=rows('tasks').find(x=>path(x.slug)===p),kw=rows('keywords').filter(x=>x.page&&path(x.page)===p).sort((a,c)=>(c.volume||0)-(a.volume||0));
  const jump=(l,tt,x)=>t===tt?'':x?`<button class="btn alt" data-jump="${tt}:${x.id}">Open ${l}</button>`:`<button class="btn alt" data-mk="${tt}">${ic('plus')}Make ${l}</button>`;
  const line=(l,v)=>v?`<dt>${l}</dt><dd>${esc(v)}</dd>`:'';
  return`<h3>This page elsewhere</h3><div class="row tight">${jump('map entry','map',m)}${jump('brief','briefs',b)}${jump('task','tasks',k)}</div>${b&&t!=='briefs'?`<h3>Brief</h3><dl>${[['Main keyword',b.keyword],['Reader needs',b.job],['Page to beat',b.beat],['Must cover',b.cover],['Facts',b.facts],['Links in',b.linksIn],['Links out',b.linksOut],['Title',b.title],['Meta',b.meta]].map(x=>line(...x)).join('')||'<dd>The brief is still empty.</dd>'}</dl>`:''}${kw.length?`<h3>Keywords (${kw.length})</h3><div class="chips">${kw.slice(0,40).map(x=>`<span class="pill ${x.role==='main'?'blue':'note'}">${esc(x.keyword)}${x.volume?` <b>${num(x.volume)}</b>`:''}</span>`).join('')}</div>`:''}`}
const nice=s=>cap(path(s).split('/').filter(Boolean).pop()?.replace(/[-_]+/g,' ')||'Home page');
function makeFor(t,r){const m=rows('map').find(x=>path(x.slug)===path(r.slug))||r;
  const v=t==='map'?{slug:r.slug,keyword:r.keyword,stage:r.stage||'planned',type:r.type}:t==='briefs'?{slug:r.slug,keyword:m.keyword||r.keyword,beat:m.competitors}:{slug:r.slug,page:r.title||nice(r.slug),type:m.type,stage:m.stage||'planned'};
  const o=add(t,v);change(o);render();rowBox(t,o.row.id,true)}

function tableView(t){
  const info=tabInfo(t),rs=rows(t),cols=shownCols(t);
  main.innerHTML=`${info.stats?statRow(info.stats(rs)):''}<div class="tools"><span id="ex" class="row tight"></span><span class="sp"></span><button class="btn alt" id="cols">${ic('columns')}Columns</button>${info.custom?`<button class="btn alt" id="ctab">Edit tab</button>`:''}</div><div id="g"></div>`;
  if(!rs.length){$('#g').innerHTML=`<div class="card">${emptyBox(info.empty?.[0]||'This tab is empty',info.empty?.[1]||'Add rows here or import a CSV.',`<button class="btn" id="e1">Add ${esc(info.one||'row')}</button>${info.keep?'':'<button class="btn alt" id="e2">Import a CSV</button>'}`)}</div>`;$('#e1').onclick=()=>addRow(t);if($('#e2'))$('#e2').onclick=()=>importBox(t)}
  else grid($('#g'),t,rs,cols,{mark:r=>t==='keywords'&&r.position>=5&&r.position<=20});
  $('#cols').onclick=()=>colBox(t);if($('#ctab'))$('#ctab').onclick=()=>customTab(info);
  EXTRA[t]?.($('#ex'),rs);
}
const EXTRA={
  serps:(e,r)=>{if(r.length<2)return;e.innerHTML='<button class="btn alt">Find searches that share results</button>';e.firstChild.onclick=overlapBox},
  queries:(e,r)=>{e.innerHTML=`<span class="sub">Open a row number to see its details. The search opens in Google:</span><button class="btn alt">${ic('ext')}Search the next one</button>`;$('button',e).onclick=()=>{const n=rows('queries').find(x=>x.search&&(!x.status||x.status==='to do'));if(!n)return toast('No searches left to do');change(set('queries',n.id,{status:'searched'}));window.open('https://www.google.com/search?q='+encodeURIComponent(n.search),'_blank','noopener');render()}},
  briefs:e=>{const miss=rows('map').filter(m=>m.slug&&!rows('briefs').some(b=>path(b.slug)===path(m.slug)));if(miss.length){e.innerHTML=`<button class="btn alt">Make ${num(miss.length)} missing from the map</button>`;e.firstChild.onclick=()=>{change(miss.map(m=>add('briefs',{slug:m.slug,keyword:m.keyword,beat:m.competitors})));render()}}},
};
function colBox(t){const h=new Set(data('hidden',{})[t]||[]),c=colsOf(t);
  dialog('Columns',`<div class="checks">${c.map((x,i)=>`<label class="ck"><input type="checkbox" value="${x[0]}" ${h.has(x[0])?'':'checked'} ${i?'':'disabled'}>${esc(x[1])}</label>`).join('')}</div>`,{onOpen:d=>d.onchange=e=>{e.target.checked?h.delete(e.target.value):h.add(e.target.value);setData('hidden',{...data('hidden',{}),[t]:[...h]});render()}})}
function customTab(old){
  const d=dialog(old?'Edit tab':'New tab',`<form class="form"><label><span>Name</span><input type="text" name="t" maxlength="30" required value="${esc(old?.t)}"></label><label><span>Columns, one per line</span><textarea name="c" rows="7" required>${esc(old?old.cols.map(c=>c[1]).join('\n'):'Platform link\nMy link\nPage linked to\nAnchor text\nStatus\nRemarks')}</textarea></label><div class="row"><button class="btn">${old?'Save':'Create tab'}</button>${old?'<button type="button" class="btn bad" id="dt">Delete tab</button>':''}</div></form>`,{onOpen:d=>{
    $('form',d).onsubmit=e=>{e.preventDefault();const f=e.target,names=[...new Set(f.c.value.split('\n').map(x=>x.trim()).filter(Boolean))].slice(0,25);if(!names.length)return;
      const used=new Set(old?old.cols.map(c=>c[0]):[]);let n=0;const key=()=>{do n++;while(used.has('c'+n));used.add('c'+n);return'c'+n};
      const cols=names.map(x=>old?.cols.find(c=>c[1]===x)||[key(),x,/date/i.test(x)?'date':/link|url|page/i.test(x)?'url':/^(da|dr|volume|price|cost|traffic|score|count)$/i.test(x)?'num':'text',170]);
      const id=old?.id||'x'+uid(),tab={id,t:f.t.value.trim(),cols,custom:true,one:'row'};setData('custom',[...data('custom',[]).filter(c=>c.id!==id),tab]);d.close();V.tab===id?render():go(id)};
    if($('#dt',d))$('#dt',d).onclick=()=>{const n=rows(old.id).length;change([...rows(old.id).map(r=>({op:'del',tab:old.id,id:r.id})),{op:'data',key:'custom',value:data('custom',[]).filter(c=>c.id!==old.id)}]);d.close();go('links');toast(`Tab deleted${n?` with ${n} rows`:''}. Press Undo to bring it back.`)}}})}

// ---- import and export ----
async function readText(file){const b=new Uint8Array(await file.arrayBuffer());const enc=b[0]===255&&b[1]===254?'utf-16le':b[0]===254&&b[1]===255?'utf-16be':'utf-8';return new TextDecoder(enc).decode(b)}
function parseCSV(s){s=s.replace(/^\ufeff/,'');const first=s.slice(0,(s.indexOf('\n')+1||s.length+1)-1),dl=[['\t',first.split('\t').length],[';',first.split(';').length],[',',first.split(',').length]].sort((a,b)=>b[1]-a[1])[0][0];
  const out=[];let r=[],f='',q=false;for(let i=0;i<s.length;i++){const c=s[i];if(q){if(c==='"'){if(s[i+1]==='"'){f+='"';i++}else q=false}else f+=c}else if(c==='"'&&f==='')q=true;else if(c===dl){r.push(f);f=''}else if(c==='\n'||c==='\r'){if(c==='\r'&&s[i+1]==='\n')i++;r.push(f);f='';if(r.some(x=>x.trim()))out.push(r);r=[]}else f+=c}
  r.push(f);if(r.some(x=>x.trim()))out.push(r);return out}
const bare=s=>String(s).trim().toLowerCase();
function matchCols(head,cols){const used=new Set(),res=head.map(()=>'');for(const pass of[0,1])head.forEach((h,i)=>{if(res[i])return;const b=bare(h);const c=cols.find(c=>!used.has(c[0])&&(pass?(ALIAS[c[0]]||[]).includes(b):b===bare(c[1])||b===c[0].toLowerCase()));if(c){res[i]=c[0];used.add(c[0])}});return res}
function importBox(t,{replace=false}={}){
  const cols=colsOf(t),first=cols[0];let csv=null,map=[];
  const d=dialog(`Import into ${tabInfo(t).t}`,`<label class="drop" id="dz">${ic('up')}<b>Choose a CSV file</b><span class="sub">or drop it here. Exports from Ahrefs, Semrush and Google work as they are.</span><input type="file" accept=".csv,.tsv,.txt" aria-label="CSV file"></label><details><summary>Paste rows instead</summary><textarea id="paste" rows="5" placeholder="First line: column names"></textarea></details><div id="pv"></div>`,{wide:1,onOpen:d=>{
    const use=s=>{csv=parseCSV(s);if(csv.length<2){$('#pv',d).innerHTML='<div class="msg err">No rows found. The first line must hold the column names.</div>';return}map=matchCols(csv[0],cols);pv()};
    const pv=()=>{const ok=map.includes(first[0]),n=csv.length-1;$('#pv',d).innerHTML=`<h3>${num(n)} rows found</h3>${ok?'':`<div class="msg warn">Choose which column holds “${esc(first[1])}”.</div>`}<div class="scroll pvt"><table class="tbl"><thead><tr>${csv[0].map((h,i)=>`<th><span class="sub">${esc(h)}</span><select data-c="${i}" aria-label="Use ${esc(h)} as"><option value="">Skip</option>${cols.map(c=>`<option value="${c[0]}" ${map[i]===c[0]?'selected':''}>${esc(c[1])}</option>`).join('')}</select></th>`).join('')}</tr></thead><tbody>${csv.slice(1,5).map(r=>`<tr>${csv[0].map((_,i)=>`<td><span class="clip">${esc(r[i])}</span></td>`).join('')}</tr>`).join('')}</tbody></table></div>
      <div class="row"><label class="ck"><input type="checkbox" id="rp" ${replace?'checked':''}>Replace what is in this tab now</label><span class="sp"></span><button class="btn" id="do" ${ok?'':'disabled'}>Import</button></div>`;
      $$('[data-c]',d).forEach(s=>s.onchange=()=>{const v=s.value;map=map.map((m,i)=>i==s.dataset.c?v:m===v?'':m);pv()});
      $('#do',d).onclick=()=>{const r=importRows(t,csv,map,$('#rp',d).checked);d.close();render();toast(`${num(r.added)} added${r.updated?`, ${num(r.updated)} updated`:''}`)}};
    $('input[type=file]',d).onchange=async e=>{if(e.target.files[0])use(await readText(e.target.files[0]))};
    const z=$('#dz',d);z.ondragover=e=>{e.preventDefault();z.classList.add('over')};z.ondragleave=()=>z.classList.remove('over');z.ondrop=async e=>{e.preventDefault();z.classList.remove('over');if(e.dataTransfer.files[0])use(await readText(e.dataTransfer.files[0]))};
    $('#paste',d).oninput=e=>{if(e.target.value.includes('\n'))use(e.target.value)}}});return d}
// Rows with the same first column are updated, so importing a file twice does not double it.
function importRows(t,csv,map,replace){
  const cols=colsOf(t),k=cols[0][0],ky=v=>k==='slug'||k==='page'&&t!=='tasks'?path(v):bare(v),ops=[],have=new Map();
  if(replace&&t!=='ailog')rows(t).forEach(r=>ops.push({op:'del',tab:t,id:r.id}));else if(!LINKTABS().includes(t)&&!['ailog','plan'].includes(t))rows(t).forEach(r=>have.set(ky(r[k]),r.id));
  let added=0,updated=0;const fresh=new Map();
  for(const line of csv.slice(1)){const v={};map.forEach((m,i)=>{if(m){const x=parse(cols.find(c=>c[0]===m),line[i]??'');if(x!==null)v[m]=x}});if(v[k]===undefined)continue;const id=have.get(ky(v[k]));
    if(id){ops.push(set(t,id,v));updated++}else if(have.size&&fresh.has(ky(v[k])))Object.assign(fresh.get(ky(v[k])).row,v);else{const o=add(t,v);ops.push(o);if(!LINKTABS().includes(t)&&!['ailog','plan'].includes(t)){if(fresh.has(ky(v[k]))){Object.assign(fresh.get(ky(v[k])).row,v);ops.pop();continue}fresh.set(ky(v[k]),o)}added++}}
  change(ops,{ws:isWS(t)});return{added,updated}}
const cell=v=>{v=v===true?'yes':String(v??'');if(/^[=+\-@\t\r]/.test(v)&&isNaN(v))v="'"+v;return/[",\n\r]/.test(v)?`"${v.replace(/"/g,'""')}"`:v};
const toCSV=(cols,rs)=>'\ufeff'+[cols.map(c=>cell(c[1])),...rs.map(r=>cols.map(c=>cell(r[c[0]])))].map(x=>x.join(',')).join('\r\n');
function exportTab(){let t=V.tab,rs=rows(t),c=colsOf(t);if(t==='budget'){t='budgetrows';rs=rows(t);c=colsOf(t)}if(t==='gsc'||t==='bing'){t=(t==='gsc'?'gsc':'bing')+(V.sub==='p'?'p':'q');rs=rows(t);c=colsOf(t)}if(t==='links'){rs=linkRows();c=[['src','From tab'],...LINK]}
  if(!rs.length)return toast('There is nothing to export yet');save(`${isWS(V.tab)?'workspace':site().name}-${t}-${today()}.csv`,toCSV(c,rs),'text/csv')}
