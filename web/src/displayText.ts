// Keep route and API identifiers intact. Only shorten their visible labels.
export function compactId(value: string | null | undefined) {
  return (value ?? '').replace(/\b([0-9a-f]{8})-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b/gi, '$1...')
}

export function shortName(value: string) {
  const characters = Array.from(compactId(value))
  return characters.length > 32 ? characters.slice(0, 29).join('') + '...' : characters.join('')
}
