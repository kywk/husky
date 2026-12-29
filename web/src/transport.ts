export function sendRequest(path: string, options: RequestInit) {
  return fetch(import.meta.env.BASE_URL + path, options)
}
