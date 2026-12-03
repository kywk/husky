window.renderLogin = function renderLogin(root, onLogin) {
  root.innerHTML = `
    <section class="hk-login" aria-labelledby="hk-login-heading">
      <div class="hk-login-visual">
        <div class="hk-login-brand"><img src="assets/mark.svg" width="38" height="38" alt="">Husky</div>
        <figure><img src="assets/login-art.webp" alt="哈士奇、部署看板與建置、測試、部署流程"></figure>
        <div class="hk-login-caption"><strong>專案部署工作台</strong><span>CI / CD</span></div>
      </div>
      <div class="hk-login-panel">
        <form class="hk-login-form">
          <h1 id="hk-login-heading">登入工作區</h1>
          <p>使用團隊的 LDAP 帳號登入。</p>
          <label>目錄帳號<input readonly value="demo.engineer" autocomplete="off"></label>
          <label>密碼<input readonly type="password" value="demoonly" autocomplete="off"></label>
          <button type="submit">以示範帳號登入 <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true"><path d="M4 12h15m-6-6 6 6-6 6"/></svg></button>
          <small>此為操作原型，已填入示範帳密。</small>
        </form>
      </div>
    </section>`;
  root.querySelector('form').addEventListener('submit', event => {
    event.preventDefault();
    onLogin();
  });
};
