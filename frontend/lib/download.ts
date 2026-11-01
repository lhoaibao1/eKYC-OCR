/** Fetches a file from the API (signed-in) and saves it under the name the server gives. */
export async function downloadFile(path: string, fallback: string, headers?: Record<string, string>) {
  const res = await fetch(path, { credentials: "include", headers })
  if (!res.ok) {
    const payload = await res.json().catch(() => ({}))
    throw new Error(payload?.error?.message || "Không tải được file")
  }
  const blob = await res.blob()
  const file = /filename="([^"]+)"/.exec(res.headers.get("content-disposition") ?? "")?.[1] ?? fallback
  const url = URL.createObjectURL(blob)
  const a = document.createElement("a")
  a.href = url
  a.download = file
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 2000)
}
