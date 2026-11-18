import type { Component } from "vue"
import { navIcon } from "~/lib/navIcons"
import {
  BadgeCheck,
  Banknote,
  BarChart3,
  Bell,
  Building2,
  ExternalLink,
  FolderKanban,
  KeyRound,
  LayoutDashboard,
  Link,
  Megaphone,
  Monitor,
  MousePointerClick,
  Package,
  Palette,
  Radio,
  Receipt,
  RefreshCw,
  ScrollText,
  Settings,
  Shield,
  Tags,
  Users,
  Wallet,
  Webhook,
} from "lucide-vue-next"

export type NavItem = {
  label: string
  to: string
  icon: Component
  iconKey?: string
  module?: string
  permission?: string
  wide?: boolean // only for unit-wide roles (Admin, Sale Admin)
  security?: boolean // admins always; others only when 2-step sign-in is on for them to set up
  inSettings?: boolean // reached from the Settings hub, not from the menu (still named in the breadcrumb)
  role?: string // only members holding this role (Tích hợp API: "partner")…
  roleOrAdmin?: boolean // …or unit-wide admins with settings.manage (they work for the Partner)
  uatOnly?: boolean // only on uat-app.3rdvn.io.vn (Phát hành: UAT decides what goes to Prod)
  feature?: string // a release switch (config/release-items.json) that must be on
}

export type NavGroup = { label: string; items: NavItem[] }

// Every tenant page that can appear in the menu. Where it sits (top level or inside a folder) comes from
// defaultTenantMenu or the layout a tenant saved in Settings.
export const tenantNav: NavGroup[] = [
  {
    label: "Affiliate",
    items: [
      { label: "Tổng quan", to: "/dashboard", icon: navIcon("dashboard"), iconKey: "dashboard", module: "dashboard" },
      { label: "Trợ lý Ember", to: "/assistant", icon: navIcon("message"), iconKey: "message", inSettings: true },
      { label: "Chiến dịch", to: "/campaigns", icon: navIcon("megaphone"), iconKey: "megaphone", module: "campaigns", permission: "campaigns.read" },
      { label: "Tạo link", to: "/tracking", icon: navIcon("link"), iconKey: "link", module: "tracking", permission: "tracking.manage" },
      { label: "Đơn hàng", to: "/report/orders", icon: navIcon("cart"), iconKey: "cart", module: "conversions", permission: "conversions.read" },
      { label: "Click", to: "/report/clicks", icon: navIcon("pointer"), iconKey: "pointer", module: "clicks", permission: "clicks.read" },
      { label: "Báo cáo nguồn", to: "/report/sources", icon: navIcon("target"), iconKey: "target", module: "clicks", permission: "clicks.read", feature: "bao_cao_nguon" },
      { label: "Lead FE Credit", to: "/report/deeplink", icon: navIcon("link"), iconKey: "link", module: "leads", permission: "fe_leads.read" },
      { label: "Lead", to: "/report/leads", icon: navIcon("user-plus"), iconKey: "user-plus", module: "leads", permission: "leads.manage" },
      { label: "Báo mất đơn", to: "/report/lost-orders", icon: navIcon("package-x"), iconKey: "package-x", module: "leads", permission: "leads.read|lost_orders.manage" },
    ],
  },
  {
    label: "Nguồn",
    items: [
      { label: "Advertiser", to: "/partner/advertisers", icon: navIcon("building"), iconKey: "building", module: "advertisers", permission: "advertisers.read" },
      { label: "Publisher tham gia", to: "/partner/participants", icon: navIcon("users"), iconKey: "users", module: "campaigns", permission: "campaigns.manage" },
      { label: "Thành viên", to: "/user_manager/members", icon: navIcon("users"), iconKey: "users", module: "publishers", permission: "publishers.read" },
      { label: "Kênh · Vùng · Team", to: "/user_manager/groups", icon: navIcon("network"), iconKey: "network", module: "publishers", permission: "publishers.manage" },
      { label: "Hợp đồng", to: "/user_manager/contracts", icon: navIcon("file"), iconKey: "file", module: "publishers", permission: "publishers.manage" },
      { label: "Duyệt định danh", to: "/setting/kyc", icon: navIcon("badge"), iconKey: "badge", module: "publishers", permission: "publishers.manage", wide: true },
    ],
  },
  {
    label: "Tiền",
    items: [
      { label: "Đối soát", to: "/doi-soat", icon: navIcon("chart"), iconKey: "chart", module: "finance", permission: "reconcile.read", feature: "doi_soat" },
      // Tài chính by task (owner, 2026-10-20: "Thanh toán và cả cái Tài chính nó đang rối"). The old estimate by
      // order price (/payment/commission) is no longer in the menu; its page stays for anyone with the link.
      { label: "Nạp hoa hồng", to: "/payment/credits", icon: navIcon("coins"), iconKey: "coins", module: "payments", permission: "payments.manage" },
      { label: "Duyệt rút tiền", to: "/payment/payouts", icon: navIcon("banknote"), iconKey: "banknote", module: "payments", permission: "payments.manage" },
      { label: "Số dư thành viên", to: "/payment/balances", icon: navIcon("wallet"), iconKey: "wallet", module: "payments", permission: "payments.manage" },
      { label: "Ví", to: "/payment/wallet", icon: navIcon("banknote"), iconKey: "banknote", module: "payments", permission: "wallet.withdraw" },
      { label: "Khoán hoa hồng", to: "/payment/commission/pricing", icon: navIcon("coins"), iconKey: "coins", permission: "commission.pricing", wide: true },
      { label: "Chia hoa hồng", to: "/payment/commission/split", icon: navIcon("network"), iconKey: "network", permission: "commission.split" },
    ],
  },
  {
    label: "Hệ thống",
    items: [
      { label: "Thông báo", to: "/notifications", icon: navIcon("bell"), iconKey: "bell" }, // own inbox: everyone
      { label: "Tên miền", to: "/setting/domains", icon: navIcon("globe"), iconKey: "globe", inSettings: true, permission: "settings.manage" },
      { label: "Cài đặt Ember", to: "/setting/ai", icon: navIcon("message"), iconKey: "message", inSettings: true, permission: "settings.manage", wide: true },
      { label: "Trạng thái đơn", to: "/setting/order-statuses", icon: navIcon("layers"), iconKey: "layers", inSettings: true, permission: "settings.manage" },
      { label: "Trường báo cáo đơn", to: "/setting/report-fields", icon: navIcon("database"), iconKey: "database", inSettings: true, permission: "settings.manage" },
      { label: "Giao diện mặc định", to: "/setting/appearance", icon: navIcon("palette"), iconKey: "palette", inSettings: true },
      // Tích hợp API (owner, 2026-10-19): the role Partner, and admins who set it up for a Partner.
      { label: "Đối tác", to: "/integration/partners", icon: navIcon("handshake"), iconKey: "handshake", permission: "settings.manage", wide: true },
      { label: "API key", to: "/integration", icon: navIcon("key"), iconKey: "key", role: "partner", roleOrAdmin: true },
      { label: "Postback", to: "/integration/postbacks", icon: navIcon("zap"), iconKey: "zap", role: "partner", roleOrAdmin: true },
      { label: "Môi trường test", to: "/integration/test", icon: navIcon("activity"), iconKey: "activity", role: "partner", roleOrAdmin: true },
      { label: "Tài liệu API", to: "/integration/docs", icon: navIcon("file"), iconKey: "file", role: "partner", roleOrAdmin: true },
      { label: "Bản quyền & ký số", to: "/setting/signing", icon: navIcon("shield"), iconKey: "shield", permission: "settings.manage", wide: true },
      // Phiên bản (owner, 2026-10-25): Máy tính / Điện thoại releases; on UAT also "Áp dụng cho Prod".
      { label: "Phiên bản", to: "/setting/versions", icon: navIcon("layers"), iconKey: "layers", permission: "settings.manage" },
      // Phát hành (owner, 2026-10-26: "chỉ có trên UAT thôi, vì UAT quyết định việc phát hành"): the release console.
      { label: "Phát hành", to: "/setting/release", icon: navIcon("zap"), iconKey: "zap", permission: "settings.manage", wide: true, uatOnly: true },
      { label: "Phân quyền", to: "/setting/access", icon: navIcon("shield"), iconKey: "shield", permission: "rbac.manage" },
      { label: "Bảo mật đăng nhập", to: "/setting/security", icon: navIcon("lock"), iconKey: "lock", security: true },
      { label: "Cài đặt", to: "/setting", icon: navIcon("settings"), iconKey: "settings", permission: "settings.manage" },
    ],
  },
]

// Saved menu shape: a page on its own, or a folder of pages. Icons are keys from lib/navIcons.
export type MenuChild = { path: string; icon?: string }
export type MenuEntry = { type: "link"; path: string; icon?: string } | { type: "folder"; label: string; icon?: string; items: MenuChild[] }

export const defaultTenantMenu: MenuEntry[] = [
  { type: "link", path: "/dashboard" },
  { type: "link", path: "/campaigns" },
  { type: "link", path: "/tracking" },
  { type: "folder", label: "Báo cáo", icon: "chart", items: [{ path: "/report/orders" }, { path: "/report/clicks" }, { path: "/report/sources" }, { path: "/report/leads" }, { path: "/report/deeplink" }, { path: "/report/lost-orders" }] },
  { type: "folder", label: "Advertiser", icon: "handshake", items: [{ path: "/partner/advertisers" }, { path: "/partner/participants" }] },
  { type: "folder", label: "Tài chính", icon: "coins", items: [{ path: "/doi-soat" }, { path: "/payment/credits" }, { path: "/payment/payouts" }, { path: "/payment/balances" }, { path: "/payment/wallet" }, { path: "/payment/commission/pricing" }, { path: "/payment/commission/split" }] },
  { type: "folder", label: "Đội nhóm", icon: "users", items: [{ path: "/user_manager/members" }, { path: "/user_manager/groups" }, { path: "/user_manager/contracts" }] },
  { type: "folder", label: "Tích hợp API", icon: "zap", items: [{ path: "/integration/partners" }, { path: "/integration" }, { path: "/integration/postbacks" }, { path: "/integration/test" }, { path: "/integration/docs" }] },
  { type: "link", path: "/notifications" },
  { type: "folder", label: "Hệ thống", icon: "settings", items: [{ path: "/setting" }, { path: "/setting/security" }, { path: "/setting/access" }, { path: "/setting/kyc" }, { path: "/setting/signing" }, { path: "/setting/versions" }, { path: "/setting/release" }] },
]

export const controlNav: NavGroup[] = [
  {
    label: "Điều hành",
    items: [{ label: "Tổng quan", to: "/control/dashboard", icon: LayoutDashboard }],
  },
  {
    label: "Doanh nghiệp",
    items: [
      { label: "Doanh nghiệp", to: "/control/tenants", icon: Building2 },
      { label: "Gói dịch vụ", to: "/control/plans", icon: ScrollText },
      { label: "Giấy phép", to: "/control/licenses", icon: BadgeCheck },
      { label: "Module", to: "/control/modules", icon: FolderKanban },
    ],
  },
  {
    label: "Nền tảng",
    items: [
      { label: "API License", to: "/control/api-licenses", icon: KeyRound },
      { label: "Mức dùng", to: "/control/usage", icon: BarChart3 },
      { label: "Tên miền", to: "/control/domains", icon: Link },
      { label: "Hóa đơn", to: "/control/billing", icon: Receipt },
      { label: "Nhật ký", to: "/control/audit", icon: ScrollText },
    ],
  },
  {
    label: "Phát hành",
    items: [
      { label: "Sản phẩm", to: "/control/products", icon: Package },
      { label: "Phiên bản", to: "/control/versions", icon: Tags },
      { label: "Bản phát hành", to: "/control/releases", icon: ScrollText },
      { label: "Kênh", to: "/control/channels", icon: Radio },
      { label: "Máy cài", to: "/control/instances", icon: Monitor },
    ],
  },
]

export function flatNav(groups: NavGroup[]): NavItem[] {
  return groups.flatMap((group) => group.items)
}
