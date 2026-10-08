import type { InjectionKey } from "vue"

// A <Field> hands its label's id to the first control inside it, so only the label text points at the control.
// (Wrapping everything in <label> made clicks anywhere in the field's box open or focus the control.)
type FieldSlot = { id: string; claimed: boolean }
export const fieldKey: InjectionKey<FieldSlot> = Symbol("field")

/** The id this control should use: its own, or the enclosing Field's if no other control took it yet. */
export function useFieldId(own?: () => unknown): ComputedRef<string | undefined> {
  const slot = inject(fieldKey, undefined)
  let mine = false
  if (slot && !slot.claimed) {
    slot.claimed = true
    mine = true
  }
  onBeforeUnmount(() => {
    if (mine && slot) slot.claimed = false
  })
  return computed(() => (own?.() as string | undefined) || (mine ? slot?.id : undefined))
}
