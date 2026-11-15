import { api } from "~/lib/api/client"

export type Account = {
  email: string
  display_name: string
  phone: string
  bank_name: string
  bank_account_number: string
  bank_account_name: string
  id_number: string
  date_of_birth: string
  id_issue_date: string
  id_issue_place: string
  address: string
  tax_code: string
  contract_signed: boolean
  contract_note: string
  api_key_prefix: string
  consent_bank_needed?: boolean // the bank details still need the person's consent (backend/server/consent.go)
}

export function emptyAccount(): Account {
  return {
    email: "",
    display_name: "",
    phone: "",
    bank_name: "",
    bank_account_number: "",
    bank_account_name: "",
    id_number: "",
    date_of_birth: "",
    id_issue_date: "",
    id_issue_place: "",
    address: "",
    tax_code: "",
    contract_signed: false,
    contract_note: "",
    api_key_prefix: "",
  }
}

export function useAccount() {
  const form = reactive<Account>(emptyAccount())
  const pending = ref(true)
  const session = useSessionStore()
  async function load() {
    pending.value = true
    const res = await api<{ data: Account }>("/api/v1/tenant/account")
    Object.assign(form, emptyAccount(), res.data)
    pending.value = false
  }
  // The unticked "đồng ý xử lý thông tin tài khoản ngân hàng" box on the payment page (Nghị định 356).
  const consentBank = ref(false)
  async function save() {
    const body = { ...form }
    const res = await api<{ data: Account }>("/api/v1/tenant/account", {
      method: "PUT",
      body: {
        display_name: body.display_name,
        phone: body.phone,
        bank_name: body.bank_name,
        bank_account_number: body.bank_account_number,
        bank_account_name: body.bank_account_name,
        id_number: body.id_number,
        date_of_birth: body.date_of_birth,
        id_issue_date: body.id_issue_date,
        id_issue_place: body.id_issue_place,
        address: body.address,
        tax_code: body.tax_code,
        contract_signed: body.contract_signed,
        contract_note: body.contract_note,
        consent_bank: consentBank.value,
      },
    })
    Object.assign(form, res.data)
    await session.load(true)
  }
  return { form, pending, load, save, consentBank }
}
