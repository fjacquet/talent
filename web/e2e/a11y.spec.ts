// Every screen of the app: no violation of axe and no sideways scroll, light and dark, on both sizes.
import type { Page } from '@playwright/test'
import en from '../src/i18n/en.json' with { type: 'json' }
import fr from '../src/i18n/fr.json' with { type: 'json' }
import { accessible, account, call, categories, day, member, operation, share, spaceId, start, tour } from './app'
import { camt, csv, iban, otherIban } from './bank-files'
import { button, expect, test, title, type Server } from './fixtures'

const chf = (amount: string) => ({ amount, currency: 'CHF' })

for (const [language, texts, locale] of [['fr', fr, 'fr-CH'], ['en', en, 'en-GB']] as const) {
  /** The text of the interface, with its values filled in. */
  const t = (key: keyof typeof fr, values: Record<string, string> = {}) =>
    texts[key].replace(/\{\{(\w+)\}\}/g, (_, name) => values[name])

  test.describe(language, () => {
    test.use({ locale })

    async function books(page: Page, server: Server) {
      // The fixtures sign up in French.
      await page.addInitScript((chosen) => localStorage.getItem('talent.language') ?? localStorage.setItem('talent.language', chosen), 'fr')
      await start(page, server)
      await page.evaluate((chosen) => localStorage.setItem('talent.language', chosen), language)
      await page.reload()
      const space = await spaceId(page)
      const courant = (await account(page, space, 'Courant', 'CHF', '1000')).id
      const epargne = (await account(page, space, 'Épargne', 'CHF', '0', 'savings')).id
      const euros = (await account(page, space, 'Euros', 'EUR', '30', 'savings')).id
      const c = await categories(page, space)
      return { space, courant, epargne, euros, c }
    }

    const nav = (page: Page, key: 'navAccounts' | 'navSettings' | 'navOperations') =>
      page.getByRole('navigation').getByRole('link', { name: t(key) })

    test('before and around the app', async ({ page, server, authenticator }) => {
      test.slow()
      await tour(page, server, authenticator, language === 'en', (screen) => accessible(page, screen))
    })

    test('accounts and settings', async ({ page, server, authenticator: _ }) => {
      test.slow()
      const { space, courant } = await books(page, server)
      await operation(page, space, courant, '-5', 'CHF', { payee: 'Marché' })
      // A backup long past: its warning shows on the home and in the settings.
      server.sql("INSERT INTO talent.last_backup (at) VALUES (now() - interval '5 days')")
      await page.goto('/')
      await expect(page.locator('.shortcuts li').first()).toBeVisible()
      await accessible(page, 'home')
      await nav(page, 'navAccounts').click()
      await button(page, t('changeOrder')).click()
      await accessible(page, 'accounts')
      await page.getByRole('link', { name: t('newAccount') }).click()
      await button(page, t('createAccount')).click()
      await accessible(page, 'new account')
      await page.goto(`/accounts/${courant}`)
      // The list, and the same operation under the curve, which comes after it.
      await expect(page.locator('li.op')).toHaveCount(2)
      await accessible(page, 'account')
      await page.getByRole('link', { name: t('editAccount') }).click()
      await expect(title(page, 'Courant')).toBeVisible()
      await accessible(page, 'account forms')
      await button(page, t('closeAccount')).first().click()
      await accessible(page, 'close')
      await page.keyboard.press('Escape')

      await nav(page, 'navSettings').click()
      await expect(page.getByRole('list', { name: t('passkeys') }).getByRole('listitem')).toHaveCount(1)
      await page.getByText(t('iconLicence')).click()
      await expect(page.getByRole('link', { name: t('privacyLink') })).toHaveAttribute('href', 'https://fjacquet.github.io/talent/vie-privee/')
      await accessible(page, 'settings')
      // The next test of this server starts without a backup again.
      server.sql('DELETE FROM talent.last_backup')
      await button(page, t('showShortcuts')).click()
      await accessible(page, 'shortcuts')
      await page.keyboard.press('Escape')
      await button(page, t('newCodes')).click()
      await accessible(page, 'new codes')
      await page.keyboard.press('Escape')
      await page.getByRole('link', { name: t('categories') }).click()
      // A starting category, in the language of the interface.
      const alimentation = language === 'en' ? 'Food' : 'Alimentation'
      const food = page.getByRole('button', { name: `${alimentation} ${t('sense_expense')}` })
      await expect(food).toBeVisible()
      await accessible(page, 'categories')
      await button(page, t('newCategory')).click()
      await accessible(page, 'category')
      await page.keyboard.press('Escape')
      await food.click()
      await page.getByRole('dialog').getByRole('button', { name: t('delete') }).click()
      await accessible(page, 'delete category')
      await page.goto('/settings/known-names')
      await button(page, t('knownNamesAdd')).click()
      await accessible(page, 'new known name')
      await page.getByRole('dialog').getByLabel(t('knownNamesText')).fill('Marché')
      await page.getByRole('dialog').getByLabel(t('category')).selectOption({ label: alimentation })
      await page.getByRole('dialog').getByRole('button', { name: t('save') }).click()
      await expect(page.getByRole('button', { name: /^Marché/ })).toBeVisible()
      await accessible(page, 'known names')
    })

    test('entry and transfer', async ({ page, server, authenticator: _ }) => {
      test.slow()
      const { space, courant, euros, c } = await books(page, server)
      await operation(page, space, courant, '-20', 'CHF', { payee: 'Boulangerie', category: c['Alimentation'] })
      const amount = page.locator('#amount')
      await page.goto('/operations/new')
      await expect(amount).toBeFocused()
      await accessible(page, 'entry')
      await amount.fill('48 EUR')
      await page.getByText(t('moreDetails')).click()
      await accessible(page, 'entry with an error and details')
      await button(page, t('others')).click()
      await accessible(page, 'category picker')
      await page.keyboard.press('Escape')
      await button(page, `${t('split')} ${t('oneCategory')}`).click()
      await accessible(page, 'split')
      await amount.fill('5')
      await page.getByLabel(t('payeeExpense')).fill('Nouveau')
      await button(page, t('oneCategory')).click()
      await button(page, t('save')).click()
      await expect(page.getByRole('heading', { name: t('logoQuestion', { name: 'Nouveau' }) })).toBeVisible()
      await accessible(page, 'after saving')

      await page.goto('/operations/new')
      await page.getByRole('radio', { name: t('transfer') }).check({ force: true })
      await accessible(page, 'transfer')
      await page.getByRole('combobox', { name: new RegExp(`^${t('to')}`) }).selectOption(euros)
      await amount.fill('500')
      await page.getByLabel(t('received', { currency: 'EUR' })).fill('532,10'.replace(',', language === 'fr' ? ',' : '.'))
      await accessible(page, 'exchange')
    })

    test('operations', async ({ page, server, browser, authenticator: _ }) => {
      test.slow()
      const { space, courant, epargne, c } = await books(page, server)
      const noe = await member(page, server, browser)
      await share(page, space, courant, noe.id)
      const split = crypto.randomUUID()
      await call(page, 'POST', `/spaces/${space}/operations`, {
        id: split, account_id: courant, amount: chf('-100'), operated_on: day(), payee: 'Marché du Pont', note: 'Repas',
        splits: [{ category_id: c['Alimentation'], amount: chf('-70') }, { category_id: c['Cadeaux'], amount: chf('-30') }],
      })
      await operation(page, space, courant, '-7', 'CHF', { payee: 'Loyer', date: day(3) })
      const ids = { id: crypto.randomUUID(), out_id: crypto.randomUUID(), in_id: crypto.randomUUID() }
      await call(page, 'POST', `/spaces/${space}/transfers`, { ...ids, from: courant, to: epargne, sent: chf('50'), received: chf('50'), date: day(-1) })

      await page.goto('/operations?q=a')
      await accessible(page, 'operations')
      await button(page, t('filters')).click()
      await accessible(page, 'filters')
      await page.goto('/operations?q=rien')
      await expect(page.getByRole('heading', { name: t('noMatch') })).toBeVisible()
      await accessible(page, 'no match')
      await page.goto(`/operations/${split}`)
      await expect(page.locator('.history li')).not.toHaveCount(0)
      await accessible(page, 'detail')
      await page.goto(`/operations/${ids.out_id}`)
      await expect(page.locator('.history li')).not.toHaveCount(0)
      await accessible(page, 'transfer detail')
      await button(page, t('delete')).click()
      await expect(page.getByRole('dialog').getByRole('listitem')).toHaveCount(2)
      await accessible(page, 'delete')
      await page.keyboard.press('Escape')
      await page.goto('/operations')
      await button(page, t('undo')).click()
      await expect(page.getByRole('dialog').getByRole('button', { name: t('undo') })).toBeVisible()
      await accessible(page, 'undo')
      await page.goto(`/operations/${ids.in_id}/edit`)
      await expect(page.locator('#amount')).toHaveValue(/50/)
      await accessible(page, 'transfer correction')

      await page.goto(`/operations/${split}/edit`)
      await expect(page.locator('#amount')).toHaveValue(/100/)
      await call(noe.page, 'PATCH', `/spaces/${space}/operations/${split}`, { version: 1, note: 'autre' })
      await page.getByText(t('moreDetails')).click()
      await page.getByLabel(t('note'), { exact: true }).fill('mienne')
      await button(page, t('save')).click()
      await expect(page.getByRole('dialog', { name: t('conflictBy', { name: 'Noé' }) })).toBeVisible()
      await accessible(page, 'conflict')
      await page.keyboard.press('Escape')
      await call(noe.page, 'DELETE', `/spaces/${space}/operations/${split}`, { version: 2 })
      await button(page, t('save')).click()
      await expect(page.getByRole('dialog', { name: t('deletedMeanwhile') })).toBeVisible()
      await accessible(page, 'deleted meanwhile')
      await noe.context.close()
    })

    test('search filters, payees, lines to sort out, linking and export', async ({ page, server, authenticator: _ }) => {
      test.slow()
      const { space, c } = await books(page, server)
      const bank = (
        await call(page, 'POST', `/spaces/${space}/accounts`, {
          name: 'Banque', type: 'current', currency: 'CHF', iban, opening_balance: chf('1000'), opening_date: '2020-01-01',
        })
      ).id
      // A line of the bank that nothing is linked to any more, and an operation that could be.
      const file = camt('file', iban, [[3, '-49.50', 'Epicerie du Coin']])
      await call(page, 'POST', `/spaces/${space}/imports`, { name: file.name, data: file.buffer.toString('base64') })
      const preview = await call<{ digest: string }>(page, 'GET', `/spaces/${space}/imports/preview`)
      await call(page, 'POST', `/spaces/${space}/imports/preview/commit`, { digest: preview.digest })
      const [imported] = (await call<{ operations: { id: string; version: number }[] }>(page, 'GET', `/spaces/${space}/operations?account=${bank}`)).operations
      const detached = await call<{ version: number }>(page, 'POST', `/spaces/${space}/operations/${imported.id}/detach`, { version: imported.version })
      await call(page, 'DELETE', `/spaces/${space}/operations/${imported.id}`, { version: detached.version })
      await operation(page, space, bank, '-50', 'CHF', { payee: 'Courses', date: day(-2), category: c['Alimentation'] })
      await operation(page, space, bank, '-8', 'CHF', { payee: 'Boulangerie', date: day(-1) })

      await page.goto('/operations')
      await button(page, t('filters')).click()
      await expect(page.getByRole('dialog', { name: t('filters') })).toBeVisible()
      await accessible(page, 'search filters')
      await page.keyboard.press('Escape')

      await page.goto('/settings/payees')
      await expect(title(page, t('payees'))).toBeVisible()
      await accessible(page, 'payees')
      await page.getByRole('button', { name: /Boulangerie/ }).click()
      await expect(page.getByRole('dialog')).toBeVisible()
      await accessible(page, 'a payee')
      await page.keyboard.press('Escape')

      await page.goto(`/accounts/${bank}/lines`)
      await expect(title(page, t('linesTitle'))).toBeVisible()
      await expect(page.getByText('Epicerie du Coin')).toBeVisible()
      await accessible(page, 'lines to sort out')
      await page.locator('main a[href*="/lines/"]').first().click()
      await expect(title(page, t('lineTitle'))).toBeVisible()
      await page.getByRole('checkbox', { name: /Courses/ }).check()
      await accessible(page, 'linking')

      await page.goto('/settings/export')
      await expect(title(page, t('exportTitle'))).toBeVisible()
      await accessible(page, 'export')
    })

    test('the screens of the import', async ({ page, server, authenticator: _ }) => {
      test.slow()
      const { space, c } = await books(page, server)
      const bank = (
        await call(page, 'POST', `/spaces/${space}/accounts`, {
          name: 'Banque', type: 'current', currency: 'CHF', iban, opening_balance: chf('100'), opening_date: '2020-01-01',
        })
      ).id
      await operation(page, space, bank, '-20', 'CHF', { payee: 'Boulangerie', category: c['Alimentation'], date: day(-4) })
      await operation(page, space, bank, '-20', 'CHF', { payee: 'Kiosque', date: day(-2) })
      const input = page.getByLabel(t('importChoose'))
      const commit = page.locator('.commit button')
      await page.goto('/import')
      await expect(page.getByText(t('importNone'))).toBeVisible()
      await accessible(page, 'choose')
      await input.setInputFiles(csv('a.csv', [[6, '-48.20', 'Boulangerie'], [5, '12,4O', 'Illisible']]))
      await expect(title(page, t('importColumns'))).toBeVisible()
      await page.getByLabel(t('importCurrency')).selectOption('CHF')
      await accessible(page, 'columns')
      await input.page().goto('/import')
      await input.setInputFiles(camt('nouveau.xml', otherIban, [[9, '-10.00', 'Kiosque']], '50.00'))
      await expect(title(page, t('newAccount'))).toBeVisible()
      await accessible(page, 'account of a file')
      await button(page, t('importExisting')).click()
      await accessible(page, 'existing account of a file')

      await page.goto('/import')
      await input.setInputFiles(
        camt('mois.xml', iban, [[3, '-20.00', 'Epicerie'], [3, '-5.00', 'Kiosque'], [2, '-7.00', 'Librairie']], '100.00'),
      )
      await expect(page.locator('.doubt')).toHaveCount(1)
      await accessible(page, 'check')
      await page.getByRole('button', { name: /Librairie/ }).click()
      await accessible(page, 'row of a file')
      await button(page, t('done')).click()
      await page.goto('/import')
      await expect(page.getByRole('heading', { name: t('importPending', { file: 'mois.xml' }) })).toBeVisible()
      await accessible(page, 'pending import')
      await page.getByRole('link', { name: t('importContinue') }).click()
      await page.locator('.doubt input').first().check()
      await expect(commit).toHaveAttribute('aria-disabled', 'false')
      await commit.click()
      await expect(title(page, t('importDone'))).toBeVisible()
      await expect(page.locator('.balances')).toHaveCount(1)
      await accessible(page, 'imported')
      await button(page, t('importUndoThis')).click()
      await accessible(page, 'cancel an import')
      await button(page, t('keep')).click()
      await page.goto('/import')
      await expect(page.locator('.imports li')).toHaveCount(1)
      await accessible(page, 'past imports')
      await page.goto('/operations')
      await button(page, t('undo')).click()
      await expect(page.getByRole('dialog').getByRole('button', { name: t('undo') })).toBeVisible()
      await accessible(page, 'undo an import')
      await page.keyboard.press('Escape')
      await page.goto('/operations?only=uncategorised')
      await page.getByRole('link', { name: /Librairie/ }).click()
      await expect(page.getByText(t('bankText'))).toBeVisible()
      await accessible(page, 'operation from the bank')
    })

    // Without a service worker, so that the test can hold and lose a request.
    test.describe(() => {
      test.use({ serviceWorkers: 'block' })
      test('empty, loading and failed list', async ({ page, server, authenticator: _ }) => {
        await books(page, server)
        let lose = () => {}
        const held = new Promise<void>((resolve) => (lose = resolve))
        await page.route('**/operations?*', async (route) => {
          await held
          // An answer that is an error: without an answer at all, the copy of the device would be read.
          await route.fulfill({ status: 500, contentType: 'application/problem+json', body: '{"type":"about:blank","title":"","status":500,"code":"internal"}' })
        })
        await nav(page, 'navOperations').click()
        await expect(page.getByRole('status').filter({ hasText: t('loadingOperations') })).toBeVisible()
        await accessible(page, 'loading list')
        lose()
        await expect(page.getByRole('heading', { name: t('listFailed') })).toBeVisible()
        await accessible(page, 'failed list')
        await page.unroute('**/operations?*')
        await button(page, t('retry')).click()
        await expect(page.getByText(t('noOperation'))).toBeVisible()
        await accessible(page, 'empty list')
      })
    })
  })
}
