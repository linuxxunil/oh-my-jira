export class ApiError extends Error {
  constructor(public status: number, public code: string, public params: Record<string, string> = {}, public body: unknown = null) {
    super(code)
  }
}

export async function api<T = unknown>(path: string, init: { method?: string; body?: unknown; form?: FormData } = {}): Promise<T> {
  const headers: Record<string, string> = { 'X-OHJ': '1' }
  if (init.body !== undefined) headers['Content-Type'] = 'application/json'
  const res = await fetch('/api' + path, {
    method: init.method ?? (init.body !== undefined || init.form ? 'POST' : 'GET'),
    headers,
    body: init.form ?? (init.body !== undefined ? JSON.stringify(init.body) : undefined),
  })
  const text = await res.text()
  const data = text ? JSON.parse(text) : null
  if (!res.ok) throw new ApiError(res.status, data?.code ?? String(res.status), data?.params, data)
  return data as T
}
