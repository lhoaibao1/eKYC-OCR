import type { BiRow } from '~/lib/bi'

export const commissionLabels = { paid: 'Đã thanh toán', partial: 'Thanh toán một phần', unpaid: 'Chưa thanh toán', none: 'Chưa có hoa hồng' }
export function commissionState(row: BiRow): keyof typeof commissionLabels {
  return row.commission_state || (row.mine_total <= 0 ? 'none' : row.mine_paid >= row.mine_total ? 'paid' : row.mine_paid > 0 ? 'partial' : 'unpaid')
}

export async function exportReconciliation(parameters: string, rows: BiRow[], projects: string[], filters: string[]) {
  const response = await fetch(`/api/v1/tenant/reconcile/export?${parameters}`, {
    method: 'POST', credentials: 'include', headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ rows: rows.map(row => row.id), projects, filters }),
  })
  if (!response.ok) throw new Error((await response.json().catch(() => ({})))?.error?.message || 'Không xuất được báo cáo đối soát')
  const link = document.createElement('a')
  link.href = URL.createObjectURL(await response.blob())
  link.download = /filename="([^"]+)"/.exec(response.headers.get('content-disposition') || '')?.[1] || 'bao-cao-doi-soat.xlsx'
  link.click()
  setTimeout(() => URL.revokeObjectURL(link.href), 2000)
}
