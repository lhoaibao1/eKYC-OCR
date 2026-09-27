export const tenantModules: Record<string, string> = {
  "/app/dashboard": "dashboard",
  "/app/campaigns": "campaigns",
  "/app/publishers": "publishers",
  "/app/advertisers": "advertisers",
  "/app/projects": "projects",
  "/app/tracking": "tracking",
  "/app/clicks": "clicks",
  "/app/leads": "leads",
  "/app/conversions": "conversions",
  "/app/reports": "reports",
  "/app/reports/campaigns": "reports",
  "/app/reports/publishers": "reports",
  "/app/reports/conversions": "reports",
  "/app/reports/revenue": "reports",
  "/app/finance": "finance",
  "/app/commission": "finance",
  "/app/ledger": "finance",
  "/app/payments": "payments",
  "/app/postback": "postback",
  "/app/utm": "utm",
  "/app/deeplink": "deeplink",
  "/app/notifications": "notifications",
  "/app/tools": "audit",
  "/app/tools/postback-tester": "postback",
  "/app/tools/link-checker": "tracking",
  "/app/settings": "white_label",
}

export function moduleForPath(path: string): string | undefined {
  if (tenantModules[path]) return tenantModules[path]
  const match = Object.keys(tenantModules)
    .sort((a, b) => b.length - a.length)
    .find((prefix) => path.startsWith(`${prefix}/`))
  return match ? tenantModules[match] : undefined
}
