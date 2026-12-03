(() => {
  const app = document.getElementById('app');
  const services = window.huskyServices;
  const projects = {commerce: '交易平台', identity: '身分平台'};
  const state = {page: 'home', project: window.hsWorkspace(), service: services[0].id, tab: 'board', env: ''};
  const paths = {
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
  function go(update) {
    Object.assign(state, update);
    draw();
    window.scrollTo(0, 0);
    app.querySelector('main')?.focus({preventScroll: true});
  }
  function openService(service, tab='board', env='') {
    go({page:'service', service, tab, env});
  }
  function link(type, id, name) {
    const active = state.page===type && state[type]===id;
    return '<button class="hs-link" data-view="'+type+'" data-id="'+id+'"'+(active?' aria-current="page"':'')+'>'+icon(type)+name+'</button>';
  }
  function draw() {
    const {page, project, service, tab, env} = state;
    if (page==='login') {
      document.title='登入 · Husky';
      window.renderLogin(app, () => go({page:'home'}));
      return;
    }
    const current = services.find(item => item.id===service);
    const title = {home:'環境總覽', project:'跨服務開發進度', gitlab:'工作區 GitLab', service:current.name, settings:'發佈線設定'}[page];
    document.title=title+' · Husky';
    const projectLinks=link('project',project,'跨服務開發進度');
    const serviceLinks=services.map(s=>link('service',s.id,s.name)).join('');
    const workspaceButtons=Object.entries(projects).map(([id,name])=>
      `<button type="button" data-workspace="${id}" aria-pressed="${id===project}"><span>${name}</span>${id===project?'<span aria-hidden="true">✓</span>':''}</button>`
    ).join('');
    const serviceOptions=services.map(s=>'<option value="'+s.id+'">'+s.name+'</option>').join('');
    const filter=
      page==='settings'?'<label>服務<select id="line-service">'+serviceOptions+'</select></label>':'';
    app.innerHTML=`
      <div class="hs">
        <a class="hs-skip" href="#main">跳至主要內容</a>
        <aside class="hs-side">
          <button class="hs-brand" aria-label="Husky 首頁"><img src="assets/mark.svg" alt="">Husky</button>
          <nav aria-label="工作區導覽">
            <h2>團隊工作區</h2>${projectLinks}
            <h2>服務看板</h2>${serviceLinks}
          </nav>
        </aside>
        <div class="hs-utility-wrap">
          <button class="hs-utility" type="button" popovertarget="hs-menu">${icon('menu')}功能選單${icon('more')}</button>
          <div id="hs-menu" popover aria-label="功能選單">
            <div class="hs-workspaces" role="group" aria-label="切換工作區"><small>切換工作區</small>${workspaceButtons}</div>
            <button data-action="gitlab">${icon('service')}工作區 GitLab</button>
            <button data-action="settings">${icon('branch')}發佈線設定</button>
            <button data-action="logout">${icon('logout')}登出</button>
          </div>
        </div>
        <div class="hs-body">
          <header class="hs-top">
            <div class="hs-title"><span>${projects[project]}工作區</span><i aria-hidden="true">/</i><h1>${title}</h1>${page==='service'?'<code>'+current.repo+'</code>':''}</div>
            ${filter}
          </header>
          <main id="main" class="hs-main" tabindex="-1" aria-label="${title}"><div id="surface"></div></main>
        </div>
      </div>`;
    const root = document.getElementById('surface');
    if (page==='home' || page==='project') window.renderMatrix(root,{page,project,onService:openService});
    if (page==='service') window.renderService(root,{service,tab,env,onTab:next=>openService(service,next)});
    if (page==='gitlab') window.renderWorkspaceGitLab(root);
    if (page==='settings') window.renderRelease(root,{page,service});
    app.querySelector('.hs-brand').onclick=()=>go({page:'home'});
    for(const button of app.querySelectorAll('.hs-link')){
      button.onclick=()=>button.dataset.view==='service'?openService(button.dataset.id):go({page:'project',project:button.dataset.id});
    }
    const select=app.querySelector('.hs-top select');
    if(select){
      select.value=service;
      select.onchange=()=>go({service:select.value});
    }
    for(const button of app.querySelectorAll('[data-workspace]')){
      button.onclick=()=>{
        window.activateHuskyWorkspace(button.dataset.workspace);
        go({page:'home',project:button.dataset.workspace,service:services[0].id,tab:'board',env:''});
      };
    }
    app.querySelector('[data-action="gitlab"]').onclick=()=>go({page:'gitlab'});
    app.querySelector('[data-action="settings"]').onclick=()=>go({page:'settings'});
    app.querySelector('[data-action="logout"]').onclick=()=>go({page:'login'});
  }
  draw();
})();
