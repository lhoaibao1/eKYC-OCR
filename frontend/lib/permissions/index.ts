export function allowed(permissions: Record<string, string> | undefined, key: string): boolean {
  return Boolean(permissions && permissions[key])
}
