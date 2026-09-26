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
  "/app/finance": "finance",
  "/app/payments": "payments",
  "/app/postback": "postback",
  "/app/utm": "utm",
  "/app/deeplink": "deeplink",
  "/app/notifications": "notifications",
  "/app/tools": "audit",
  "/app/settings": "white_label",
}

export function moduleForPath(path: string): string | undefined {
  return tenantModules[path]
}
