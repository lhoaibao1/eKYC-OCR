<script setup lang="ts">
import NetworkBackdrop from "~/components/auth/NetworkBackdrop.vue"
import "~/assets/auth.css"

// The sign-in frame (sign in, create account, forgot password, reset / confirm email). Desktop (owner, 2026-10-30,
// demo "Đường đi của đồng tiền" approved): the 3RDHub Vietnam lockup, the path a link takes to become commission and
// the Bộ Công Thương notice on night navy; the card on a raised panel on the right. Phones keep their own look (the
// network backdrop as a header, the card as a sheet — assets/auth.css).
useHead({ link: [{ rel: "stylesheet", href: "https://fonts.googleapis.com/css2?family=Nunito:wght@600;700;800;900&display=swap" }] })
const year = new Date().getFullYear()
// Behind the release switch "login_v2" (Phát hành → hạng mục): until it is on, Prod keeps the previous look. The
// frame waits for the switch (an empty page for a moment) rather than flashing one look and then the other.
const { feature, ready } = useFeatures()
const night = computed(() => feature("login_v2"))
</script>
<template>
  <main v-if="!ready" class="login" />
  <main v-else class="login" :class="{ 'login--night': night }">
    <NetworkBackdrop class="login__net" />
    <section class="login__side">
      <slot name="side"><template v-if="night">
        <div class="login__lockup">
          <svg viewBox="0 0 62 42" aria-hidden="true"><path d="M31 3C45 3 53 3.6 56.6 6.2C59.8 8.6 59.2 14.6 59.2 20.4C59.2 28.3 57.6 33.6 54.6 36C51.6 38.2 44.8 37.4 31 37.4C17.2 37.4 10.4 38.2 7.4 36C4.4 33.6 2.8 28.3 2.8 20.4C2.8 14.6 2.2 8.6 5.4 6.2C9 3.6 17 3 31 3Z" fill="none" stroke="currentColor" stroke-width="3.6" /><rect x="18" y="13" width="5.6" height="12" rx="2.8" fill="currentColor" /><path d="M36.5 22Q41 15.5 45.5 22" fill="none" stroke="currentColor" stroke-width="3.6" stroke-linecap="round" /></svg>
          <span>3RDHub <b>Vietnam</b></span>
        </div>
        <h2 class="login__story">Từ một đường link đến từng đồng hoa hồng.</h2>
        <p class="login__story-sub">3RDHub theo dõi mỗi bước của đơn hàng, để bạn biết tiền của mình đang ở đâu.</p>
        <div class="login__trail" aria-hidden="true">
          <svg viewBox="0 0 900 320">
            <path class="t-road" d="M110 240C200 240 200 110 300 110S420 240 530 240S660 90 790 90" />
            <path class="t-ink" d="M110 240C200 240 200 110 300 110S420 240 530 240S660 90 790 90" />
            <g class="t-bot" transform="translate(28 198)">
              <path class="t-rim" d="M44 4C64 4 75 5 80 9C84.5 12.5 84 21 84 29C84 40 81.6 47.6 77.4 51C73 54 63.4 53 44 53C24.6 53 15 54 10.6 51C6.4 47.6 4 40 4 29C4 21 3.5 12.5 8 9C13 5 24 4 44 4Z" />
              <rect class="t-pupil" x="26" y="18" width="8" height="17" rx="4" />
              <path class="t-wink" d="M51 31Q57.5 22 64 31" />
            </g>
            <circle class="t-node" cx="300" cy="110" r="12" /><circle class="t-node" cx="530" cy="240" r="12" />
            <circle class="t-coin" cx="790" cy="90" r="32" /><text class="t-coin-t" x="779" y="101">₫</text>
            <text class="t-step" x="28" y="282">Bước 1</text><text class="t-what" x="28" y="306">Khách bấm link của bạn</text>
            <text class="t-step" x="250" y="60">Bước 2</text><text class="t-what" x="250" y="84">Đơn hàng được ghi nhận</text>
            <text class="t-step" x="480" y="282">Bước 3</text><text class="t-what" x="480" y="306">Đối tác duyệt đơn</text>
            <text class="t-step" x="672" y="20">Bước 4</text><text class="t-what" x="672" y="44">Hoa hồng vào số dư</text>
          </svg>
        </div>
      </template></slot>
      <footer v-if="night" class="login__foot">
        <span>© {{ year }} 3RDVN Technology</span>
        <NuxtLink to="/privacy">Bảo vệ dữ liệu cá nhân</NuxtLink>
        <NuxtLink to="/terms">Điều khoản sử dụng</NuxtLink>
        <a href="https://online.gov.vn/nen-tang/07af9ec2-8fb6-4bfa-93ed-b960a9d6f21d" target="_blank" rel="noopener" title="Đã xác nhận với Bộ Công Thương" class="login__bct">
          <img src="https://fileserver.online.gov.vn/uploads/Resources/iconxacnhan/DaThongBao.png" alt="Đã thông báo Bộ Công Thương" height="44" />
        </a>
      </footer>
    </section>
    <section class="login__panel">
      <div v-if="!night" class="login__halo" aria-hidden="true" />
      <slot />
    </section>
  </main>
</template>
