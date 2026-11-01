// Addresses follow the menu folders (owner, 2026-10-01): Báo cáo → /report, Advertiser → /partner,
// Tài chính → /payment, Đội nhóm → /user_manager, Hệ thống → /setting. Old addresses (bookmarks, emails, Zalo
// messages, saved menus) still work: they are redirected here, on the server and in the app.
// Plain data, no Nuxt imports: nuxt.config.ts reads it too.
export const routeMoves: [from: string, to: string][] = [
  ["/conversions", "/report/orders"],
  ["/clicks", "/report/clicks"],
  ["/leads", "/report/leads"],
  ["/lost-orders", "/report/lost-orders"],
  ["/reports", "/report/summary"],
  ["/advertisers", "/partner/advertisers"],
  ["/projects", "/partner/projects"],
  ["/commission", "/payment/commission"],
  ["/payments", "/payment/payouts"],
  ["/wallet", "/payment/wallet"],
  ["/finance", "/payment/finance"],
  ["/ledger", "/payment/ledger"],
  ["/publishers", "/user_manager/members"],
  ["/groups", "/user_manager/groups"],
  ["/contracts", "/user_manager/contracts"],
  ["/kyc", "/setting/kyc"],
  ["/access", "/setting/access"],
  ["/security", "/setting/security"],
  ["/settings/access", "/setting/access"],
  ["/settings/security", "/setting/security"],
  ["/appearance", "/setting/appearance"],
  ["/settings", "/setting"],
  ["/account/api-key", "/integration"], // the old personal API key page; keys now live in Tích hợp API (2026-10-19)
]

/** The new address for an old one (same tail, query kept by the caller), or null when it did not move. */
export function movedPath(path: string): string | null {
  for (const [from, to] of [...routeMoves].sort((a, b) => b[0].length - a[0].length)) {
    if (path === from) return to
    if (path.startsWith(`${from}/`)) return to + path.slice(from.length)
  }
  return null
}
