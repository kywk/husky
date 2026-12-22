
'use strict';
(() => {
const paths={
 board:'M3 4h18v16H3z M9 4v16 M15 4v16',
 flow:'M3 3h7v6H3z M14 15h7v6h-7z M6 9v9h8 M14 5h7 M17.5 2v6',
 runs:'M3 12a9 9 0 1 0 3-7L3 8m0-5v5h5 M12 7v5l4 2',
 library:'M3 3h7v7H3z M14 3h7v7h-7z M3 14h7v7H3z M14 14h7v7h-7z',
 images:'M3 7l9-5 9 5v10l-9 5-9-5z M3 7l9 5 9-5 M12 12v10 M7 5l9 5',
 storage:'M3 11h18v9H3z M3 11l3-7h12l3 7 M7 16h1m4 0h1',
 keys:'M13 14a6 6 0 1 0-3-3l-8 8v3h5v-3h3v-2z M17 7h.1',
 scan:'M12 2L3 6v5q0 7 9 11 9-4 9-11V6z M8 12l3 3 5-6',
 doc:'M5 2h9l5 5v15H5z M14 2v6h5 M9 12h6m-6 4h5',
 mail:'M2 5h20v14H2z M2 6l10 7L22 6',
 link:'M10 14l4-4 M8 11l-3 3a4 4 0 0 0 6 6l3-3 M16 13l3-3a4 4 0 0 0-6-6l-3 3',
 code:'M7 7l-5 5 5 5 M17 7l5 5-5 5 M14 4l-4 16',
 bolt:'M13 2L4 14h7l-1 8 10-13h-8z',
 play:'M6 3l14 9-14 9z',search:'M17 10a7 7 0 1 1-14 0 7 7 0 0 1 14 0 M15 15l6 6',
 plus:'M5 12h14M12 5v14',check:'M4 12l5 5L20 6',menu:'M3 6h18M3 12h18M3 18h18'
}
const pages={flow:'流程編輯器',runs:'執行紀錄',library:'外掛元件庫',images:'Docker 映像檔',storage:'儲存與清理',keys:'憑證管理'}

window.huskyPlugins={pages,paths,create}
function create(onRoute){
const root=document.createElement('div')
root.className='hp'
root.innerHTML='<div class="hp-content"></div><dialog></dialog><div id="notice" role="status"></div>'
const $=s=>root.querySelector(s), $$=s=>[...root.querySelectorAll(s)]
const esc=s=>String(s).replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('"','&quot;')
const icon=k=>`<svg aria-hidden="true" viewBox="0 0 24 24"><path d="${paths[k]}"/></svg>`
const tile=k=>`<span class="tile ${k}">${icon(k)}</span>`
const button=(label,action,cls='',attr='')=>`<button type="button" class="${cls}" data-do="${action}" ${attr}>${label}</button>`
const options=(items,val)=>items.map(v=>`<option ${v==val?'selected':''}>${esc(v)}</option>`).join('')
const pill=(label,cls='')=>`<span class="pill ${cls}">${label}</span>`
const events=['部署成功','部署失敗','CI/CD 成功','CI/CD 失敗','CI/CD 結束（不限結果）','手動執行']
const services=['CMS','Staff','CRM'], stages=['DEV','SIT','UAT','PROD'], lines=['正式發佈線','Hotfix']
const requirement=['必要','選用','不需要']
const plugins=[
 ['scan','弱點掃描','安全檢查','比對已知弱點與風險',0,1,'scan.json','建議通過分數',80],
 ['doc','更新文件','文件','同步本次異動摘要',0,2,'changes.md','文件空間','CMS'],
 ['mail','寄送通知','通知','寄送結果與報告給團隊',2,2,'','收件群組','QA 團隊'],
 ['images','產物檢查','安全檢查','檢查套件與授權',2,0,'packages.json','檢查範圍','全部套件'],
 ['library','稽核報告','文件','彙整結果並產生 PDF',0,1,'audit.pdf','報告標題','發佈稽核'],
 ['link','同步工單','跨系統','更新外部行政追蹤單',2,2,'','工單類別','稽核']
].map(([type,name,category,description,s,a,output,label,value],i)=>({
 type,name,category,description,version:['1.4.0','2.1.0','1.2.3','1.0.2','1.0.0','1.1.0'][i],
 image:`registry.example.com/ops/${type}:1`,command:`/app/${type}`,timeout:600,
 source:requirement[s],artifact:requirement[a],output,success:[0],result:'result.json',
 parameters:[{label,value,overridable:true,...(i===0?{min:0,max:100}:{})},...(i===0?[{label:'掃描等級',value:'High',choices:['Critical','High','Medium'],overridable:true}]:[])]
}))
let page='flow',service='CMS',line=lines[0],stage='SIT',selected=1,serial=0,historyIndex=0
const node=id=>({id,uid:++serial,values:{},on:true,stop:false,from:[]})
const flows={},saved={},defaults={},runs=[],drafts=[]
const key=()=>[service,line,stage].join('/')
function init(){
 for(const s of services)for(const l of lines)for(const t of stages){
  const groups=l==='Hotfix'?[]:({DEV:[[0]],SIT:[[0,1],[2]],UAT:[[0,3],[4],[2]],PROD:[[2]]})[t].map(g=>g.map(node))
  const k=[s,l,t].join('/')
  if(t==='SIT'&&groups.length){
   groups[0][0].values[0]=s==='CMS'?85:90
   groups[1][0].from=[groups[0][0].uid]
  }
  flows[k]={groups,event:events[0],source:'依版本自動取得',script:''}
  saved[k]=structuredClone(flows[k])
 }
 selected=flows[key()].groups[0][0].uid
 defaults.CMS={0:{0:75}}
}
const workspace=window.hsWorkspace()
const workspaceName=workspace==='identity'?'身分平台':'交易平台'
init()
const flow=()=>flows[key()], nodes=()=>flow().groups.flat(), current=()=>nodes().find(n=>n.uid===selected)
const dirty=()=>JSON.stringify(flow())!==JSON.stringify(saved[key()])
const base=(id,i)=>defaults[service]?.[id]?.[i]??plugins[id].parameters[i].value
const value=(n,i)=>n.values[i]??base(n.id,i)
const name=n=>esc(plugins[n.id].name)
const table=(cols,rows,filter)=>`<div class="table"><table><thead><tr>${cols.map(c=>`<th>${c}</th>`).join('')}</tr></thead><tbody>${rows.map((row,i)=>`<tr${filter?' data-filter="'+esc(filter(i))+'"':''}>${row.map(c=>`<td>${c}</td>`).join('')}</tr>`).join('')}</tbody></table></div>`
let timer
function toast(msg){(dialog.open?dialog:root).append($('#notice'));$('#notice').textContent=msg;clearTimeout(timer);timer=setTimeout(()=>$('#notice').textContent='',3200)}
const dialog=$('dialog')
function modal(title,body,ok,fn){
 root.append($('#notice'));dialog.innerHTML=`<form><div class="row"><h2>${title}</h2>${button('×','close','plain','aria-label="關閉"')}</div>${body}<footer>${button('關閉','close')}${ok?`<button class="primary">${ok}</button>`:''}</footer></form>`
 dialog.querySelector('form').onsubmit=e=>{e.preventDefault();if(fn?.(new FormData(e.target))!==false){dialog.close();render()}}
 if(!dialog.open)dialog.showModal()
}
dialog.onclick=e=>{if(e.target===dialog)dialog.close()}
const search=placeholder=>`<div class="search">${icon('search')}<input id="search" type="search" placeholder="${placeholder}" aria-label="${placeholder}"></div>`
function render(route){
 $('.hp-content').innerHTML=({flow:editor,runs:historyView,library,images:imagesView,storage,keys:credentials})[page]()
 const context={page,service:service.toLowerCase(),stage,line,runId:page==='runs'?runs[historyIndex]?.id:null}
 if(route)Object.assign(route,context)
 else onRoute(context)
 if($('#search'))$('#search').oninput=()=>$$('[data-filter]').forEach(el=>el.hidden=!el.dataset.filter.toLowerCase().includes($('#search').value.toLowerCase()))
}
const heading=(title,desc,actions='')=>`<div class="row heading"><div><h1>${title}</h1><p>${desc}</p></div><div class="actions">${actions}</div></div>`
const lineSelect=()=>`<select aria-label="發佈線" id="line">${options(lines,line)}</select>`
function editor(){
 const f=flow()
 return `<div class="editorHead"><div class="row"><div class="actions"><h1>後續流程</h1>${lineSelect()}${dirty()?pill('未儲存','warn'):''}</div><div class="actions">${dirty()?button('捨棄','reset'):''}${button(icon('play')+'模擬執行','simulate')}${button('儲存流程','save','primary')}</div></div>
 <div class="tabs">${stages.map(t=>button(t+`<b>${flows[[service,line,t].join('/')].groups.flat().length}</b>`,'stage:'+t,t===stage?'chosen':'')).join('')}</div></div>
 <div class="editor"><section class="palette"><h2>元件庫</h2>${search('搜尋元件')}
 ${plugins.map((p,i)=>`<div data-filter="${esc(p.name+' '+p.category)}">${button(`${tile(p.type)}<span>${esc(p.name)}<small>${esc(p.category)}</small></span>${icon('plus')}`,'add:'+i,'item',`draggable="true" data-drag="add:${i}" title="新增為下一組"` )}</div>`).join('')}
 <p>拖到流程中，或按 ＋ 加在最後一組之後。</p>${button('管理元件庫 ↗','go:library','plain')}</section>
 <section class="canvas"><div class="row"><strong>${stage} · ${nodes().length} 個元件</strong>${button('原始碼設定','source','plain')}</div>
 ${button(`${tile('bolt')}<span><small>觸發條件</small>${f.event}</span>⌄`,'trigger','trigger')}
 ${f.groups.map((g,i)=>`<div class="wire"></div><div class="group" data-drop="${i}"><div class="row"><strong>第 ${i+1} 組　${g.length>1?'平行執行':'依序執行'}</strong>${button('＋ 平行加入','choose:'+i,'plain')}</div>
 <div class="branch">${g.map(n=>`<button class="node ${selected===n.uid?'selected':''} ${n.on?'':'off'}" draggable="true" data-drag="move:${n.uid}" data-do="select:${n.uid}">${tile(plugins[n.id].type)}<span>${name(n)}<small>${!n.on?'已停用':(plugins[n.id].type==='scan'?'建議 ≥ ':'')+esc(value(n,0))+(plugins[n.id].type==='scan'?' 分':'')}</small></span><i>⠿</i></button>`).join('')}</div></div>`).join('')}
 <div class="wire"></div>${button(icon('plus')+'新增下一組','choose:'+f.groups.length,'next',`data-drop="${f.groups.length}"`)}
 <div class="end">外掛結果僅供參考，不影響部署或晉級</div></section>
 <section class="inspector">${inspect()}</section></div>`
}


function field(param,v,attrs){
 const a=`${attrs} aria-label="${esc(param.label)}"`
 return param.choices?`<select ${a}>${options(param.choices,v)}</select>`:`<input ${a} required value="${esc(v)}" ${typeof param.value==='number'?`type="number" min="${esc(param.min??0)}" max="${esc(param.max??9999)}"`:''}>`
}
function inspect(){
 const n=current()
 if(!n)return '<h2>元件設定</h2><p>從元件庫選取一個動作，開始編排流程。</p>'
 const p=plugins[n.id],i=flow().groups.findIndex(g=>g.includes(n))
 const upstream=flow().groups.slice(0,i).flat().filter(m=>plugins[m.id].output)
 return `<div class="row"><h2>元件設定</h2><label class="inline"><input type="checkbox" id="on" ${n.on?'checked':''}>啟用</label></div>
 <div class="identity">${tile(p.type)}<div><strong>${name(n)}</strong><small>v${esc(p.version)}</small></div></div>
 <div class="row"><h3>此階段參數</h3>${button('看板預設','defaults','plain')}</div>
 ${p.parameters.map((r,j)=>`<label>${esc(r.label)}${field(r,value(n,j),`data-param="${j}" ${r.overridable?'':'disabled'}`)}</label><div class="row"><small>${r.overridable?`看板預設 ${esc(base(n.id,j))}`:'範本鎖定'}</small>${j in n.values?button('還原','inherit:'+j,'plain'):'<small>繼承</small>'}</div>`).join('')}
 <hr><h3>唯讀輸入</h3><div class="row">原始碼 ${pill(p.source)}</div><div class="row">最終產物 ${pill(p.artifact)}</div>
 ${upstream.length?'<h3>使用前組輸出</h3>'+upstream.map(m=>`<label class="inline"><input type="checkbox" data-from="${m.uid}" ${n.from.includes(m.uid)?'checked':''}>${name(m)} · ${esc(plugins[m.id].output)}</label>`).join(''):''}
 <label>執行失敗時<select id="stop">${options(['警告並繼續','停止後續外掛'],n.stop?'停止後續外掛':'警告並繼續')}</select></label>
 <label>移動元件<select id="position">${flow().groups.map((_,j)=>`<option value="${j}" ${j===i?'selected':''}>第 ${j+1} 組</option>`).join('')}<option value="${flow().groups.length}">另建最後一組</option></select></label>
 <div class="actions">${button('↑','up','','aria-label="往前一組" '+(!i?'disabled':''))}${button('↓','down','','aria-label="往後一組" '+(i===flow().groups.length-1?'disabled':''))}${button('複製','copy')}${button('移除','remove','danger')}</div>`
}
function modify(action,id,target){
 const f=flow(),before=structuredClone(f.groups),n=nodes().find(n=>n.uid===id)
 if(action==='add'||action==='copy'){
  const m=action==='add'?node(id):{...structuredClone(n),uid:++serial}
  ;(f.groups[target]??=[]).push(m);selected=m.uid
 }else{
  const i=f.groups.findIndex(g=>g.includes(n))
  if(action==='up'||action==='down'){
   const j=i+(action==='up'?-1:1)
   ;[f.groups[i],f.groups[j]]=[f.groups[j],f.groups[i]]
  }else{
   f.groups[i].splice(f.groups[i].indexOf(n),1)
   if(action==='move')(f.groups[target]??=[]).push(n)
   f.groups=f.groups.filter(g=>g.length)
   selected=action==='remove'?nodes()[0]?.uid:id
  }
 }
 let seen=new Set()
 for(const group of f.groups){
  if(group.some(m=>m.from.some(uid=>!seen.has(uid)))){
   f.groups=before;selected=id;toast('下游仍引用這個輸出，請先取消引用');break
  }
  group.forEach(m=>seen.add(m.uid))
 }
 render()
}
function run(artifact=true,source=true,fail='',preview=dirty(),snapshot=flow()){
 const results=[],outputs=[],f=structuredClone(snapshot)
 for(const n of f.groups.flat())plugins[n.id].parameters.forEach((_,i)=>{n.values[i]=value(n,i)})
 let stopped=false
 f.groups.forEach((group,i)=>{
  let stop=false
  group.forEach(n=>{
   const p=plugins[n.id],score=72
   const missing=(p.source==='必要'&&!source)||(p.artifact==='必要'&&!artifact)||n.from.some(uid=>!outputs.includes(uid))
   const state=!n.on?'停用':stopped?'略過':missing?'缺少執行資源':n.uid===Number(fail)?'失敗':fail==='timeout:'+n.uid?'逾時':'成功'
   const ok=state==='成功',warn=ok&&p.type==='scan'&&typeof value(n,0)==='number'&&score<value(n,0)
   if(ok&&p.output)outputs.push(n.uid)
   if(!ok&&n.on&&n.stop)stop=true
   results.push({group:i+1,name:p.name,state,warn,check:ok&&p.type==='scan'&&typeof value(n,0)==='number'?`${score} / 100 · ${warn?'建議改善':'符合'}（門檻 ${value(n,0)}）`:'—',
    file:ok?p.output:'',log:[`Image  ${p.image}`,`來源  ${n.from.map(uid=>plugins[f.groups.flat().find(m=>m.uid===uid).id].output).join(', ')||'無上游輸出'}`,ok?`Exit ${p.success[0]}`:state==='失敗'?'模擬執行錯誤':state,warn?'建議更新相依套件，再重新掃描。':''].join('\n')})
  })
  stopped||=stop
 })
 runs.unshift({key:key(),f,artifact,source,preview,id:1248+runs.length,results,status:results.some(r=>['缺少執行資源','失敗','逾時'].includes(r.state))?'執行異常':results.some(r=>r.warn)?'建議改善':results.some(r=>r.state==='成功')?'完成':'略過'})
 historyIndex=0
}
run()
function historyView(){
 const r=runs[historyIndex]
 const records=runs.map((v,i)=>({...v,index:i})).filter(v=>v.key.startsWith(service+'/'))
 if(!r)return `<article>${heading('執行紀錄',key()+' 尚未執行，請回流程編輯器試跑。',button('返回流程','go:flow','primary'))}
 ${records.map(v=>button('#'+v.id+' · '+v.key,'run:'+v.index)).join('')}</article>`
 return `<article>${heading('執行紀錄','僅模擬外掛作業，不重跑 GitLab CI/CD。',button('返回流程','go:flow')+button('重試外掛','retry','primary'))}
 <div class="records"><section>${records.map(v=>button(`<strong>#${v.id}　${v.preview?'草稿試跑':v.status}</strong><small>${v.key}</small>`,'run:'+v.index,v.index===historyIndex?'highlight':'')).join('')}</section>
 <section><div class="row"><h2>#${r.id}　${r.key}</h2>${pill(r.status,r.status==='完成'?'ok':'warn')}</div>
 <p>${r.preview?'草稿試跑 · ':''}原流程事件 · ${r.f.event}　外掛結果不影響原有部署</p>
 <div class="summary">Pipeline #3816　·　SHA 7fa21c8<br>原始碼 ${r.source?'唯讀':'未取得'}　·　最終產物 ${r.artifact?'app.jar（唯讀）':'未取得'}</div>
 ${r.results.map((a,i)=>`<details ${a.locked?'open':''}><summary><small>第 ${a.group} 組</small><strong>${esc(a.name)}</strong>${pill(a.state,a.state==='成功'?'ok':'warn')}<span>${esc(a.check)}</span></summary><pre>${esc(a.log)}</pre>${a.file?'外掛輸出 · '+esc(a.file)+button(a.locked?'解除保留':'鎖定報告','pin:'+i,'plain'):''}</details>`).join('')}
 </section></div></article>`
}


const refs=id=>Object.values(saved).filter(f=>f.groups.flat().some(n=>n.id===id)).length
function library(){
 const rows=plugins.map((p,i)=>[`${tile(p.type)} <strong>${esc(p.name)}</strong>`,esc(p.category),esc(p.version),refs(i)?button(refs(i)+' 個流程','refs:'+i,'plain'):'尚未使用',button('查看範本','edit:'+i)+button('加入 '+service+' '+stage,'add:'+i,'plain')])
 return `<article>${heading('外掛元件庫','發布的範本可供工作區內各服務使用',button('管理映像檔','go:images')+button('＋ 建立元件','edit:-1','primary'))}
 ${search('搜尋名稱或分類')}${table(['元件','分類','版本','已儲存引用','操作'],rows,i=>plugins[i].name+' '+plugins[i].category)}
 ${drafts.length?'<h2>草稿</h2>'+drafts.map((p,i)=>button(esc(p.name),'draft:'+i)).join(''):''}</article>`
}

const images=plugins.map((p,i)=>({name:p.image,size:[6,3,2,4,5,2][i],age:4,source:'Registry'}))
images.push({name:'audit:0.7',size:2,age:65,source:'上傳',locked:true},{name:'legacy:0.1',size:8,age:94,source:'上傳'})
for(let i=2;i<=4;i++)images.push({name:`legacy:0.${i}`,size:2,age:35-i,source:'上傳'})
const credentialsList=[{name:'QA 郵件服務',host:'smtp.example.com',allowed:['寄送通知@1.2.3']},{name:'文件平台',host:'docs.example.com',allowed:['更新文件@2.1.0']}]
function credentials(){
 return `<article>${heading('憑證管理','只顯示憑證名稱與核准目的地。禁止授予專案寫入或部署權限。',button('＋ 新增引用','credential:-1','primary'))}
 ${table(['外部憑證名稱','允許連線','授權元件',''],credentialsList.map((c,i)=>[esc(c.name),esc(c.host),esc(c.allowed.join('、')||'無'),button('編輯','credential:'+i)]))}</article>`
}
function yaml(p){
 return ['apiVersion: husky/v1','kind: Plugin',...Object.entries(p).map(([k,v])=>`${k}: ${JSON.stringify(v)}`)].join('\n')
}
function readTemplate(){
 const raw=$('#yaml').value
 const p=Object.create(null)
 if(!raw.startsWith('apiVersion: husky/v1\nkind: Plugin\n'))throw Error()
 for(const line of raw.trim().split('\n').slice(2)){
  const [,k,v]=line.match(/^(\w+): (.+)$/)
  if(!(Object.hasOwn(plugins[0],k))||k in p)throw Error()
  p[k]=JSON.parse(v)
 }
 if(typeof p.type!=='string'||!Object.keys(plugins[0]).every(k=>typeof p[k]===typeof plugins[0][k])||!Object.hasOwn(paths,p.type)||!p.name.trim()||!p.command||!p.version||p.timeout<=0||!requirement.includes(p.source)||!requirement.includes(p.artifact)||!Array.isArray(p.success)||!p.success.length||!Array.isArray(p.parameters)||!p.parameters.length||!p.parameters.every(r=>typeof r.label==='string'&&['string','number'].includes(typeof r.value)&&typeof r.overridable==='boolean'&&(!r.choices||Array.isArray(r.choices)))||!images.some(m=>m.name===p.image))throw Error()
 return p
}
function template(p,index){
 modal('外掛範本 · '+esc(p.name),`<p>示範 YAML 支援每行一個欄位，值採 JSON 格式。發布為新元件版本，原流程保留原版本。</p>
 <label>可用映像檔<select id="image">${options(images.map(m=>m.name),p.image)}</select></label>
 <textarea id="yaml" rows="16" spellcheck="false" aria-label="YAML">${esc(yaml(p))}</textarea>
 <div id="preview"></div><div class="actions">${button('預覽表單','preview')}${button('模擬測試','test')}${button('儲存草稿','stash')}</div>`,'發布版本',()=>{
 const q=parse();if(!q)return false
 if(plugins.some(v=>v.name===q.name&&v.version===q.version)){toast('請使用新的名稱或版本');return false}
 plugins.push(q);if(index!=null)drafts.splice(index,1);toast('已發布到模擬元件庫')
 })
 dialog.dataset.index=index??-1
}
function parse(){
 try{return readTemplate()}catch{toast('請檢查 YAML 格式、欄位及映像檔');return null}
}
const policy={'未引用映像檔（天）':30,'至少保留版本數':3,'原始碼快取（天）':7,'外掛輸出（天）':90,'執行紀錄 Log（天）':30,'執行摘要與稽核（天）':365,'工作區配額（GB）':100}
let buckets=[['原始碼快取',3.1,9,2],['外掛輸出',18.5,45,3],['執行 Log',7.2,19,4],['執行摘要與稽核',0.6,100,5]]
const rules=()=>Object.values(policy)
function reason(m){
 if(m.locked)return '已鎖定'
 if(m.running)return '使用中'
 if([...plugins,...drafts].some(p=>p.image===m.name))return '範本引用'
 if(images.filter(x=>x.name.replace(/:[^/:]+$/,'')===m.name.replace(/:[^/:]+$/,'')&&x.age<m.age).length<rules()[1])return '保留版本'
 return m.age>rules()[0]?'可清理':'保留期內'
}
const used=()=>images.reduce((a,m)=>a+m.size,0)+buckets.reduce((a,m)=>a+m[1],0)
const eligible=()=>images.filter(m=>reason(m)==='可清理')
const expired=()=>buckets.filter(b=>b[2]>rules()[b[3]])
function imagesView(){
 return `<article>${heading('Docker 映像檔','Runner 01 · 僅管理工作區副本',button('外掛元件庫','go:library')+button('儲存與清理','go:storage')+button('＋ 加入映像檔','image','primary'))}
 ${table(['映像檔','來源','大小','上次使用','狀態',''],images.map((m,i)=>[esc(m.name),m.source,`${m.size} GB`,m.age+' 天前',pill(reason(m)),button(m.locked?'解鎖':'鎖定','lock:'+i)]))}</article>`
}
function storage(){
 const ratio=used()/rules()[6]*100
 const parts=[['Docker 映像檔',images.reduce((a,m)=>a+m.size,0)],...buckets]
 return `<article>${heading('儲存與清理','每日 02:00 自動清理到期資源',button('管理映像檔','go:images')+button('平台總覽','platform')+button('調整政策','policy')+button('預覽清理','clean','primary'))}
 <section><h2>${used().toFixed(1)} GB / ${rules()[6]} GB　${pill(ratio>=95?'暫停新增外掛資源':ratio>=80?'容量警告':'容量正常',ratio>=80?'warn':'ok')}</h2>
 <div class="bar">${parts.map((b,i)=>`<i style="width:${b[1]/rules()[6]*100}%;background:var(--c${i})"></i>`).join('')}</div>
 <div class="actions">${parts.map((b,i)=>`<span><b style="color:var(--c${i})">●</b> ${b[0]} ${b[1]} GB</span>`).join('')}</div></section>
 <h2>保留政策</h2><p>達 80% 提醒，達 95% 限制新增。容器、暫存與原流程產物副本在執行結束時清除。另有 ${runs.flatMap(r=>r.results).filter(a=>a.locked).length} 份鎖定報告排除於清理之外。</p>
 ${table(['資源','設定'],Object.entries(policy).map(([k,v])=>[k,v]))}</article>`
}


function navigate(next){
 page=next;render();window.scrollTo(0,0)
}
function switchContext(){
 selected=nodes()[0]?.uid
 render()
}
root.addEventListener('change',e=>{
 const t=e.target,n=current()
 if(t.id==='image'){
  $('#yaml').value=$('#yaml').value.replace(/^image: .+$/m,()=>`image: ${JSON.stringify(t.value)}`);return
 }
 if(t.id==='line'){
  line=t.value

  switchContext();return
 }
 if(t.id==='position')return modify('move',selected,+t.value)
 if(t.hasAttribute('data-param')){
  if(!t.checkValidity()){t.reportValidity();return}
  n.values[t.dataset.param]=t.type==='number'?+t.value:t.value
  // Keep a pending click (e.g. Save) alive when a text input loses focus.
  if(t.tagName==='INPUT'){
   const next=document.createElement('div')
   next.innerHTML=editor()
   for(const selector of ['.canvas','.editorHead .actions:first-child']){
    $(selector).replaceWith(next.querySelector(selector))
   }
   const index=+t.dataset.param
   t.parentElement.nextElementSibling.innerHTML=next.querySelectorAll('[data-param]')[index].parentElement.nextElementSibling.innerHTML
   if(!$('[data-do="reset"]')&&dirty())$('.editorHead .actions:last-child').insertAdjacentHTML('afterbegin',button('捨棄','reset'))
   return
  }
 }else if(t.hasAttribute('data-from'))n.from=$$('[data-from]:checked').map(c=>+c.dataset.from)
 else if(t.id==='on')n.on=t.checked
 else if(t.id==='stop')n.stop=!!t.selectedIndex
 else return
 render()
})
root.addEventListener('dragstart',e=>{
 const item=e.target.closest('[data-drag]')
 if(item)e.dataTransfer.setData('text/plain',item.dataset.drag)
})
root.addEventListener('dragover',e=>{
 const zone=e.target.closest('[data-drop]')
 $$('.over').forEach(z=>z.classList.remove('over'))
 if(zone){e.preventDefault();zone.classList.add('over')}
})
root.addEventListener('dragend',()=>$$('.over').forEach(z=>z.classList.remove('over')))
root.addEventListener('drop',e=>{
 const zone=e.target.closest('[data-drop]')
 if(!zone)return
 e.preventDefault()
 const [a,i]=e.dataTransfer.getData('text/plain').split(':')
 if((a==='add'&&plugins[+i])||(a==='move'&&nodes().some(n=>n.uid===+i)))modify(a,+i,+zone.dataset.drop)
})
root.addEventListener('click',e=>{
 const btn=e.target.closest('[data-do]')
 if(!btn)return
 const [act,arg,to]=btn.dataset.do.split(':'),id=+arg,n=current(),f=flow()
 switch(act){
 case 'go':return navigate(arg)
 case 'stage':stage=arg;page='flow';return switchContext()
 case 'close':dialog.close();return
 case 'save':
  if($('.inspector :invalid'))return $('.inspector :invalid').reportValidity()
  saved[key()]=structuredClone(f);toast('已儲存至本次模擬工作階段');break
 case 'reset':flows[key()]=structuredClone(saved[key()]);return switchContext()
 case 'select':
  selected=id;render()
  if(matchMedia('(max-width:960px)').matches)$('.inspector').scrollIntoView()
  return
 case 'choose':modal('加入元件',plugins.map((p,i)=>button(tile(p.type)+esc(p.name)+' · '+esc(p.version),'add:'+i+':'+id,'item')).join(''));return
 case 'add':dialog.close();page='flow';return modify(act,id,+(to??f.groups.length))
 case 'copy':case 'remove':case 'up':case 'down':return modify(act,selected,f.groups.findIndex(g=>g.includes(n)))
 case 'inherit':delete n.values[id];break
 case 'defaults':{
  const p=plugins[n.id]
  modal(`${service} · ${name(n)}`,`<p>套用到此看板未覆寫的階段。清空後沿用工作區範本。</p>`+p.parameters.map((r,i)=>`<label>${esc(r.label)} · 工作區 ${esc(r.value)}${field(r,base(n.id,i),`name="${i}" ${r.overridable?'':'disabled'}`).replace(' required','')}</label>`).join(''),'套用看板預設',data=>{
   const d=(defaults[service]??={})[n.id]={}
   for(const [k,v] of data)if(v!=='')d[k]=typeof p.parameters[k].value==='number'?+v:v
  });return
 }
 case 'trigger':modal('何時啟動後續流程',`<label>階段事件<select name="event">${options(events,f.event)}</select></label><p>由 Husky 接收並核對事件，不必修改原專案。</p>`,'套用',d=>{f.event=d.get('event')});return
 case 'source':modal('原始碼設定',`<label>取得方式<select name="source">${options(['依版本自動取得','自訂準備腳本','不取得原始碼'],f.source)}</select></label><label>自訂模式專用腳本<textarea rows="4" name="script">${esc(f.script)}</textarea></label><p>固定使用此次 Commit SHA，隔離準備後唯讀提供給元件。此處不執行腳本。</p>`,'套用',d=>{Object.assign(f,Object.fromEntries(d))});return
 case 'simulate':
  if($('.inspector :invalid'))return $('.inspector :invalid').reportValidity()
  if(!nodes().length)return toast('請先加入元件')
  modal('模擬執行 · '+stage,`<p>${dirty()?'使用未儲存草稿':'使用已儲存流程'}。不會寄信或啟動容器。</p><label class="inline"><input name="source" type="checkbox" ${f.source==='不取得原始碼'?'disabled':'checked'}>原始碼 · 7fa21c8</label><label class="inline"><input name="artifact" type="checkbox" checked>最終產物 · app.jar</label><label>模擬異常<select name="fail"><option value="">無</option>${nodes().filter(m=>m.on).map(m=>`<option value="${m.uid}">${name(m)} · 失敗</option><option value="timeout:${m.uid}">${name(m)} · 逾時</option>`).join('')}</select></label>`,'開始模擬',d=>{run(d.has('artifact'),d.has('source'),d.get('fail'));page='runs'});return
 case 'run':historyIndex=id;[service,line,stage]=runs[id].key.split('/');selected=nodes()[0]?.uid;return navigate('runs')
 case 'pin':{
  const a=runs[historyIndex].results[id]
  a.locked=!a.locked;toast(a.locked?'已排除於自動清理之外':'已解除保留');break
 }
 case 'retry':{
  const r=runs[historyIndex];[service,line,stage]=r.key.split('/');selected=nodes()[0]?.uid
  run(r.artifact,r.source,'',r.preview,r.f);toast('已模擬重跑外掛');break
 }
 case 'refs':{
  const links=Object.entries(saved).map(([k,f],i)=>f.groups.flat().some(m=>m.id===id)?button(esc(k),'jump:'+i,'item'):'')
  modal(esc(plugins[id].name)+' · 使用中的流程',links.join(''));return
 }
 case 'jump':
  dialog.close();[service,line,stage]=Object.keys(saved)[id].split('/');page='flow';return switchContext()
 case 'edit':return template(plugins[id]??{...plugins[0],name:'自訂檢查',version:'1.0.0',type:'code'})
 case 'draft':return template(drafts[id],id)
 case 'preview':case 'test':case 'stash':{
  const p=parse();if(!p)return
  if(act==='stash'){
   const i=+dialog.dataset.index
   drafts[i<0?drafts.length:i]=p;dialog.close();break
  }
  $('#preview').innerHTML=`<h3>${act==='test'?'模擬成功 · Exit '+esc(p.success[0]):'表單預覽'}</h3>`+p.parameters.map(r=>`<label>${esc(r.label)}${field(r,r.value,'')}</label>`).join('')
  $('#preview').scrollIntoView();return
 }
 case 'credential':{
  const c=credentialsList[id]??{name:'',host:'',allowed:[]}
  modal('外部憑證引用',`<p>僅輸入示範別名，請勿輸入密碼或 Token。</p><label>憑證名稱<input required name="name" value="${esc(c.name)}"></label><label>核准目的地主機<input required name="host" value="${esc(c.host)}"></label><h3>授權元件</h3>`+plugins.map(p=>`<label class="inline"><input type="checkbox" name="allowed" value="${esc(p.name+'@'+p.version)}" ${c.allowed.includes(p.name+'@'+p.version)?'checked':''}>${esc(p.name)} · ${esc(p.version)}</label>`).join(''),'儲存',d=>{credentialsList[id<0?credentialsList.length:id]={...Object.fromEntries(d),allowed:d.getAll('allowed')}});return
 }
 case 'lock':images[id].locked=!images[id].locked;break
 case 'image':modal('加入映像檔',`<p>只模擬檔名與容量，不讀取或上傳檔案。</p><label>Registry 路徑或映像檔名稱（含版本）<input name="name" required placeholder="registry.example.com/ops/audit:2"></label><label>選擇本機檔案即改用上傳模式<input type="file" name="file" accept=".tar,.gz"></label>`,'加入',d=>{
  const file=d.get('file'),size=file.name?Math.ceil(file.size/1e8)/10:1
  if(images.some(m=>m.name===d.get('name')))return toast('已有相同映像檔'),false
  if(used()>=rules()[6]*.95||used()+size>rules()[6])return toast('容量不足，請先清理'),false
  images.push({name:d.get('name'),size,source:file.name?'上傳':'Registry',age:0})
 });return
 case 'policy':modal('清理政策',Object.entries(policy).map(([k,v])=>`<label>${k}<input type="number" min="1" required name="${k}" value="${v}"></label>`).join(''),'儲存',d=>{for(const [k,v] of d)policy[k]=+v});return
 case 'platform':modal('平台總覽 · 管理員視角',table(['工作區','Runner','已使用'],[[workspaceName,'01',used().toFixed(1)+' GB'],[workspace==='identity'?'交易平台':'身分平台','02','22 GB']]));return
 case 'clean':{
  const list=[...eligible().map(m=>[m.name,m.size]),...expired()]
  modal('清理預覽',`<p>只清理 Husky 副本，排除使用中、鎖定或仍引用的資源。原專案與 Registry 不受影響。</p>`+(list.length?table(['可清理項目','大小'],list.map(([k,v])=>[esc(k),v+' GB'])):'沒有到期項目'),list.length?'模擬釋放 '+list.reduce((a,b)=>a+b[1],0).toFixed(1)+' GB':'',()=>{
   const del=eligible();for(const m of del)images.splice(images.indexOf(m),1)
   buckets=buckets.filter(b=>!expired().includes(b));toast('模擬清理完成')
  });return
 }
 }
 render()
})
function mount(surface,route){
 const nextService=services.find(s=>s.toLowerCase()===route.service)
 const nextStage=stages.includes(route.stage)?route.stage:stage
 const nextLine=lines.includes(route.line)?route.line:line
 const changed=nextService!==service||nextStage!==stage||nextLine!==line
 page=route.page
 service=nextService
 stage=nextStage
 line=nextLine
 if(page==='runs'&&route.runId&&runs.some(r=>r.id===route.runId&&r.key===key()))historyIndex=runs.findIndex(r=>r.id===route.runId)
 if(page==='runs'&&runs[historyIndex]?.key!==key())historyIndex=runs.findIndex(r=>r.key===key())
 surface.append(root)
 if(changed)selected=nodes()[0]?.uid
 render(route)
}
mount.summary=(repo,t)=>{
 const k=[services.find(s=>s.toLowerCase()===repo),lines[0],t].join('/')
 const f=saved[k]
 if(!f)return null
 const latest=runs.find(r=>r.key===k&&!r.preview)
 const groups=f.groups.map(g=>g.filter(n=>n.on).map(name)).filter(g=>g.length)
 return {groups,event:f.event,count:f.groups.flat().filter(n=>n.on).length,status:latest?.status,runId:latest?.id,dirty:JSON.stringify(f)!==JSON.stringify(flows[k])}
}
return mount
}
})()
