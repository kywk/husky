import { messages } from '../src/i18n'
import type { V } from '../src/i18n'

const zh = {
  roles: { 唯讀: '唯讀', 開發: '開發', 管理: '管理' },
  chooseSyntheticIdentityToEnter: '選擇合成身分進入展示工作區。無須帳密，請勿輸入真實資料。',
  signInAs: (name: V) => `以${name}身分登入`,
  aboutThisDemo: '展示說明',
  syntheticDataNeverConnectsOr: (role: V) => `合成資料 · ${role} · 不連線或執行部署 · 重整即重設變更`,
  switchIdentity: '切換身分',
  demo: (role: V) => `展示 · ${role}`,
  signOut: '登出',
  thisActionIsntAvailableIn: '展示版未提供這項操作，不會連線至 GitLab、執行部署或試跑外掛。',
}

const en: typeof zh = {
  roles: { 唯讀: 'Viewer', 開發: 'Developer', 管理: 'Admin' },
  chooseSyntheticIdentityToEnter: 'Choose a synthetic identity to enter the demo workspace. No account is needed. Don’t enter real data.',
  signInAs: (name: V) => `Sign in as ${name}`,
  aboutThisDemo: 'About this demo',
  syntheticDataNeverConnectsOr: (role: V) => `Synthetic data · ${role} · Never connects or deploys · Reload to reset changes`,
  switchIdentity: 'Switch identity',
  demo: (role: V) => `Demo · ${role}`,
  signOut: 'Sign out',
  thisActionIsntAvailableIn: 'This action isn’t available in the demo. It never connects to GitLab, deploys or test-runs plugins.',
}

export const demo = messages(zh, en)
