(() => {
  const tabs = {board:'看板',releases:'環境部署',runs:'組版紀錄',archives:'發版封存',flow:'流程編輯器',pluginRuns:'執行紀錄',connection:'接入設定'};
  const scoped = service => window.hsWorkspace() + '/' + service;
  const paths = {flow:'M3 3h7v6H3z M14 15h7v6h-7z M6 9v9h8 M14 5h7 M17.5 2v6',pluginRuns:'M4 3h16v18H4z M8 8h8 M8 12h8 M8 16h5',board:'M3 4h18v16H3z M9 4v16 M15 4v16',releases:'M3 4h18v7H3z M3 14h18v6H3z M7 7h2 M7 17h2',runs:'M3 11a9 9 0 1 1 2 7 M3 4v7h7 M12 7v6l4 2',archives:'M3 4h18v5H3z M5 9v11h14V9 M9 13h6',connection:'M5 7h14 M5 17h14 M9 4v6 M15 14v6'};
  const tabIcon = id => '<svg aria-hidden="true" viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="'+paths[id]+'"/></svg>';
  const gitlab = new Map();
  const preferences = new Map();
  const hideEmpty = new Set();
  const escape = value => String(value).replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));

  function board(root, service) {
    root.innerHTML = '<div class="sv-tools"><strong></strong><label><input type="checkbox">只看有工單</label><select aria-label="前往欄位"><option value="">前往欄位</option></select></div><div class="sv-lanes"></div>';
    root.querySelector('strong').textContent=window.huskyLineName(service);
    const lanes=root.querySelector('.sv-lanes');
    window.renderBoard(lanes,{service,variant:'flow'});
    const toggle=root.querySelector('input');
    toggle.checked=hideEmpty.has(scoped(service));
    lanes.classList.toggle('sv-occupied',toggle.checked);
    toggle.onchange=()=>{
      if(toggle.checked) hideEmpty.add(scoped(service)); else hideEmpty.delete(scoped(service));
      lanes.classList.toggle('sv-occupied',toggle.checked);
    };
    const jump=root.querySelector('select');
    lanes.querySelectorAll('.hb-col').forEach(col=>jump.add(new Option(col.dataset.stage,col.dataset.stage)));
    jump.onchange=()=>{
      if(!jump.value)return;
      const col=lanes.querySelector('[data-stage="'+jump.value+'"]');
      if(!col.querySelector('.hb-card')){toggle.checked=false;toggle.onchange()}
      col.tabIndex=-1;
      col.focus({preventScroll:true});
      col.scrollIntoView({block:'nearest',inline:'center'});
      jump.value='';
    };
  }

  function history(root,service,isArchive){
    const snapshots=window.huskyEnvironment(service);
    const records=isArchive?snapshots.filter(r=>r.env==='PROD'):snapshots;
    const failed=window.huskyTickets.find(t=>t.service===service && t.conflict);
    function items(tickets){
      return tickets.map(t=>'<button type="button" class="rl-ticket" data-key="'+escape(t.key)+'"><code>'+escape(t.id)+'</code> '+escape(t.title)+'</button>').join('');
    }
    const conflictRow=(!isArchive && failed)?'<details class="sv-record"><summary><b>Run #'+(snapshots[0].run+1)+'</b><span>'+failed.stage+'</span><em>合併衝突</em><time>12/03 14:41</time></summary><div><p>組版已中斷，環境保留最近成功部署的版本。</p>'+items([failed])+'</div></details>':'';
    root.innerHTML='<section class="rl-page"><div class="rl-sheet"><div class="rl-toolbar"><strong>'+tabs[isArchive?'archives':'runs']+'</strong><small>'+(records.length+(conflictRow?1:0))+' 筆紀錄</small></div>'+conflictRow+records.map(r=>
      '<details class="sv-record"><summary><b>'+(isArchive?r.version:'Run #'+r.run)+'</b><span>'+r.env+'</span><span class="rl-status">'+(isArchive?'已封存':'部署成功')+'</span><time>12/03 '+r.time+'</time></summary><div><p>'+r.version+' · '+r.sha+' · '+r.tickets.length+' 張工單</p>'+items(r.tickets)+'</div></details>').join('')+'</div></section>';
    root.onclick=e=>{const btn=e.target.closest('[data-key]');if(btn)window.openHuskyTicket(btn.dataset.key)};
  }

  const branchDefaults={base:'main',pattern:'([A-Z][A-Z0-9]*-[0-9]+)',branches:'ticket/*',scan:300,delay:10,max:60};
  window.huskyBranchSettings=service=>({...branchDefaults,...preferences.get(scoped(service))});
  window.setHuskyBranchSettings=(service,values)=>preferences.set(scoped(service),{...values});
  function connection(root,service){
    const repo=window.huskyServices.find(s=>s.id===service);
    const config=window.huskyBranchSettings(service);
    const snapshots=window.huskyEnvironment(service);
    root.innerHTML=`<section class="rl-page"><form class="rl-sheet sv-form"><div class="rl-toolbar"><strong>分支與排程</strong><code>${escape(repo.repo)}</code></div>
      <div class="sv-fields"><label>基底分支<input name="base" required></label><label>工單編號擷取規則<input name="pattern" required></label>
      <label>工單分支比對樣式（每行一條）<textarea name="branches" required rows="2"></textarea></label></div>
      <div class="sv-fields"><label>分支巡檢間隔（秒）<input name="scan" type="number" min="1" required></label><label>異動收集間隔（秒）<input name="delay" type="number" min="1" required></label><label>最長收集時間（秒）<input name="max" type="number" min="1" required></label></div>
      <footer><output role="status"></output><button class="rl-primary">儲存設定</button></footer></form>
      <details class="sv-advanced"><summary>GitLab 連線與入站 Webhook</summary><dl><dt>GitLab 實例</dt><dd>${escape(gitlab.get(window.hsWorkspace())?.baseUrl || 'https://gitlab.example.com')}</dd><dt>Project ID</dt><dd>${101+window.huskyServices.indexOf(repo)}</dd><dt>Webhook 路徑</dt><dd><code>/api/v1/hooks/gitlab/${escape(scoped(service).replace('/','-'))}</code></dd></dl></details>
      <details class="sv-advanced"><summary>核對環境部署</summary><p>以示範部署紀錄核對各環境的版本與產物。</p>${snapshots.filter(r=>r.env!=='PROD').map(r=>'<button type="button" data-verify="'+r.env+'">核對 '+r.env+'</button>').join(' ')}<p role="status"></p></details></section>`;
    root.querySelectorAll('[data-verify]').forEach(button=>button.onclick=()=>{const r=snapshots.find(row=>row.env===button.dataset.verify);button.parentNode.querySelector('[role=status]').textContent=r.env+' · '+r.version+' · Run #'+r.run+' · 已核對';});
    const form=root.querySelector('form'),status=form.querySelector('output');
    Object.entries(config).forEach(([k,v])=>form.elements.namedItem(k).value=v);
    form.onsubmit=e=>{
      e.preventDefault();
      const values=Object.fromEntries(new FormData(form));
      try {new RegExp(values.pattern)} catch {status.textContent='請輸入有效的正規表示式。';return}
      if(+values.max<+values.delay){status.textContent='最長等待秒數須大於或等於組版等待秒數。';return}
      preferences.set(scoped(service),values);
      status.textContent='已儲存本次預覽的設定';
    };
  }

  window.renderWorkspaceGitLab=root=>{
    const workspace=window.hsWorkspace();
    const config=gitlab.get(workspace)||{baseUrl:'https://gitlab.example.com',group:'platform',auth:'environment',credential:'env:GITLAB_ACCESS_TOKEN',webhook:'env:GITLAB_WEBHOOK_SECRET',subgroups:true,tls:false};
    root.innerHTML=`<form class="rl-page rl-sheet sv-form"><div class="rl-toolbar"><strong>實例與專案範圍</strong></div><div class="sv-fields">
      <label>GitLab 實例網址<input required type="url" name="baseUrl"></label><label>GitLab 群組<input name="group"></label>
      <label><span><input type="checkbox" name="subgroups"> 包含子群組</span></label><label><span><input type="checkbox" name="tls"> 忽略 TLS 憑證驗證</span></label>
      </div><div class="rl-toolbar"><strong>身分驗證</strong></div><div class="sv-fields"><label>驗證方式<select name="auth"><option value="none">公開專案</option><option value="environment">伺服器權杖參照</option><option value="token">GitLab Access Token</option></select></label>
      <label data-ref>權杖參照<input name="credential" pattern="env:[A-Za-z_][A-Za-z0-9_]*"></label><label data-token>示範權杖<input type="password" value="sampleOnly" readonly></label>
      <label>入站 Webhook 驗證參照<input name="webhook" pattern="env:[A-Za-z_][A-Za-z0-9_]*"></label></div><footer><output role="status"></output><button class="rl-primary">儲存工作區連線</button></footer></form>`;
    const form=root.querySelector('form'), fields=form.elements;
    Object.entries(config).forEach(([key,value])=>{const input=fields.namedItem(key);if(input.type==='checkbox')input.checked=value;else input.value=value});
    const sync=()=>{const ref=fields.auth.value==='environment';root.querySelector('[data-ref]').hidden=!ref;fields.credential.disabled=!ref;fields.credential.required=ref;root.querySelector('[data-token]').hidden=fields.auth.value!=='token';fields.subgroups.disabled=!fields.group.value.trim();fields.tls.disabled=!fields.baseUrl.value.startsWith('https://')};
    form.oninput=sync;sync();
    form.onsubmit=e=>{e.preventDefault();const values=Object.fromEntries(new FormData(form));gitlab.set(workspace,{...config,...values,subgroups:!fields.subgroups.disabled&&fields.subgroups.checked,tls:!fields.tls.disabled&&fields.tls.checked});form.querySelector('output').textContent='已儲存本次預覽的工作區連線'};
  };

  window.renderService=(root,{service,tab='board',env='',onTab,onPlugin})=>{
    root.innerHTML='<nav class="sv-tabs" aria-label="服務看板功能">'+Object.entries(tabs).map(([id,label])=>'<button type="button" data-sv-tab="'+id+'" '+(tab===id?'aria-current="page"':'')+'>'+tabIcon(id)+label+'</button>').join('')+'</nav><div class="sv-surface"></div>';
    root.querySelector('.sv-tabs').onclick=e=>{const btn=e.target.closest('button');if(btn)onTab(btn.dataset.svTab)};
    const content=root.querySelector('.sv-surface');
    if(tab==='flow'||tab==='pluginRuns')onPlugin(content);
    else if(tab==='releases')window.renderRelease(content,{service,page:tab,env});
    else if(tab==='runs'||tab==='archives')history(content,service,tab==='archives');
    else if(tab==='connection')connection(content,service);
    else board(content,service);
  };
})();
