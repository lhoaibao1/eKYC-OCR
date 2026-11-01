// Lead FE Credit fields (HTFN document "Field reference", lead detail), in its order — the desktop report's columns
// and the phone's lead sheet (owner, 2026-10-02 / 2026-10-11).
export const feDocOrder = [
  "id", "trans_id", "lead_gen_id", "full_name", "phone_number", "nid", "dob", "email", "agent_code", "created_by", "created_at",
  "eligibility", "status", "status_label", "is_end_of_journey", "app_id", "app_type", "referral_code", "loan_amount", "tenor",
  "offer_amt", "cash_amt", "insurance_amt", "topup_amt", "deeplink", "sent_at", "expired_at", "is_expired",
  "feol_response_code", "feol_response_description", "remark", "status_histories",
]
// Money fields arrive as "10000000.00": shown as whole đồng, 10.000.000.
export const feMoneyFields = new Set(["loan_amount", "offer_amt", "cash_amt", "insurance_amt", "topup_amt"])
const vnd = new Intl.NumberFormat("vi-VN", { maximumFractionDigits: 0 })
export function feShown(k: string, v: string) {
  if (v === "") return "—"
  if (feMoneyFields.has(k) && v.trim() !== "" && !Number.isNaN(Number(v))) return vnd.format(Math.round(Number(v)))
  return v
}
