(() => {
  const app = document.getElementById('app');
  const services = window.huskyServices;
  const projects = {commerce: '交易平台', identity: '身分平台'};
  const state = {page: 'home', project: window.hsWorkspace(), service: services[0].id, tab: 'board', env: ''};
  const plugins = window.huskyPlugins;
  const editors = new Map();
  const serviceTabs={flow:'flow',runs:'pluginRuns'};
  const params = new URLSearchParams(location.search);
  if (params.get('page')==='board') {
    state.page='service';
    if(services.some(s=>s.id===params.get('service')))state.service=params.get('service');
  }
  if (Object.hasOwn(plugins.pages, params.get('page'))) {
    state.page = params.get('page');
    if (services.some(s=>s.id===params.get('service'))) state.service=params.get('service');
    state.stage=params.get('stage');
    state.line=params.get('line');
  }
  let compact=false;
  try { compact=localStorage.getItem('husky-compact')==='1'; } catch {}
  const paths = {
    fold:'M3 4h18v16H3z M9 4v16 M16 9l-3 3 3 3',
    ...plugins.paths,
    home: 'M3 11l9-8 9 8v10h-6v-7H9v7H3z',
    project: 'M3 7V5a1 1 0 0 1 1-1h5l2 2h9a1 1 0 0 1 1 1v11a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V7Z',
    service: 'm4 7 8-4 8 4v10l-8 4-8-4z M4 7l8 4 8-4 M12 11v10',
    menu: 'M3 6h18 M3 12h18 M3 18h18 M8 4v4 M16 10v4 M10 16v4',
    logout: 'M10 4H4v16h6 M10 12h11 M17 8l4 4-4 4',
    branch: 'M6 6v12 M6 14c7 0 11-2 11-8 M4 4h4v3H4z M15 3h4v3h-4z M4 17h4v4H4z',
    more: 'm8 14 4-4 4 4'
  };
  function icon(name) {
    return '<svg aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="'+paths[name]+'"/></svg>';
  }

  function record(replace=false) {
    const url = new URL(location.href);
    url.search = '';
    url.hash = '';
    if (Object.hasOwn(plugins.pages,state.page)) {
      for (const key of ['page','service','stage','line']) url.searchParams.set(key,state[key]);
    }
    history[replace?'replaceState':'pushState']({...state},'',url.protocol==='file:'?undefined:url);
  }
  function go(update) {
    if (Object.keys(update).every(k=>state[k]===update[k])) {
      app.querySelector('#hs-menu:popover-open')?.hidePopover();
      window.scrollTo(0,0);
      return;
    }
    Object.assign(state, update);
    draw();
    record();
    window.scrollTo(0, 0);
    app.querySelector('main')?.focus({preventScroll: true});
  }
  function openService(service, tab='board', env='') {
    go({page:'service', service, tab, env});
  }
  function link(type, id, name) {
    const active = type==='service' ? (state.page==='service'||Object.hasOwn(serviceTabs,state.page)) && state.service===id : state.page===type;
    const glyph=type==='service'?'<span class="hs-initial" aria-hidden="true">'+name+'</span>':'';
    return '<button title="'+name+'" aria-label="'+name+'" class="hs-link"  data-view="'+type+'" data-id="'+id+'"'+(active?' aria-current="page"':'')+'>'+icon(type)+glyph+'<span class="hs-text">'+name+'</span></button>';
  }
  function draw() {
    const {page, project, service, tab, env} = state;
    if (page==='login') {
      document.title='登入 · Husky';
      window.renderLogin(app, () => go({page:'home'}));
      return;
    }
    const current = services.find(item => item.id===service);
    const isPlugin=Object.hasOwn(plugins.pages,page);
    const servicePage=page==='service'||Object.hasOwn(serviceTabs,page);
    const title = servicePage?current.name:{...plugins.pages,home:'環境總覽', project:'跨服務開發進度', gitlab:'工作區 GitLab', service:current.name, settings:'發佈線設定'}[page];
    document.title=title+' · Husky';
    const projectLinks=link('home','home','工作區首頁')+link('project',project,'跨服務開發進度');
    const serviceLinks=services.map(s=>link('service',s.id,s.name)).join('');
    const workspaceButtons=Object.entries(projects).map(([id,name])=>
      `<button type="button" data-workspace="${id}" aria-pressed="${id===project}"><span>${name}</span>${id===project?'<span aria-hidden="true">✓</span>':''}</button>`
    ).join('');
    const serviceOptions=services.map(s=>'<option value="'+s.id+'">'+s.name+'</option>').join('');
    const pluginLinks=Object.entries(plugins.pages).filter(([id])=>!Object.hasOwn(serviceTabs,id)).map(([id,name])=>link(id,id,name)).join('');
    const filter=isPlugin?`<div class="hp-context"><small>模擬資料 · 重新整理重設</small></div>`:
      page==='settings'?'<label>服務<select id="line-service">'+serviceOptions+'</select></label>':'';
    app.innerHTML=`
      <div class="hs${compact?' hs-compact':''}">
        <a class="hs-skip" href="#main">跳至主要內容</a>
        <aside class="hs-side">
          <button class="hs-brand" aria-label="Husky 首頁"><img src="assets/mark.svg" alt=""><span class="hs-text">Husky</span></button>
          <button class="hs-fold" aria-controls="hs-nav">${icon('fold')}</button>
          <nav id="hs-nav" aria-label="工作區導覽">
            <h2>團隊工作區</h2>${projectLinks}
            <h2>服務看板</h2>${serviceLinks}
            <h2>工作區外掛</h2>${pluginLinks}
          </nav>
        </aside>
        <div class="hs-utility-wrap">
          <button class="hs-utility" aria-label="功能選單" title="功能選單" type="button" popovertarget="hs-menu">${icon('menu')}<span class="hs-text">功能選單</span>${icon('more')}</button>
          <div id="hs-menu" popover aria-label="功能選單">
            <div class="hs-workspaces" role="group" aria-label="切換工作區"><small>切換工作區</small>${workspaceButtons}</div>
            <button data-action="gitlab">${icon('service')}工作區 GitLab</button>
            <button data-action="settings">${icon('branch')}發佈線設定</button>
            <button data-action="plugins">${icon('library')}外掛元件庫</button>
            <button data-action="logout">${icon('logout')}登出</button>
          </div>
        </div>
        <div class="hs-body">
          <header class="hs-top">
            <div class="hs-title"><span>${projects[project]}工作區</span><i aria-hidden="true">/</i><h1>${title}</h1>${servicePage?'<code>'+current.repo+'</code>':''}</div>
            ${filter}
          </header>
          <main id="main" class="hs-main${isPlugin&&!servicePage?' hp-main':''}" tabindex="-1" aria-label="${title}"><div id="surface"></div></main>
        </div>
      </div>`;
    const root = document.getElementById('surface');
    if (servicePage) {
      window.renderService(root,{
        service,tab:serviceTabs[page]||tab,env,
        onTab:next=>{
          const destination=Object.keys(serviceTabs).find(k=>serviceTabs[k]===next);
          if(destination)go({page:destination,runId:null});
          else openService(service,next);
        },
        onPlugin:content=>editorFor(project)(content,state)
      });
    } else if(isPlugin) editorFor(project)(root,state);
    if (page==='home' || page==='project') window.renderMatrix(root,{page,project,onService:openService});
    if (page==='gitlab') window.renderWorkspaceGitLab(root);
    if (page==='settings') window.renderRelease(root,{page,service});
    const fold=app.querySelector('.hs-fold');
    function syncFold(){
      app.querySelector('.hs').classList.toggle('hs-compact',compact);
      fold.title=compact?'展開側欄':'收合側欄';
      fold.setAttribute('aria-label',fold.title);
      fold.setAttribute('aria-expanded',String(!compact));
    }
    syncFold();
    fold.onclick=()=>{
      compact=!compact;
      syncFold();
      try { localStorage.setItem('husky-compact',compact?'1':'0'); } catch {}
    };
    const nav=app.querySelector('.hs-side nav');
    const active=nav.querySelector('[aria-current="page"]');
    if (active) {
      const box=active.getBoundingClientRect();
      const bounds=nav.getBoundingClientRect();
      if (box.bottom>bounds.bottom) nav.scrollTop+=box.bottom-bounds.bottom;
      if (box.right>bounds.right) nav.scrollLeft+=box.right-bounds.right;
    }
    app.querySelector('.hs-brand').onclick=()=>go({page:'home'});
    for(const button of app.querySelectorAll('.hs-link')){
      button.onclick=()=>button.dataset.view==='service'?openService(button.dataset.id):go({page:button.dataset.view});
    }
    const select=app.querySelector('.hs-top select');
    if(select){
      select.value=service;
      select.onchange=()=>go({service:select.value});
    }
    for(const button of app.querySelectorAll('[data-workspace]')){
      button.onclick=()=>{
        window.activateHuskyWorkspace(button.dataset.workspace);
        go({page:'home',project:button.dataset.workspace,service:services[0].id,tab:'board',env:'',stage:null,line:null});
      };
    }
    app.querySelector('[data-action="gitlab"]').onclick=()=>go({page:'gitlab'});
    app.querySelector('[data-action="settings"]').onclick=()=>go({page:'settings'});
    app.querySelector('[data-action="plugins"]').onclick=()=>{
      go({page:'library'});
    };
    app.querySelector('[data-action="logout"]').onclick=()=>go({page:'login'});
  }
  function editorFor(project){
    if (!editors.has(project)) editors.set(project,plugins.create(route=>{
      if(Object.keys(route).some(key=>state[key]!==route[key]))go(route);
    }));
    return editors.get(project);
  }
  window.huskyFlowSummary=(service,stage)=>editorFor(state.project).summary(service,stage);
  app.addEventListener('click',event=>{
    const link=event.target.closest('.hb-flow');
    if (!link || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    go({page:link.hasAttribute('data-result')?'runs':'flow',runId:Number(link.dataset.result)||null,stage:link.closest('[data-stage]').dataset.stage,line:'正式發佈線'});
  });
  window.addEventListener('popstate',event=>{
    if (!event.state) return;
    Object.assign(state,event.state);
    window.activateHuskyWorkspace(state.project);
    draw();
  });
  draw();
  record(true);
})();
