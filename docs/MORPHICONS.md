# Icon chuyển trạng thái

Dùng `AnimatedIcon` (Nuxt tự import từ `frontend/components/ui/AnimatedIcon.vue`) khi hình icon thay đổi theo trạng thái. Component dùng `morphicons/vue`, spring `snappy`, màu kế thừa và tôn trọng `prefers-reduced-motion`. Không gắn `key` theo trạng thái hoặc dùng `v-if` để đổi giữa hai icon: cần giữ cùng SVG để chuyển hình liên tục.

```vue
<script setup lang="ts">
import { ChevronDown, ChevronUp } from "lucide"
const open = ref(false)
</script>

<template>
  <button type="button" :aria-expanded="open" @click="open = !open">
    Tùy chọn
    <AnimatedIcon :icon="open ? ChevronUp : ChevronDown" :size="16" />
  </button>
</template>
```

`icon` nhận dữ liệu từ `lucide`, không nhận component từ `lucide-vue-next`. Hai package đang cùng phiên bản 0.544.0 để hình đồng nhất; khi nâng phiên bản hãy nâng cùng nhau. Các icon đứng yên vẫn dùng component Lucide hiện có.

Đã áp dụng: drawer mobile, thu/mở sidebar, thư mục menu, chế độ sáng/tối, Select, Combobox, hiện/ẩn mật khẩu trong đăng nhập/đăng ký/xác nhận email/đặt lại mật khẩu, accordion thông tin chiến dịch. Nút giữ tên/ARIA của hành động; SVG trang trí tự ẩn khỏi trình đọc màn hình. Wrapper vô hiệu hóa CSS xoay SVG cũ để tránh xoay hai lần. Icon sáng/tối chuyển sau khi hiệu ứng vòng tròn đổi nền hoàn tất, tránh bị snapshot của View Transitions che chuyển động.
