(() => {
  const services = [
    { id: 'cms', name: 'CMS', repo: 'platform/cms' },
    { id: 'staff', name: 'Staff', repo: 'platform/staff' },
    { id: 'crm', name: 'CRM', repo: 'platform/crm' }
  ];
  const stages = ['LOCAL', 'DEV', 'SIT', 'UAT', 'PROD'];
  const work = [
    ['COM-248', '會員分級優惠', 'commerce', { cms: 'SIT', staff: 'DEV', crm: 'DEV' }],
    ['COM-247', '訂單折讓流程', 'commerce', { cms: 'DEV', staff: 'LOCAL' }],
    ['COM-246', '退貨原因分類', 'commerce', { cms: 'DEV', staff: 'SIT', crm: 'LOCAL' }],
    ['COM-245', '活動檔期排程', 'commerce', { cms: 'UAT', crm: 'SIT' }],
    ['COM-244', '折扣碼兌換明細', 'commerce', { cms: 'DEV', staff: 'DEV' }],
    ['COM-243', '購物金到期通知', 'commerce', { cms: 'DEV', crm: 'UAT' }],
    ['COM-242', '發票補寄申請', 'commerce', { cms: 'PROD', staff: 'PROD' }],
    ['COM-241', '通路對帳匯出', 'commerce', { cms: 'LOCAL', staff: 'DEV' }],
    ['IAM-106', '會員資料遮罩', 'identity', { cms: 'SIT', staff: 'SIT', crm: 'UAT' }],
    ['IAM-105', '角色權限異動紀錄', 'identity', { cms: 'LOCAL', staff: 'DEV' }],
    ['IAM-104', '合併重複會員', 'identity', { staff: 'UAT', crm: 'SIT' }],
    ['IAM-103', '門市人員轉調', 'identity', { staff: 'LOCAL', crm: 'DEV' }]
  ];
  const owners = ['陳子晴', '林柏宇', '徐以安', '吳明哲'];
  const tickets = work.flatMap(([id, title, project, placements], index) =>
    Object.entries(placements).map(([service, reached], offset) => {
      const conflict = id === 'COM-246' && service === 'cms';
      return {
        key: service + '/' + id, id, title, project, service,
        stage: reached === 'PROD' ? 'UAT' : reached,
        deployed: stages.slice(1, stages.indexOf(reached) + 1),
        owner: owners[(index + offset) % owners.length],
        kind: ['功能', '改善', '修正'][index % 3], conflict,
        comments: conflict ? [{name:'林柏宇', text:'退貨原因欄位與訂單折讓共用驗證邏輯，請一起確認。'}] : []
      };
    })
  );
  // Keep the active collection stable for drag sorting and shared card details.
  const visible = [];
  const byWorkspace = new Map(['commerce', 'identity'].map(id => [id, tickets.filter(t => t.project === id)]));
  let current;
  function activate(id) {
    if (!byWorkspace.has(id) || id === current) return;
    if (current) byWorkspace.set(current, visible.slice());
    current = id;
    visible.splice(0, visible.length, ...byWorkspace.get(id));
    services.forEach(repo => { repo.repo = id + '/' + repo.id });
    try { localStorage.setItem('husky-workspace', id) } catch {}
  }
  let saved;
  try { saved = localStorage.getItem('husky-workspace') } catch {}
  activate(byWorkspace.has(saved) ? saved : 'commerce');
  Object.assign(window, {hsWorkspace: () => current, activateHuskyWorkspace: activate,
    huskyServices: services, huskyStages: stages, huskyTickets: visible});
})();
