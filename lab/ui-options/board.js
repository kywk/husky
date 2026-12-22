(() => {
  const tickets = window.huskyTickets;
  const stages = window.huskyStages.filter(stage => stage !== 'PROD');
  let refresh = () => {};
  const branch = t => 'ticket/' + t.id.toLowerCase();
  const stagesMenu = t => stages.map(s => '<option '+(s===t.stage?'selected':'')+'>'+s+'</option>').join('');
  const branchIcon = '<svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><circle cx="4" cy="3" r="1.6"/><circle cx="4" cy="13" r="1.6"/><circle cx="12" cy="4" r="1.6"/><path d="M4 5v6m0-2c4 0 8 0 8-3"/></svg>';
  const dialog = document.createElement('dialog');
  dialog.className='hb-dialog';
  dialog.setAttribute('aria-labelledby','hb-detail-title');
  function showDetail(key) {
    const t = tickets.find(item=>item.key===key);
    if (!t) return;
    if (!dialog.isConnected) document.body.append(dialog);
    dialog.innerHTML = '<header><code>'+t.service+' / '+t.id+'</code><button aria-label="關閉工單詳情" class="hb-close">×</button></header><h2 id="hb-detail-title">'+t.title+'</h2><p class="hb-meta">'+branchIcon+' <code>'+branch(t)+'</code> · '+t.owner+'</p><div class="hb-facts"><label>規劃位置 <select>'+stagesMenu(t)+'</select></label><span>已部署環境 <b>'+(t.deployed.join('、')||'尚未部署')+'</b></span></div>'+
      (t.conflict?'<section class="hb-conflict"><strong>組版中斷 · 合併衝突</strong><p>與前序工單 COM-247 同時修改 <code>src/validation.ts</code>。請在工單分支解決衝突後重新推送。</p></section>':'')+
      '<section><h3>合併請求 <small>GitLab · 目標 '+branch(t)+'</small></h3>'+['validation','fixtures'].map((s,i)=>'<div class="hb-mr"><code>!'+(184-i)+'</code><span><strong>'+['補齊欄位驗證','新增測試案例'][i]+'</strong><br><code>feat/'+t.id.toLowerCase()+'-'+s+' → '+branch(t)+'</code></span><em>'+['審查中','已合併'][i]+'</em></div>').join('')+'</section><section><h3>討論串</h3><div class="hb-thread"></div><form><label for="hb-note">新增留言</label><textarea id="hb-note" required rows="2" placeholder="留下進度或交接事項"></textarea><button>送出留言</button></form></section>';
    const thread = dialog.querySelector('.hb-thread');
    function notes() {
      thread.replaceChildren();
      if (!t.comments.length) thread.textContent='還沒有留言。';
      t.comments.forEach(c=>{const p=document.createElement('p'),b=document.createElement('strong');b.textContent=c.name;p.append(b, document.createTextNode('　'+c.text));thread.append(p)});
    }
    notes();
    dialog.querySelector('.hb-close').onclick=()=>dialog.close();
    dialog.querySelector('select').onchange=e=>{t.stage=e.target.value;refresh()};
    dialog.querySelector('form').onsubmit=e=>{e.preventDefault();const input=dialog.querySelector('textarea');if(input.value.trim()){t.comments.push({name:'我',text:input.value.trim()});input.value='';notes()}};
    if (!dialog.open) dialog.showModal();
  }
  window.openHuskyTicket=showDetail;
  function card(t) {
    return '<article class="hb-card" data-ticket="'+t.key+'" tabindex="0" aria-label="'+t.id+' '+t.title+'，開啟詳情"><div class="hb-line"><code>'+t.id+'</code><button class="hb-more" aria-label="開啟 '+t.id+' 詳情">···</button></div><strong>'+t.title+'</strong><div class="hb-branch">'+branchIcon+' <code>'+branch(t)+'</code></div><footer><span class="hb-tag '+(t.conflict?'hb-danger':'')+'">'+(t.conflict?'合併衝突':t.kind)+'</span><span class="hb-owner">'+t.owner+'</span></footer></article>'
  }
  window.renderBoard = (root,ctx) => {
    const service = ctx.service;
    const rows = tickets.filter(t=>t.service===service);
    refresh=()=>{if(root.querySelector('.hb-board'))window.renderBoard(root,ctx)};
    root.innerHTML='<div class="hb-board"><header class="hb-heading"><p>'+branchIcon+' ' + (window.huskyLineName?.(service)||'正式發佈線').replace(/[&<>]/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;'}[c])) + '</p><small>雙擊工單查看詳情</small></header><div class="hb-grid">'+stages.map((s,i)=>{
      const planned=rows.filter(t=>t.stage===s);
      const info=s==='LOCAL'?null:window.huskyFlowSummary(service,s);
      const href=`plugins.html?service=${service}&stage=${s}`;
      const flow=info?`<div class="hb-overview">
        <div class="hb-links">
          <a class="hb-flow" href="${href}" aria-label="編輯 ${s} 後續流程">${branchIcon} 後續流程 · ${info.count}${info.dirty?'（草稿）':''}</a>
          ${info.status?`<a class="hb-flow" data-result="${info.runId}" href="${href}&page=runs">${info.status} ›</a>`:''}
        </div>
        ${info.count?`<div class="hb-steps" title="＋ 同時執行，→ 依序執行"><small>${info.event==='手動執行'?info.event:info.event+'後'}</small>
          ${info.groups.map(group=>`<span>${group.join(' ＋ ')}</span>`).join('<b>→</b>')}
        </div>`:`<a class="hb-flow" href="${href}">＋ 建立流程</a>`}
      </div>`:'';
      return '<section class="hb-col" data-stage="'+s+'"><header><i class="hb-dot hb-dot-'+i+'"></i><b>'+s+'</b><span>'+planned.length+'</span>'+window.huskyEnvButton(s)+'</header><div class="hb-caption">'+window.huskyEnvCaption(service,s)+'</div>'+flow+'<div class="hb-stack">'+planned.map(card).join('')+'</div></section>'}).join('')+'</div><p class="hb-hint">拖曳調整規劃位置與順序。實際部署內容以成功紀錄為準。</p><div class="hb-live" aria-live="polite"></div></div>';
    const board=root.querySelector('.hb-board');
    board.onclick=e=>{const btn=e.target.closest('button');if(btn?.dataset.envConfig)window.openHuskyEnvironment(service,btn.dataset.envConfig);else if(btn)showDetail(btn.dataset.open||btn.closest('article').dataset.ticket)};
    board.ondblclick=e=>{const c=e.target.closest('article');if(c)showDetail(c.dataset.ticket)};
    board.onkeydown=e=>{if(e.target.matches('article')&&['Enter',' '].includes(e.key)){e.preventDefault();showDetail(e.target.dataset.ticket)}};
    board.onpointerdown=e=>{
      const tile=e.target.closest('article');if (!tile||e.button!==0||e.target.closest('button')) return;
      const bounds=tile.getBoundingClientRect(), x=e.clientX, y=e.clientY;
      let ghost, placeholder, frame, px=x, py=y;
      const grid=board.querySelector('.hb-grid');
      function positionPlaceholder(){
        ghost.style.transform='translate3d('+(px-x)+'px,'+(py-y)+'px,0) rotate(1deg)';
        const rect=grid.getBoundingClientRect();
        if(px>rect.right-35)grid.scrollLeft+=9;
        if(px<rect.left+35)grid.scrollLeft-=9;
        const col=document.elementFromPoint(px,py)?.closest('.hb-col');
        if(col&&board.contains(col)){
          const stack=col.querySelector('.hb-stack');
          const before=[...stack.querySelectorAll('.hb-card')].find(n=>{const r=n.getBoundingClientRect();return n!==tile&&py<r.top+r.height/2});
          if(placeholder.parentNode!==stack||placeholder.nextElementSibling!==(before||null))stack.insertBefore(placeholder,before||null);
        }
      }
      function paint(){
        positionPlaceholder();
        frame=requestAnimationFrame(paint);
      }
      function move(ev){
        if(ev.pointerId!==e.pointerId)return;
        px=ev.clientX;py=ev.clientY;
        if(!ghost && Math.hypot(px-x,py-y)>5){
          ghost=tile.cloneNode(true);ghost.classList.add('hb-ghost');
          Object.assign(ghost.style,{width:bounds.width+'px',top:bounds.top+'px',left:bounds.left+'px'});
          document.body.append(ghost);placeholder=document.createElement('div');placeholder.className='hb-placeholder';placeholder.style.height=bounds.height+'px';tile.before(placeholder);tile.hidden=true;paint();
        }
      }
      function end(ev){
        if(ev.pointerId!==e.pointerId)return;
        window.removeEventListener('pointermove',move);window.removeEventListener('pointerup',end);window.removeEventListener('pointercancel',end);
        if(!ghost)return;
        cancelAnimationFrame(frame);
        px=ev.clientX; py=ev.clientY;
        positionPlaceholder();
        const stage=placeholder.closest('.hb-col').dataset.stage;
        const next=placeholder.nextElementSibling;
        const hit=document.elementFromPoint(ev.clientX,ev.clientY)?.closest('.hb-col');
        if(ev.type==='pointerup'&&hit&&board.contains(hit)){
          const t=tickets.find(v=>v.key===tile.dataset.ticket); t.stage=stage;
          tickets.splice(tickets.indexOf(t),1);
          let after=next;
          if(after===tile)after=tile.nextElementSibling;
          const idx=tickets.findIndex(v=>v.key===after?.dataset.ticket);
          tickets.splice(idx<0?tickets.length:idx,0,t);
          const stack = placeholder.parentElement;
          if (stack.moveBefore) stack.moveBefore(tile, placeholder);
          else stack.insertBefore(tile, placeholder);
          board.querySelector('.hb-live').textContent = t.id + ' 已移至 ' + stage;
          board.querySelectorAll('.hb-col').forEach(col => {
            col.querySelector('header span').textContent = col.querySelectorAll('.hb-card').length;
          });
        }
        ghost.remove();placeholder.remove();tile.hidden=false;
      }
      window.addEventListener('pointermove',move);window.addEventListener('pointerup',end);window.addEventListener('pointercancel',end);
    };
  }
})();
