export async function request(path: string, body?: unknown) {
  const response = await fetch('/admin/api/' + path, {
    method: body === undefined ? 'GET' : 'POST',
    headers: { 'Content-Type': 'application/json', 'X-AgyBridge': '1' },
    body: JSON.stringify(body),
  })
  if (response.status === 401 && path !== 'login') location.reload()
  return response
}

export async function api(path: string, body?: unknown) {
  const response = await request(path, body)
  const data = await response.json()
  if (!response.ok) throw new Error(data.error?.message || '请求失败')
  return data
}
