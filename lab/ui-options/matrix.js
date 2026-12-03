(() => {
  const stageNames = {
    LOCAL: '本機開發', DEV: '開發環境', SIT: '整合測試', UAT: '使用者驗收', PROD: '正式環境'
  };
  const escape = value => String(value).replace(/[&<>"']/g, c => ({
    '&':'&amp;', '<':'&lt;', '>':'&gt;', '"':'&quot;', "'":'&#39;'
  }[c]));

  function stageHeaders(stages) {
    return stages.map(stage => `<th scope="col"><span class="mx-stage" data-env="${escape(stage)}">${escape(stage)}</span><small>${escape(stageNames[stage] || stage)}</small></th>`).join('');
  }

  function environmentLink(service, stage, text, description, className) {
    return `<button class="${className}" data-service="${escape(service)}" data-env="${escape(stage)}" aria-label="${escape(description)}">${escape(text)}</button>`;
  }

  function serviceRow(service, tickets, stages) {
    const rows = tickets.filter(ticket => ticket.service === service.id);
    const snapshots = window.huskyEnvironment(service.id);
    const cells = stages.map(stage => {
      const local = stage === 'LOCAL';
      const visible = rows.filter(ticket => local ? !ticket.deployed.length : ticket.deployed.includes(stage));
      const version = snapshots.find(row => row.env === stage)?.version;
      const description = local ? '開啟服務看板' : '檢視部署內容';
      const label = `${service.name} ${stage}，${visible.length} 張工單，${description}`;
      const ids = visible.slice(0, 5).map(ticket =>
        `<button class="mx-ticket" data-ticket="${escape(ticket.key)}" title="${escape(ticket.title)}">${escape(ticket.id)}</button>`
      ).join('');
      return `<td><div class="mx-cellhead">${environmentLink(service.id, stage, local ? '本機開發' : version || '尚無部署', label, version ? 'mx-version mx-live' : 'mx-version')}<b aria-label="${visible.length} 張工單">${visible.length}</b></div>
        <div class="mx-ticket-list">${ids}${visible.length > 5 ? environmentLink(service.id, stage, '...', label, 'mx-more') : ''}</div></td>`;
    }).join('');
    return `<tr><th scope="row"><button class="mx-repo" data-service="${escape(service.id)}">${escape(service.name)}<small>${escape(service.repo)}</small></button></th>${cells}</tr>`;
  }

  const reached = (ticket, stages) => stages.filter(s => ticket.deployed.includes(s)).at(-1) || 'LOCAL';

  function warningSection(tickets, services) {
    const blocked = tickets.filter(t => t.conflict);
    const content = blocked.map(ticket => {
      const service = services.find(s => s.id === ticket.service);
      return `<div class="mx-warning"><strong>合併衝突</strong><span><code>${escape(ticket.id)}</code> · ${escape(ticket.title)}<small>${escape(service.name)} ／ ${escape(ticket.stage)} · ${escape(ticket.owner)}</small></span><button data-ticket="${escape(ticket.key)}">查看工單 →</button></div>`;
    }).join('');
    return `<section class="mx-assist"><h3>需要協作</h3>${content || '<p>目前沒有待處理的合併衝突。</p>'}</section>`;
  }

  function projectRow(group, services, stages) {
    const main = group[0];
    const cells = stages.map(stage => {
      const entries = group.filter(t => reached(t, stages) === stage);
      const chips = entries.map(t => {
        const service = services.find(s => s.id === t.service);
        return `<button class="mx-service-chip" data-repo="${escape(service.id)}" data-ticket="${escape(t.key)}" aria-label="${escape(main.id + ' ' + service.name + ' 工單詳情')}">${escape(service.name)}</button>`;
      }).join('');
      return `<td>${chips || '<span class="mx-empty">—</span>'}</td>`;
    }).join('');
    return `<tr><th scope="row"><code>${escape(main.id)}</code><strong>${escape(main.title)}</strong></th>${cells}</tr>`;
  }

  window.renderMatrix = (root, {page, project, onService}) => {
    const home = page === 'home';
    const stages = window.huskyStages;
    const tickets = window.huskyTickets.filter(t => project === 'all' || t.project === project);
    const services = window.huskyServices.filter(s => project === 'all' || tickets.some(t => t.service === s.id));
    const groups = new Map();
    for (const ticket of tickets) {
      if (!groups.has(ticket.id)) groups.set(ticket.id, []);
      groups.get(ticket.id).push(ticket);
    }
    const intro = home ? '環境部署總覽' : '跨服務開發進度';
    const description = home ? '依部署證據核對各服務的現行版本與工單。' : '每個服務標在目前已部署的最高環境，點選服務可查看工單細節。';
    const divergent = [...groups.values()].filter(group => new Set(group.map(t => reached(t, stages))).size > 1);
    const rows = home ? services.map(s => serviceRow(s, tickets, stages)) : [...groups.values()].map(g => projectRow(g, services, stages));
    root.innerHTML = `<section class="mx-view ${home ? 'mx-dashboard' : ''}">
      <header class="mx-intro"><div><h2>${intro}</h2><p>${description}</p></div>${home ? '<img src="assets/logo.webp" alt="">' : ''}</header>
      ${home ? '<h3 class="mx-section-title">各環境現行版本</h3>' : ''}
      <div class="mx-sheet">
        <div class="mx-summary"><span><b>${services.length}</b> 個服務</span><span><b>${groups.size}</b> 張主單</span><span><b>${stages.length}</b> 個環境</span>${home ? '' : `<div class="mx-filters"><label><input type="checkbox">只看進度不同</label></div>`}</div>
        <div class="mx-scroll" tabindex="0" role="region" aria-label="${intro}"><table class="${home ? 'mx-home' : 'mx-project'}">
          <thead><tr><th scope="col">${home ? '服務看板' : '主單號／工單'}</th>${stageHeaders(stages)}</tr></thead>
          <tbody>${rows.join('') || '<tr><td colspan="'+(stages.length+1)+'">此專案尚無工單。</td></tr>'}</tbody>
        </table></div>
      </div>${home ? warningSection(tickets, services) : ''}</section>`;
    const filter = root.querySelector('.mx-summary input');
    function applyFilters() {
      const selected = filter.checked ? divergent : [...groups.values()];
      root.querySelector('.mx-summary span:nth-child(2) b').textContent = selected.length;
      root.querySelector('tbody').innerHTML = selected.map(g => projectRow(g, services, stages)).join('') || '<tr><td colspan="'+(stages.length+1)+'">目前條件沒有符合的主單。</td></tr>';
    };
    if (filter) {
      filter.onchange = applyFilters;
    }
    root.querySelector('.mx-view').onclick = event => {
      const button = event.target.closest('button');
      if (!button) return;
      if (button.dataset.ticket) {
        window.openHuskyTicket(button.dataset.ticket);
      } else if (button.dataset.service) {
        const env = button.dataset.env;
        onService(button.dataset.service, env && env !== 'LOCAL' ? 'releases' : 'board', env || '');
      }
    };
  };
})();
