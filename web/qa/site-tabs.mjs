// Run against the output of scripts/ci/pages.sh served over HTTP.
import assert from 'node:assert/strict'
import { chromium } from 'playwright'

const url = process.argv[2]
assert(url, 'Usage: node web/qa/site-tabs.mjs <site-url>')
const browser = await chromium.launch({ channel: process.env.PLAYWRIGHT_CHROMIUM_CHANNEL })
try {
  for (const width of [1440, 1101, 961, 390, 320]) {
    const page = await browser.newPage({
      viewport: { width, height: width === 1440 ? 900 : 844 },
      reducedMotion: width === 1440 ? 'no-preference' : 'reduce',
    })
    page.setDefaultTimeout(4500)
    const errors = []
    page.on('pageerror', error => errors.push(error.message))
    await page.goto(url)
    const css = (selector, property) => page.locator(selector).first()
      .evaluate((element, key) => getComputedStyle(element)[key], property)
    assert.equal(await css('.ticket-route code', 'animationName'), width === 1440 ? 'deploy' : 'none')
    const capture = process.env.HUSKY_UI_SCREENS
    if (capture && [1440, 390].includes(width)) await page.screenshot({ path: capture + '/' + width + '-hero.png' })
    const demo = page.frameLocator('#preview iframe')
    const tabs = page.getByRole('tab')
    const views = ['.mx-home', '.mx-project', '.hb-board', '.rl-node', '.hp-content']
    assert.equal(await tabs.count(), views.length)
    for (const lang of ['en', 'zh-TW']) {
      if (lang !== 'en') {
        const menu = page.locator('#nav-toggle')
        if (await menu.isVisible()) await menu.click()
        await page.locator('[data-locale="zh-TW"]').click()
        await page.keyboard.press('Escape')
        assert.equal(await page.locator('html').getAttribute('lang'), 'zh-Hant-TW')
      }
      assert.equal(await css('.site-header', 'height'), '64px')
      assert.equal(await css('.site-brand img', 'width'), '34px')
      assert.equal(await css('.site-brand', 'fontWeight'), '750')
      assert.equal(await css('.container', 'width'), Math.min(1280, width - 48) + 'px')
      for (const [selector, size, weight] of [
        ['body', 14, 400], ['.hero-lead', 15.68, 400], ['h3', 16, 700],
        ['.nav-links a', 14, 600], ['.locale-btn', 12, 600], ['.button.lg', 14, 600],
        ['.preview-caption', 12, 400], ['pre code', 13, 400], ['[role=tab]', 14.4, 600],
        ['h1', Math.max(28, Math.min(42.4, 19.2 + width * .02)), 700],
        ['h2', Math.max(20.8, Math.min(27.2, 16.8 + width * .009)), 700],
      ]) {
        assert(Math.abs(parseFloat(await css(selector, 'fontSize')) - size) < .01, selector)
        assert.equal(await css(selector, 'fontWeight'), String(weight), selector)
      }
      assert.equal(await css('.tablist', 'columnGap'), '5.6px')
      assert.equal(await css('[role=tab]', 'minHeight'), '44px')
      assert.equal(await css('body', 'lineHeight'), '22.4px')
      assert.equal(await css('pre code', 'lineHeight'), '20.8px')
      assert.equal(await tabs.evaluateAll(items => items.filter(el => el.tabIndex === 0).length), 1)
      await tabs.first().click()
      for (const [i, selector] of views.entries()) {
        if (i) await tabs.nth(i - 1).press('ArrowRight')
        assert.equal(await tabs.nth(i).getAttribute('aria-selected'), 'true')
        await demo.locator(selector).first().waitFor()
        assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), width + ' page')
        const overflow = await demo.locator('html').evaluate(el => el.scrollWidth - el.clientWidth)
        assert.equal(overflow, 0, selector)
        assert.equal(await tabs.nth(i).evaluate(el => getComputedStyle(el, '::after').borderBottomWidth), '3px')
        if (capture && [1440, 390].includes(width) && lang === 'zh-TW') {
          await page.locator('#workbench').evaluate(el => el.scrollIntoView({ behavior: 'instant' }))
          await page.screenshot({ path: capture + '/' + width + '-' + i + '.png' })
        }
        console.log(width, lang, selector, 'OK')
        if (i === 0) {
          await demo.locator('.mx-ticket').first().click()
          await demo.locator('dialog[open]').waitFor()
          await page.keyboard.press('Escape')
        }
        if (i === 1) await demo.locator('.mx-summary input').click()
        if (i === 2) {
          const search = demo.locator('#board-search')
          await search.fill('COM-246')
          assert.equal(await demo.locator('.hb-card:visible').count(), 1)
          await search.clear()
          await demo.locator('.hb-flow').first().click()
          await demo.locator('.hp-content').waitFor()
          assert.equal(await tabs.last().getAttribute('aria-selected'), 'true')
          await tabs.nth(2).click()
        }
        if (i === 4) {
          await demo.locator('[data-do="simulate"]').click()
          await demo.locator('dialog[open]').waitFor()
          await page.keyboard.press('Escape')
        }
        if (i === 3) await demo.locator('.rl-node').last().click()
      }
      await tabs.last().press('Home')
      await tabs.first().press('ArrowLeft')
      await tabs.last().press('ArrowRight')
      await tabs.first().press('End')
      assert.equal(await tabs.last().getAttribute('aria-selected'), 'true')
    }
    assert.deepEqual(errors, [])
    await page.close()
  }
} finally {
  await browser.close()
}
