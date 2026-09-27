import type { Component } from "vue"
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
  Radio,
  Receipt,
  RefreshCw,
  ScrollText,
  Settings,
  Tags,
  Users,
  Wallet,
  Webhook,
} from "lucide-vue-next"

export type NavItem = {
  label: string
  to: string
  icon: Component
  module?: string
  permission?: string
}

export type NavGroup = { label: string; items: NavItem[] }

export const tenantNav: NavGroup[] = [
  {
    label: "Mạng lưới",
    items: [
      { label: "Tổng quan", to: "/app/dashboard", icon: LayoutDashboard, module: "dashboard" },
      { label: "Nhà quảng cáo", to: "/app/advertisers", icon: Building2, module: "advertisers", permission: "advertisers.read" },
      { label: "Dự án", to: "/app/projects", icon: FolderKanban, module: "projects", permission: "projects.read" },
      { label: "Chiến dịch", to: "/app/campaigns", icon: Megaphone, module: "campaigns", permission: "campaigns.read" },
      { label: "Publisher", to: "/app/publishers", icon: Users, module: "publishers", permission: "publishers.read" },
    ],
  },
  {
    label: "Theo dõi",
    items: [
      { label: "Link theo dõi", to: "/app/tracking", icon: Link, module: "tracking", permission: "tracking.manage" },
      { label: "Lượt click", to: "/app/clicks", icon: MousePointerClick, module: "clicks", permission: "clicks.read" },
      { label: "Chuyển đổi", to: "/app/conversions", icon: BadgeCheck, module: "conversions", permission: "conversions.read" },
      { label: "Postback", to: "/app/postback", icon: Webhook, module: "postback", permission: "postback.manage" },
    ],
  },
  {
    label: "Tài chính",
    items: [
      { label: "Hoa hồng", to: "/app/commission", icon: Wallet, module: "finance", permission: "finance.read" },
      { label: "Sổ hoa hồng", to: "/app/ledger", icon: ScrollText, module: "finance", permission: "finance.read" },
      { label: "Thanh toán", to: "/app/payments", icon: Banknote, module: "payments", permission: "payments.manage" },
    ],
  },
  {
    label: "Báo cáo",
    items: [
      { label: "Báo cáo chiến dịch", to: "/app/reports/campaigns", icon: BarChart3, module: "reports", permission: "reports.read" },
      { label: "Báo cáo Publisher", to: "/app/reports/publishers", icon: Users, module: "reports", permission: "reports.read" },
      { label: "Báo cáo chuyển đổi", to: "/app/reports/conversions", icon: BadgeCheck, module: "reports", permission: "reports.read" },
      { label: "Báo cáo doanh thu", to: "/app/reports/revenue", icon: Receipt, module: "reports", permission: "reports.read" },
    ],
  },
  {
    label: "Công cụ",
    items: [
      { label: "Deeplink", to: "/app/deeplink", icon: ExternalLink, module: "deeplink" },
      { label: "UTM", to: "/app/utm", icon: Tags, module: "utm" },
      { label: "Kiểm tra Postback", to: "/app/tools/postback-tester", icon: Webhook, module: "postback", permission: "postback.manage" },
      { label: "Kiểm tra link", to: "/app/tools/link-checker", icon: Link, module: "tracking", permission: "tracking.manage" },
    ],
  },
  {
    label: "Hệ thống",
    items: [
      { label: "Thông báo", to: "/app/notifications", icon: Bell, module: "notifications", permission: "notifications.read" },
      { label: "Cài đặt", to: "/app/settings", icon: Settings, module: "white_label" },
      { label: "API", to: "/app/api", icon: KeyRound },
      { label: "Cập nhật", to: "/app/update", icon: RefreshCw },
    ],
  },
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
