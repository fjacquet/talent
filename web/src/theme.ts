// public/boot.js applies the stored choice before the first paint.
export type Theme = 'system' | 'light' | 'dark'

export const theme = () => (document.documentElement.dataset.theme ?? 'system') as Theme

export function chooseTheme(choice: Theme) {
  if (choice === 'system') delete document.documentElement.dataset.theme
  else document.documentElement.dataset.theme = choice
  try {
    localStorage.setItem('talent.theme', choice)
  } catch {
    // Not remembered, but applied.
  }
}
