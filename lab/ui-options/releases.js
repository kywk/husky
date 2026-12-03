(() => {
  const stages = ['DEV', 'SIT', 'UAT', 'PROD'];
  const names = ['開發環境', '整合測試', '驗收環境', '正式環境'];
  const state = new Map();
  const evidence = new Map();
  const escape = value => String(value).replace(/[&<>"']/g, char => ({'&':'&amp;', '<':'&lt;', '>':'&gt;', '"':'&quot;', "'":'&#39;'}[char]));
  const icon = (paths, size=18) => `<svg aria-hidden="true" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">${paths}</svg>`;
  const branch = icon('<circle cx="7" cy="5" r="2"/><circle cx="7" cy="19" r="2"/><circle cx="17" cy="7" r="2"/><path d="M7 7v10m0-4h4a6 6 0 0 0 6-4"/>');
  const target = icon('<rect x="3" y="4" width="18" height="7" rx="2"/><rect x="3" y="14" width="18" height="7" rx="2"/><path d="M7 7.5h1M7 17.5h1"/>');
  const arrow = icon('<path d="m9 5 7 7-7 7"/>',14);
  const scope = service => window.hsWorkspace() + '/' + service;
  const templates=new Map();
  const kindNames={tracking:'追蹤',deploy:'部署',release:'正式發版'};
  const defaults=()=>({rev:3,lines:[{id:'default',name:'正式發佈線',steps:['LOCAL',...stages].map((id,i)=>({id,name:id,kind:i===0?'tracking':id==='PROD'?'release':'deploy',target:i?id:'',source:i===1?'SIT':i===2?'UAT':''}))}]});
  const saved=service=>state.get(scope(service))||defaults();
  window.huskyLineName=service=>saved(service).lines.find(l=>l.id==='default').name;

  function settings(root,service){
    const workspace=window.hsWorkspace();
    let draft=structuredClone(saved(service)), lineIndex=0, stepIndex=0, pane='flow', message='';
    if(!templates.has(workspace))templates.set(workspace,{versions:[{name:'標準發佈流程',lines:defaults().lines,branches:window.huskyBranchSettings(service)}],defaultVersion:1});
    const catalog=templates.get(workspace);
    let version=catalog.versions.length, pendingBranches;
    const options=(values,current)=>values.map(([v,text])=>`<option value="${escape(v)}" ${v===current?'selected':''}>${escape(text)}</option>`).join('');
    function validate(){
      for(const line of draft.lines){
        if(!line.name.trim())return '請填寫部署線名稱。';
        const edges=new Map();
        for(const step of line.steps){
          if(!step.name.trim())return '請填寫所有階段名稱。';
          if(step.kind==='deploy'&&!step.target)return '部署階段需選擇實體目標。';
          if(step.source && step.kind==='deploy')edges.set(step.target,step.source);
        }
        for(const start of edges.keys()){const seen=new Set();let id=start;while(edges.has(id)){if(seen.has(id))return '組版來源不可形成循環。';seen.add(id);id=edges.get(id)}}
      }
      return '';
    }
    function draw(){
      const line=draft.lines[lineIndex], step=line.steps[stepIndex];
      const used=line.id==='default'&&window.huskyTickets.some(t=>t.service===service&&t.stage===step.id);
      const hasBatch=line.id==='default' && step.id==='UAT'; // 示範看板的 release/20261205 批次
      const blockers=[used && '尚有活動工單',hasBatch && '尚有發版批次',line.steps.length===1 && '部署線須保留一個階段'].filter(Boolean);
      const envOptions=[['','無'],...stages.map(env=>[env,env])];
      const flow=`<div class="sv-actions rl-line-picker"><label>部署線<select data-select="line">${options(draft.lines.map((l,i)=>[String(i),l.name]),String(lineIndex))}</select></label><button type="button" data-do="addLine">新增部署線</button><button type="button" data-do="lineUp" ${lineIndex===0?'disabled':''}>上移</button><button type="button" data-do="lineDown" ${lineIndex===draft.lines.length-1?'disabled':''}>下移</button><button type="button" data-do="lineRemove" ${line.id==='default'?'disabled':''}>移除部署線</button></div>
        <div class="sv-fields"><label>部署線名稱<input name="line" maxlength="48" value="${escape(line.name)}" required></label><label>部署線識別碼<input readonly value="${escape(line.id)}"></label></div>
        <div class="rl-flow" aria-label="晉級順序">${line.steps.map((item,i)=>{
          const binding=item.kind==='tracking'?'僅追蹤工單':item.target?'目標 · '+item.target:'未綁定部署目標';
          return `${i?arrow:''}<button type="button" class="rl-node" data-step="${i}" aria-pressed="${i===stepIndex}"><strong>${escape(item.name)}</strong><small>${escape(binding)}</small></button>`;
        }).join('')}<button type="button" data-do="addStep">＋ 新增階段</button></div>
        <div class="rl-toolbar rl-step-heading"><strong>階段設定 · ${escape(step.id)}</strong><div>${blockers.length?`<small id="rl-delete-reason">${blockers.join('、')}</small>`:''}<button type="button" data-do="remove" ${blockers.length?'disabled aria-describedby="rl-delete-reason"':''}>刪除階段</button></div></div><div class="sv-fields">
        <label>階段名稱<input name="stepName" value="${escape(step.name)}" required></label><label>階段用途<select name="kind" ${(line.id==='default'&&['LOCAL',...stages].includes(step.id))||used?'disabled':''}>${options(Object.entries(kindNames),step.kind)}</select></label>
        ${step.kind==='tracking'?'':`<label>實體部署目標<select name="target">${options(envOptions,step.target)}</select></label>`}
        ${step.kind==='deploy'?`<label>組版來源<select name="source">${options([['','基底分支'],...stages.filter(e=>e!==step.target).map(e=>[e,e+' 最近成功版本'])],step.source)}</select></label>`:''}</div>
        <div class="sv-actions"><button type="button" data-do="earlier" ${stepIndex===0?'disabled':''}>階段提前</button><button type="button" data-do="later" ${stepIndex===line.steps.length-1?'disabled':''}>階段延後</button></div>`;
      const targets=`<div class="rl-stages">${stages.map((env,i)=>`<div class="rl-stage"><b>${env}<small>${names[i]}</small></b><span>${draft.lines.flatMap(l=>l.steps.filter(s=>s.target===env).map(s=>escape(l.name)+' / '+escape(s.name))).join('、')||'尚無階段綁定'}</span><button type="button" data-env="${env}">設定部署目標</button></div>`).join('')}</div>`;
      const template=catalog.versions[version-1];
      const library=`<div class="sv-fields"><label>工作區樣板版本<select data-select="version">${options(catalog.versions.map((v,i)=>[String(i+1),v.name+' · v'+(i+1)+(catalog.defaultVersion===i+1?'（接入預設）':'')]),String(version))}</select></label><label>新版本名稱<input name="templateName" value="${escape(template.name)}" maxlength="48"></label></div><div class="rl-stages">${template.lines.map(l=>`<p><b>${escape(l.name)}</b>　${l.steps.map(s=>escape(s.name)).join(' → ')}</p>`).join('')}</div><details class="sv-advanced"><summary>樣板分支規則與排程</summary><dl><dt>基底分支</dt><dd>${escape(template.branches.base)}</dd><dt>工單分支</dt><dd>${escape(template.branches.branches)}</dd><dt>單號擷取</dt><dd>${escape(template.branches.pattern)}</dd><dt>巡檢／收集／最長</dt><dd>${[template.branches.scan,template.branches.delay,template.branches.max].map(escape).join(' / ')} 秒</dd></dl></details><div class="sv-actions"><button type="button" data-do="version">將目前草稿存為新版本</button><button type="button" data-do="default">設為接入預設</button><button type="button" data-do="apply" ${window.huskyTickets.some(t=>t.service===service)?'disabled':''}>套用至看板草稿</button></div><p class="rl-note">${window.huskyTickets.some(t=>t.service===service)?'此看板有活動工單，須先清空指派才可套用樣板。':'套用後可檢查草稿，再儲存看板設定。'}</p>`;
      root.innerHTML=`<section class="rl-page"><form class="rl-sheet rl-config"><div class="rl-toolbar"><strong>${branch} 發佈線配置</strong><span class="rl-code">修訂 #${draft.rev}</span></div><nav class="rl-section" aria-label="配置範圍">${Object.entries({flow:'部署流程',targets:'實體目標',templates:'工作區樣板'}).map(([k,v])=>`<button type="button" data-pane="${k}" aria-pressed="${pane===k}">${k==='flow'?branch:k==='targets'?target:icon('<path d="m3 8 9-5 9 5-9 5-9-5Zm0 5 9 5 9-5M3 17l9 5 9-5"/>')} ${v}</button>`).join('')}</nav>${pane==='flow'?flow:pane==='targets'?targets:library}<footer><output role="status">${escape(message)}</output><button type="button" data-do="reset">捨棄草稿</button><button class="rl-primary">儲存設定</button></footer></form></section>`;
      const form=root.querySelector('form');
      form.oninput=e=>{const {name,value}=e.target;if(name==='line')line.name=value;if(name==='stepName'){step.name=value;form.querySelector('[data-step="'+stepIndex+'"] strong').textContent=value}if(['kind','target','source'].includes(name))step[name]=value};
      form.onchange=e=>{const el=e.target;if(el.dataset.select==='line'){lineIndex=+el.value;stepIndex=0;draw()}if(el.dataset.select==='version'){version=+el.value;draw()}if(el.name==='kind'||el.name==='target'){if(step.kind!=='deploy'||step.source===step.target)step.source='';if(step.kind==='tracking')step.target='';draw()}};
      form.onclick=e=>{
        const b=e.target.closest('button[type=button]');if(!b)return;
        message='';
        if(b.dataset.env){window.openHuskyEnvironment(service,b.dataset.env);return}
        if(b.dataset.pane)pane=b.dataset.pane;
        if(b.dataset.step!==undefined)stepIndex=+b.dataset.step;
        const action=b.dataset.do;
        if(action==='addLine'){lineIndex=draft.lines.length;stepIndex=0;draft.lines.push({id:'line-'+Date.now(),name:'新部署線',steps:[{id:'local',name:'LOCAL',kind:'tracking',target:'',source:''}]})}
        if(action==='lineUp'||action==='lineDown'){const dest=lineIndex+(action==='lineUp'?-1:1);draft.lines.splice(dest,0,draft.lines.splice(lineIndex,1)[0]);lineIndex=dest}
        if(action==='lineRemove'){draft.lines.splice(lineIndex,1);lineIndex=stepIndex=0}
        if(action==='addStep'){stepIndex=line.steps.length;line.steps.push({id:'stage-'+Date.now(),name:'新階段',kind:'tracking',target:'',source:''})}
        if(action==='remove'&&!blockers.length){message='已從草稿移除 '+step.name;line.steps.splice(stepIndex,1);stepIndex=Math.max(0,stepIndex-1)}
        if(action==='earlier'||action==='later'){const dest=stepIndex+(action==='earlier'?-1:1);line.steps.splice(dest,0,line.steps.splice(stepIndex,1)[0]);stepIndex=dest}
        if(action==='reset'){draft=structuredClone(saved(service));pendingBranches=undefined;lineIndex=stepIndex=0;message='已還原草稿'}
        if(action==='version'){message=validate();if(!message){catalog.versions.push({name:form.elements.templateName.value.trim()||template.name,lines:structuredClone(draft.lines),branches:window.huskyBranchSettings(service)});version=catalog.versions.length;message='已建立樣板 v'+version}}
        if(action==='default'){catalog.defaultVersion=version;message='已更新工作區接入預設'}
        if(action==='apply'){draft.lines=structuredClone(template.lines);pendingBranches=template.branches;lineIndex=stepIndex=0;pane='flow';message='已載入樣板草稿'}
        draw();
      };
      form.onsubmit=e=>{e.preventDefault();message=validate();if(!message){draft.rev++;if(pendingBranches)window.setHuskyBranchSettings(service,pendingBranches);pendingBranches=undefined;state.set(scope(service),structuredClone(draft));message='已儲存至本次預覽'}draw()};
    }
    draw();
  }
  window.huskyEnvironment = service => {
    if (evidence.has(scope(service))) return evidence.get(scope(service));
    const tickets = (window.huskyTickets || []).filter(t => t.service === service);
    const serial = {cms:400,staff:300,crm:200}[service] || 100;
    const rows = stages.map((env,i) => ({
      env, version:`v2.${i===3?7:8}.${[4,3,1,9][i]}`, run:serial+[28,26,24,18][i],
      sha:['42b6ed8','6a3982d','bb4092f','cf15a7a'][i],time:['14:32','13:56','11:20','09:05'][i],
      tickets:tickets.filter(t => t.deployed.includes(env)).map(({key,id,title})=>({key,id,title})),status:'部署成功'
    }));
    if(tickets.length) evidence.set(scope(service),rows);
    return rows;
  };

  function releases(root, service, env = '') {
    const rows = window.huskyEnvironment(service);
    root.innerHTML = `<section class="rl-page">
      <div class="rl-sheet"><div class="rl-toolbar"><strong>${target} 現行部署</strong><select aria-label="篩選環境"><option value="">所有環境</option>${stages.map(e=>`<option>${e}</option>`).join('')}</select></div><div class="rl-records"></div></div></section>`;
    const list = root.querySelector('.rl-records');
    function filter(env) {
      list.innerHTML = rows.filter(r=>!env || env===r.env).map(r=>`<details class="rl-record" ${env?'open':''}><summary><b>${r.env}<small>${names[stages.indexOf(r.env)]}</small></b><span class="rl-version">${escape(r.version)}<small>Run #${r.run}</small></span><span class="rl-status"><i></i>${escape(r.status)}</span><span class="rl-count">${r.tickets.length} 張工單</span>${arrow}</summary><div class="rl-detail"><div class="rl-metadata">12/03 ${r.time} 部署成功 <button type="button" data-target="${r.env}">環境設定</button> <code>${r.sha}</code></div>${r.tickets.map(t=>`<button type="button" class="rl-ticket" data-ticket="${escape(t.key)}"><code>${escape(t.id)}</code><span>${escape(t.title)}</span></button>`).join('') || '<p>此版本未納入工單。</p>'}</div></details>`).join('');
    }
    list.onclick = event => {
      const button=event.target.closest('[data-target]');if(button){window.openHuskyEnvironment(service,button.dataset.target);return}
      const ticket = event.target.closest('[data-ticket]');
      if (ticket) window.openHuskyTicket(ticket.dataset.ticket);
    };
    root.querySelector('select').value=env;
    filter(env);
    root.querySelector('select').onchange = event=>filter(event.target.value);
  }

  window.renderRelease = (root,ctx) => ctx.page==='settings' ? settings(root,ctx.service) : releases(root,ctx.service,ctx.env);
})();
