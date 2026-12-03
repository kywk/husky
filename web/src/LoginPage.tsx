import './login.css'
import { useEffect } from 'react'
import type { ReactNode } from 'react'
import illustration from './assets/login-art.webp'
import mark from './assets/mark.svg'

export function LoginPage({ description, children }: { description: string; children: ReactNode }) {
  useEffect(() => { document.title = '登入工作區 · Husky' }, [])

  return <main className="brand-login">
    <div className="brand-login-layout">
      <div className="brand-login-visual">
        <div className="brand-login-name"><img src={mark} width={38} height={38} alt="" />Husky</div>
        <img className="brand-login-art" src={illustration} width={1216} height={790} alt="" />
        <p className="brand-login-caption">專案部署工作台</p>
      </div>
      <div className="brand-login-panel">
        <section className="brand-login-actions" aria-labelledby="login-heading">
          <h1 id="login-heading">登入工作區</h1>
          <p>{description}</p>
          {children}
        </section>
      </div>
    </div>
  </main>
}
