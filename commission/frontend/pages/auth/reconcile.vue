<script setup lang="ts">
import { ArrowLeft, ArrowRight, BarChart3, Fingerprint, ScanFace, ShieldCheck } from 'lucide-vue-next'
import { checkedDevicePasskey, deviceBiometric, passkeyCancelled, passkeyError, passkeySupported, prepareSignIn, preparedFresh, signInWithPasskey, type Prepared } from '~/lib/passkey'
import { errorMessage } from '~/lib/feedback'
import { useQuery } from '@tanstack/vue-query'
import SignInPane from '~/components/auth/SignInPane.vue'
import SocialButtons from '~/components/auth/SocialButtons.vue'
import ForgotPane from '~/components/auth/ForgotPane.vue'
import { api } from '~/lib/api/client'
definePageMeta({layout:'default',middleware:['guest']})

const brand=computed(()=>'3RDHub Vietnam') // the app's own name, not the HUB appearance setting
useHead({title:computed(()=>`Đăng nhập Đối soát · ${brand.value}`)})
// Two backgrounds from Superdesign (owner, 2026-10-31), picked in Cài đặt đối soát → Giao diện: night / light.
const lookQ=useQuery({queryKey:['/api/v1/doisoat/look'],queryFn:()=>api<{data:{login:'classic'|'night'|'light'}}>('/api/v1/doisoat/look')})
const bg=computed(()=>lookQ.data.value?.data.login||'classic') // 'classic' = the first Power BI sign-in (Mặc định)
useHead({link:[{rel:'stylesheet',href:'https://fonts.googleapis.com/css2?family=Nunito:wght@600;700;800;900&display=swap'}]})
const bars=[22,34,28,46,40,58,50,66,44,72,62,80,70,88,76,92]
const reset=useQuery({queryKey:['reset-status'],queryFn:()=>api<{data:{enabled:boolean}}>('/api/v1/auth/password/forgot')})
const step=ref<'email'|'password'|'forgot'>('email'),email=ref(''),error=ref('')
const emailInput=ref<HTMLInputElement|null>(null)
// Microsoft / Power BI sign-in feel (owner, 2026-11-01: "hiệu ứng login chưa thấy rõ, đặc biệt là khúc nhập email"):
// after Tiếp theo the dots run along the card, the email step slides out left and the password step slides in.
const going=ref(false)
function next(){if(going.value)return;error.value='';const value=email.value.trim();if(!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(value)){error.value='Vui lòng nhập địa chỉ email tài khoản HUB hợp lệ.';emailInput.value?.focus();return}email.value=value;going.value=true;setTimeout(()=>{step.value='password';going.value=false},750)}
// Sign in with the device's Face ID / Touch ID / fingerprint (owner, 2026-11-01), shown only on a device that turned it
// on in Cài đặt → Bảo mật & đăng nhập; no email needed — the device knows whose passkey it holds.
const bio=ref(deviceBiometric()),canPasskey=ref(false),hasPasskey=ref(false),pkBusy=ref(false)
let prep:Prepared|null=null
const prime=async()=>{try{prep=await prepareSignIn()}catch{prep=null}}
// Like a banking app: on a device that turned it on, Face ID / Touch ID starts by itself when the page opens. Some
// browsers refuse a scan nobody tapped for; then the button stays there, one tap away, without an error.
const auto=ref(false),signedOut=!!useRoute().query.thoat // no automatic scan right after Đăng xuất
onMounted(async()=>{bio.value=deviceBiometric();canPasskey.value=await passkeySupported();hasPasskey.value=canPasskey.value&&!!(await checkedDevicePasskey());if(canPasskey.value&&hasPasskey.value){await prime();if(step.value==='email'&&!going.value&&!signedOut){auto.value=true;void passkey()}}})
const session=useSessionStore()
// No await before signInWithPasskey: iPhone opens Face ID only straight from the tap.
async function passkey(){
 if(going.value||pkBusy.value)return
 error.value=''
 if(!preparedFresh(prep)){await prime();if(!prep){error.value='Không kết nối được, thử lại';return}}
 pkBusy.value=true
 try{await signInWithPasskey(prep!);session.loaded=false;await session.load(true);useTenantStore().reset();await navigateTo('/bi')}
 catch(e){const quiet=auto.value&&e instanceof DOMException;if(!passkeyCancelled(e)&&!quiet)error.value=e instanceof DOMException?passkeyError(e,bio.value):errorMessage(e,passkeyError(e,bio.value));pkBusy.value=false;prep=null;void prime()}
 finally{auto.value=false}
}
watch(step,()=>void nextTick(()=>document.querySelector<HTMLInputElement>(':is(.bi-login,.blc) input:not([type="hidden"])')?.focus()))
</script>
<template>
 <main v-if="bg==='classic'" class="blc">
  <div class="blc__backdrop" aria-hidden="true"/>
  <section class="blc__card" :class="{'is-busy':going||pkBusy}" aria-label="Đăng nhập cổng đối soát">
   <div class="pbi-dots" aria-hidden="true"><i/><i/><i/><i/><i/></div>
   <div class="blc__brand"><BarChart3 :size="25"/><span>{{brand}}</span></div>
   <p class="blc__product">Cổng Đối soát</p>
   <button v-if="step!=='email'" type="button" class="blc__account" aria-label="Đổi tài khoản" @click="step='email'"><ArrowLeft :size="16"/><span>{{email}}</span></button>
   <h1 :key="step" :class="{'is-leaving':going}">{{step==='email'?'Đăng nhập':step==='forgot'?'Đặt lại mật khẩu':'Nhập mật khẩu'}}</h1>
   <p v-if="step==='email'" class="blc__intro">Xem báo cáo đối soát theo quyền tài khoản của bạn.</p>
   <form v-if="step==='email'" class="blc__email" :class="{'is-leaving':going}" novalidate @submit.prevent="next">
    <button v-if="canPasskey&&hasPasskey" type="button" class="blc__passkey" :class="{'is-main':hasPasskey}" :disabled="pkBusy" @click="passkey"><ScanFace v-if="bio.kind==='faceid'||bio.kind==='hello'" :size="22"/><Fingerprint v-else :size="22"/><span>Đăng nhập bằng {{bio.label}}</span></button><p v-if="canPasskey&&hasPasskey" class="blc__or"><span>hoặc dùng email</span></p>
        <label class="blc__sr" for="reconcile-email-c">Email tài khoản HUB</label><input id="reconcile-email-c" ref="emailInput" v-model="email" type="email" inputmode="email" autocomplete="username" placeholder="Email tài khoản HUB" required maxlength="320" :aria-invalid="!!error" aria-describedby="reconcile-login-error-c"/>
    <p v-if="error" id="reconcile-login-error-c" role="alert" class="blc__error">{{error}}</p>
    <p class="blc__help">Sử dụng tài khoản {{brand}} đã được cấp quyền <b>Xem Đối soát</b>.</p>
    <div class="blc__buttons"><button type="submit">Tiếp theo<ArrowRight :size="14"/></button></div>
    <SocialButtons/>
   </form>
   <SignInPane v-else-if="step==='password'" :email="email" :reset-enabled="Boolean(reset.data.value?.data.enabled)" redirect-to="/bi" hide-email hide-social quiet @forgot="step='forgot'"/>
   <template v-else><ForgotPane :email="email" :enabled="Boolean(reset.data.value?.data.enabled)" plain @back="step='password'"/><button type="button" class="blc__back" @click="step='password'">Quay lại đăng nhập</button></template>
   <div class="blc__scope"><ShieldCheck :size="13"/><span>Dữ liệu chỉ hiển thị trong phạm vi được cấp.</span></div>
  </section>
  <div class="blc__support">Chưa có quyền truy cập? Liên hệ quản trị viên {{brand}}.</div>
  <footer class="blc__footer"><span>© {{new Date().getFullYear()}} 3RDVN Technology</span><a href="https://app.3rdvn.io.vn/terms" target="_blank" rel="noopener">Điều khoản sử dụng</a><a href="https://app.3rdvn.io.vn/privacy" target="_blank" rel="noopener">Quyền riêng tư</a><a class="blc__bct" href="https://online.gov.vn/nen-tang/07af9ec2-8fb6-4bfa-93ed-b960a9d6f21d" target="_blank" rel="noopener" title="Đã thông báo Bộ Công Thương"><img src="https://fileserver.online.gov.vn/uploads/Resources/iconxacnhan/DaThongBao.png" alt="Đã thông báo Bộ Công Thương" height="36"></a></footer>
 </main>
 <main v-else class="bi-login" :class="`bi-login--${bg}`">
  <div class="bi-login__backdrop" aria-hidden="true">
   <template v-if="bg==='night'">
    <div class="bl-grid"/>
    <div class="bl-bars"><i v-for="(h,i) in bars" :key="i" :class="{o:h===66||h===88}" :style="{height:h+'%'}"/></div>
    <svg class="bl-trend" viewBox="0 0 1440 300" preserveAspectRatio="none"><defs><linearGradient id="bl-g" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#FF6A2B" stop-opacity=".16"/><stop offset="1" stop-color="#FF6A2B" stop-opacity="0"/></linearGradient></defs><path d="M0 250 C160 230 240 180 380 190 S620 120 760 140 S1000 70 1140 90 S1340 30 1440 40 L1440 300 L0 300Z" fill="url(#bl-g)"/><path d="M0 250 C160 230 240 180 380 190 S620 120 760 140 S1000 70 1140 90 S1340 30 1440 40" fill="none" stroke="#FF6A2B" stroke-width="2.5" stroke-opacity=".7"/></svg>
   </template>
   <template v-else>
    <div class="bl-band"/><div class="bl-glow"/><div class="bl-ledger"/>
    <div class="bl-kpis"><svg v-for="d in ['M0 60 L30 48 L60 52 L90 30 L120 36 L150 18 L190 10','M0 50 L40 54 L80 34 L120 40 L160 20 L190 24','M0 62 L30 58 L60 40 L100 44 L140 26 L190 14','M0 40 L40 46 L80 30 L120 34 L160 16 L190 20']" :key="d" viewBox="0 0 190 70"><path :d="d" fill="none" stroke="#0B2A6F" stroke-width="2.5" stroke-linecap="round"/></svg></div>
   </template>
  </div>
  <section class="bi-login__card" :class="{'is-busy':going||pkBusy}" aria-label="Đăng nhập cổng đối soát">
   <div class="pbi-dots" aria-hidden="true"><i/><i/><i/><i/><i/></div>
   <div class="bi-login__brand">
    <svg class="bi-login__mark" viewBox="0 0 64 64" width="40" height="40" aria-hidden="true"><rect width="64" height="64" rx="15" fill="#0B2A6F"/><rect x="11" y="17" width="42" height="30" rx="13" fill="none" stroke="#fff" stroke-width="4.4"/><rect x="22.5" y="25.5" width="5.6" height="13" rx="2.8" fill="#fff"/><path d="M35.5 35a6.6 6.6 0 0 1 11 0" stroke="#FF6A2B" stroke-width="4.4" fill="none" stroke-linecap="round"/></svg>
    <div><b class="bi-login__wm">3RDHub <span>Vietnam</span></b><small class="bi-login__product">Cổng Đối soát</small></div>
   </div>
   <button v-if="step!=='email'" type="button" class="bi-login__account" aria-label="Đổi tài khoản" @click="step='email'"><ArrowLeft :size="16"/><span>{{email}}</span></button>
   <h1 :key="step" :class="{'is-leaving':going}">{{step==='email'?'Đăng nhập':step==='forgot'?'Đặt lại mật khẩu':'Nhập mật khẩu'}}</h1>
   <p v-if="step==='email'" class="bi-login__intro">Xem báo cáo đối soát theo quyền tài khoản của bạn.</p>
   <form v-if="step==='email'" class="bi-login__email" :class="{'is-leaving':going}" novalidate @submit.prevent="next">
    <button v-if="canPasskey&&hasPasskey" type="button" class="bi-login__passkey" :class="{'is-main':hasPasskey}" :disabled="pkBusy" @click="passkey"><ScanFace v-if="bio.kind==='faceid'||bio.kind==='hello'" :size="22"/><Fingerprint v-else :size="22"/><span>Đăng nhập bằng {{bio.label}}</span></button><p v-if="canPasskey&&hasPasskey" class="bi-login__or"><span>hoặc dùng email</span></p>
        <label class="bi-login__label" for="reconcile-email">Email tài khoản HUB</label><input id="reconcile-email" ref="emailInput" v-model="email" type="email" inputmode="email" autocomplete="username" placeholder="ten@congty.vn" required maxlength="320" :aria-invalid="!!error" aria-describedby="reconcile-login-error"/>
    <p v-if="error" id="reconcile-login-error" role="alert" class="bi-login__error">{{error}}</p>
    <p class="bi-login__help">Sử dụng tài khoản {{brand}} đã được cấp quyền <b>Xem Đối soát</b>.</p>
    <div class="bi-login__buttons"><button type="submit">Tiếp theo<ArrowRight :size="16"/></button></div>
    <SocialButtons/>
   </form>
   <SignInPane v-else-if="step==='password'" :email="email" :reset-enabled="Boolean(reset.data.value?.data.enabled)" redirect-to="/bi" hide-email hide-social quiet @forgot="step='forgot'"/>
   <template v-else><ForgotPane :email="email" :enabled="Boolean(reset.data.value?.data.enabled)" plain @back="step='password'"/><button type="button" class="bi-login__back" @click="step='password'">Quay lại đăng nhập</button></template>
   <div class="bi-login__scope"><ShieldCheck :size="14"/><span>Dữ liệu chỉ hiển thị trong phạm vi được cấp.</span></div>
  </section>
  <div class="bi-login__support">Chưa có quyền truy cập? Liên hệ quản trị viên {{brand}}.</div>
  <footer class="bi-login__footer">
   <span>© {{new Date().getFullYear()}} 3RDVN Technology</span><a href="https://app.3rdvn.io.vn/terms" target="_blank" rel="noopener">Điều khoản sử dụng</a><a href="https://app.3rdvn.io.vn/privacy" target="_blank" rel="noopener">Quyền riêng tư</a>
   <a class="bi-login__bct" href="https://online.gov.vn/nen-tang/07af9ec2-8fb6-4bfa-93ed-b960a9d6f21d" target="_blank" rel="noopener" title="Đã thông báo Bộ Công Thương"><img src="https://fileserver.online.gov.vn/uploads/Resources/iconxacnhan/DaThongBao.png" alt="Đã thông báo Bộ Công Thương" height="44"></a>
  </footer>
 </main>
</template>
<style scoped>
.blc{min-height:100dvh;position:relative;display:flex;flex-direction:column;align-items:center;justify-content:center;padding:65px 24px 90px;background:#f0f0ed;color:#1b1b1b;font:15px/1.5 "Segoe UI",-apple-system,BlinkMacSystemFont,Arial,sans-serif;color-scheme:light;isolation:isolate}.blc__backdrop{position:absolute;inset:0;z-index:-1;overflow:hidden;background:radial-gradient(ellipse at 18% 24%,#dae7eb88,transparent 48%),radial-gradient(ellipse at 82% 72%,#ece4d7aa,transparent 45%),#f1f1ee}.blc__card{width:440px;max-width:100%;background:#fff;padding:43px 44px 30px;box-shadow:0 2px 7px #0003;min-height:345px}.blc__brand{display:flex;align-items:center;gap:9px;color:#5e5e5e;font-size:17px;font-weight:600;letter-spacing:-.2px}.blc__brand svg{color:#d8a400;flex:none}.blc__product{font-size:11px;color:#777;margin:7px 0 22px}.blc h1{color:#1b1b1b!important;font-size:24px;font-weight:600;line-height:1.3;margin:14px 0 17px;letter-spacing:-.4px}.blc__intro{font-size:13px;margin:0 0 15px;color:#605e5c}.blc__email>input{height:38px;width:100%;border:0;border-bottom:1px solid #666;border-radius:0;background:#fff;color:#1b1b1b;outline:0;font:15px "Segoe UI",Arial,sans-serif;padding:6px 0}.blc__email>input:focus{border-bottom:2px solid #0067b8}.blc__help{font-size:12px;line-height:1.7;margin:20px 0 24px;color:#605e5c}.blc__help b{font-weight:600}.blc__buttons{display:flex;justify-content:flex-end;margin:22px 0 9px}.blc__buttons>button{display:flex;align-items:center;justify-content:center;gap:10px;min-width:108px;min-height:33px;padding:6px 15px;border:0;border-radius:0;background:#0067b8;color:#fff;font:14px "Segoe UI",Arial,sans-serif;cursor:pointer}.blc__buttons>button:hover{background:#005da6}.blc__scope{display:flex;align-items:center;gap:6px;margin-top:28px;color:#8a8886;font-size:10px}.blc__account{display:flex;align-items:center;gap:9px;border:0;background:transparent;padding:0;color:#323130;font:13px "Segoe UI",Arial,sans-serif;cursor:pointer;max-width:100%;margin:5px 0 15px}.blc__account>span{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}.blc__account>svg{flex:none}.blc__support{width:440px;max-width:100%;padding:16px 22px;background:#ffffffbd;box-shadow:0 2px 7px #0002;margin-top:20px;font-size:11px;color:#605e5c;line-height:1.7}.blc__footer{position:absolute;bottom:12px;right:24px;display:flex;align-items:center;gap:20px;color:#605e5c;font-size:11px}.blc__footer a{color:inherit;text-decoration:none}.blc__footer a:hover{text-decoration:underline}.blc__bct img{height:36px;display:block}.blc__error{font-size:13px;color:#c42b1c;margin:10px 0}.blc__back{padding:0;border:0;background:none;color:#0067b8;font-size:12px;margin-top:16px;cursor:pointer}.blc__sr{position:absolute;width:1px;height:1px;clip-path:inset(50%);overflow:hidden}.blc :deep(.login__pane){display:grid;gap:12px}.blc :deep(.login__field){display:grid;gap:5px}.blc :deep(.login__label){display:flex;align-items:center;justify-content:space-between;font-size:12px;color:#605e5c}.blc :deep(.login__control){display:flex;align-items:center;border:0;border-bottom:1px solid #666;border-radius:0;background:#fff;box-shadow:none;height:39px;padding:0}.blc :deep(.login__control:focus-within){border-bottom:2px solid #0067b8;box-shadow:none}.blc :deep(.login__control input){flex:1;min-width:0;width:0;border:0;outline:0;box-shadow:none;border-radius:0;background:#fff;color:#1b1b1b;font:15px "Segoe UI",Arial,sans-serif;padding:6px 0}.blc :deep(.login__icon){display:none}.blc :deep(.login__eye){display:grid;place-items:center;background:none;border:0;color:#605e5c;width:34px;height:34px;padding:0}.blc :deep(.login__submit){display:flex;align-items:center;justify-content:center;gap:7px;justify-self:end;min-width:108px;width:auto;min-height:33px;height:auto;padding:7px 16px;margin-top:16px;border:0;border-radius:0;background:#0067b8;color:#fff;box-shadow:none;font:14px "Segoe UI",Arial,sans-serif;cursor:pointer}.blc :deep(.login__submit-shine){display:none}.blc :deep(.login__submit:disabled){opacity:.55}.blc :deep(.login__forgot),.blc :deep(.login__linkbtn){color:#0067b8;background:none;border:0;padding:0;font-size:12px;text-decoration:none;cursor:pointer}.blc :deep(.login__alert),.blc :deep(.login__err){color:#c42b1c;background:none;border:0;padding:0;font-size:12px}.blc :deep(.login__help),.blc :deep(.login__done){font-size:12px;line-height:1.8;color:#605e5c}.blc :deep(.login__social){display:flex;flex-wrap:wrap;gap:9px;margin-top:23px}.blc :deep(.login__sso){display:flex;align-items:center;justify-content:center;gap:7px;background:#fff;border:1px solid #d2d0ce;color:#323130;border-radius:0;padding:7px 10px;flex:1;font:12px "Segoe UI",Arial,sans-serif;box-shadow:none}.blc :deep(.login__sso-mark){display:grid;place-items:center;width:17px;height:17px}.blc :deep(.login__sso-mark svg){width:17px;height:17px}.blc :deep(.login__or){display:none}.blc :deep(.login__done h1){font-size:19px}.blc :is(button,input,a):focus-visible{outline:2px solid #0067b8;outline-offset:3px}
.bi-login{--n:#0B2A6F;--o:#FF6A2B;--ink:#14213d;--sub:#4a5677;--mut:#7a84a0;--ln:#cfd6e6;min-height:100dvh;position:relative;display:flex;flex-direction:column;align-items:center;justify-content:center;padding:72px 24px 120px;color:var(--ink);font:600 15px/1.5 Nunito,system-ui,sans-serif;color-scheme:light;isolation:isolate;overflow:hidden}
.bi-login__backdrop{position:absolute;inset:0;z-index:-1;overflow:hidden}
.bi-login--night{background:radial-gradient(1200px 700px at 78% 18%,#16408f55,transparent 60%),radial-gradient(900px 600px at 12% 88%,#FF6A2B1f,transparent 60%),linear-gradient(160deg,#0a2160 0%,#071a46 45%,#040f2b 100%)}
.bl-grid{position:absolute;inset:0;background-image:linear-gradient(#ffffff0a 1px,transparent 1px),linear-gradient(90deg,#ffffff0a 1px,transparent 1px);background-size:56px 56px;mask-image:radial-gradient(ellipse at 50% 45%,#000 30%,transparent 78%)}
.bl-bars{position:absolute;left:6%;right:6%;bottom:78px;height:240px;display:flex;align-items:flex-end;gap:14px;opacity:.55}
.bl-bars i{flex:1;border-radius:6px 6px 0 0;background:linear-gradient(#2a5bd0,#0B2A6F00)}.bl-bars i.o{background:linear-gradient(#FF6A2B,#FF6A2B00)}
.bl-trend{position:absolute;left:0;right:0;bottom:78px;width:100%;height:300px;opacity:.85}
.bi-login--light{background:#f3f5fa}
.bl-band{position:absolute;inset:0 0 auto 0;height:46%;background:linear-gradient(135deg,#0B2A6F 0%,#0a2160 60%,#123a8f 100%);clip-path:polygon(0 0,100% 0,100% 72%,0 100%)}
.bl-band::after{content:"";position:absolute;inset:0;background-image:radial-gradient(#ffffff22 1.2px,transparent 1.3px);background-size:22px 22px;mask-image:linear-gradient(90deg,transparent,#000 30%,#000 70%,transparent)}
.bl-glow{position:absolute;width:520px;height:520px;right:-120px;top:-160px;border-radius:50%;background:radial-gradient(#FF6A2B55,transparent 65%)}
.bl-ledger{position:absolute;left:0;right:0;bottom:70px;height:38%;background-image:repeating-linear-gradient(#0B2A6F0d 0 1px,transparent 1px 34px);mask-image:linear-gradient(transparent,#000 40%)}
.bl-kpis{position:absolute;bottom:96px;left:5%;right:5%;display:flex;justify-content:space-between;opacity:.5}.bl-kpis svg{width:190px;height:70px}
.bi-login__card{width:440px;max-width:100%;background:#fff;border-radius:14px;padding:40px 42px 28px}
.bi-login--night .bi-login__card{box-shadow:0 30px 80px #00081f99,0 0 0 1px #ffffff14}.bi-login--light .bi-login__card{box-shadow:0 24px 60px #0B2A6F2e,0 2px 6px #0B2A6F14}
.bi-login__brand{display:flex;align-items:center;gap:12px}.bi-login__mark{flex:none}
.bi-login__wm{display:block;font-weight:900;font-size:19px;letter-spacing:-.2px;color:var(--n)}.bi-login__wm span{color:var(--o)}
.bi-login__product{display:block;font-weight:700;font-size:12px;color:#5b6787;margin-top:1px}
.bi-login h1{color:var(--n)!important;font-weight:900;font-size:26px;line-height:1.3;margin:26px 0 6px;letter-spacing:-.3px}
.bi-login__intro{margin:0 0 20px;font-size:14px;color:var(--sub)}
.bi-login__label{display:block;margin-bottom:6px;font-size:12px;font-weight:800;color:#3b4767}
.bi-login__email>input{height:44px;width:100%;border:1.5px solid var(--ln);border-radius:10px;padding:0 14px;background:#fff;color:var(--ink);outline:0;font:600 15px Nunito,sans-serif}
.bi-login__email>input:focus{border-color:var(--n);box-shadow:0 0 0 3px #0B2A6F22}
.bi-login__help{font-size:12.5px;line-height:1.6;margin:14px 0 4px;color:#5b6787}.bi-login__help b{color:var(--n);font-weight:800}
.bi-login__buttons{display:flex;justify-content:flex-end;margin:16px 0 18px}
.bi-login__buttons>button,.bi-login :deep(.login__submit){display:inline-flex;align-items:center;justify-content:center;gap:8px;min-width:120px;height:42px;padding:0 20px;border:0;border-radius:10px;background:var(--n);color:#fff;font:800 14px Nunito,sans-serif;cursor:pointer;box-shadow:none}
.bi-login__buttons>button:hover,.bi-login :deep(.login__submit:hover){background:#0d3389}
.bi-login__scope{display:flex;align-items:center;gap:6px;margin-top:22px;color:var(--mut);font-size:11.5px;font-weight:700}
.bi-login__account{display:flex;align-items:center;gap:9px;border:0;background:transparent;padding:0;color:var(--sub);font:700 13px Nunito,sans-serif;cursor:pointer;max-width:100%;margin:18px 0 0}.bi-login__account>span{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}.bi-login__account>svg{flex:none}
.bi-login__support{width:440px;max-width:100%;margin-top:16px;padding:14px 20px;border-radius:12px;font-size:12.5px;font-weight:700}
.bi-login--night .bi-login__support{background:#ffffff10;color:#c9d3ec;border:1px solid #ffffff1c;backdrop-filter:blur(6px)}.bi-login--light .bi-login__support{background:#fff;color:var(--sub);border:1px solid #e3e8f2}
.bi-login__footer{position:absolute;left:0;right:0;bottom:0;display:flex;align-items:center;justify-content:center;gap:22px;padding:12px 28px;font-size:12px;font-weight:700}
.bi-login--night .bi-login__footer{color:#9fb0d6;border-top:1px solid #ffffff12;background:#040f2bcc}.bi-login--light .bi-login__footer{color:#5b6787;background:#fff;border-top:1px solid #e3e8f2}
.bi-login__footer a{color:inherit;text-decoration:none}.bi-login__footer a:hover{text-decoration:underline}
.bi-login__bct img{height:44px;display:block}.bi-login--night .bi-login__bct{background:#fff;border-radius:8px;padding:3px 6px}
.bi-login__error{font-size:13px;color:#c42b1c;margin:10px 0 0;font-weight:700}
.bi-login__back{padding:0;border:0;background:none;color:var(--n);font:800 12.5px Nunito,sans-serif;margin-top:16px;cursor:pointer}
.bi-login :deep(.login__pane){display:grid;gap:12px;margin-top:14px}
.bi-login :deep(.login__field){display:grid;gap:6px}
.bi-login :deep(.login__label){display:flex;align-items:center;justify-content:space-between;font-size:12px;font-weight:800;color:#3b4767}
.bi-login :deep(.login__control){display:flex;align-items:center;border:1.5px solid var(--ln);border-radius:10px;background:#fff;box-shadow:none;height:44px;padding:0 6px 0 14px}
.bi-login :deep(.login__control:focus-within){border-color:var(--n);box-shadow:0 0 0 3px #0B2A6F22}
.bi-login :deep(.login__control input){flex:1;min-width:0;width:0;border:0;outline:0;box-shadow:none;border-radius:0;background:#fff;color:var(--ink);font:600 15px Nunito,sans-serif;padding:0}
.bi-login :deep(.login__icon){display:none}
.bi-login :deep(.login__eye){display:grid;place-items:center;background:none;border:0;color:var(--sub);width:34px;height:34px;padding:0}
.bi-login :deep(.login__submit){justify-self:end;margin-top:12px}
.bi-login :deep(.login__submit-shine){display:none}.bi-login :deep(.login__submit:disabled){opacity:.55}
.bi-login :deep(.login__forgot),.bi-login :deep(.login__linkbtn){color:var(--n);background:none;border:0;padding:0;font-size:12px;font-weight:800;text-decoration:none;cursor:pointer}
.bi-login :deep(.login__alert),.bi-login :deep(.login__err){color:#c42b1c;background:none;border:0;padding:0;font-size:12.5px;font-weight:700}
.bi-login :deep(.login__help),.bi-login :deep(.login__done){font-size:12.5px;line-height:1.7;color:#5b6787}
.bi-login :deep(.login__social){display:grid;grid-template-columns:1fr 1fr;gap:10px;margin-top:4px}
.bi-login :deep(.login__sso){display:flex;align-items:center;justify-content:center;gap:8px;height:40px;background:#fff;border:1.5px solid #dfe4ef;color:#24304f;border-radius:10px;padding:0 10px;font:700 13px Nunito,sans-serif;box-shadow:none}
.bi-login :deep(.login__sso:hover){border-color:#b9c3da}
.bi-login :deep(.login__sso-mark){display:grid;place-items:center;width:17px;height:17px}.bi-login :deep(.login__sso-mark svg){width:17px;height:17px}
.bi-login :deep(.login__or){display:none}.bi-login :deep(.login__done h1){font-size:19px}
.bi-login :is(button,input,a):focus-visible{outline:2px solid var(--o);outline-offset:3px}

/* One border per field (owner, 2026-11-01): the box shows focus; the input inside never draws the HUB's own outline. */
.bi-login :deep(.login__control input:focus),.bi-login :deep(.login__control input:focus-visible),.blc :deep(.login__control input:focus),.blc :deep(.login__control input:focus-visible){outline:none!important;box-shadow:none!important;border:0!important}
.bi-login__email>input:focus-visible{outline:none}.blc__email>input:focus-visible{outline:none}

/* Power BI / Microsoft sign-in motion (owner, 2026-11-01): the card rises in, each step slides in from the right
   (the email step slides out left after Tiếp theo), the running dots sit on top of the card while working, the
   field underline grows on focus. */
.blc__backdrop,.bi-login__backdrop{animation:pbi-fade .8s ease both}
.blc__card,.bi-login__card{position:relative;overflow:hidden;animation:pbi-rise .6s cubic-bezier(.16,.8,.24,1) .1s both}
.blc__support{animation:pbi-rise .6s cubic-bezier(.16,.8,.24,1) .25s both}
.blc__card form,.bi-login__card form,.blc__card h1,.bi-login__card h1,.blc__account,.bi-login__account{animation:pbi-slide .45s cubic-bezier(.16,.8,.24,1) both}
.blc__card .is-leaving,.bi-login__card .is-leaving{animation:pbi-out .3s cubic-bezier(.6,0,.8,.4) .42s both}
.is-busy :is(input,button){pointer-events:none}
.is-busy .blc__email>input,.is-busy .bi-login__email>input{opacity:.6}
.pbi-dots{position:absolute;top:0;left:0;right:0;height:4px;overflow:hidden;opacity:0;transition:opacity .2s}
.blc__card.is-busy .pbi-dots,.bi-login__card.is-busy .pbi-dots,.blc__card:has([aria-busy="true"]) .pbi-dots,.bi-login__card:has([aria-busy="true"]) .pbi-dots{opacity:1}
.pbi-dots i{position:absolute;top:0;left:-6px;width:5px;height:5px;border-radius:50%;background:#0067b8;animation:pbi-dot 1.8s cubic-bezier(.2,.6,.8,.4) infinite}
.bi-login .pbi-dots i{background:#F2C811}
.pbi-dots i:nth-child(2){animation-delay:.1s}.pbi-dots i:nth-child(3){animation-delay:.2s}.pbi-dots i:nth-child(4){animation-delay:.3s}.pbi-dots i:nth-child(5){animation-delay:.4s}
.blc__email>input{background-image:linear-gradient(#0067b8,#0067b8);background-repeat:no-repeat;background-position:50% 100%;background-size:0 2px;transition:background-size .3s ease}
.blc__email>input:focus{background-size:100% 2px}
@keyframes pbi-dot{0%{left:-6px;opacity:0}15%{opacity:1}85%{opacity:1}100%{left:100%;opacity:0}}
@keyframes pbi-fade{from{opacity:0}to{opacity:1}}
@keyframes pbi-rise{from{opacity:0;transform:translateY(40px) scale(.98)}to{opacity:1;transform:none}}
@keyframes pbi-slide{from{opacity:0;transform:translateX(70px)}to{opacity:1;transform:none}}
@keyframes pbi-out{from{opacity:1;transform:none}to{opacity:0;transform:translateX(-70px)}}
@media (prefers-reduced-motion:reduce){.blc__card,.bi-login__card,.blc__card *,.bi-login__card *{animation:none!important}}

/* Passkey button: outlined until this device has turned it on, then the main action (bank-app style). */
.blc__passkey,.bi-login__passkey{display:flex;align-items:center;justify-content:center;gap:10px;width:100%;min-height:44px;margin:4px 0 6px;padding:8px 14px;border:1px solid #8a8886;background:#fff;color:#1b1b1b;font:600 14px "Segoe UI",Arial,sans-serif;cursor:pointer;transition:background .15s,transform .1s}
.blc__passkey:hover,.bi-login__passkey:hover{background:#f3f2f1}.blc__passkey:active,.bi-login__passkey:active{transform:scale(.98)}
.blc__passkey.is-main{border-color:#0067b8;background:#0067b8;color:#fff}.blc__passkey.is-main:hover{background:#005da6}
.bi-login__passkey{border-radius:10px;font-family:Nunito,sans-serif;font-weight:800}
.bi-login__passkey.is-main{border-color:var(--n,#0B2A6F);background:var(--n,#0B2A6F);color:#fff}
.blc__passkey svg,.bi-login__passkey svg{flex:none}
.blc__passkey.is-main svg,.bi-login__passkey.is-main svg{animation:pbi-pulse 2s ease-in-out infinite}
.blc__or,.bi-login__or{display:flex;align-items:center;gap:10px;margin:10px 0 6px;color:#8a8886;font-size:12px}
.blc__or::before,.blc__or::after,.bi-login__or::before,.bi-login__or::after{content:"";flex:1;height:1px;background:#e1dfdd}
@keyframes pbi-pulse{0%,100%{transform:scale(1)}50%{transform:scale(1.12)}}
</style>
