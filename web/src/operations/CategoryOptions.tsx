// The categories in a native select, one under another set in.
import type { Category } from '../api/queries'

export const optionText = (c: Pick<Category, 'name' | 'parent_id'>) => (c.parent_id ? `\u2003${c.name}` : c.name)

/** `categories` as `tree` orders them. */
export const CategoryOptions = ({ categories }: { categories: Category[] }) =>
  categories.map((c) => (
    <option key={c.id} value={c.id}>
      {optionText(c)}
    </option>
  ))
