// In-app confirm and prompt (owner, 2026-10-22: "Popup xác nhận vẫn đang là mặc định của trình duyệt?, icon này kia
// tạo xóa gì cũng không thấy"): one dialog for the whole app (components/ui/ConfirmHost.vue, mounted in app.vue) with
// an icon and colour for what the action does, instead of window.confirm / window.prompt.
export type ConfirmKind = "delete" | "danger" | "warning" | "create" | "send" | "lock" | "unlock" | "key" | "money" | "undo" | "info"
export type ConfirmAsk = {
  kind?: ConfirmKind
  title: string
  body?: string
  ok?: string // the confirm button's text
  cancel?: string
  input?: { label: string; placeholder?: string; required?: boolean; value?: string; multiline?: boolean; choices?: string[] } // choices: quick answers that fill the field
}

export const confirmState = reactive<{ ask: ConfirmAsk | null; value: string; resolve: ((v: string | null) => void) | null }>({ ask: null, value: "", resolve: null })

function open(ask: ConfirmAsk): Promise<string | null> {
  // "Xóa X? Không hoàn tác được." → title "Xóa X?", the rest as the explanation.
  const cut = ask.body ? -1 : ask.title.indexOf("? ")
  if (cut > 0) ask = { ...ask, title: ask.title.slice(0, cut + 1), body: ask.title.slice(cut + 2) }
  confirmState.resolve?.(null) // a dialog already open counts as cancelled
  return new Promise((resolve) => {
    confirmState.ask = ask
    confirmState.value = ask.input?.value ?? ""
    confirmState.resolve = resolve
  })
}

/** Asks yes / no; true when confirmed. */
export async function askConfirm(ask: ConfirmAsk | string): Promise<boolean> {
  const a = typeof ask === "string" ? { title: ask } : ask
  return (await open({ ...a, input: undefined })) !== null
}

/** Asks for a text; null when cancelled. */
export function askText(ask: ConfirmAsk & { input: NonNullable<ConfirmAsk["input"]> }): Promise<string | null> {
  return open(ask)
}

/** Closes the dialog with an answer (the host's buttons). */
export function answerConfirm(ok: boolean) {
  const resolve = confirmState.resolve
  confirmState.ask = null
  confirmState.resolve = null
  resolve?.(ok ? confirmState.value : null)
}
