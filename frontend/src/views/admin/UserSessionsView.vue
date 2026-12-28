<template>
  <AppLayout>
    <div class="session-console session-home">
      <div class="session-tools">
        <button class="ss-button" :aria-expanded="ops" @click="ops=!ops"><Icon name="grid" size="sm"/>{{ m('moreOps') }}<Icon name="chevronDown" size="xs"/></button>
        <span class="flex-1"></span>
        <select v-model="period" class="input" :aria-label="m('range')">
          <option v-for="k in ['today','24h','7d','custom']" :key="k" :value="k">{{m(k)}}</option>
        </select>
        <template v-if="period==='custom'">
          <input v-model="start" class="input" type="datetime-local" :aria-label="m('from')"/>
          <input v-model="end" class="input" type="datetime-local" :aria-label="m('to')"/>
        </template>
        <button class="ss-button" :disabled="!!invalid" @click="refresh"><Icon name="refresh" size="sm"/>{{m('refresh')}}</button>
        <button class="ss-button" :aria-pressed="auto" :title="m('autorefresh')" @click="auto=!auto">
          <span class="h-2 w-2 rounded-full" :class="auto?'bg-teal-500':'bg-slate-400'"/>{{ m('auto') }} {{auto?'30s':''}}
        </button>
      </div>
      <SmartOpsNav v-if="ops"/>
      <p v-if="invalid" role="alert" class="ss-warning">{{m('invalid')}}</p>
      <UserSessionBrowser v-else :range="range" :initial-user="uid" :initial-account="aid" :initial-view="initialView"
        @profile="showProfile" @detail="showDetail" @access="showAccess" @filter-user="filterUser" />
    </div>

    <BaseDialog :show="!!profile" placement="right" width="extra-wide" :title="m('profile')" close-on-click-outside @close="profile=undefined">
      <div v-if="profile" class="session-console">
        <div class="person-banner">
          <div class="ss-avatar">{{ profile.name.slice(0,1) }}</div>
          <div class="min-w-0 flex-1">
            <strong class="break-all text-lg">{{ profile.name }}</strong>
            <div class="ss-muted">#{{profile.user}} · {{profile.group_name || '—'}}</div>
          </div>
          <RouterLink class="ss-button" target="_blank" :to="usageLink(profile.user)"><Icon name="chart" size="sm"/>{{m('usageLink')}} ↗</RouterLink>
          <button class="ss-button" @click="keys(profile.user)"><Icon name="key" size="sm"/>{{m('keyLink')}}</button>
        </div>
        <UserSessionBrowser :key="profile.user+'-'+profileView" :range="range" :initial-user="profile.user"
          :initial-view="profileView" scoped-user @detail="showDetail" @profile="showProfile" @access="showAccess"/>
      </div>
    </BaseDialog>

    <BaseDialog :show="!!session" :title="m('detail')+' · S-'+(session?.ref.slice(0,8) || '')" width="full"
      :fullscreen="fullscreen" :z-index="70" close-on-click-outside @close="session=undefined">
      <div v-if="session" class="session-console">
        <div class="session-tools">
          <button class="ss-person" @click="showProfile(session)">
            <span class="ss-avatar">{{session.name.slice(0,1)}}</span><b>{{session.name}}</b><span class="ss-muted">#{{session.user}}</span>
          </button>
          <button class="ss-button" @click="showAccess(session)">{{m('access')}}</button>
          <span class="flex-1"></span>
          <button class="ss-button" @click="copyToClipboard('S-'+session.ref)"><Icon name="copy" size="sm"/>{{m('copySession')}}</button>
          <button class="ss-button" @click="fullscreen=!fullscreen"><Icon name="grid" size="sm"/>{{m(fullscreen?'restore':'maximise')}}</button>
        </div>
        <UserSessionBrowser :range="range" :initial-user="session.user" :session="session" initial-view="detail"
          :focus-id="focusID" @profile="showProfile" @access="showAccess"/>
      </div>
    </BaseDialog>
    <UserApiKeysModal :user="keyUser" :show="!!keyUser" @close="keyUser=null"/>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, shallowRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { getById } from '@/api/admin/users'
import type { AdminUser } from '@/types'
import type { SessionRow, SessionUser } from '@/api/admin/userSessions'
import { useClipboard } from '@/composables/useClipboard'
import { useAppStore } from '@/stores/app'
import AppLayout from '@/components/layout/AppLayout.vue'
import SmartOpsNav from '@/components/admin/operations/SmartOpsNav.vue'
import Icon from '@/components/icons/Icon.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import UserApiKeysModal from '@/components/admin/user/UserApiKeysModal.vue'
import UserSessionBrowser from './UserSessionBrowser.vue'

const {t} = useI18n()
const m = (k:string) => t('admin.userSessions.'+k)
const route = useRoute()
const router = useRouter()
const app = useAppStore()
const { copyToClipboard } = useClipboard()
function validId(v:unknown) {
  const id=Number(v)
  return Number.isSafeInteger(id) && id>0 ? id : 0
}
const uid=computed(()=>validId(route.query.user_id))
const aid=validId(route.query.account_id)
const initialView = uid.value || aid ? 'sessions' : 'users'
function filterUser(id:number) {
  void router.replace({query:{...route.query,user_id:id || undefined}})
}
const period=ref('24h')
const now=ref(Date.now())
const localDate=(ms:number)=>new Date(ms-new Date(ms).getTimezoneOffset()*60000).toISOString().slice(0,16)
const start=ref(localDate(now.value-86400000))
const end=ref(localDate(now.value))
const ops=ref(false)
const auto=ref(false)
const session=shallowRef<SessionRow>()
const profile=shallowRef<SessionUser>()
const profileView=ref<'sessions'|'access'>('sessions')
const fullscreen=ref(false)
const focusID=ref('')
const keyUser=shallowRef<AdminUser|null>(null)
const range=computed(()=>{
  const to=now.value
  if(period.value==='custom') return {from:Date.parse(start.value),to:Date.parse(end.value)}
  const from=period.value==='today'?new Date(to).setHours(0,0,0,0):to-(period.value==='7d'?7:1)*86400000
  return {from,to}
})
const invalid=computed(()=>{
  const {from,to}=range.value
  return !(to>from && to-from<=31*86400000 && to<=Date.now()+60000)
})
function usageLink(id:number) {
  return {path:'/admin/usage',query:{user_id:id,start_date:localDate(range.value.from).slice(0,10),end_date:localDate(range.value.to-1).slice(0,10)}}
}
let keySeq=0
async function keys(id:number) {
  const seq=++keySeq
  try {
    const row=await getById(id)
    if(seq===keySeq && profile.value?.user===id) keyUser.value=row
  } catch { if(seq===keySeq) app.showError(m('loadError')) }
}
function showProfile(row:SessionUser) {
  session.value=undefined
  profileView.value='sessions'
  profile.value=row
}
function showAccess(row:SessionRow) {
  session.value=undefined
  profileView.value='access'
  profile.value=row
}
function showDetail(row:SessionRow,focus=false) {
  fullscreen.value=false
  focusID.value=focus?row.id:''
  session.value=row
}
function refresh(){now.value=Date.now()}
watch(period,refresh)
let timer:ReturnType<typeof setInterval>
onMounted(()=>{
  timer=setInterval(()=>{
    if(auto.value && !document.hidden && !session.value && !profile.value) refresh()
  },30000)
})
onUnmounted(()=>{clearInterval(timer);keySeq++})
</script>

<style>
/* Also used by the teleported profile and session dialogs. */
.session-console {
  @apply min-w-0 space-y-3 text-sm text-slate-800 dark:text-gray-100;
  font-variant-numeric: tabular-nums;
  container-type: inline-size;
}
.session-home { @apply lg:-mx-3 lg:-mt-4; }
.session-console .ss-surface, .session-console .ss-metrics {
  @apply min-w-0 overflow-hidden rounded-xl border border-slate-200/80 bg-white shadow-sm dark:border-dark-700 dark:bg-dark-800;
}
.session-console .ss-metrics { display:grid; grid-template-columns: repeat(5,minmax(0,1fr)); }
.session-console .ss-metric {
  @apply relative flex min-w-0 items-center gap-3 px-4 py-3 text-left;
}
.session-console .ss-metric + .ss-metric:before {
  content:""; @apply absolute inset-y-4 left-0 border-l border-slate-100 dark:border-dark-700;
}
.session-console button.ss-metric:hover { @apply bg-teal-50/60 dark:bg-teal-900/20; }
.session-console .ss-metric strong { @apply text-2xl font-semibold leading-8 tracking-tight; }
.session-console .ss-icon, .session-console .ss-avatar {
  @apply inline-flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-teal-50 font-semibold text-teal-700 dark:bg-teal-900/40 dark:text-teal-300;
}
.session-console .ss-avatar { @apply h-8 w-8 rounded-full; }
.session-console .ss-metric:nth-child(2) .ss-icon { @apply bg-sky-50 text-sky-700 dark:bg-sky-900/30 dark:text-sky-300; }
.session-console .ss-metric:nth-child(3) .ss-icon { @apply bg-slate-100 text-slate-600 dark:bg-slate-700 dark:text-slate-100; }
.session-console .ss-metric:nth-child(5) strong { @apply text-teal-700 dark:text-teal-400; }
.session-console .amber strong,.session-console .ss-amber { @apply text-amber-700 dark:text-amber-400; }
.session-console .red strong,.session-console .ss-red { @apply text-rose-700 dark:text-rose-400; }
.session-console .ss-warning, .session-console .amber .ss-icon,.session-console .ss-chip.amber {
  @apply border-amber-200 bg-amber-50 text-amber-800 dark:border-amber-800 dark:bg-amber-950/40 dark:text-amber-300;
}
.session-console .ss-warning { @apply rounded-lg border p-2 text-xs; }
.session-console .red .ss-icon,.session-console .ss-chip.red {
  @apply border-rose-100 bg-rose-50 text-rose-700 dark:border-rose-800 dark:bg-rose-950/40 dark:text-rose-300;
}
.session-console .session-tools, .session-console .person-banner, .session-console .ss-tabs {
  @apply flex min-w-0 flex-wrap items-center gap-2;
}
.session-console .person-banner { @apply gap-3 rounded-xl bg-slate-50 p-3 dark:bg-dark-900; }
.session-console .person-banner .ss-avatar { @apply h-11 w-11 text-lg; }
.session-console .ss-muted,.session-console small { @apply text-xs font-normal leading-5 text-slate-500 dark:text-slate-400; }
.session-console small { @apply block; }
.session-console .ss-tabs { @apply min-h-12 justify-between border-b border-slate-100 px-4 dark:border-dark-700; }
.session-console .ss-tabs nav button { @apply border-b-2 border-transparent py-3 font-medium text-slate-500 dark:text-slate-300; }
.session-console .ss-tabs nav button[aria-pressed=true] { @apply border-teal-600 text-teal-700 dark:text-teal-400; }
.session-console .ss-button,.session-console .ss-chip,.session-console .input,.session-console .ss-search {
  @apply inline-flex h-9 w-auto min-w-0 max-w-full items-center justify-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-sm font-medium text-slate-700 shadow-none dark:border-dark-600 dark:bg-dark-800 dark:text-slate-200;
}
.session-console .ss-button, .session-console .ss-chip { @apply whitespace-nowrap; }
.session-console select.input { @apply max-w-48 pr-8; }
.session-console .ss-button:hover:not(:disabled),.session-console .ss-button.active,.session-console .ss-button[aria-pressed=true] {
  @apply border-teal-300 bg-teal-50 text-teal-800 dark:bg-teal-900/40 dark:text-teal-300;
}
.session-console button:disabled { @apply cursor-not-allowed opacity-40; }
.session-console .ss-chip { @apply h-7 rounded-md bg-slate-50 px-2 py-1 text-xs; }
.session-console button.ss-chip:is(.active,:hover) { @apply ring-1 ring-current; }
.session-console .ss-user-filter { @apply inline-flex h-9 max-w-full items-center rounded-lg border border-teal-200 bg-teal-50 text-sm text-teal-800 dark:border-teal-800 dark:bg-teal-900/40 dark:text-teal-200; }
.session-console .ss-user-filter button { @apply h-full rounded-md whitespace-nowrap hover:bg-teal-100 dark:hover:bg-teal-800; }
.session-console .ss-search { @apply flex-[1_1_230px] justify-start text-gray-400 focus-within:border-teal-500; }
.session-console .ss-search input { @apply w-full min-w-0 border-none bg-transparent p-0 text-sm font-normal text-gray-800 outline-none ring-0 dark:text-gray-100; }
.session-console .ss-meta { @apply flex flex-wrap items-center gap-x-5 gap-y-1 bg-teal-50/60 px-4 text-xs text-teal-800 dark:bg-teal-900/20 dark:text-teal-200; }
.session-console .ss-meta:not(:empty) { @apply py-2; }
.session-console .ss-table { @apply min-w-0 overflow-auto; max-height:max(320px,calc(100dvh - 385px)); }
.modal-body .session-console .ss-table { max-height:55dvh; }
.session-console table { @apply w-full text-left text-sm; }
.session-console th { @apply sticky top-0 z-10 whitespace-nowrap bg-slate-50 px-3 py-2.5 text-xs font-semibold text-slate-500 dark:bg-dark-900 dark:text-gray-300; }
.session-console td { @apply border-b border-gray-100 px-3 py-2.5 align-middle dark:border-dark-700; }
.session-console td:first-child,.session-console th:first-child { @apply pl-4; }
.session-console td:last-child { @apply pr-4; }
.session-console tr:last-child td { @apply border-0; }
.session-console td { white-space:nowrap; }
.session-console .ss-trace { white-space: normal; overflow-wrap:anywhere; }
.session-console .ss-copy-ref { @apply flex max-w-full items-center gap-1 break-all text-left font-mono text-xs text-slate-500 hover:text-teal-700 dark:text-slate-400 dark:hover:text-teal-300; }
.session-console .ss-wrap { @apply min-w-24 max-w-48 whitespace-normal break-all; }
.session-console .ss-sort,.session-console .ss-number,.session-console .link { @apply inline-flex items-center gap-1 whitespace-nowrap; }
.session-console .ss-trace .link { @apply max-w-full whitespace-normal text-left; overflow-wrap:anywhere; }
.session-console .link,.session-console .ss-number,.session-console .ss-sort.active { @apply font-medium text-teal-700 dark:text-teal-400; }
.session-console .link:hover { @apply underline underline-offset-4; }
.session-console .ss-person { @apply flex min-w-0 items-center gap-2 text-left; }
.session-console .ss-person b,.session-console .ss-person small { @apply block max-w-44 truncate; }
.session-console button.ss-person:hover b { @apply text-teal-600 underline; }
.session-console tr.chosen,.session-console tbody tr:hover { @apply bg-teal-50/60 dark:bg-teal-900/20; }
.session-console tr.ss-changed { @apply bg-amber-50/50 dark:bg-amber-900/10; box-shadow:inset 3px 0 #f59e0b; }
.session-console .ss-pill { @apply inline-flex items-center gap-1 rounded-md bg-slate-100 px-2 py-1 text-xs font-medium text-slate-600 dark:bg-slate-700 dark:text-slate-200; }
.session-console .ss-pill.ok { @apply bg-teal-50 text-teal-700 dark:bg-teal-900/50 dark:text-teal-300; }
@container (min-width: 651px) and (max-width: 1120px) {
  .session-console td, .session-console th { padding-inline: 7px; }
  .session-console td:first-child, .session-console th:first-child { padding-left: 10px; }
  .session-console td:last-child { padding-right: 10px; }
  .session-console .ss-person b,.session-console .ss-person small { max-width:125px; }
  .session-console .ss-users td:nth-child(2) .link { max-width:128px; overflow-wrap:anywhere; white-space:normal; }
  .session-console .ss-users td:nth-child(9) { white-space:normal; }
}
@container (max-width: 940px) {
  .session-console .ss-metric { @apply px-3; }
  .session-console .ss-icon { display:none; }
  .session-console .ss-metric strong { @apply text-xl; }
}
@container (max-width: 650px) {
  .session-console .ss-metrics { grid-template-columns:repeat(3,minmax(0,1fr)); }
  .session-console .ss-metric { @apply p-2; }
  .session-console .ss-tabs { @apply gap-1 px-3 pb-2; }
  .session-console .ss-tabs .session-tools { margin-left:0; }
  .session-console .ss-button,.session-console .input { @apply px-2 text-xs; }
  .session-console .ss-search { flex-basis:100%; }
  .session-console td,.session-console th { @apply px-2; }
  .session-console .ss-table { max-height:65dvh; }
  .session-console table,.session-console tbody { display:block; }
  .session-console thead { display:none; }
  .session-console :is(.ss-sessions,.ss-turns) tr {
    @apply grid items-start gap-x-2 gap-y-2 border-t border-slate-100 px-3 py-3 dark:border-dark-700;
    grid-template-columns:minmax(0,1.2fr) minmax(0,1fr);
  }
  .session-console :is(.ss-sessions,.ss-turns) td {
    @apply min-w-0 max-w-full whitespace-normal border-0 p-0 text-xs;
    overflow-wrap:anywhere;
  }
  .session-console td.ss-wide,.session-console td[colspan] { grid-column:1/-1; }
  .session-console td.ss-wide button,.session-console td .link,.session-console td small { max-width:100%; }
  .session-console td .link { @apply whitespace-normal text-left; overflow-wrap:anywhere; }
  .session-console .ss-table + footer { @apply gap-1 px-2 text-xs; }
  .session-console .ss-table + footer select.input { @apply max-w-24 pl-1 pr-5; }
  .session-console .ss-users tr {
    @apply grid grid-cols-3 gap-y-2 border-t border-slate-100 px-3 py-3 dark:border-dark-700;
  }
  .session-console .ss-users td {
    @apply min-w-0 whitespace-normal border-0 p-0;
  }
  .session-console td[data-label]::before {
    content:attr(data-label);
    @apply mb-0.5 block text-xs text-slate-500 dark:text-slate-400;
  }
  .session-console .ss-users td:first-child { grid-column:span 2; }
  .session-console .ss-users .ss-expanded td { grid-column:1 / -1; }
  .session-console .ss-users td:nth-child(2) { @apply text-right text-xs; }
  .session-console .ss-users td:nth-child(2) button { @apply max-w-full truncate; }
  .session-console .ss-users td:nth-child(9) { @apply col-span-2 text-xs text-slate-500; }
  .session-console .ss-users td:last-child > div { @apply justify-end; }
  .session-console .ss-users td:last-child button { @apply text-xs; }
  .session-console .ss-person b,.session-console .ss-person small { max-width: 37cqw; }
  .session-console .ss-trace { @apply w-full p-3; }
  .session-console .ss-tabs { align-items:start; }
  .session-console .ss-button svg { flex-shrink:0; }
}
</style>
