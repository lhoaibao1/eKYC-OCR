<script setup lang="ts">
import { ChevronLeft, ChevronRight, Copy, Check, Printer } from "lucide-vue-next"
import { partnerMacroInfo } from "~/lib/partnerMacros"
import { toast } from "~/stores/toast"
import "~/assets/integration.css"

// Tài liệu API (owner, 2026-10-20): documentation only — the same for every Partner, no partner picker, no keys, no
// test calls (those are on Môi trường test). One section per page with a menu on the left, like a bank's API docs.
// The link & tracking pages are written for people who do not code: take the original link from HUB and append
// your own tracking (sub1…sub5, utm_*), which HUB keeps on the click and returns with the order.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const route = useRoute()
const ov = usePartnerIntegration()
const base = computed(() => ov.data.value?.data.base_url || "https://<địa chỉ API>/api/partner/v1")
const linkBase = computed(() => ov.data.value?.data.link_base || "https://<tên miền link>")
const sampleLink = computed(() => `${linkBase.value}/t/AbC123`)
const KEY = "<API_KEY>"

const groups = [
  { title: "Bắt đầu", items: [["overview", "Tổng quan"], ["auth", "Xác thực"], ["limits", "Giới hạn"]] },
  { title: "Link & tracking", items: [["links", "Lấy link gốc"], ["tracking", "Gắn tracking của bạn"], ["tracking-examples", "Ví dụ gắn tracking"], ["tracking-check", "Kiểm tra & câu hỏi thường gặp"]] },
  { title: "API", items: [["conversions", "Lấy đơn"], ["campaigns", "Lấy chiến dịch & link"], ["ping", "Kiểm tra API key"]] },
  { title: "Postback", items: [["postback", "Postback là gì"], ["postback-setup", "Tạo postback"], ["macros", "Macro"], ["retry", "Phản hồi & gửi lại"]] },
  { title: "Tham chiếu", items: [["statuses", "Trạng thái đơn"], ["errors", "Mã lỗi"]] },
] as const
type Section = (typeof groups)[number]["items"][number][0]
const flat = groups.flatMap((g) => g.items.map(([id, label]) => ({ id: id as Section, label })))
const section = computed<Section>(() => (flat.some((x) => x.id === route.query.s) ? (route.query.s as Section) : "overview"))
const go = (id: string) => navigateTo({ query: { s: id } })
const index = computed(() => flat.findIndex((x) => x.id === section.value))
const prev = computed(() => flat[index.value - 1])
const next = computed(() => flat[index.value + 1])
const titleOf = (id: string) => flat.find((x) => x.id === id)?.label ?? ""

// Code samples for an endpoint.
const langs = ["cURL", "JavaScript", "PHP", "Python"] as const
const lang = ref<(typeof langs)[number]>("cURL")
function sample(path: string, query = "") {
  const url = `${base.value}${path}${query ? `?${query}` : ""}`
  switch (lang.value) {
    case "JavaScript": return `const res = await fetch("${url}", {\n  headers: { Authorization: "Token ${KEY}" },\n})\nconst json = await res.json()\nconsole.log(json.data)`
    case "PHP": return `$ch = curl_init("${url}");\ncurl_setopt($ch, CURLOPT_HTTPHEADER, ["Authorization: Token ${KEY}"]);\ncurl_setopt($ch, CURLOPT_RETURNTRANSFER, true);\n$json = json_decode(curl_exec($ch), true);\nprint_r($json["data"]);`
    case "Python": return `import requests\n\nres = requests.get(\n    "${url}",\n    headers={"Authorization": "Token ${KEY}"},\n)\nprint(res.json()["data"])`
    default: return `curl -H "Authorization: Token ${KEY}" \\\n  "${url}"`
  }
}

// Ghép link: the original link plus the tracking a reader types, built the way HUB reads it.
const trackKeys = ["sub1", "sub2", "sub3", "sub4", "sub5", "utm_source", "utm_medium", "utm_campaign", "utm_content", "utm_term"] as const
const builderBase = ref("")
const builder = reactive<Record<string, string>>({ sub1: "", sub2: "", sub3: "", sub4: "", sub5: "", utm_source: "", utm_medium: "", utm_campaign: "", utm_content: "", utm_term: "" })
const built = computed(() => {
  const link = builderBase.value.trim() || sampleLink.value
  const parts = trackKeys.filter((k) => builder[k]?.trim()).map((k) => `${k}=${encodeURIComponent(builder[k]!.trim())}`)
  return parts.length ? `${link}${link.includes("?") ? "&" : "?"}${parts.join("&")}` : link
})
const badValue = computed(() => trackKeys.some((k) => /[\s]|[^\x00-\x7F]/.test(builder[k] ?? "")))

const copied = ref("")
async function copy(text: string, what: string) {
  try {
    await navigator.clipboard.writeText(text)
    copied.value = what
    setTimeout(() => (copied.value = ""), 1500)
  } catch {
    toast({ tone: "error", title: "Không sao chép được" })
  }
}
const statuses = [["pending", "Chờ duyệt", "Đơn mới về, chưa được duyệt."], ["hold", "Tạm giữ", "Đã được chấp nhận, chờ đối soát."], ["approved", "Đã duyệt", "Đơn được duyệt, có hoa hồng."], ["paid", "Đã thanh toán", "Hoa hồng của đơn đã được trả."], ["rejected", "Từ chối", "Đơn không được duyệt, hoa hồng 0."], ["cancelled", "Hủy", "Đơn đã duyệt rồi bị hủy, hoa hồng 0."]]
const errors = [["200", "OK", "Thành công."], ["400", "bad_request", "Tham số sai: thời gian không đúng định dạng, khoảng quá 31 ngày…"], ["401", "unauthorized", "Thiếu hoặc sai API key, hoặc key đã được tạo lại."], ["403", "forbidden", "Tài khoản không còn quyền dùng API hoặc đã bị khóa."], ["429", "rate_limited", "Quá 60 yêu cầu / phút / key. Chờ theo header Retry-After."], ["5xx", "—", "Lỗi tạm thời phía HUB, gọi lại sau."]]
const orderFields = [
  ["conversion_id", "string", "Mã đơn trong HUB, duy nhất. Dùng làm khóa khi lưu."], ["order_id", "string", "Mã đơn / mã lead."], ["status", "string", "Trạng thái đơn (Tham chiếu → Trạng thái đơn)."],
  ["sale_amount", "integer", "Giá trị đơn, đồng."], ["commission", "integer", "Hoa hồng của bạn cho đơn, đồng."], ["campaign_id", "string", "ID chiến dịch."], ["campaign_code", "string", "Mã chiến dịch."],
  ["campaign_name", "string", "Tên chiến dịch."], ["click_id", "string", "Mã lượt bấm HUB (clk_…), có thể trống."], ["sub1 … sub5", "string", "Giá trị bạn gắn vào link ở lượt bấm tạo ra đơn."],
  ["utm_source … utm_term", "string", "UTM bạn gắn vào link ở lượt bấm tạo ra đơn."],
  ["member_code", "string", "Pub ID của bạn."], ["created_at", "string", "Thời điểm đơn phát sinh, RFC3339 UTC."], ["updated_at", "string", "Lần đổi gần nhất, RFC3339 UTC."],
]
const sampleOrders = JSON.stringify({ data: [{ conversion_id: "6f1c2b7e-1d0a-4f5e-9b8a-2c3d4e5f6a7b", order_id: "ORD123456", status: "approved", sale_amount: 20000000, commission: 180000, campaign_id: "0b9d3e12-7c4a-4f0e-a1d2-9e8f7a6b5c4d", campaign_code: "CAMP01", campaign_name: "Chiến dịch A", click_id: "clk_8f2c1a7d9e", sub1: "abc-789", sub2: "", sub3: "", sub4: "", sub5: "", utm_source: "facebook", utm_medium: "cpc", utm_campaign: "thang10", utm_content: "", utm_term: "", member_code: "RD…", created_at: "2026-10-19T03:05:11Z", updated_at: "2026-10-19T08:41:02Z" }], page: 1, limit: 100, total: 1, has_more: false, updated_from: "2026-10-18T17:00:00Z", updated_to: "2026-10-19T17:00:00Z" }, null, 2)
const sampleCampaigns = computed(() => JSON.stringify({ data: [{ campaign_id: "0b9d3e12-7c4a-4f0e-a1d2-9e8f7a6b5c4d", campaign_code: "CAMP01", campaign_name: "Chiến dịch A", status: "active", tracking_links: [{ name: "Link chính", url: sampleLink.value }] }] }, null, 2))
const print = () => window.print()
</script>
<template>
  <div class="itg">
    <div class="dz-top">
      <PageHeader eyebrow="Tích hợp API" title="Tài liệu API" description="Hướng dẫn lấy link, gắn tracking của bạn, kéo đơn qua API và nhận postback. Mỗi mục một trang." />
      <button type="button" class="itg-btn dz-print" @click="print"><Printer :size="15" /> In mục này</button>
    </div>

    <div class="dz">
      <aside class="dz-nav">
        <nav>
          <div v-for="g in groups" :key="g.title" class="dz-group">
            <b>{{ g.title }}</b>
            <button v-for="[id, label] in g.items" :key="id" type="button" :aria-current="section === id ? 'page' : undefined" @click="go(id)">{{ label }}</button>
          </div>
        </nav>
      </aside>

      <article class="dz-page">
        <!-- The section title stays pinned while the page scrolls (owner, 2026-10-20); on phones it is the section picker. -->
        <header class="dz-head">
          <p class="dz-crumb">{{ groups.find((g) => g.items.some(([id]) => id === section))?.title }}</p>
          <h1>{{ titleOf(section) }}</h1>
          <select class="dz-select" :value="section" aria-label="Mục" @change="go(($event.target as HTMLSelectElement).value)">
            <optgroup v-for="g in groups" :key="g.title" :label="g.title"><option v-for="[id, label] in g.items" :key="id" :value="id">{{ label }}</option></optgroup>
          </select>
        </header>

        <!-- Bắt đầu -->
        <template v-if="section === 'overview'">
          <p>Tài liệu này hướng dẫn đối tác đấu nối với 3RDVN HUB: lấy link của từng chiến dịch, gắn mã theo dõi của bên bạn, rồi nhận đơn về hệ thống của bạn.</p>
          <div class="dz-cards">
            <div><b>Postback</b><span>HUB tự gọi link của bạn ngay khi có đơn mới hoặc đơn đổi trạng thái. Bạn không phải hỏi liên tục.</span><button type="button" @click="go('postback')">Postback là gì →</button></div>
            <div><b>API</b><span>Hệ thống của bạn gọi HUB để lấy danh sách đơn theo khoảng thời gian, dùng để đối chiếu hoặc lấy bù.</span><button type="button" @click="go('conversions')">Lấy đơn →</button></div>
          </div>
          <h2>Các bước đấu nối</h2>
          <ol class="dz-steps">
            <li><b>Lấy API key và Pub ID</b> ở trang <NuxtLink to="/integration">API key</NuxtLink>.</li>
            <li><b>Lấy link gốc</b> của từng chiến dịch — trên web hoặc qua API. Xem <button type="button" class="dz-link" @click="go('links')">Lấy link gốc</button>.</li>
            <li><b>Gắn tracking của bạn</b> (sub, UTM) vào link gốc trước khi phát cho khách. Xem <button type="button" class="dz-link" @click="go('tracking')">Gắn tracking của bạn</button>.</li>
            <li><b>Tạo postback</b> cho từng chiến dịch để nhận đơn tự động. Xem <button type="button" class="dz-link" @click="go('postback-setup')">Tạo postback</button>.</li>
            <li><b>Thử bằng đơn test</b> ở trang <NuxtLink to="/integration/test">Môi trường test</NuxtLink> trước khi chạy thật.</li>
          </ol>
          <table class="dz-kv"><tbody>
            <tr><th>Địa chỉ API</th><td><code>{{ base }}</code></td></tr>
            <tr><th>Định dạng</th><td>JSON, UTF-8. Tiền là số nguyên, đơn vị đồng. Thời gian theo RFC3339.</td></tr>
            <tr><th>Thử nghiệm</th><td>Trang <NuxtLink to="/integration/test">Môi trường test</NuxtLink>: gọi API và bắn postback bằng đơn test, không ảnh hưởng đơn thật.</td></tr>
          </tbody></table>
        </template>

        <template v-else-if="section === 'auth'">
          <p>Mọi yêu cầu gọi API phải gửi API key trong header <code>Authorization</code>, theo dạng <code>Token &lt;API key&gt;</code>:</p>
          <pre><code>Authorization: Token {{ KEY }}</code></pre>
          <ul>
            <li>Mỗi tài khoản đối tác có một API key, xem và sao chép ở trang <NuxtLink to="/integration">API key</NuxtLink>.</li>
            <li>Tạo key mới thì key cũ ngừng hoạt động ngay — nhớ cập nhật vào hệ thống của bạn.</li>
            <li>Chỉ gọi API từ máy chủ của bạn. Không đặt key trong mã chạy trên trình duyệt hay ứng dụng điện thoại.</li>
          </ul>
          <p>Kiểm tra key đúng chưa: <button type="button" class="dz-link" @click="go('ping')">Kiểm tra API key</button>.</p>
        </template>

        <template v-else-if="section === 'limits'">
          <table class="dz-kv"><tbody>
            <tr><th>Tần suất</th><td>60 yêu cầu / phút / key. Vượt thì nhận HTTP 429 kèm <code>Retry-After</code>.</td></tr>
            <tr><th>Khoảng thời gian</th><td>Tối đa 31 ngày mỗi lần gọi <code>/conversions</code>.</td></tr>
            <tr><th>Phân trang</th><td>Tối đa 500 đơn / trang, mặc định 100.</td></tr>
            <tr><th>Khuyến nghị</th><td>Nhận đơn qua postback; chỉ gọi API để đối chiếu mỗi giờ hoặc mỗi ngày.</td></tr>
          </tbody></table>
        </template>

        <!-- Link & tracking -->
        <template v-else-if="section === 'links'">
          <p><b>Link gốc</b> là link theo dõi HUB tạo riêng cho bạn ở mỗi chiến dịch. Khách bấm vào link này sẽ được chuyển sang trang của chiến dịch, và đơn của khách được ghi nhận cho bạn. Link gốc có dạng:</p>
          <pre><code>{{ sampleLink }}</code></pre>
          <p class="dz-note">Link gốc dùng lâu dài. Khi chiến dịch đổi trang đích, link gốc vẫn giữ nguyên — không cần lấy lại.</p>

          <h2>Cách 1 — Lấy trên web (không cần code)</h2>
          <ol class="dz-steps">
            <li>Đăng nhập HUB bằng tài khoản đối tác.</li>
            <li>Mở menu <NuxtLink to="/tracking">Tạo link</NuxtLink>.</li>
            <li>Chọn chiến dịch, đặt tên link (vd. “Facebook tháng 10”) rồi bấm tạo.</li>
            <li>Bấm <b>Sao chép</b> ở link vừa tạo. Đó là link gốc.</li>
          </ol>
          <p>Mỗi chiến dịch tạo được tối đa 4 link. Thường chỉ cần 1 link gốc — phân biệt nguồn bằng tracking ở bước sau, không cần tạo nhiều link.</p>

          <h2>Cách 2 — Lấy qua API (cho bộ phận kỹ thuật)</h2>
          <p>Gọi API dưới đây để lấy link gốc của mọi chiến dịch một lần, rồi lưu vào hệ thống của bạn:</p>
          <div class="dz-ep"><span class="dz-verb">GET</span><code>{{ base }}/campaigns</code></div>
          <p>Mỗi chiến dịch trả về <code>campaign_code</code>, <code>campaign_name</code> và <code>tracking_links</code> (tên và <code>url</code> của link gốc). Chi tiết: <button type="button" class="dz-link" @click="go('campaigns')">Lấy chiến dịch & link</button>.</p>
          <p>Có link gốc rồi thì sang bước tiếp: <button type="button" class="dz-link" @click="go('tracking')">Gắn tracking của bạn</button>.</p>
        </template>

        <template v-else-if="section === 'tracking'">
          <p>Bạn có thể dán thêm <b>thông tin theo dõi của bên bạn</b> vào sau link gốc — ví dụ khách đến từ Facebook hay Zalo, từ đại lý nào, hoặc mã click của hệ thống bạn. HUB ghi lại thông tin này cho từng lượt bấm, và <b>trả lại đúng như vậy</b> khi có đơn (trong API và postback). Nhờ đó bạn biết đơn nào đến từ đâu, theo cách đặt tên của chính bạn.</p>

          <h2>Cấu tạo của link sau khi gắn tracking</h2>
          <div class="dz-anatomy">
            <span class="a-base">{{ sampleLink }}</span><span class="a-q">?</span><span class="a-p">utm_source=facebook</span><span class="a-and">&amp;</span><span class="a-p">sub1=daily_A</span>
          </div>
          <table>
            <tbody>
              <tr><td><span class="a-base">{{ sampleLink }}</span></td><td>Link gốc lấy từ HUB. Giữ nguyên, không sửa.</td></tr>
              <tr><td><span class="a-q">?</span></td><td>Dấu chấm hỏi: bắt đầu phần tracking. Chỉ có <b>một</b> dấu <code>?</code> trong cả link.</td></tr>
              <tr><td><span class="a-p">tên=giá trị</span></td><td>Một thông tin theo dõi. Tên lấy trong bảng dưới, giá trị do bạn tự đặt.</td></tr>
              <tr><td><span class="a-and">&amp;</span></td><td>Dấu và: nối thêm thông tin tiếp theo.</td></tr>
            </tbody>
          </table>

          <h2>Các tên HUB nhận</h2>
          <p>HUB chỉ ghi lại 10 tên dưới đây. Tên khác (vd. <code>clickid</code>, <code>source</code>) sẽ bị bỏ qua — hãy đặt giá trị của bạn vào một trong các tên này.</p>
          <table>
            <thead><tr><th>Tên</th><th>Thường dùng để ghi</th><th>Ví dụ</th></tr></thead>
            <tbody>
              <tr><td><code>sub1</code></td><td>Mã click / mã giao dịch của hệ thống bạn — để ghép đơn chính xác. <b>Nên dùng.</b></td><td><code>sub1=abc-789</code></td></tr>
              <tr><td><code>sub2</code> … <code>sub5</code></td><td>Thông tin thêm tùy bạn: đại lý, cộng tác viên, kênh, bài đăng…</td><td><code>sub2=daily_A</code></td></tr>
              <tr><td><code>utm_source</code></td><td>Nguồn khách: facebook, zalo, tiktok, google…</td><td><code>utm_source=facebook</code></td></tr>
              <tr><td><code>utm_medium</code></td><td>Hình thức: cpc (quảng cáo), social, email, sms…</td><td><code>utm_medium=cpc</code></td></tr>
              <tr><td><code>utm_campaign</code></td><td>Tên đợt quảng cáo của bạn.</td><td><code>utm_campaign=thang10</code></td></tr>
              <tr><td><code>utm_content</code></td><td>Mẫu quảng cáo / vị trí đặt link.</td><td><code>utm_content=banner_1</code></td></tr>
              <tr><td><code>utm_term</code></td><td>Từ khóa (khi chạy quảng cáo tìm kiếm).</td><td><code>utm_term=vay_tieu_dung</code></td></tr>
            </tbody>
          </table>

          <h2>Quy tắc đặt giá trị</h2>
          <ul>
            <li>Viết <b>không dấu</b>, không khoảng trắng. Thay khoảng trắng bằng <code>_</code> hoặc <code>-</code>: <code>daily_A</code>, không viết <code>đại lý A</code>.</li>
            <li>Chỉ dùng chữ, số, <code>_</code>, <code>-</code>, <code>.</code>. Tối đa 255 ký tự mỗi giá trị.</li>
            <li>Không cần dùng đủ 10 tên — chỉ gắn những gì bạn cần.</li>
            <li>Thứ tự các tên không quan trọng.</li>
            <li><b>Không ghi thông tin cá nhân</b> của khách (tên, số điện thoại, email, CCCD) vào tracking.</li>
          </ul>

          <h2>Tự ghép link</h2>
          <p>Dán link gốc, điền các ô cần dùng, link hoàn chỉnh hiện ở dưới để sao chép.</p>
          <div class="dz-builder">
            <label class="dz-builder__base">Link gốc<Input v-model="builderBase" :placeholder="sampleLink" /></label>
            <div class="dz-builder__grid">
              <label v-for="k in trackKeys" :key="k"><code>{{ k }}</code><Input v-model="builder[k]" maxlength="255" /></label>
            </div>
            <p v-if="badValue" class="dz-warn">Có giá trị chứa dấu hoặc khoảng trắng. Link vẫn chạy, nhưng nên viết không dấu, không khoảng trắng để dễ đọc lại.</p>
            <div class="dz-builder__out">
              <code>{{ built }}</code>
              <button type="button" class="itg-btn" @click="copy(built, 'built')"><Check v-if="copied === 'built'" :size="14" /><Copy v-else :size="14" /> Sao chép</button>
            </div>
          </div>
          <p>Xem thêm các tình huống cụ thể: <button type="button" class="dz-link" @click="go('tracking-examples')">Ví dụ gắn tracking</button>.</p>
        </template>

        <template v-else-if="section === 'tracking-examples'">
          <p>Các ví dụ dưới đều dùng cùng một link gốc <code>{{ sampleLink }}</code>. Thay bằng link gốc của bạn.</p>

          <h2>1. Chạy quảng cáo Facebook</h2>
          <p>Muốn biết đơn đến từ quảng cáo Facebook nào:</p>
          <pre><code>{{ sampleLink }}?utm_source=facebook&amp;utm_medium=cpc&amp;utm_campaign=thang10&amp;utm_content=video_1</code></pre>
          <p>Đơn về sẽ có <code>utm_source=facebook</code>, <code>utm_campaign=thang10</code>, <code>utm_content=video_1</code>.</p>

          <h2>2. Chia link cho nhiều đại lý / cộng tác viên</h2>
          <p>Mỗi người một giá trị <code>sub2</code>, cùng một link gốc:</p>
          <pre><code>Đại lý A:  {{ sampleLink }}?sub2=daily_A
Đại lý B:  {{ sampleLink }}?sub2=daily_B
CTV Lan:   {{ sampleLink }}?sub2=ctv_lan</code></pre>
          <p>Đơn về có <code>sub2</code> cho biết của ai — bạn tự tính hoa hồng cho từng người bên bạn.</p>

          <h2>3. Hệ thống của bạn có mã click riêng</h2>
          <p>Mỗi lần khách bấm, hệ thống của bạn tạo một mã (vd. <code>abc-789</code>) rồi chuyển khách tới:</p>
          <pre><code>{{ sampleLink }}?sub1=abc-789</code></pre>
          <p>Khi có đơn, HUB trả về <code>sub1=abc-789</code>. Bạn tìm lượt bấm <code>abc-789</code> trong hệ thống mình và cập nhật đơn theo <code>status</code>.</p>
          <ol class="dz-steps">
            <li>Hệ thống bạn tạo mã click <code>abc-789</code> và chuyển khách tới <code>…/t/AbC123?sub1=abc-789</code>.</li>
            <li>Khách hoàn tất ở trang của chiến dịch; đơn về HUB.</li>
            <li>HUB gọi postback của bạn với <code>sub1=abc-789</code> (và có trong API <code>/conversions</code>).</li>
            <li>Bạn ghép đơn với lượt bấm <code>abc-789</code>.</li>
          </ol>

          <h2>4. Kết hợp nhiều thông tin</h2>
          <pre><code>{{ sampleLink }}?sub1=abc-789&amp;sub2=daily_A&amp;utm_source=zalo&amp;utm_medium=social</code></pre>

          <h2>5. Nền tảng quảng cáo tự điền mã</h2>
          <p>Nhiều nền tảng quảng cáo cho đặt “tham số động” trong link — nền tảng tự thay bằng mã quảng cáo khi khách bấm. Đặt tham số động đó làm giá trị của <code>sub1</code> … <code>sub5</code> hoặc <code>utm_content</code>. Cách viết tham số động xem trong hướng dẫn của nền tảng bạn dùng.</p>
        </template>

        <template v-else-if="section === 'tracking-check'">
          <h2>Kiểm tra link đã gắn đúng chưa</h2>
          <ol class="dz-steps">
            <li>Dán link đã gắn tracking vào trình duyệt. Mở ra đúng trang của chiến dịch là link chạy.</li>
            <li>Đếm dấu <code>?</code>: chỉ được có <b>một</b>. Các thông tin sau đó nối bằng <code>&amp;</code>.</li>
            <li>Tên tham số đúng chính tả như bảng ở <button type="button" class="dz-link" @click="go('tracking')">Gắn tracking của bạn</button> (chữ thường, vd. <code>utm_source</code>, không phải <code>UTM_Source</code>).</li>
            <li>Muốn xem đơn trả về trông thế nào: vào <NuxtLink to="/integration/test">Môi trường test</NuxtLink>, gọi đơn test với <code>sub1</code> của bạn.</li>
          </ol>

          <h2>Câu hỏi thường gặp</h2>
          <dl class="dz-faq">
            <dt>Link gốc đã có sẵn dấu <code>?</code> thì gắn thế nào?</dt>
            <dd>Không thêm <code>?</code> nữa — nối bằng <code>&amp;</code>. Vd. <code>…/t/AbC123?sub1=abc&amp;utm_source=zalo</code>.</dd>
            <dt>Mỗi nguồn có cần tạo một link gốc mới không?</dt>
            <dd>Không. Dùng chung một link gốc, chỉ đổi phần tracking phía sau.</dd>
            <dt>Gắn tracking có làm mất đơn hay hoa hồng không?</dt>
            <dd>Không. Đơn vẫn ghi nhận cho bạn như link gốc; tracking chỉ là thông tin thêm.</dd>
            <dt>Tracking có được gửi sang trang của chiến dịch không?</dt>
            <dd>Có thể. HUB luôn giữ lại để trả cho bạn khi có đơn, và một số chiến dịch còn chuyển tiếp UTM (đôi khi cả sub) sang trang của chiến dịch. Vì vậy không ghi thông tin cá nhân của khách vào tracking.</dd>
            <dt>Gắn tên khác ngoài bảng (vd. <code>clickid=…</code>) thì sao?</dt>
            <dd>HUB bỏ qua tên đó, link vẫn chạy. Muốn nhận lại thì đặt giá trị vào <code>sub1</code> … <code>sub5</code>.</dd>
            <dt>Đơn về mà sub / UTM trống?</dt>
            <dd>Đơn không khớp được với lượt bấm nào (khách vào bằng cách khác) thì các trường này trống.</dd>
            <dt>Xem tracking của đơn ở đâu?</dt>
            <dd>Trong API <code>/conversions</code> (trường <code>sub1</code> … <code>utm_term</code>) và trong postback (macro <code>{sub1}</code>, <code>{utm_source}</code>…).</dd>
          </dl>
        </template>

        <!-- API -->
        <template v-else-if="section === 'conversions' || section === 'campaigns' || section === 'ping'">
          <div class="dz-ep">
            <span class="dz-verb">GET</span>
            <code>{{ base }}/{{ section }}</code>
            <button type="button" class="itg-btn" @click="copy(base + '/' + section, 'ep')"><Check v-if="copied === 'ep'" :size="14" /><Copy v-else :size="14" /></button>
          </div>
          <p v-if="section === 'conversions'">Lấy đơn được tạo mới hoặc đổi trạng thái trong khoảng thời gian. <code>/orders</code> trả cùng dữ liệu. Đơn sắp theo <code>updated_at</code> tăng dần; một đơn xuất hiện lại khi đổi trạng thái — lưu theo <code>conversion_id</code> và ghi đè.</p>
          <p v-else-if="section === 'campaigns'">Các chiến dịch bạn có link gốc, kèm link. Dùng để lấy link gốc về hệ thống của bạn.</p>
          <p v-else>Kiểm tra API key: trả tên tài khoản và giờ máy chủ.</p>

          <template v-if="section === 'conversions'">
            <h2>Tham số</h2>
            <table>
              <thead><tr><th>Tham số</th><th>Bắt buộc</th><th>Mô tả</th></tr></thead>
              <tbody>
                <tr><td><code>updated_from</code></td><td>Không</td><td>Từ thời điểm (RFC3339 hoặc <code>YYYY-MM-DD</code> giờ Việt Nam). Mặc định 24 giờ trước <code>updated_to</code>.</td></tr>
                <tr><td><code>updated_to</code></td><td>Không</td><td>Đến thời điểm (không gồm). Mặc định hiện tại. Tối đa 31 ngày.</td></tr>
                <tr><td><code>status</code></td><td>Không</td><td>Chỉ lấy một trạng thái.</td></tr>
                <tr><td><code>campaign_code</code></td><td>Không</td><td>Chỉ lấy một chiến dịch.</td></tr>
                <tr><td><code>page</code>, <code>limit</code></td><td>Không</td><td>Trang (từ 1), số đơn / trang (tối đa 500, mặc định 100). Còn trang khi <code>has_more</code> = <code>true</code>.</td></tr>
                <tr><td><code>test</code></td><td>Không</td><td><code>1</code> = trả một đơn test đúng cấu trúc, mã bắt đầu bằng <code>TEST-</code>. Kèm <code>status</code> và <code>sub1</code> để chọn trạng thái và mã click của đơn test.</td></tr>
              </tbody>
            </table>
            <h2>Trường của mỗi đơn</h2>
            <table>
              <thead><tr><th>Trường</th><th>Kiểu</th><th>Mô tả</th></tr></thead>
              <tbody><tr v-for="[k, ty, d] in orderFields" :key="k"><td><code>{{ k }}</code></td><td>{{ ty }}</td><td>{{ d }}</td></tr></tbody>
            </table>
          </template>

          <h2>Mã mẫu</h2>
          <p class="dz-muted">Thay <code>{{ KEY }}</code> bằng API key ở trang <NuxtLink to="/integration">API key</NuxtLink>.</p>
          <nav class="dz-langs"><button v-for="l in langs" :key="l" type="button" :aria-pressed="lang === l" @click="lang = l">{{ l }}</button></nav>
          <pre><code>{{ sample("/" + section, section === "conversions" ? "updated_from=2026-10-19&limit=100" : "") }}</code></pre>
          <h2>Phản hồi mẫu</h2>
          <pre><code>{{ section === "conversions" ? sampleOrders : section === "campaigns" ? sampleCampaigns : '{ "data": { "ok": true, "account": "Tên tài khoản", "time": "2026-10-20T08:00:00Z" } }' }}</code></pre>
          <p class="dz-note">Gọi thử thật bằng API key của bạn ở trang <NuxtLink to="/integration/test">Môi trường test</NuxtLink>.</p>
        </template>

        <!-- Postback -->
        <template v-else-if="section === 'postback'">
          <p><b>Postback</b> là một link trên hệ thống của bạn. Mỗi khi có đơn mới hoặc đơn đổi trạng thái, HUB tự gọi link đó và gửi kèm thông tin đơn. Nhờ vậy hệ thống của bạn có đơn ngay mà không cần gọi API liên tục.</p>
          <table class="dz-kv"><tbody>
            <tr><th>Khi nào HUB gọi</th><td>Khi đơn mới về (<code>event=new</code>) và mỗi lần đơn đổi trạng thái (<code>event=status</code>).</td></tr>
            <tr><th>Mỗi postback</th><td>Một chiến dịch, một link nhận. Nhiều chiến dịch thì tạo nhiều postback.</td></tr>
            <tr><th>Thông tin gửi kèm</th><td>Do bạn chọn bằng macro — xem <button type="button" class="dz-link" @click="go('macros')">Macro</button>.</td></tr>
          </tbody></table>
          <h2>Kiểu GET</h2>
          <p>Bạn viết macro trong link; HUB thay bằng giá trị của đơn rồi gọi link:</p>
          <pre><code>https://api.cua-ban.vn/postback?order={order_id}&amp;status={status}&amp;click={sub1}&amp;source={utm_source}&amp;event={event}</code></pre>
          <h2>Kiểu POST</h2>
          <p>HUB gửi body JSON gồm mọi macro tới link, <code>Content-Type: application/json</code>:</p>
          <pre><code>{ "event": "status", "order_id": "ORD123456", "status": "approved", "sale_amount": "20000000", "commission": "180000", "campaign_code": "CAMP01", "sub1": "abc-789", "utm_source": "facebook", "member_code": "RD…", … }</code></pre>
        </template>

        <template v-else-if="section === 'postback-setup'">
          <ol class="dz-steps">
            <li>Vào trang <NuxtLink to="/integration/postbacks">Postback</NuxtLink>, bấm <b>Tạo postback</b>.</li>
            <li>Chọn chiến dịch.</li>
            <li>Dán link nhận của hệ thống bạn, có macro ở chỗ cần điền (vd. <code>?order={order_id}&amp;status={status}&amp;click={sub1}</code>).</li>
            <li>Chọn kiểu gửi GET hoặc POST.</li>
            <li>Xem bảng macro hiện ra: <code>{order_id}</code> và <code>{status}</code> bắt buộc phải có; <code>{sub1}</code> nên có để ghép đơn.</li>
            <li>Lưu, rồi vào <NuxtLink to="/integration/test">Môi trường test</NuxtLink> bấm <b>Bắn postback test</b> để xem hệ thống bạn nhận đúng chưa.</li>
          </ol>
        </template>

        <template v-else-if="section === 'macros'">
          <p>Macro viết trong ngoặc nhọn trong link postback; HUB thay bằng giá trị của đơn (đã mã hóa URL).</p>
          <table>
            <thead><tr><th>Macro</th><th>Ý nghĩa</th><th /></tr></thead>
            <tbody><tr v-for="m in partnerMacroInfo" :key="m.key"><td><code>{{ "{" + m.key + "}" }}</code></td><td>{{ m.label }}</td><td><small v-if="m.need" class="dz-need">bắt buộc</small><small v-else-if="m.advise" class="dz-advise">nên có</small></td></tr></tbody>
          </table>
        </template>

        <template v-else-if="section === 'retry'">
          <table class="dz-kv"><tbody>
            <tr><th>Nhận thành công</th><td>Trả HTTP 2xx trong 10 giây. Nội dung trả về không quan trọng.</td></tr>
            <tr><th>Gửi lại</th><td>Không nhận được 2xx: gửi lại sau 1 phút, 5 phút, 15 phút, 1 giờ, 3 giờ rồi dừng.</td></tr>
            <tr><th>Chuyển hướng</th><td>HUB không theo 3xx — dùng đúng link cuối.</td></tr>
            <tr><th>Trùng lặp</th><td>Mỗi đơn gửi một lần cho mỗi trạng thái; vẫn nên xử lý trùng theo cặp <code>conversion_id</code> + <code>status</code>.</td></tr>
            <tr><th>Thứ tự</th><td>Có thể đến không theo thứ tự; so <code>updated_at</code> để giữ trạng thái mới nhất.</td></tr>
            <tr><th>Lỡ postback</th><td>Gọi <code>/conversions</code> theo <code>updated_from</code> để lấy bù.</td></tr>
          </tbody></table>
        </template>

        <!-- Tham chiếu -->
        <template v-else-if="section === 'statuses'">
          <table>
            <thead><tr><th>status</th><th>Tên</th><th>Ý nghĩa</th></tr></thead>
            <tbody><tr v-for="[k, n, d] in statuses" :key="k"><td><code>{{ k }}</code></td><td>{{ n }}</td><td>{{ d }}</td></tr></tbody>
          </table>
        </template>
        <template v-else-if="section === 'errors'">
          <table>
            <thead><tr><th>HTTP</th><th>code</th><th>Ý nghĩa</th></tr></thead>
            <tbody><tr v-for="[h, c, d] in errors" :key="h"><td><code>{{ h }}</code></td><td><code>{{ c }}</code></td><td>{{ d }}</td></tr></tbody>
          </table>
          <pre><code>{ "error": { "code": "unauthorized", "message": "Authorization: Token &lt;API key&gt; is missing or invalid" } }</code></pre>
        </template>

        <footer class="dz-pager">
          <button v-if="prev" type="button" @click="go(prev.id)"><ChevronLeft :size="16" /><span><small>Trước</small>{{ prev.label }}</span></button>
          <span v-else />
          <button v-if="next" type="button" class="dz-pager__next" @click="go(next.id)"><span><small>Tiếp</small>{{ next.label }}</span><ChevronRight :size="16" /></button>
        </footer>
      </article>
    </div>
  </div>
</template>
<style scoped>
.dz-top { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: 12px; }
.dz-print { height: 38px; }
.dz { display: grid; grid-template-columns: 240px minmax(0, 1fr); gap: 20px; align-items: start; }
.dz-nav { position: sticky; top: 84px; padding: 14px 10px; border-radius: 16px; background: var(--hub-surface, #fff); border: 1px solid var(--hub-line, var(--color-border-default)); }
.dz-select { display: none; }
.dz-group { display: grid; gap: 1px; margin-bottom: 12px; }
.dz-group b { padding: 4px 10px; font-size: .7rem; font-weight: 800; letter-spacing: .06em; text-transform: uppercase; color: var(--hub-muted, var(--color-body-subtle)); }
.dz-group button { padding: 7px 10px; border: 0; border-radius: 8px; background: transparent; color: inherit; font: inherit; font-size: .88rem; text-align: left; cursor: pointer; }
.dz-group button:hover { background: color-mix(in srgb, var(--hub-accent, #6d4aff) 6%, transparent); }
.dz-group button[aria-current="page"] { background: color-mix(in srgb, var(--hub-accent, #6d4aff) 12%, transparent); color: var(--hub-accent, #6d4aff); font-weight: 700; }
.dz-page { min-width: 0; padding: 26px 32px 22px; border-radius: 16px; background: var(--hub-surface, #fff); border: 1px solid var(--hub-line, var(--color-border-default)); font-size: .93rem; line-height: 1.65; }
.dz-crumb { margin: 0; font-size: .74rem; font-weight: 800; letter-spacing: .06em; text-transform: uppercase; color: var(--hub-accent, #6d4aff); }
.dz-head { position: sticky; top: var(--hub-topbar-h, 74px); z-index: 6; margin: -26px -32px 14px; padding: 18px 32px 12px; border-radius: 16px 16px 0 0; background: var(--hub-surface, #fff); border-bottom: 1px solid var(--hub-line, var(--color-border-default)); }
.dz-page h1 { margin: 2px 0 0; font-size: 1.5rem; font-weight: 800; }
.dz-page h2 { margin: 24px 0 8px; font-size: 1.05rem; font-weight: 800; }
.dz-page p, .dz-page li { margin: 6px 0; }
.dz-page ul { padding-left: 22px; list-style: disc; }
.dz-steps { padding-left: 22px; list-style: decimal; }
.dz-page code { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: .84em; padding: 1px 5px; border-radius: 5px; background: color-mix(in srgb, currentColor 7%, transparent); overflow-wrap: anywhere; }
.dz-page pre { margin: 8px 0; padding: 14px 16px; border-radius: 12px; background: #16142b; color: #e9e7ff; overflow-x: auto; font-size: .82rem; line-height: 1.55; }
.dz-page pre code { background: none; padding: 0; color: inherit; overflow-wrap: normal; white-space: pre; }
.dz-page table { width: 100%; margin: 8px 0; border-collapse: collapse; font-size: .88rem; }
.dz-page th { padding: 8px 10px; text-align: left; font-size: .78rem; font-weight: 700; color: var(--hub-muted, #4b5563); background: color-mix(in srgb, currentColor 4%, transparent); border: 1px solid var(--hub-line, #e5e7eb); }
.dz-page td { padding: 8px 10px; vertical-align: top; border: 1px solid var(--hub-line, #e5e7eb); }
.dz-page td:first-child { white-space: nowrap; }
.dz-kv th { width: 170px; }
.dz-muted { color: var(--hub-muted, var(--color-body-subtle)); font-size: .86rem; }
.dz-cards { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; margin: 10px 0; }
.dz-cards div { display: grid; gap: 6px; padding: 14px 16px; border-radius: 12px; border: 1px solid var(--hub-line, var(--color-border-default)); }
.dz-cards span { font-size: .86rem; color: var(--hub-muted, var(--color-body-subtle)); }
.dz-cards button, .dz-link { justify-self: start; padding: 0; border: 0; background: none; color: var(--hub-accent, #6d4aff); font: inherit; font-weight: 600; cursor: pointer; }
.dz-ep { display: flex; align-items: center; gap: 8px; padding: 10px 12px; border-radius: 10px; border: 1px solid var(--hub-line, var(--color-border-default)); }
.dz-ep code { flex: 1; min-width: 0; background: none !important; font-size: .9rem !important; }
.dz-verb { padding: 2px 9px; border-radius: 6px; background: #16a34a; color: #fff; font-size: .74rem; font-weight: 800; }
.dz-langs { display: flex; gap: 4px; }
.dz-langs button { height: 30px; padding: 0 12px; border-radius: 8px 8px 0 0; border: 0; background: color-mix(in srgb, currentColor 6%, transparent); color: inherit; font: inherit; font-size: .82rem; font-weight: 600; cursor: pointer; }
.dz-langs button[aria-pressed="true"] { background: #16142b; color: #fff; }
.dz-langs + pre { margin-top: 0; border-top-left-radius: 0; }
.dz-note { padding: 8px 12px; border-radius: 10px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 6%, transparent); font-size: .86rem; }
.dz-warn { margin: 0 !important; font-size: .84rem; color: #b45309; }
.dz-need { color: #dc2626; font-weight: 700; }
.dz-advise { color: #d97706; font-weight: 700; }
/* Cấu tạo link */
.dz-anatomy { margin: 8px 0; padding: 14px 16px; border-radius: 12px; border: 1px solid var(--hub-line, var(--color-border-default)); font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: .9rem; overflow-wrap: anywhere; line-height: 2; }
.a-base, .a-q, .a-p, .a-and { padding: 2px 4px; border-radius: 5px; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: .86em; }
.a-base { background: color-mix(in srgb, #2563eb 12%, transparent); color: #1d4ed8; }
.a-q { background: color-mix(in srgb, #dc2626 14%, transparent); color: #b91c1c; font-weight: 800; }
.a-p { background: color-mix(in srgb, #16a34a 14%, transparent); color: #15803d; }
.a-and { background: color-mix(in srgb, #d97706 16%, transparent); color: #b45309; font-weight: 800; }
/* Tự ghép link */
.dz-builder { display: grid; gap: 12px; margin: 8px 0; padding: 16px; border-radius: 14px; border: 1px solid color-mix(in srgb, var(--hub-accent, #6d4aff) 35%, transparent); background: color-mix(in srgb, var(--hub-accent, #6d4aff) 4%, transparent); }
.dz-builder label { display: grid; gap: 4px; font-size: .8rem; font-weight: 600; color: var(--hub-muted, var(--color-body-subtle)); }
.dz-builder label > code { justify-self: start; }
.dz-builder__grid { display: grid; grid-template-columns: repeat(5, minmax(0, 1fr)); gap: 10px; }
.dz-builder__out { display: flex; align-items: flex-start; gap: 8px; padding: 10px 12px; border-radius: 10px; background: var(--hub-surface, #fff); border: 1px solid var(--hub-line, var(--color-border-default)); }
.dz-builder__out code { flex: 1; min-width: 0; background: none !important; font-size: .86rem !important; overflow-wrap: anywhere; }
.dz-faq dt { margin-top: 14px; font-weight: 700; }
.dz-faq dd { margin: 4px 0 0; color: var(--hub-muted, var(--color-body-subtle)); }
.dz-pager { display: flex; justify-content: space-between; gap: 12px; margin-top: 26px; padding-top: 16px; border-top: 1px solid var(--hub-line, var(--color-border-default)); }
.dz-pager button { display: inline-flex; align-items: center; gap: 8px; padding: 8px 12px; border-radius: 10px; border: 1px solid var(--hub-line, var(--color-border-default)); background: transparent; color: inherit; font: inherit; cursor: pointer; text-align: left; }
.dz-pager button:hover { border-color: var(--hub-accent, #6d4aff); color: var(--hub-accent, #6d4aff); }
.dz-pager span { display: grid; font-weight: 700; font-size: .9rem; }
.dz-pager small { font-size: .72rem; font-weight: 500; color: var(--hub-muted, var(--color-body-subtle)); }
.dz-pager__next { text-align: right !important; }
@media (max-width: 1100px) { .dz-builder__grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
@media (max-width: 767px) { .dz-head { top: calc(68px + var(--sat, 0px)); } }
@media (max-width: 900px) {
  .dz { grid-template-columns: 1fr; }
  .dz-nav { display: none; }
  .dz-head { margin: -18px -14px 14px; padding: 12px 14px; }
  .dz-head h1 { display: none; }
  .dz-select { display: block; width: 100%; height: 44px; margin-top: 4px; font-weight: 700 !important; padding: 0 12px; border-radius: 12px; border: 1px solid var(--hub-line, var(--color-border-default)); background: var(--hub-surface, #fff); color: inherit; font: inherit; font-size: 16px; }
  .dz-page { padding: 18px 14px; }
  .dz-cards { grid-template-columns: 1fr; }
  .dz-page td:first-child { white-space: normal; }
}
</style>
<style>
@media print {
  body * { visibility: hidden !important; }
  .dz-page, .dz-page * { visibility: visible !important; }
  .dz-page { position: absolute; left: 0; top: 0; width: 100%; border: 0; padding: 0; }
  .dz-page pre { background: #f3f4f6 !important; color: #111 !important; }
  .dz-builder, .dz-pager { display: none !important; }
}
</style>
