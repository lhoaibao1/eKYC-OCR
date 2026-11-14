import { api } from "~/lib/api/client"

// Kéo đơn ngay (owner, 2026-11-13: "call api là call về thật chứ call thử là thử đéo gì"): a real pull of the
// project's orders. The API answers with the result when the pull is quick, or 202 {running} and the pull goes on
// in the background — then GET /projects/{id}/sync is asked every few seconds until it says it is done.
export type PullResult = {
  fetched: number; created: number; updated: number; unchanged: number; matched: number; failed: number
  first_error?: string; removed?: number; auto_mapped?: number
}
type RunState = { running: boolean; result?: PullResult; error?: string }

export async function pullNow(projectId: string): Promise<PullResult> {
  const first = (await api<{ data: PullResult | { running: true } }>(`/api/v1/projects/${projectId}/sync/run`, { method: "POST" })).data
  if (!("running" in first)) return first
  const until = Date.now() + 11 * 60 * 1000
  while (Date.now() < until) {
    await new Promise((r) => setTimeout(r, 3000))
    const now = (await api<{ data: { running: boolean; last_result?: RunState | null } }>(`/api/v1/projects/${projectId}/sync`)).data
    if (now.running) continue
    const last = now.last_result
    if (last?.error) throw new Error(last.error)
    if (last?.result) return last.result
    // Not running and no result: the API restarted mid-pull (the run is kept in memory only).
    throw new Error("Lượt kéo đơn bị gián đoạn (máy chủ khởi động lại) — xem “Lần chạy gần nhất” hoặc bấm lại")
  }
  throw new Error("Lượt kéo đơn chạy quá lâu — xem lại ở “Lần chạy gần nhất”")
}

// One line for the person: what came back and what the HUB did with it.
export function pullSummary(r: PullResult, merchant?: string): string {
  if (!r.fetched) return merchant ? `Đối tác không trả đơn nào cho merchant “${merchant}” — kiểm tra mã merchant` : "Đối tác không trả đơn nào trong khoảng đang kéo"
  let s = `Kéo về ${r.fetched} đơn: ${r.created} mới, ${r.updated} cập nhật, ${r.unchanged} không đổi, ${r.matched} khớp thành viên, ${r.failed} lỗi`
  if (r.removed) s += `, gỡ ${r.removed} đơn không thuộc dự án`
  if (r.first_error) s += ` (lỗi đầu: ${r.first_error})`
  return s
}
