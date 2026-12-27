import type { TFunction } from 'i18next'
import type { Category } from '../api/queries'
import type { BudgetLine } from './queries'

export function lineName(line: Pick<BudgetLine, 'category_id' | 'side'>, categories: Map<string, Category>, t: TFunction) {
  const name = line.category_id ? (categories.get(line.category_id)?.name ?? t('noCategory')) : t('otherCategories')
  return line.side === 'received' ? t('receivedLine', { name }) : name
}
