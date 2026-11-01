import { api } from "~/lib/api/client"

// Passkeys for the Đối soát app (owner, 2026-11-01: "kiểu giống như app bank sẽ tự nhận diện thiết bị … macbook thì
// nó sẽ nhận là vân tay … Android thì chỉ có vân tay, rồi iPhone thì FaceID cho dòng có FaceID, TouchID cũng vậy").
// The browser cannot say which sensor a device has, so the name and icon come from the device kind and, for iPhones
// and iPads, the screen size (home-button models use Touch ID). Backend: backend/server/passkey.go.

export type Biometric = { kind: "faceid" | "touchid" | "fingerprint" | "hello" | "device"; label: string; device: string }

export function deviceBiometric(): Biometric {
  if (typeof navigator === "undefined") return { kind: "device", label: "khóa thiết bị", device: "Thiết bị" }
  const ua = navigator.userAgent
  const touch = navigator.maxTouchPoints > 1
  const long = Math.max(screen.width, screen.height), short = Math.min(screen.width, screen.height)
  if (/iPhone/.test(ua)) {
    // iPhone SE / 8 and older: 667 or 568 points tall, Touch ID in the home button; every other iPhone has Face ID.
    return long <= 667 ? { kind: "touchid", label: "Touch ID", device: "iPhone" } : { kind: "faceid", label: "Face ID", device: "iPhone" }
  }
  if (/iPad/.test(ua) || (/Macintosh/.test(ua) && touch)) {
    // iPad Pro 11" (834×1194) and 12.9" (1024×1366) unlock with the face; other iPads with Touch ID.
    const faceId = (short === 834 && long === 1194) || (short === 1024 && long === 1366)
    return faceId ? { kind: "faceid", label: "Face ID", device: "iPad" } : { kind: "touchid", label: "Touch ID", device: "iPad" }
  }
  if (/Macintosh|Mac OS X/.test(ua)) return { kind: "touchid", label: "Touch ID", device: "MacBook" }
  if (/Android/.test(ua)) return { kind: "fingerprint", label: "vân tay", device: "Android" }
  if (/Windows/.test(ua)) return { kind: "hello", label: "Windows Hello", device: "Máy Windows" }
  return { kind: "device", label: "khóa thiết bị", device: "Thiết bị" }
}

/** True when the device has its own Face ID / Touch ID / fingerprint / Windows Hello that a website may use. */
export async function passkeySupported(): Promise<boolean> {
  try {
    return typeof PublicKeyCredential !== "undefined" && (await PublicKeyCredential.isUserVerifyingPlatformAuthenticatorAvailable())
  } catch {
    return false
  }
}

// Which environment this browser tab talks to: UAT and Prod share the domain but not the accounts.
const flagKey = () => `ds-passkey:${/(?:^|;\s*)hub_env=uat(?:;|$)/.test(document.cookie) ? "uat" : "prod"}`
/** The remembered passkey, only if the server still has it (else forgotten here: removed, or turned on in UAT). */
export async function checkedDevicePasskey(): Promise<string> {
  const id = devicePasskey()
  if (!id) return ""
  try {
    const r = await api<{ data: { known: boolean } }>("/api/v1/auth/passkey/known", { method: "POST", body: { id } })
    if (r.data.known) return id
    rememberPasskey("")
    return ""
  } catch {
    return ""
  }
}
/** The passkey this device turned on, remembered so the sign-in page offers it first. */
export function devicePasskey(): string {
  try {
    return localStorage.getItem(flagKey()) || ""
  } catch {
    return ""
  }
}
export function rememberPasskey(id: string) {
  try {
    if (id) localStorage.setItem(flagKey(), id)
    else localStorage.removeItem(flagKey())
  } catch {}
}

const b64 = {
  decode: (s: string) => Uint8Array.from(atob(s.replace(/-/g, "+").replace(/_/g, "/").padEnd(Math.ceil(s.length / 4) * 4, "=")), (c) => c.charCodeAt(0)).buffer,
  encode: (b: ArrayBuffer | null) => (b ? btoa(String.fromCharCode(...new Uint8Array(b))).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "") : undefined),
}

function creationOptions(o: any): PublicKeyCredentialCreationOptions {
  return { ...o, challenge: b64.decode(o.challenge), user: { ...o.user, id: b64.decode(o.user.id) }, excludeCredentials: (o.excludeCredentials || []).map((c: any) => ({ ...c, id: b64.decode(c.id) })) }
}
function requestOptions(o: any): PublicKeyCredentialRequestOptions {
  return { ...o, challenge: b64.decode(o.challenge), allowCredentials: (o.allowCredentials || []).map((c: any) => ({ ...c, id: b64.decode(c.id) })) }
}
function credentialJSON(c: PublicKeyCredential) {
  const r = c.response as AuthenticatorAttestationResponse & AuthenticatorAssertionResponse
  const response: Record<string, string | string[] | undefined> = { clientDataJSON: b64.encode(r.clientDataJSON) }
  if ("attestationObject" in r) {
    response.attestationObject = b64.encode(r.attestationObject)
    response.transports = typeof r.getTransports === "function" ? r.getTransports() : undefined
  } else {
    response.authenticatorData = b64.encode(r.authenticatorData)
    response.signature = b64.encode(r.signature)
    response.userHandle = b64.encode(r.userHandle)
  }
  return { id: c.id, rawId: b64.encode(c.rawId), type: c.type, authenticatorAttachment: c.authenticatorAttachment ?? undefined, response, clientExtensionResults: c.getClientExtensionResults() }
}

/** A person cancelling the system sheet is not an error to show. */
export function passkeyCancelled(err: unknown) {
  return err instanceof DOMException && err.name === "AbortError"
}

/** What went wrong, in words the person can act on (iPhone answers NotAllowedError both for "Hủy" and for a block). */
export function passkeyError(err: unknown, bio: Biometric): string {
  if (err instanceof DOMException) {
    if (err.name === "NotAllowedError") return `${bio.label} chưa xác nhận (đã hủy hoặc hết thời gian). Bấm lại nút. Trên iPhone cần bật Cài đặt → [tên bạn] → iCloud → Mật khẩu & Chuỗi khóa.`
    if (err.name === "InvalidStateError") return `${bio.device} báo khóa này đã có sẵn. Vào Cài đặt ${bio.device === "iPhone" || bio.device === "iPad" ? "iPhone → Mật khẩu" : "→ Mật khẩu"}, xóa passkey doisoat.3rdvn.io.vn rồi bật lại.`
    if (err.name === "SecurityError") return "Trình duyệt chặn vì sai địa chỉ trang, hãy mở đúng doisoat.3rdvn.io.vn."
    if (err.name === "NotSupportedError") return `Trình duyệt này chưa hỗ trợ ${bio.label} cho web, hãy dùng Safari hoặc Chrome bản mới.`
  }
  if (err instanceof DOMException) return `Không dùng được ${bio.label} (${err.name}: ${err.message})`
  return err instanceof Error && err.message ? err.message : `Không dùng được ${bio.label}`
}

// Safari on iPhone opens Face ID only straight from the tap (owner, 2026-11-01: "Không add được FaceID trên iPhone"):
// the server's challenge is fetched beforehand, and the tap itself calls navigator.credentials with nothing awaited
// first. A prepared challenge lives 5 minutes on the server; it is fetched again when older than 4.
export type Prepared = { ticket: string; options: any; at: number }
const fresh = (p: Prepared | null) => !!p && Date.now() - p.at < 4 * 60_000

/** Step 1 of turning it on: the password is checked and the device's challenge prepared. */
export async function prepareRegister(password: string): Promise<Prepared> {
  const start = await api<{ data: { ticket: string; options: { publicKey: any } } }>("/api/v1/tenant/account/passkeys/start", { method: "POST", body: { password } })
  return { ticket: start.data.ticket, options: creationOptions(start.data.options.publicKey), at: Date.now() }
}

/** Step 2, called directly from the tap: Face ID / Touch ID / fingerprint, then the server keeps the public key. */
export function finishRegister(prep: Prepared, name: string): Promise<string> {
  if (!fresh(prep)) return Promise.reject(new Error("Hết thời gian, nhập lại mật khẩu"))
  return navigator.credentials.create({ publicKey: prep.options }).then(async (c) => {
    const cred = c as PublicKeyCredential | null
    if (!cred) throw new Error("Thiết bị không tạo được khóa")
    const done = await api<{ data: { id: string } }>("/api/v1/tenant/account/passkeys", { method: "POST", body: { ticket: prep.ticket, name, credential: credentialJSON(cred) } })
    rememberPasskey(done.data.id)
    return done.data.id
  })
}

/** Fetched when the sign-in page opens, so the tap can open Face ID at once. */
export async function prepareSignIn(): Promise<Prepared> {
  const start = await api<{ data: { ticket: string; options: { publicKey: any } } }>("/api/v1/auth/passkey/start", { method: "POST", body: {} })
  const options = requestOptions(start.data.options.publicKey)
  // This device's own passkey named up front, so the phone goes straight to the face / finger instead of asking which
  // passkey to use (owner, 2026-11-01: "vừa vào là nó auto quét mặt lun"). The server accepts any of the person's keys.
  const mine = devicePasskey()
  // Only the key inside this device: never "use a phone / scan a QR" (owner, 2026-11-01: "1 tk ngta login 2 máy mỗi
  // máy 1 kiểu khác mà"), each device signs in with its own Face ID / Touch ID / fingerprint.
  if (mine) {
    options.allowCredentials = [{ type: "public-key", id: b64.decode(mine), transports: ["internal"] }]
    ;(options as any).hints = ["client-device"]
  }
  return { ticket: start.data.ticket, options, at: Date.now() }
}
export const preparedFresh = fresh

/** Called directly from the tap; the session cookie is set by the answer. */
export function signInWithPasskey(prep: Prepared): Promise<void> {
  return navigator.credentials.get({ publicKey: prep.options }).then(async (c) => {
    const cred = c as PublicKeyCredential | null
    if (!cred) throw new Error("Thiết bị không xác thực được")
    await api("/api/v1/auth/passkey/finish", { method: "POST", body: { ticket: prep.ticket, credential: credentialJSON(cred) } })
    rememberPasskey(cred.id)
  })
}
