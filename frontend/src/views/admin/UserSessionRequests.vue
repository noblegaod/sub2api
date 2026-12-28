<template>
  <table ref="table" class="ss-turns">
    <thead><tr>
      <th v-for="k in (access?['accessTime','user','client','endpoint','result','id','actions']:['time','models','account','inputOut','cache','timing','result','actions'])" :key="k">{{m(k)}}</th>
    </tr></thead>
    <tbody>
      <template v-for="r in rows" :key="r.id">
        <tr :class="{chosen:open.has(r.id),'ss-changed':r.changes?.length}" :data-turn="r.id">
          <td><button class="inline-flex items-center gap-1 whitespace-nowrap" :aria-expanded="open.has(r.id)" @click="toggle(r)"><Icon :name="open.has(r.id)?'chevronDown':'chevronRight'" size="xs"/> {{ date(r.at) }}</button>
            <small v-if="r.changes?.length"><button class="ss-chip amber" :aria-expanded="open.has(r.id)" @click="toggle(r)"><Icon name="swap" size="xs"/>{{m(r.changes[0].kind)}}</button></small>
          </td>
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
            <td class="ss-wrap" :data-label="m('models')">{{r.model}}<small v-if="r.compact">{{m('compact')}}</small></td>
            <td class="ss-wide" :data-label="m('account')">
              <button class="inline-flex items-center gap-1.5 hover:text-teal-700 dark:hover:text-teal-300" :aria-expanded="open.has(r.id)" :title="accountID(actualAccount(r)) || m('path')" @click="toggle(r)">
                <span class="h-2 w-2 shrink-0 rounded-full" :class="actualAccount(r)?'bg-teal-500':'bg-slate-300'"/>
                <span class="max-w-48 truncate">{{actual(r)}}</span>
                <span v-if="retried(r)" class="ss-amber text-xs">{{m('retryCount')}} ×{{retries(r)}}</span>
              </button>
              <small v-if="r.account"><RouterLink class="link" target="_blank" :to="{path:'/admin/account-monitor',query:{account_id:r.account}}">
                {{channel(r)}} <span v-if="r.cpr && r.channel" class="max-w-36 truncate" :title="r.channel">{{r.channel}}</span>
                <Icon name="externalLink" size="xs"/>
              </RouterLink></small>
            </td>
            <td :data-label="m('inputOut')">{{r.billed?r.input.toLocaleString():'—'}}<small v-if="r.billed">↓ {{r.output.toLocaleString()}}</small></td>
            <td :data-label="m('cache')">{{rate(r)}}</td>
            <td :data-label="m('timing')">{{seconds(r.first)}}<small>{{seconds(r.duration)}}</small></td>
          </template>
          <td>
            <span :class="r.outcome==='success' ? retried(r)?'ss-chip amber':'ss-pill ok' : r.outcome==='usage'?'ss-pill':'ss-chip red'">
              {{ m(r.outcome==='success' && retried(r)?'recovered':r.outcome) }} {{ r.status>=400?r.status:'' }}
            </span>
          </td>
          <td v-if="access"><button v-if="r.ref" class="link" @click="$emit('detail',r)">S-{{r.ref.slice(0,8)}} ↗</button><span v-else>—</span></td>
          <td><button class="link" :aria-expanded="open.has(r.id)" @click="toggle(r)">{{ m(open.has(r.id)?'collapse':'view') }} <Icon :name="open.has(r.id)?'chevronUp':'chevronDown'" size="xs"/></button></td>
        </tr>
        <tr v-if="open.has(r.id)" class="chosen"><td :colspan="access?7:8">
          <div v-if="r.outcome==='blocked'">{{m('reason')}} · {{r.reason||'—'}} · HTTP {{r.status}} · <RouterLink class="link" target="_blank" :to="{path:'/admin/ip-audit',query:{tab:'records',ip:r.ip}}">{{m('risk')}} ↗</RouterLink></div>
          <div v-else class="ss-trace space-y-3 rounded-xl border border-teal-100 bg-white p-4 dark:border-dark-700 dark:bg-dark-900">
            <div class="session-tools"><strong>{{m('route')}}</strong>
              <button class="link text-xs" :title="m('copyRecord')+' · '+r.id" @click="copyToClipboard(r.id)"><Icon name="copy" size="sm"/>{{m('requestId')}} · {{r.id.slice(0,12)}}</button>
              <span class="flex-1"></span>
              <RouterLink class="link" v-if="r.ip" target="_blank" :to="{path:'/admin/ip-audit',query:{tab:'records',ip:r.ip}}">{{m('risk')}} ↗</RouterLink>
              <RouterLink v-if="r.account" target="_blank" class="link" :to="{path:'/admin/account-monitor',query:{account_id:r.account}}">{{m('monitor')}} ↗</RouterLink></div>
            <UserSessionChanges v-if="r.changes?.length" :changes="r.changes" :directory="directory"/>
            <div class="flex flex-wrap items-center gap-3">
              <div>{{r.client}}<small>{{r.ip}} · {{r.transport.toUpperCase()}}</small></div>
              <span>→</span><div class="min-w-0">Sub2API<small>
                <button v-if="r.user && !scopedUser" class="link" @click="$emit('profile',r)">{{r.name}} · #{{r.user}}</button>
                <span v-else>{{r.name}} · #{{r.user}}</span> / Key #{{r.key}} · {{r.group_name}}</small></div>
              <template v-if="r.account"><span>→</span><div class="min-w-0">{{channel(r)}}<small>{{r.channel}}</small></div></template>
              <template v-if="r.cpr">
                <Icon name="arrowRight" size="sm" class="text-slate-400"/>
                <div class="min-w-0">
                  <span class="ss-muted">{{m('account')}} · </span>
                  <a v-if="cprLink(actualAccount(r))" class="link" :href="cprLink(actualAccount(r))" target="_blank" rel="noopener noreferrer">{{actual(r)}} <Icon name="externalLink" size="xs"/></a>
                  <strong v-else>{{actual(r)}}</strong>
                  <small v-if="r.route">{{routeOutcome(r.route.outcome)}} {{r.route.status||''}}</small>
                  <button v-if="actualAccount(r)" class="ss-copy-ref" :title="m('copyAccount')" @click="copyToClipboard(accountID(actualAccount(r)))">
                    <span>{{accountID(actualAccount(r))}}</span><Icon name="copy" size="xs" class="shrink-0"/>
                  </button>
                </div>
              </template>
              <button v-if="access&&r.ref" class="link ml-auto" @click="$emit('detail',r)">{{m('detail')}} ›</button>
            </div>
            <div v-if="retried(r)" class="flex flex-wrap items-center gap-3 rounded-lg bg-amber-50 p-3 text-amber-900 dark:bg-amber-900/20 dark:text-amber-300">
              <span v-for="(d,i) in r.dispatches?.slice(0,-1)" :key="i">{{d.cpr?'CPR ':''}}#{{d.account}} {{directory.channels[d.account]}} · {{d.status || m(d.outcome)}} →</span>
              <span v-for="(a,i) in r.route?.prior" :key="'a'+i">
                <button v-if="a.account" class="inline-flex items-center gap-1" :title="m('copyAccount')+' · '+a.account" @click="copyToClipboard(a.account)">
                  {{accountName('CPR:'+a.account,directory)}} <Icon name="copy" size="xs"/>
                </button>
                <template v-else>—</template> · {{a.status||'—'}} →
              </span>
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
import { nextTick, reactive, ref, watch } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'
const {copyToClipboard}=useClipboard()
import { useI18n } from 'vue-i18n'
import type { SessionRow } from '@/api/admin/userSessions'
import type { SessionPage } from '@/api/admin/userSessions'
import { actualAccount, accountName, accountID, cprLink } from './sessionAccounts'
import UserSessionChanges from './UserSessionChanges.vue'
const props=defineProps<{rows:SessionRow[];directory:SessionPage;access:boolean;focus:string;scopedUser:boolean}>()
defineEmits<{detail:[row:SessionRow];ip:[value:string];profile:[row:SessionRow];key:[id:number]}>()
const {t}=useI18n()
const m=(key:string)=>t('admin.userSessions.'+key)
const open=reactive(new Set<string>())
const table=ref<HTMLTableElement>()
watch([()=>props.focus,()=>props.rows],async ([id,rows])=>{
  const ids=new Set(rows.map(row=>row.id))
  for(const current of open) if(!ids.has(current)) open.delete(current)
  if(!id || !ids.has(id)) return
  open.add(id)
  await nextTick()
  const tr=Array.from(table.value?.rows||[]).find(row=>row.dataset.turn===id)
  tr?.scrollIntoView?.({block:'center',inline:'nearest'})
},{immediate:true})
function toggle(r:SessionRow){
  if(open.has(r.id)) open.delete(r.id)
  else open.add(r.id)
}
const seconds=(ms:number|null)=>ms==null?'—':(ms/1000).toFixed(2)+'s'
const rate=(r:SessionRow)=>r.input?(r.cache/r.input*100).toFixed(1)+'%':'—'
const date=(at:string)=>new Date(at).toLocaleString([],{month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit',second:'2-digit'})
const channel=(r:SessionRow)=>r.account?(r.cpr?'CPR #':'#')+r.account:'—'
const retries=(r:SessionRow)=>Math.max(0,(r.route?.count||0)-1)+Math.max(0,(r.dispatches?.length||0)-1)
const retried=(r:SessionRow)=>retries(r)>0
function routeOutcome(value:string){
  if(value==='succeeded') return m('success')
  return ['cancelled','incomplete','failed','rejected','limited'].includes(value)?m(value):value
}
function actual(r:SessionRow){
  if(actualAccount(r)) return accountName(actualAccount(r),props.directory)
  if(!r.cpr) return '—'
  if(!r.route) return m(r.linked?'waiting':'missing')
  if(r.route.sent!=='sent') return m('selected')
  return m('unknownRoute')
}
</script>
