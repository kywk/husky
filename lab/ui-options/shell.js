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
  const mobile = matchMedia('(max-width: 960px)');
  const wide = matchMedia('(min-width: 1280px)');
  let compact;
  function syncRail() {
    const shell = app.querySelector('.hs');
    if (!shell) return;
    const drawer = shell.querySelector('.hs-drawer');
    const side = shell.querySelector('.hs-side');
    const fold = shell.querySelector('.hs-fold');
    const collapsed = !mobile.matches && (compact ?? !wide.matches);
    if (mobile.matches && !drawer.contains(side)) drawer.append(side);
    if (!mobile.matches && drawer.contains(side)) {
      drawer.close();
      drawer.after(side);
    }
    shell.classList.toggle('hs-compact', collapsed);
    fold.querySelector('path').setAttribute('d', collapsed
      ? 'M3 5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2ZM9 3v18m4-12 3 3-3 3'
      : 'M3 5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2ZM9 3v18m6-12-3 3 3 3');
    const nav = side.querySelector('nav');
    const active = nav.querySelector('[aria-current="page"]');
    if (active && nav.clientHeight) {
      const item = active.getBoundingClientRect();
      const bounds = nav.getBoundingClientRect();
      if (item.bottom > bounds.bottom) nav.scrollTop += item.bottom - bounds.bottom;
      else if (item.top < bounds.top) nav.scrollTop += item.top - bounds.top;
    }
    fold.title = mobile.matches ? '開啟導覽' : collapsed ? '展開側欄' : '收合側欄';
    fold.setAttribute('aria-label', fold.title);
    fold.setAttribute('aria-expanded', String(mobile.matches ? drawer.open : !collapsed));
  }
  mobile.addEventListener('change', syncRail);
  wide.addEventListener('change', syncRail);
  try { const value = localStorage.getItem('husky-compact'); if (value !== null) compact = value === '1'; } catch {}
  const paths = {
    menuOpen:'M3 6h18 M3 12h18 M3 18h18',
    close:'M5 5l14 14 M19 5L5 19',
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
    app.querySelector('.hs-drawer[open]')?.close();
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
    return '<button title="'+name+'" aria-label="'+name+'" class="hs-link"  data-view="'+type+'" data-id="'+id+'"'+(active?' aria-current="page"':'')+'>'+icon(type)+'<span class="hs-text">'+name+'</span></button>';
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
      <div class="hs">
        <a class="hs-skip" href="#main">跳至主要內容</a>
        <dialog class="hs-drawer" aria-label="工作區選單"></dialog>
        <aside class="hs-side" id="hs-side">
          <button class="hs-close" aria-label="關閉導覽">${icon('close')}</button>
          <button class="hs-brand" aria-label="Husky 首頁"><img src="assets/mark.svg" alt=""><span class="hs-text">Husky</span></button>
          <nav id="hs-nav" aria-label="工作區導覽">
            <h2>團隊工作區</h2>${projectLinks}
            <h2>服務看板</h2>${serviceLinks}
            <h2>工作區外掛</h2>${pluginLinks}
          </nav>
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
        </aside>
        <div class="hs-body">
          <header class="hs-top">
            <button class="hs-fold" aria-controls="hs-side">
              <svg aria-hidden="true" width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                <path/>
              </svg>
              ${icon('menuOpen')}
            </button>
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
    const drawer = app.querySelector('.hs-drawer');
    drawer.onclose = syncRail;
    drawer.onclick = event => { if (event.target === drawer) drawer.close(); };
    app.querySelector('.hs-close').onclick = () => drawer.close();
    syncRail();
    fold.onclick = () => {
      if (mobile.matches) drawer.showModal();
      else {
        compact = !app.querySelector('.hs').classList.contains('hs-compact');
        try { localStorage.setItem('husky-compact', compact ? '1' : '0'); } catch {}
      }
      syncRail();
    };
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
