// After scripts/ci/pages.sh, run node scripts/qa/site-type.mjs [_site].
import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

const { chromium } = createRequire(new URL('../../web/package.json', import.meta.url))('playwright')
const root = resolve(process.argv[2] ?? '_site')
const css = readFileSync(resolve(root, 'styles.css'), 'utf8')
assert.doesNotMatch(css, /(?:font-(?:family|smoothing|synthesis[\w-]*|variant-numeric)|text-rendering)\s*:/i)

const browser = await chromium.launch({ channel: process.env.PLAYWRIGHT_CHROMIUM_CHANNEL })
try {
  for (const width of [1440, 390]) {
    const page = await browser.newPage({ viewport: { width, height: 900 }, reducedMotion: 'reduce' })
    // Serve the built homepage locally, excluding the independent demo document.
    await page.route('**/*', route => {
      const { pathname } = new URL(route.request().url())
      if (pathname.startsWith('/demo/')) return route.fulfill({ body: '', contentType: 'text/html' })
      return route.fulfill({ path: resolve(root, '.' + pathname) })
    })
    await page.goto('http://localhost/index.html')
    // Keep the page behind the open mobile menu and hover fades out of pixel comparisons.
    await page.addStyleTag({ content: 'main, footer { visibility: hidden } .frame-bar * { transition: none !important }' })
    if (width < 1280) await page.click('#nav-toggle')
    for (const locale of ['en', 'zh-TW']) {
      await page.click(`[data-locale="${locale}"]`)
      await page.mouse.move(0, 0)
      const result = await page.evaluate(() => {
        const all = selector => [...document.querySelectorAll(selector)]
        const links = all('.frame-links a, .frame-actions a')
        const native = all('html, body, .frame-bar *, button, input, select, textarea').every(el => {
          const s = getComputedStyle(el)
          return s.webkitFontSmoothing === 'auto' && s.textRendering === 'auto' &&
            s.fontSynthesis === 'weight style small-caps' && s.fontVariantNumeric === 'normal'
        })
        return {
          typography: all('.frame-brand, .frame-links a, .frame-actions a, [data-locale]').every(el => {
            const s = getComputedStyle(el)
            const brand = el.matches('.frame-brand')
            const size = brand ? 20 : el.matches('[data-locale]') ? 12 : 14
            return s.fontFamily === getComputedStyle(document.body).fontFamily &&
              s.fontSize === size + 'px' && s.fontWeight === (brand ? '700' : '600') &&
              Math.abs(parseFloat(s.lineHeight) - size * 1.6) < 0.01 &&
              s.letterSpacing === (brand ? '-0.5px' : 'normal')
          }),
          lang: document.documentElement.lang,
          native,
          brand: getComputedStyle(document.querySelector('.site-header')).backgroundColor,
          github: document.querySelector('.nav-github').innerText.trim(),
          links: links.map(a => {
            const icon = a.querySelector('svg')
            const s = getComputedStyle(icon)
            return a.childElementCount === 2 && a.firstElementChild === icon &&
              a.lastElementChild.matches('span') && a.querySelectorAll('svg').length === 1 &&
              s.width === '18px' && s.height === '18px' && s.margin === '0px' &&
              getComputedStyle(a, '::after').content === 'none'
          }),
          heights: all('.frame-actions > *, [data-locale]').map(el => el.offsetHeight),
          overflow: document.documentElement.scrollWidth - innerWidth,
        }
      })
      assert.deepEqual(result, {
        typography: true, lang: locale === 'en' ? 'en' : 'zh-Hant-TW', native: true, brand: 'rgb(50, 104, 148)',
        github: 'GitHub', links: Array(6).fill(true), heights: [36, 30, 30, 36, 36], overflow: 0,
      })

      // Compare the same glyphs in place against explicit native rendering on this OS.
      const clip = { x: 0, y: 0, width, height: width < 1280 ? 420 : 64 }
      const actual = await page.screenshot({ clip, animations: 'disabled' })
      const reference = await page.addStyleTag({ content: `
        .frame-bar, .frame-bar * {
          font-family: "Inter", "Noto Sans TC", "PingFang TC", "Microsoft JhengHei", system-ui, sans-serif !important;
          font-synthesis: weight style small-caps !important;
          text-rendering: auto !important;
          -webkit-font-smoothing: auto !important;
          line-height: 1.6 !important;
          font-size: 14px !important;
          font-weight: 600 !important;
          letter-spacing: normal !important;
        }
        .frame-bar .frame-brand, .frame-bar .frame-brand span {
          font-size: 20px !important; font-weight: 700 !important; letter-spacing: -0.025em !important;
        }
        .frame-bar [data-locale] { font-size: 12px !important; }
      ` })
      const expected = await page.screenshot({ clip, animations: 'disabled' })
      assert(actual.equals(expected), `${width} ${locale} header differs from native rendering`)
      await reference.evaluate(el => el.remove())
      console.log(width, locale, 'PASS')
    }
    await page.close()
  }
} finally {
  await browser.close()
}
