<template>
  <table ref="table">
    <thead><tr>
      <th v-for="k in (access?['accessTime','user','client','endpoint','result','id','actions']:['time','models','account','inputOut','cache','timing','result','actions'])" :key="k">{{m(k)}}</th>
    </tr></thead>
    <tbody>
      <template v-for="r in rows" :key="r.id">
        <tr :class="{chosen:open===r.id}" :data-turn="r.id">
          <td><button class="whitespace-nowrap" :aria-expanded="open===r.id" @click="toggle(r)">{{open===r.id?'⌄':'›'}} {{ date(r.at) }}</button></td>
          <template v-if="access">
            <td class="ss-wrap">
              <button v-if="r.user && !scopedUser" class="link max-w-48 truncate" :title="r.name" @click="$emit('profile',r)">{{r.name}} · #{{r.user}}</button>
              <span v-else>{{r.name||m('unverified')}}</span>
              <small v-if="r.user"><button class="link" :title="m('keyScope')" @click="$emit('key',r.key)">Key #{{r.key}}</button></small>
            </td>
            <td>{{r.client}}<small><button v-if="r.ip" class="link" @click="$emit('ip',r.ip)">{{r.ip}}</button></small></td>
            <td class="ss-wrap">{{r.endpoint||'—'}}<small>{{r.transport.toUpperCase()}}</small></td>
          </template>
          <template v-else>
            <td class="ss-wrap">{{r.model}}<small v-if="r.compact">{{m('compact')}}</small></td>
            <td class="ss-wrap">{{actual(r)}}<small v-if="r.account"><RouterLink class="link" target="_blank" :to="{path:'/admin/account-monitor',query:{account_id:r.account}}">{{channel(r)}} ↗</RouterLink></small></td>
            <td>{{r.billed?r.input.toLocaleString():'—'}}<small v-if="r.billed">↓ {{r.output.toLocaleString()}}</small></td>
            <td>{{rate(r)}}</td>
            <td>{{seconds(r.first)}}<small>{{seconds(r.duration)}}</small></td>
          </template>
          <td>
            <span :class="r.outcome==='success' ? retried(r)?'ss-chip amber':'ss-pill ok' : r.outcome==='usage'?'ss-pill':'ss-chip red'">
              {{ m(r.outcome==='success' && retried(r)?'recovered':r.outcome) }} {{ r.status>=400?r.status:'' }}
            </span>
          </td>
          <td v-if="access"><button v-if="r.ref" class="link" @click="$emit('detail',r)">S-{{r.ref.slice(0,8)}} ↗</button><span v-else>—</span></td>
          <td><button class="link" @click="toggle(r)">{{ m(open===r.id?'collapse':'view') }} {{open===r.id?'⌃':'›'}}</button></td>
        </tr>
        <tr v-if="open===r.id" class="chosen"><td :colspan="access?7:8">
          <div v-if="r.outcome==='blocked'">{{m('reason')}} · {{r.reason||'—'}} · HTTP {{r.status}} · <RouterLink class="link" target="_blank" :to="{path:'/admin/ip-audit',query:{tab:'records',ip:r.ip}}">{{m('risk')}} ↗</RouterLink></div>
          <div v-else class="ss-trace space-y-3 rounded-xl border border-teal-100 bg-white p-4 dark:border-dark-700 dark:bg-dark-900">
            <div class="session-tools"><strong>{{m('route')}}</strong>
              <button class="link text-xs" :title="m('copyRecord')+' · '+r.id" @click="copyToClipboard(r.id)"><Icon name="copy" size="sm"/>{{m('requestId')}} · {{r.id.slice(0,12)}}</button>
              <span class="flex-1"></span>
              <RouterLink class="link" v-if="r.ip" target="_blank" :to="{path:'/admin/ip-audit',query:{tab:'records',ip:r.ip}}">{{m('risk')}} ↗</RouterLink>
              <RouterLink v-if="r.account" target="_blank" class="link" :to="{path:'/admin/account-monitor',query:{account_id:r.account}}">{{m('monitor')}} ↗</RouterLink></div>
            <div class="flex flex-wrap items-center gap-3">
              <div>{{r.client}}<small>{{r.ip}} · {{r.transport.toUpperCase()}}</small></div>
              <span>→</span><div>Sub2API<small>#{{r.user}} / Key #{{r.key}} · {{r.group_name}}</small></div>
              <template v-if="r.account"><span>→</span><div>{{channel(r)}}<small>{{r.channel}}</small></div></template>
              <template v-if="r.cpr"><span>→</span><div class="max-w-60 break-all">{{actual(r)}}<small>{{r.route?.outcome||m('missing')}}</small></div></template>
              <button v-if="access&&r.ref" class="link ml-auto" @click="$emit('detail',r)">{{m('detail')}} ›</button>
            </div>
            <div v-if="retried(r)" class="flex flex-wrap items-center gap-3 rounded-lg bg-amber-50 p-3 text-amber-900 dark:bg-amber-900/20 dark:text-amber-300">
              <span v-for="(d,i) in r.dispatches?.slice(0,-1)" :key="i">#{{d.account}} · {{d.status || m(d.outcome)}} →</span>
              <span v-for="(a,i) in r.route?.prior" :key="'a'+i">{{a.account||'—'}} · {{a.status||'—'}} →</span>
              <b>{{actual(r)}} · {{r.route?.status||r.status||'—'}}</b>
              <span v-if="r.route && r.route.count !== (r.route.prior?.length||0)+1">{{m('partialTrace')}}</span>
              <span v-if="r.route" class="ml-auto">{{m('attempts')}} {{r.route.count}}</span>
            </div>
            <div class="flex flex-wrap gap-x-5 gap-y-2 text-xs text-gray-500 dark:text-gray-400">
              <span>{{r.model}}</span><span>{{r.endpoint}}</span><span>{{m('input')}} {{r.billed?r.input:'—'}}</span>
              <span>{{m('output')}} {{r.billed?r.output:'—'}}</span><span>{{m('cache')}} {{rate(r)}}</span>
              <span>{{m('queue')}} {{seconds(r.queue)}}</span><span>{{m('first')}} {{seconds(r.first)}}</span>
              <span>{{m('duration')}} {{seconds(r.duration)}}</span><span>{{m('cost')}} {{r.billed?'$'+r.cost.toFixed(4):'—'}}</span>
            </div>
          </div>
        </td></tr>
      </template>
    </tbody>
  </table>
</template>
<script setup lang="ts">
import { nextTick, ref, watch } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'
const {copyToClipboard}=useClipboard()
import { useI18n } from 'vue-i18n'
import type { SessionRow } from '@/api/admin/userSessions'
const props=defineProps<{rows:SessionRow[];access:boolean;focus:string;scopedUser:boolean}>()
defineEmits<{detail:[row:SessionRow];ip:[value:string];profile:[row:SessionRow];key:[id:number]}>()
const {t}=useI18n()
const m=(key:string)=>t('admin.userSessions.'+key)
const open=ref('')
const table=ref<HTMLTableElement>()
watch([()=>props.focus,()=>props.rows],async ([id,rows])=>{
  if(!id || !rows.some(row=>row.id===id)) return
  open.value=id
  await nextTick()
  const tr=Array.from(table.value?.rows||[]).find(row=>row.dataset.turn===id)
  tr?.scrollIntoView?.({block:'center',inline:'nearest'})
},{immediate:true})
function toggle(r:SessionRow){open.value=open.value===r.id?'':r.id}
const seconds=(ms:number|null)=>ms==null?'—':(ms/1000).toFixed(2)+'s'
const rate=(r:SessionRow)=>r.input?(r.cache/r.input*100).toFixed(1)+'%':'—'
const date=(at:string)=>new Date(at).toLocaleString([],{month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit',second:'2-digit'})
const channel=(r:SessionRow)=>r.account?(r.cpr?'CPR #':'#')+r.account:'—'
const retried=(r:SessionRow)=>(r.route?.count||0)>1||(r.dispatches?.length||0)>1
function actual(r:SessionRow){
  if(!r.cpr) return r.billed || r.outcome==='success' ? r.channel||channel(r) : '—'
  if(!r.route) return m(r.linked?'waiting':'missing')
  if(r.route.sent!=='sent') return m('selected')
  return r.route.account||'—'
}
</script>
