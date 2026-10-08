export const tenantModules: Record<string, string> = {
  "/dashboard": "dashboard",
  "/campaigns": "campaigns",
  "/user_manager/members": "publishers",
  "/user_manager/groups": "publishers",
  "/setting/kyc": "publishers",
  "/partner/advertisers": "advertisers",
  "/partner/projects": "projects",
  "/tracking": "tracking",
  "/report/clicks": "clicks",
  "/report/leads": "leads",
  "/report/deeplink": "leads",
  "/report/orders": "conversions",
  "/report/summary": "reports",
  "/report/summary/campaigns": "reports",
  "/report/summary/publishers": "reports",
  "/report/summary/conversions": "reports",
  "/report/summary/revenue": "reports",
  "/payment/finance": "finance",
  "/payment/commission": "finance",
  "/payment/ledger": "finance",
  "/payment/payouts": "payments",
  "/postback": "postback",
  "/utm": "utm",
  "/deeplink": "deeplink",
  "/notifications": "notifications",
  "/tools": "audit",
  "/tools/postback-tester": "postback",
  "/tools/link-checker": "tracking",
  "/setting": "white_label",
  // Under /setting but not part of white-label: always open (permissions still apply).
  "/setting/security": "",
  "/setting/access": "",
}

export function moduleForPath(path: string): string | undefined {
  if (path in tenantModules) return tenantModules[path] || undefined
  const match = Object.keys(tenantModules)
    .sort((a, b) => b.length - a.length)
    .find((prefix) => path.startsWith(`${prefix}/`))
  return match ? tenantModules[match] || undefined : undefined
}
