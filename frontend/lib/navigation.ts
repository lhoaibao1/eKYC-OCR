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
}

export type NavGroup = { label: string; items: NavItem[] }

// Every tenant page that can appear in the menu. Where it sits (top level or inside a folder) comes from
// defaultTenantMenu or the layout a tenant saved in Settings.
export const tenantNav: NavGroup[] = [
  {
    label: "Affiliate",
    items: [
      { label: "Tổng quan", to: "/dashboard", icon: navIcon("dashboard"), iconKey: "dashboard", module: "dashboard" },
      { label: "Chiến dịch", to: "/campaigns", icon: navIcon("megaphone"), iconKey: "megaphone", module: "campaigns", permission: "campaigns.read" },
      { label: "Tạo link", to: "/tracking", icon: navIcon("link"), iconKey: "link", module: "tracking", permission: "tracking.manage" },
      { label: "Đơn hàng", to: "/report/orders", icon: navIcon("cart"), iconKey: "cart", module: "conversions", permission: "conversions.read" },
      { label: "Click", to: "/report/clicks", icon: navIcon("pointer"), iconKey: "pointer", module: "clicks", permission: "clicks.read" },
      { label: "Lead & Deeplink", to: "/report/deeplink", icon: navIcon("link"), iconKey: "link", module: "leads", permission: "leads.read" },
      { label: "Lead", to: "/report/leads", icon: navIcon("user-plus"), iconKey: "user-plus", module: "leads" },
      { label: "Báo mất đơn", to: "/report/lost-orders", icon: navIcon("package-x"), iconKey: "package-x", module: "leads", permission: "leads.read|lost_orders.manage" },
    ],
  },
  {
    label: "Nguồn",
    items: [
      { label: "Advertiser", to: "/partner/advertisers", icon: navIcon("building"), iconKey: "building", module: "advertisers", permission: "advertisers.read" },
      { label: "Dự án", to: "/partner/projects", icon: navIcon("kanban"), iconKey: "kanban", module: "projects", permission: "projects.read" },
      { label: "Thành viên", to: "/user_manager/members", icon: navIcon("users"), iconKey: "users", module: "publishers", permission: "publishers.read" },
      { label: "Kênh · Vùng · Team", to: "/user_manager/groups", icon: navIcon("network"), iconKey: "network", module: "publishers", permission: "publishers.manage" },
      { label: "Duyệt định danh", to: "/setting/kyc", icon: navIcon("badge"), iconKey: "badge", module: "publishers", permission: "publishers.manage", wide: true },
    ],
  },
  {
    label: "Tiền",
    items: [
      { label: "Hoa hồng", to: "/payment/commission", icon: navIcon("wallet"), iconKey: "wallet", module: "finance", permission: "finance.read" },
      { label: "Khoán hoa hồng", to: "/payment/commission/pricing", icon: navIcon("coins"), iconKey: "coins", permission: "commission.pricing", wide: true },
      { label: "Chia hoa hồng", to: "/payment/commission/split", icon: navIcon("network"), iconKey: "network", permission: "commission.split" },
      { label: "Rút tiền", to: "/payment/wallet", icon: navIcon("banknote"), iconKey: "banknote", module: "payments", permission: "wallet.withdraw" },
      { label: "Thanh toán", to: "/payment/payouts", icon: navIcon("banknote"), iconKey: "banknote", module: "payments", permission: "payments.manage" },
    ],
  },
  {
    label: "Hệ thống",
    items: [
      { label: "Thông báo", to: "/notifications", icon: navIcon("bell"), iconKey: "bell", module: "notifications", permission: "notifications.read" },
      { label: "Tên miền", to: "/setting/domains", icon: navIcon("globe"), iconKey: "globe", inSettings: true, permission: "settings.manage" },
      { label: "Trạng thái đơn", to: "/setting/order-statuses", icon: navIcon("layers"), iconKey: "layers", inSettings: true, permission: "settings.manage" },
      { label: "Trường báo cáo đơn", to: "/setting/report-fields", icon: navIcon("database"), iconKey: "database", inSettings: true, permission: "settings.manage" },
      { label: "Giao diện mặc định", to: "/setting/appearance", icon: navIcon("palette"), iconKey: "palette", inSettings: true },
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
  { type: "folder", label: "Báo cáo", icon: "chart", items: [{ path: "/report/orders" }, { path: "/report/clicks" }, { path: "/report/leads" }, { path: "/report/deeplink" }, { path: "/report/lost-orders" }] },
  { type: "folder", label: "Advertiser", icon: "handshake", items: [{ path: "/partner/advertisers" }, { path: "/partner/projects" }] },
  { type: "folder", label: "Tài chính", icon: "coins", items: [{ path: "/payment/commission" }, { path: "/payment/commission/pricing" }, { path: "/payment/commission/split" }, { path: "/payment/wallet" }, { path: "/payment/payouts" }] },
  { type: "folder", label: "Đội nhóm", icon: "users", items: [{ path: "/user_manager/members" }, { path: "/user_manager/groups" }] },
  { type: "link", path: "/notifications" },
  { type: "folder", label: "Hệ thống", icon: "settings", items: [{ path: "/setting" }, { path: "/setting/security" }, { path: "/setting/access" }, { path: "/setting/kyc" }] },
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
