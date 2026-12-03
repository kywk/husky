(() => {
  const settings = new Map();
  const targets = new Map();
  window.huskyTarget = (service, stage) => {
    const id = JSON.stringify([window.hsWorkspace?.() || 'default',service,stage]);
    if(!targets.has(id)) targets.set(id,{environment:stage.toLowerCase(),successBranch:({PROD:'main',UAT:'husky/release/{batch}'})[stage] || 'husky/'+stage.toLowerCase()});
    return targets.get(id);
  };
  const events = ['合併失敗','部署失敗','部署成功'];
  const names = {LOCAL:'本機開發',DEV:'開發環境',SIT:'整合測試',UAT:'使用者驗收',PROD:'正式環境'};
  const escape = value => String(value).replace(/[&<>"']/g, char => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[char]));
  const controls = '<svg aria-hidden="true" width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round"><path d="M3 6h18M3 12h18M3 18h18M8 3v6M16 9v6M9 15v6"/></svg>';
  window.huskyEnvButton = stage => '<button type="button" class="he-open" data-env-config="'+stage+'" aria-label="'+stage+' 環境設定" title="'+stage+' 環境設定">'+controls+'</button>';

  function panelIcon(path) {
    return '<svg aria-hidden="true" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="'+path+'"/></svg>';
  }
  function hookRow(hook) {
    return `<fieldset class="he-hook"><legend>通知端點</legend><div class="he-fields"><label>名稱<input name="hookName" value="${escape(hook.name)}" required></label><label>Webhook URL<input name="url" type="url" pattern="https?://.+" placeholder="https://…" value="${escape(hook.url)}" required></label></div><div class="he-events">${events.map(event=>`<label><input type="checkbox" name="event" value="${event}" ${hook.events.includes(event)?'checked':''}>${event}</label>`).join('')}<button type="button" class="he-remove">移除</button></div></fieldset>`;
  }

  window.openHuskyEnvironment = (service,stage) => {
    const ws = window.hsWorkspace?.() || 'default';
    const key = JSON.stringify([ws,service,stage]);
    const local = stage === 'LOCAL';
    const target = window.huskyTarget(service,stage);
    const config = settings.get(key) || {name:names[stage],target:stage.toLowerCase(),
      trigger: stage==='PROD'?'發版核准':'組版成功', job:'deploy-'+stage.toLowerCase(), output:'dist/release-manifest.json',
      hooks: local?[]:[{name:'團隊通知',url:'https://hooks.example.test/releases',events:['部署失敗']}]};
    const snapshot = window.huskyEnvironment(service).find(row=>row.env===stage);
    const dialog = document.createElement('dialog');
    dialog.className='he-dialog';
    dialog.setAttribute('aria-labelledby','he-heading');
    dialog.innerHTML=`<header><div><span>${escape(service)} ／ ${escape(stage)}</span><h2 id="he-heading">環境設定</h2></div><button class="he-close" aria-label="關閉環境設定">×</button></header>
      <div class="he-tabs" role="group" aria-label="環境設定分頁"><button type="button" data-panel="config">${controls}環境與 CI/CD</button><button type="button" data-panel="assets">${panelIcon('M12 3v12m-5-5 5 5 5-5M4 16v5h16v-5')}產物下載</button><button type="button" data-panel="hooks">${panelIcon('M7 12h5m0 0 5-6m-5 6 5 6M3 10h4v4H3zM17 4h4v4h-4zM17 16h4v4h-4z')}外部 Webhook</button></div>
      <form><section data-content="config"><div class="he-fields"><label>環境顯示名稱<input name="name" value="${escape(config.name)}" required></label>${local?'':`<label>GitLab 環境<input name="target" value="${escape(target.environment)}" required></label><label>成功部署分支<input name="successBranch" value="${escape(target.successBranch)}" ${stage==='PROD'?'readonly':''}></label>`}</div>
      ${local?'<p>LOCAL 用來追蹤工單分支，異動不會觸發部署。</p>':`<h3>Pipeline 觸發</h3><div class="he-fields"><label>觸發時機<select name="trigger">${(stage==='PROD'?['發版核准']:['組版成功','手動派送已驗證產物']).map(v=>`<option ${config.trigger===v?'selected':''}>${v}</option>`).join('')}</select></label><label>部署 Job<input name="job" value="${escape(config.job)}" required></label></div>
      <h3>產物回傳</h3><label>CI Job 要上傳至 Husky 的檔案<input name="output" value="${escape(config.output)}" placeholder="dist/release-manifest.json" required></label><p>Job 完成後，由 CI 將指定檔案連同 Pipeline ID 與 commit SHA 上傳。Husky 按環境與版本保留下載紀錄。</p>`}</section>
      <section data-content="assets" hidden>${snapshot?`<h3>${escape(snapshot.version)} 的產物</h3><p>示範 CI 回傳紀錄 · Run #${snapshot.run} · SHA ${snapshot.sha}</p><div class="he-file"><div><strong>release-manifest.json</strong><small>發佈清單 · ${snapshot.time} 已收件</small></div><a download="release-manifest.json">下載</a></div>`:'<p>此階段沒有 Pipeline 產物。</p>'}</section>
      <section data-content="hooks" hidden><p>符合任一勾選事件時，向該端點傳送通知。</p><div class="he-hooks">${config.hooks.map(hookRow).join('')}</div><button type="button" class="he-add">新增 Webhook</button></section>
      <footer><output role="status"></output><button type="submit" class="he-save">儲存環境設定</button></footer></form>`;
    document.body.append(dialog);
    const form=dialog.querySelector('form');
    form.noValidate=true;
    function selectPanel(id){
      dialog.querySelectorAll('[data-content]').forEach(el=>el.hidden=el.dataset.content!==id);
      dialog.querySelectorAll('[data-panel]').forEach(el=>el.setAttribute('aria-pressed',String(el.dataset.panel===id)));
    }
    selectPanel('config');
    dialog.querySelector('.he-tabs').onclick=e=>{if(e.target.dataset.panel)selectPanel(e.target.dataset.panel)};
    dialog.querySelector('.he-close').onclick=()=>dialog.close();
    dialog.querySelector('.he-add').onclick=()=>{
      dialog.querySelector('.he-hooks').insertAdjacentHTML('beforeend',hookRow({name:'',url:'',events:['部署成功']}));
      dialog.querySelector('.he-hook:last-child input').focus();
    };
    dialog.querySelector('.he-hooks').onclick=e=>{if(e.target.closest('.he-remove'))e.target.closest('fieldset').remove()};
    form.onsubmit=e=>{
      e.preventDefault();
      const hookRows=[...form.querySelectorAll('.he-hook')];
      for(const row of hookRows){
        const url=row.querySelector('[name=url]');
        url.setCustomValidity(row.querySelector('[name=event]:checked')?'':'請選擇至少一個通知條件。');
      }
      const invalid=form.querySelector(':invalid:not(fieldset)');
      if(invalid){selectPanel(invalid.closest('[data-content]').dataset.content);invalid.reportValidity();return}
      const fields = new FormData(form);
      const saved = {...config};
      for(const field of ['name','target','trigger','job','output'])if(fields.has(field))saved[field]=fields.get(field);
      saved.hooks=hookRows.map(row=>({name:row.querySelector('[name=hookName]').value,url:row.querySelector('[name=url]').value,
        events:[...row.querySelectorAll('[name=event]:checked')].map(input=>input.value)}));
      if(!local){target.environment=saved.target;target.successBranch=fields.get('successBranch')}
      settings.set(key,saved);
      const caption=document.querySelector('.hb-col[data-stage="'+stage+'"] .hb-caption');
      if(caption)caption.textContent=stage==='UAT'?saved.name+' · release/20261205':saved.name;
      form.querySelector('output').textContent='已儲存本次預覽的設定';
    };
    let blob;
    if(snapshot){
      const file = {workspace:ws,service,environment:stage,version:snapshot.version,run:snapshot.run,sha:snapshot.sha,tickets:snapshot.tickets.map(t=>t.id)};
      blob=URL.createObjectURL(new Blob([JSON.stringify(file,null,2)],{type:'application/json'}));
      dialog.querySelector('[download]').href=blob;
    }
    dialog.onclose=()=>{if(blob)URL.revokeObjectURL(blob);dialog.remove()};
    dialog.showModal();
  };
  window.huskyEnvCaption=(service,stage)=>{
    const ws=window.hsWorkspace?.()||'default';
    const name=settings.get(JSON.stringify([ws,service,stage]))?.name||names[stage];
    return escape(stage==='UAT'?name+' · release/20261205':name);
  };
})();
