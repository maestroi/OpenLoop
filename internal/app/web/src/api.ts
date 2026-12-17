// Thin fetch helpers. Cookies carry the login; POSTs need the X-OpenLoop header the server checks.
export class ApiError extends Error {
  constructor(public status: number, message: string) { super(message) }
}

async function check(r: Response): Promise<Response> {
  if (!r.ok) {
    let msg = r.statusText
    try { msg = (await r.json()).error ?? msg } catch { /* not JSON */ }
    if (r.status === 401) location.href = '/login'
    throw new ApiError(r.status, msg)
  }
  return r
}

export const enc = encodeURIComponent
export const projectPath = (name: string, rest = '') => `/api/projects/${enc(name)}${rest}`

export async function getJSON<T>(path: string): Promise<T> {
  return (await check(await fetch(path, { credentials: 'same-origin' }))).json()
}

export async function getText(path: string): Promise<string> {
  return (await check(await fetch(path, { credentials: 'same-origin' }))).text()
}

export async function post<T = unknown>(path: string, body?: unknown): Promise<T> {
  const r = await fetch(path, {
    method: 'POST', credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json', 'X-OpenLoop': '1' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  return (await check(r)).json()
}

// postRaw sends a file as the raw request body (the assets endpoint).
export async function postRaw<T = unknown>(path: string, body: Blob): Promise<T> {
  return (await check(await fetch(path, { method: 'POST', credentials: 'same-origin', headers: { 'X-OpenLoop': '1' }, body }))).json()
}
