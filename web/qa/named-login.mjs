import { createHash, randomUUID, X509Certificate } from 'node:crypto'
import { readFileSync, realpathSync, statSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { parseArgs } from 'node:util'

const timeout = 20_000
const checkout = fileURLToPath(new URL('../../', import.meta.url))
const sessionCookie = '__Secure-husky_session'
const usage = `npm --prefix web run test:lab:login -- \\
  --base-url <Husky HTTPS URL ending in /> --issuer <Keycloak realm issuer> \\
  --edge-cert <edge.crt> --accounts-file <ID2 accounts.json> --old-token-file <previous dev token file>`

class AcceptanceError extends Error {}

function check(condition, message) {
  if (!condition) throw new AcceptanceError(message)
}

function httpsURL(value, label) {
  const url = URL.canParse(value) ? new URL(value) : null
  check(url?.protocol === 'https:' && !url.username && !url.password && !url.search && !url.hash,
    `${label} 須為不含帳密、查詢參數或片段的 HTTPS 網址`)
  return url
}

function privateFile(path, label) {
  try {
    const actual = realpathSync(path)
    const info = statSync(actual)
    check(!actual.startsWith(checkout) && info.isFile() && (info.mode & 0o077) === 0,
      `${label} 須為工作樹外、僅檔案持有者可存取的一般檔案`)
    return readFileSync(actual, 'utf8')
  } catch (error) {
    if (error instanceof AcceptanceError) throw error
    throw new AcceptanceError(`無法讀取 ${label}`)
  }
}

function loadConfig(values) {
  for (const key of ['base-url', 'issuer', 'edge-cert', 'accounts-file', 'old-token-file']) {
    check(values[key], `缺少 --${key}，請參閱 --help`)
  }
  const base = httpsURL(values['base-url'], '--base-url')
  check(base.pathname.endsWith('/'), '--base-url 的部署路徑末尾須有 /')
  const issuer = httpsURL(values.issuer, '--issuer')
  check(/\/realms\/[A-Za-z0-9_-]+$/.test(issuer.pathname), '--issuer 須指向 Keycloak realm')

  let spki
  try {
    const cert = new X509Certificate(readFileSync(values['edge-cert']))
    spki = createHash('sha256').update(cert.publicKey.export({ type: 'spki', format: 'der' })).digest('base64')
  } catch {
    throw new AcceptanceError('無法從 --edge-cert 讀取 X.509 憑證並計算 SPKI')
  }

  const accountSource = privateFile(values['accounts-file'], '--accounts-file')
  let accounts
  try {
    accounts = JSON.parse(accountSource)
  } catch {
    throw new AcceptanceError('--accounts-file 須為 ID2 佈建所用的 JSON 陣列')
  }
  const accountFields = ['username', 'password', 'firstName', 'lastName', 'email']
  check(Array.isArray(accounts) && accounts.length === 2 && accounts.every(account =>
    accountFields.every(field => typeof account?.[field] === 'string' && account[field].trim())),
    '--accounts-file 須包含兩筆具備 username、password、firstName、lastName、email 的帳號')
  for (const field of ['username', 'email']) {
    check(accounts[0][field].trim().toLowerCase() !== accounts[1][field].trim().toLowerCase(), `兩人的 ${field} 須各異`)
  }
  const oldToken = privateFile(values['old-token-file'], '--old-token-file').trim()
  check(oldToken && !/\s/.test(oldToken), '--old-token-file 須包含切換前使用的開發管理員 Token')
  return { base, issuer, spki, accounts, oldToken }
}

const isUUID = value => typeof value === 'string' && /^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i.test(value)
const workspacePath = (workspace) => `workspaces/${encodeURIComponent(workspace.id)}`
const templates = (workspace) => `${workspacePath(workspace)}/deployment-templates`
const template = (workspace, version) => `${templates(workspace)}/${encodeURIComponent(version.templateId)}`
const loginTitle = (page) => page.getByRole('heading', { name: '登入工作區', exact: true })

const button = (page, name) => page.getByRole('button', { name, exact: true })

async function step(label, run) {
  try {
    const result = await run()
    console.log(`通過  ${label}`)
    return result
  } catch (error) {
    const detail = error instanceof AcceptanceError ? error.message : '瀏覽器操作或畫面驗證失敗'
    throw new AcceptanceError(`${label} — ${detail}`)
  }
}

async function runAcceptance(config) {
  // 避免 Playwright debug 日誌記錄表單輸入、Cookie、Token 或回呼 URL。
  delete process.env.DEBUG
  delete process.env.PWDEBUG
  const { chromium, expect: playwrightExpect } = await import('@playwright/test')
  const expect = playwrightExpect.configure({ timeout })
  const { base, issuer, spki, accounts: [accountA, accountB], oldToken } = config
  const appURL = (path) => new URL(path, base)
  const apiURL = (path) => appURL(`api/v1/${path}`)
  const issuerURL = (path) => new URL(`${issuer.pathname}/${path}`, issuer)
  const callbackURL = appURL('auth/callback')
  const runID = `id5-qa-${randomUUID()}`

  async function revealInMenu(page, control) {
    const menu = button(page, '功能選單')
    await expect(menu.or(control).filter({ visible: true }).first()).toBeVisible()
    if (!await control.isVisible()) await menu.click()
    return control
  }

  async function api(page, path, status, { method = 'GET', data, csrf, bearer, code } = {}) {
    // 透過 Chromium 請求，同時使用瀏覽器的 Cookie 與 edge 憑證 SPKI 設定。
    const result = await page.evaluate(async ({ url, method, data, csrf, bearer, timeout }) => {
      const headers = { Accept: 'application/json' }
      if (data !== undefined) headers['Content-Type'] = 'application/json'
      if (csrf) headers['X-CSRF-Token'] = csrf
      if (bearer) headers.Authorization = `Bearer ${bearer}`
      const response = await fetch(url, {
        method, headers, body: JSON.stringify(data), credentials: 'same-origin', mode: 'same-origin',
        cache: 'no-store', redirect: 'error', signal: AbortSignal.timeout(timeout),
      })
      return {
        status: response.status,
        cacheControl: response.headers.get('Cache-Control'),
        body: await response.json().catch(() => null),
      }
    }, { url: apiURL(path).href, method, data, csrf, bearer, timeout })
    check(result.status === status, `${method} api/v1/${path} 預期 HTTP ${status}，收到 ${result.status}`)
    if (code) check(result.body?.code === code, `${method} api/v1/${path} 預期錯誤代碼 ${code}`)
    return result
  }

  async function submit(page, method, url, control) {
    const [response] = await Promise.all([
      page.waitForResponse(r => r.url() === url.href && r.request().method() === method),
      control.click(),
    ])
    return response
  }

  async function session(page, account) {
    const { body, cacheControl } = await api(page, 'session', 200)
    const displayName = `${account.firstName.trim()} ${account.lastName.trim()}`
    check(isUUID(body?.user?.id) && body.user.displayName === displayName &&
      body.user.email?.toLowerCase() === account.email.trim().toLowerCase(), 'Session 須回傳對應的具名使用者')
    check(typeof body.csrfToken === 'string' && body.csrfToken &&
      Date.parse(body.expiresAt) > Date.now() && /\bno-store\b/i.test(cacheControl ?? ''),
      'Session 須包含 CSRF Token、有效期限與 no-store')
    const accountLabel = page.getByRole('group', { name: '登入身分', exact: true })
    await revealInMenu(page, accountLabel)
    await expect(accountLabel).toHaveText(displayName)
    if (await button(page, '功能選單').isVisible()) await page.keyboard.press('Escape')
    return body
  }

  async function signIn(page, url, account, { deepLink = false } = {}) {
    await page.goto(url.href)
    await expect(loginTitle(page)).toBeVisible()
    const authorization = issuerURL('protocol/openid-connect/auth')
    await Promise.all([
      page.waitForURL(url => url.origin === authorization.origin && url.pathname === authorization.pathname),
      page.getByRole('link', { name: '使用 SSO 登入', exact: true }).click(),
    ])
    const authorizationURL = new URL(page.url())
    check(authorizationURL.searchParams.get('redirect_uri') === callbackURL.href &&
      authorizationURL.searchParams.get('client_id') === 'husky', 'OIDC client 或回呼網址與佈建契約不符')
    const form = page.locator('#kc-form-login')
    const action = new URL(await form.getAttribute('action'), authorizationURL)
    const authenticate = issuerURL('login-actions/authenticate')
    check(action.origin === authenticate.origin && action.pathname === authenticate.pathname &&
      (await form.getAttribute('method'))?.toLowerCase() === 'post', 'Keycloak 登入表單路徑或方法與 issuer 不符')
    await form.locator('#username').fill(account.username)
    await form.locator('#password').fill(account.password)
    await Promise.all([
      page.waitForURL(url => url.origin === base.origin && url.pathname.startsWith(base.pathname) &&
        !url.pathname.startsWith(appURL('auth/').pathname)),
      form.locator('#kc-login').click(),
    ])
    if (deepLink) await expect(page).toHaveURL(url.href)
    return session(page, account)
  }

  async function createWorkspace(page, name) {
    await (await revealInMenu(page, button(page, '新增工作區'))).click()
    const dialog = page.getByRole('dialog', { name: '新增工作區' })
    await dialog.getByLabel('工作區名稱').fill(name)
    const response = await submit(page, 'POST', apiURL('workspaces'), button(dialog, '建立工作區'))
    check(response.status() === 201, `建立測試工作區預期 HTTP 201，收到 ${response.status()}`)
    const workspace = await response.json()
    check(isUUID(workspace.id) && workspace.name === name && workspace.canManageDeploymentTemplates === true,
      '新工作區須回傳當次名稱、識別碼及管理樣板權限')
    console.log(`工作區  ${name}  ${workspace.id}`)
    await expect(page).toHaveURL(appURL(workspacePath(workspace)).href)
    return workspace
  }

  async function saveTemplate(page, workspace, name, actor, previous) {
    const path = previous ? template(workspace, previous) : templates(workspace)
    if (previous) await expect(page.getByRole('heading').and(page.getByTitle(previous.name, { exact: true }))).toBeVisible()
    await button(page, previous ? '編輯最新版' : '新增樣板').click()
    await page.getByLabel('樣板名稱').fill(name)
    const response = await submit(page, previous ? 'PUT' : 'POST', apiURL(path),
      button(page, previous ? '儲存新版本' : '建立樣板'))
    const status = previous ? 200 : 201
    check(response.status() === status, `儲存測試樣板預期 HTTP ${status}，收到 ${response.status()}`)
    const version = await response.json()
    check(isUUID(version.templateId) && version.workspaceId === workspace.id && version.name === name &&
      version.version === (previous ? previous.version + 1 : 1) && version.createdBy === actor,
      '樣板版本須保存當次工作區、名稱、版本及實際操作者')
    if (previous) check(version.templateId === previous.templateId, '更新後的樣板識別碼須維持一致')
    await expect(page.getByRole('heading').and(page.getByTitle(name, { exact: true }))).toBeVisible()
    return version
  }

  async function logout(page) {
    const control = await revealInMenu(page, button(page, '登出'))
    const response = await submit(page, 'POST', appURL('auth/logout'), control)
    check([200, 204].includes(response.status()), `登出預期 HTTP 200 或 204，收到 ${response.status()}`)
    if (response.status() === 200) {
      const issuerLogout = issuerURL('protocol/openid-connect/logout')
      const isIssuerLogout = url => url.origin === issuerLogout.origin && url.pathname === issuerLogout.pathname
      await page.waitForURL(url => url.href === base.href || isIssuerLogout(url))
      const confirm = page.locator('#kc-logout')
      await expect(loginTitle(page).or(confirm)).toBeVisible()
      if (isIssuerLogout(new URL(page.url())) && await confirm.isVisible()) await confirm.click()
      await expect(page).toHaveURL(base.href)
    }
    await expect(loginTitle(page)).toBeVisible()
  }

  const browser = await step('啟動套用 edge.crt SPKI 的 Chromium', () => chromium.launch({
    channel: process.env.PLAYWRIGHT_CHROMIUM_CHANNEL,
    args: [`--ignore-certificate-errors-spki-list=${spki}`],
    headless: true,
  }))
  try {
    async function newPage() {
      const page = await browser.newPage({ serviceWorkers: 'block' })
      page.setDefaultTimeout(timeout)
      page.setDefaultNavigationTimeout(timeout)
      return page
    }
    console.log(`ID5 驗收批次  ${runID}`)
    const probe = await newPage()
    await step('AUTH-02、AUTH-05 匿名及切換前的開發 Token 皆回 401', async () => {
      await probe.goto(base.href)
      await api(probe, 'session', 401, { code: 'unauthenticated' })
      await api(probe, 'workspaces', 401, { code: 'unauthenticated' })
      await api(probe, 'workspaces', 401, { bearer: oldToken, code: 'unauthenticated' })
    })

    const pageA = await newPage()
    const userA = await step('AUTH-01、AUTH-02 A 從部署入口用 Keycloak 登入', () => signIn(pageA, base, accountA))
    const [workspaceA, originalA] = await step('AUTH-03、AUTH-04 A 建立工作區及具名樣板版本', async () => {
      const workspace = await createWorkspace(pageA, `${runID}-a`)
      await (await revealInMenu(pageA, pageA.getByRole('link', { name: '部署樣板', exact: true }))).click()
      return [workspace, await saveTemplate(pageA, workspace, `${runID}-template-a`, userA.user.id)]
    })

    const pageB = await newPage()
    const deepLink = appURL(`${templates(workspaceA)}?id5=deep#main`)
    const userB = await step('AUTH-01、AUTH-02 B 從樣板深連結登入、重新整理及核對身分', async () => {
      const before = await signIn(pageB, deepLink, accountB, { deepLink: true })
      check(before.user.id !== userA.user.id, '兩名使用者須有不同的 Husky 使用者 ID')
      await pageB.reload()
      await expect(pageB).toHaveURL(deepLink.href)
      const after = await session(pageB, accountB)
      check(after.user.id === before.user.id, '重新整理後須保有同一使用者 ID')
      return after
    })

    const [updatedA, workspaceB, originalB] = await step('AUTH-03、AUTH-04 B 編輯 A 的樣板並建立自己的測試資料', async () => {
      const updated = await saveTemplate(pageB, workspaceA, `${originalA.name}-by-b`, userB.user.id, originalA)
      const workspace = await createWorkspace(pageB, `${runID}-b`)
      await (await revealInMenu(pageB, pageB.getByRole('link', { name: '部署樣板', exact: true }))).click()
      const original = await saveTemplate(pageB, workspace, `${runID}-template-b`, userB.user.id)
      return [updated, workspace, original]
    })

    await step('AUTH-03、AUTH-04 A 編輯 B 的樣板並核對兩區的版本操作者', async () => {
      await pageA.goto(appURL(templates(workspaceB)).href)
      const updatedB = await saveTemplate(pageA, workspaceB, `${originalB.name}-by-a`, userA.user.id, originalB)
      for (const [workspace, original, updated] of [[workspaceA, originalA, updatedA], [workspaceB, originalB, updatedB]]) {
        const { body } = await api(pageA, `${template(workspace, original)}/versions`, 200)
        check(Array.isArray(body) && body.length === 2 && body[0].createdBy === updated.createdBy &&
          body[0].version === updated.version && body[1].createdBy === original.createdBy && body[1].version === 1,
          '版本歷史須依序保留兩名操作者及各自版本')
      }
    })

    await step('AUTH-02、AUTH-03 拒絕缺少 CSRF、跨區錯配及過期樣板版本', async () => {
      const { baseBranch, ticketBranchPattern, lines, targets } = updatedA
      const data = { name: `${originalA.name}-rejected`, baseBranch, ticketBranchPattern, lines, targets,
        expectedVersion: updatedA.version }
      await api(pageB, template(workspaceA, originalA), 403, { method: 'PUT', data, code: 'forbidden' })
      await api(pageB, template(workspaceB, originalA), 404, {
        method: 'PUT', data, csrf: userB.csrfToken, code: 'not_found',
      })
      const stale = await api(pageB, template(workspaceA, originalA), 409, {
        method: 'PUT', data: { ...data, expectedVersion: originalA.version }, csrf: userB.csrfToken, code: 'version_conflict',
      })
      check(stale.body.currentVersion === updatedA.version, '版本衝突須回傳實際最新版')
      const { body } = await api(pageB, templates(workspaceA), 200)
      check(body?.templates?.length === 1 && body.templates[0].name === updatedA.name &&
        body.templates[0].version === updatedA.version, '遭拒的寫入須保留原樣板及版本')
    })

    await step('AUTH-02、AUTH-05 登出後原 Cookie 與受保護 API 回 401', async () => {
      const [cookie] = (await pageB.context().cookies(apiURL('session').href)).filter(c => c.name === sessionCookie)
      check(cookie?.path === base.pathname && cookie.secure && cookie.httpOnly && cookie.sameSite === 'Lax',
        'Session Cookie 須設為部署路徑、Secure、HttpOnly 與 SameSite=Lax')
      await probe.context().addCookies([cookie])
      const { body } = await api(probe, 'session', 200)
      check(body?.user?.id === userB.user.id, '重送 Cookie 在登出前須取得 B 的 session')

      await logout(pageB)
      for (const page of [pageB, probe]) {
        await api(page, 'workspaces', 401, { code: 'unauthenticated' })
        await api(page, 'session', 401, { code: 'unauthenticated' })
      }
      await pageB.goto(deepLink.href)
      await expect(loginTitle(pageB)).toBeVisible()
      await expect(pageB).toHaveURL(deepLink.href)
      await logout(pageA)
    })
    console.log(`ID5 瀏覽器驗收通過  ${runID}`)
  } finally {
    await browser.close()
  }
}

try {
  const { values } = parseArgs({ options: {
    help: { type: 'boolean', short: 'h' },
    'base-url': { type: 'string' }, issuer: { type: 'string' }, 'edge-cert': { type: 'string' },
    'accounts-file': { type: 'string' }, 'old-token-file': { type: 'string' },
  } })
  if (values.help) console.log(usage)
  else await runAcceptance(loadConfig(values))
} catch (error) {
  // Playwright 例外可能含表單輸入值、回呼參數或 session 內容。
  const detail = error instanceof AcceptanceError ? error.message : '驗收入口執行失敗，請核對 --help 與本機 Playwright 安裝'
  console.error(`失敗  ${detail}`)
  process.exitCode = 1
}
