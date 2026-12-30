/**
 * An amount as a person reads it, to look for in a page: a space matches any white space, and ’ any
 * character, because systems group thousands differently. With several parts, anything may come between them.
 */
export const amount = (...parts: string[]) =>
  new RegExp(parts.map((part) => part.split(' ').map(RegExp.escape).join('\\s').replaceAll('’', '.')).join('.*'))
