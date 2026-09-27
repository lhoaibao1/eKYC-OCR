import { ApiError } from "~/lib/api/client"
import { localizeMessage } from "~/lib/copy"

export { localizeMessage }

export function errorMessage(err: unknown, fallback: string): string {
  if (err instanceof ApiError && err.message) return localizeMessage(err.message)
  return fallback
}
