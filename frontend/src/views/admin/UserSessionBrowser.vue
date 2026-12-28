<template>
  <div class="space-y-3">
    <p v-if="error" class="ss-warning" role="alert">{{ m('loadError') }} <button class="link" @click="load">{{m('refresh')}}</button></p>
    <div v-if="data?.partial || data?.risk_unavailable || data?.dropped" class="ss-warning">
      <p v-if="data.partial">{{ m('partial') }}</p><p v-if="data.risk_unavailable">{{ m('riskUnavailable') }}</p>
      <p v-if="data.dropped">{{m('dropped')}}: {{data.dropped}}</p>
    </div>
    <div v-if="data && stats" class="ss-metrics" :class="{'ss-metrics-compact':scopedUser || session}">
      <component v-for="item in metrics" :is="item.action ? 'button':'div'" :key="item.label"
        class="ss-metric" :class="item.tone" :title="item.hint" @click="item.action?.()">
        <span class="ss-icon"><Icon :name="item.icon" size="md"/></span>
        <span class="min-w-0"><span class="ss-muted block">{{m(item.label)}}</span>
          <strong>{{ item.value }}</strong><span v-if="item.action" class="ml-1 text-xs opacity-60">↗</span>
        </span>
      </component>
    </div>
    <div v-if="scopedUser && stats" class="space-y-2">
      <div v-for="bucket in related" :key="bucket.label" class="session-tools">
        <span class="ss-muted w-20">{{bucket.label}}</span>
        <button v-for="v in bucket.values" :key="v" class="ss-chip" @click="bucket.go(v)">{{bucket.prefix}}{{v}}</button>
      </div>
    </div>
    <UserSessionChanges v-if="session && data?.changes?.length" :changes="data.changes" :directory="data" timeline @locate="locate"/>
    <p v-else-if="session && (stats?.accounts?.length || 0)>1" class="ss-warning">{{m('crossHint')}} {{m('uncertain')}}</p>
    <UserSessionTrend v-if="session && data?.points.length" :points="data.points" :directory="data" @locate="locate"/>
    <section class="ss-surface" :aria-busy="busy">
      <div class="ss-tabs">
        <h3 v-if="session" class="font-semibold">{{m('timeline')}}</h3>
        <nav v-else class="flex gap-4 sm:gap-6">
          <button v-for="k in tabs" :key="k" :aria-pressed="view===k" @click="changeView(k)">{{m(k)}}</button>
        </nav>
        <div class="session-tools ml-auto">
          <span v-if="data" class="ss-muted">{{date(range.from)}} – {{date(data.as_of)}}</span>
          <RouterLink v-if="!session" class="link" target="_blank" :to="{path:'/admin/ip-audit',query:{tab:'records',ip:exactIP||undefined}}">{{m('risk')}} ↗</RouterLink>
        </div>
      </div>
      <div class="session-tools px-4 py-3">
        <template v-if="!session">
          <div v-if="uid && !scopedUser" class="ss-user-filter">
            <button class="flex min-w-0 items-center gap-1.5 px-2.5" :title="m('profile')+' · '+userLabel+' #'+uid"
              @click="$emit('profile',selectedUser || {user:uid,name:userLabel,group_name:''})">
              <Icon name="user" size="sm" class="shrink-0"/>
              <span class="max-w-40 truncate font-semibold">{{userLabel}}</span>
              <span class="opacity-80">· #{{uid}}</span>
            </button>
            <button class="shrink-0 border-l border-teal-200 px-2 dark:border-teal-800" :aria-label="m('clearUser')" :title="m('clearUser')" @click="uid=0"><Icon name="x" size="sm"/></button>
          </div>
          <button v-if="exactIP" class="ss-chip active" @click="exactIP=''">{{exactIP}} ×</button>
          <label class="ss-search"><Icon name="search" size="sm"/>
            <input v-model="search" @input="exactIP=''" @keydown.enter="pinUser" type="search" maxlength="128" :placeholder="m('find')" :aria-label="m('find')"/>
          </label>
          <button class="ss-button" :aria-expanded="more" :class="{active:more || group || account || model || keyId}" @click="more=!more">
            <Icon name="filter" size="sm"/>{{m('filters')}}<span v-if="filterCount">({{filterCount}})</span>
          </button>
        </template>
        <select v-model="result" class="input" :aria-label="m('all')">
          <option value="">{{m('all')}}</option>
          <option v-for="k in results" :key="k" :value="k">{{m(k==='blocked'?'onlyBlocked':k)}}</option>
        </select>
        <select v-if="view==='users'||view==='sessions'" v-model="sort" class="input" :aria-label="m('recent')">
          <option v-for="k in ['recent','requests','errors','peak','cost','switches',...(view==='users'?['sessions']:[])]" :key="k" :value="k">{{m(k==='sessions'?'ns':k==='switches'?'changeLog':k)}} ↓</option>
        </select>
        <button v-if="(view==='sessions'||session) && (stats?.switches || stats?.retry_switches || result==='changed')" class="ss-chip amber"
          :class="{active:result==='changed'}" :aria-pressed="result==='changed'" :title="m('changed')" @click="result=result==='changed'?'':'changed'">
          <Icon name="swap" size="xs"/>
          <span v-if="stats?.switches">{{m('between')}} {{stats.switches}}</span>
          <span v-if="stats?.retry_switches">{{m('retryChange')}} {{stats.retry_switches}}</span>
          <span v-if="!stats?.switches && !stats?.retry_switches">{{m('changed')}}</span>
        </button>
        <button v-for="chip in shortcuts" :key="chip.key" class="ss-chip" :class="[chip.tone,{active:result===chip.key}]"
          :aria-pressed="result===chip.key" @click="result=result===chip.key?'':chip.key">{{m(chip.label)}} {{chip.count}}</button>
        <button v-if="!session || result" class="link" @click="reset">{{m('reset')}}</button>
      </div>
      <div v-if="more && !session" class="session-tools border-t border-slate-100 px-4 py-2 dark:border-dark-700">
        <select v-model="group" class="input" :aria-label="m('groups')">
          <option :value="0">{{m('groups')}}</option><option v-for="(v,k) in data?.groups" :key="k" :value="+k">{{v || '#'+k}}</option>
        </select>
        <select v-model="account" class="input" :aria-label="m('channels')">
          <option :value="0">{{m('channels')}}</option><option v-for="(v,k) in data?.channels" :key="k" :value="+k">#{{k}} {{v}}</option>
          <option v-if="account && !data?.channels[account]" :value="account">#{{account}}</option>
        </select>
        <input v-model.trim="model" class="input" :aria-label="m('models')" :placeholder="m('models')" maxlength="128"/>
        <input v-model.number="keyId" class="input" type="number" min="1" aria-label="Key ID" placeholder="Key ID"/>
      </div>
      <div v-if="stats && data" class="ss-meta">
        <span v-if="stats.historical" :title="m('historyHint')">{{m('historical')}} {{stats.historical}}</span>
        <button v-if="stats.unidentified && !session" class="link" :title="m('unknownHint')" @click="jump('access','unknown')">{{m('missingLabel')}} {{stats.unidentified}}</button>
        <span v-if="stats.cpr" :title="m('coverageHint')">CPR · {{stats.matched}} / {{stats.cpr}}</span>
        <span v-if="stats.billed" :title="m('costHint')">{{m('cost')}} {{ money(stats.cost) }}</span>
        <span v-if="session">{{m('between')}} {{stats.switches}} · {{m('retryChange')}} {{stats.retry_switches}} · {{m('compact')}} {{stats.compact}}</span>
        <span v-if="view==='access' && !uid">{{m('blocked')}} {{data.blocked}}</span>
        <span v-if="session && result">{{m('sessionScope')}}</span>
        <span v-if="busy">{{m('loading')}}</span>
      </div>
      <p v-if="focusMiss" class="ss-warning">{{m('failedFocus')}}</p>
      <div v-if="!data?.total" class="p-10 text-center text-sm text-gray-500">
        {{busy ? m('loading') : error ? '' : m('empty')}}
        <button v-if="!busy && !error" class="link ml-2" @click="reset">{{m('noMatch')}}</button>
      </div>
      <div v-else ref="scroller" class="ss-table" :class="{'opacity-50':busy}">
        <table v-if="view==='users'" class="ss-users">
          <thead><tr>
            <th v-for="k in columns" :key="k.label">
              <button v-if="k.sort" class="ss-sort" :class="{active:sort===k.sort}" @click="sort=k.sort">{{m(k.label)}} <Icon :name="sort===k.sort?'arrowDown':'arrowsUpDown'" size="xs"/></button>
              <template v-else>{{m(k.label)}}</template>
            </th>
          </tr></thead>
          <tbody>
            <template v-for="g in data.items" :key="g.latest.user">
            <tr :class="{chosen:expandedUsers.has(g.latest.user),'ss-changed':g.change}">
              <td><button class="ss-person" @click="$emit('profile',g.latest)">
                <span class="ss-avatar">{{g.latest.name.slice(0,1)}}</span>
                <span class="min-w-0"><b>{{g.latest.name}}</b><small>#{{g.latest.user}} · {{g.latest.group_name||'—'}}</small></span>
              </button></td>
              <td><button v-if="g.latest.ip" class="link font-mono" @click="byIP(g.latest.ip)">{{g.latest.ip}}</button><span v-else>—</span>
                <small>{{g.latest.client}} · Key #{{g.latest.key}}</small></td>
              <td :data-label="m('ns')"><button class="ss-number" @click="$emit('profile',g.latest)">{{g.sessions}} <Icon name="chevronRight" size="xs"/></button></td>
              <td :data-label="m('nr')"><button class="link" @click="$emit('access',g.latest)">{{g.requests.toLocaleString()}}</button>
                <small v-if="g.retries">{{m('retryCount')}} {{g.retries}}</small></td>
              <td :data-label="m('errorCount')"><button v-if="g.errors" class="ss-chip red" @click="userErrors(g.latest.user)">{{g.errors}} {{m('errorCount')}}</button><span v-else class="ss-muted">—</span>
                <small v-if="g.timeouts">{{m('queue_timeout')}} ×{{g.timeouts}}</small></td>
              <td :data-label="m('account')">
                <button v-if="g.paths?.length" class="link font-semibold" :title="m('path')" :aria-expanded="expandedUsers.has(g.latest.user)" @click="toggleUser(g.latest.user)">
                  {{g.accounts?.length || '—'}} <Icon :name="expandedUsers.has(g.latest.user)?'chevronUp':'chevronDown'" size="xs"/>
                </button>
                <span v-else>—</span>
                <small v-if="g.change"><button class="ss-chip amber" @click="uid=g.latest.user;jump('sessions','changed')"><Icon name="swap" size="xs"/>{{m('changeLog')}}</button></small>
                <small v-else-if="g.unmatched">{{m('missing')}} {{g.unmatched}}</small>
              </td>
              <td :data-label="m('cache')"><span class="font-medium">{{percent(g.cache,g.input)}}</span>
                <div v-if="g.input" class="mt-1 h-1 w-16 overflow-hidden rounded bg-slate-100 dark:bg-dark-700"><div class="h-full rounded bg-teal-500" :style="{width:percent(g.cache,g.input)}"/></div></td>
              <td :data-label="m('cost')">{{g.billed?money(g.cost):'—'}}</td><td>{{date(g.latest.at)}}</td>
              <td><div class="flex items-center gap-3">
                <button class="link" @click="$emit('profile',g.latest)">{{m('view')}}</button>
                <button class="link" :title="m('access')" :aria-label="m('access')" @click="$emit('access',g.latest)"><Icon name="clock" size="md"/></button>
              </div></td>
            </tr>
            <tr v-if="expandedUsers.has(g.latest.user)" class="chosen ss-expanded">
              <td :colspan="columns.length"><UserSessionPaths :group="g" :directory="data" @collapse="toggleUser(g.latest.user)"/></td>
            </tr>
            </template>
          </tbody>
        </table>
        <UserSessionList v-else-if="view==='sessions'" :key="page" :items="data.items" :directory="data" :nested="!!uid" @detail="(row,focus)=>$emit('detail',row,focus)" @profile="$emit('profile',$event)"/>
        <UserSessionRequests v-else :key="view+page" :rows="data.rows" :directory="data" :access="view==='access'" :focus="focus" :scoped-user="!!scopedUser"
          @detail="$emit('detail',$event,true)" @profile="$emit('profile',$event)" @ip="byIP" @key="byKey"/>
      </div>
      <footer v-if="data" class="session-tools border-t border-slate-100 px-4 py-2 text-sm dark:border-dark-700">
        <span class="ss-muted">{{m('summary')}} {{data.total.toLocaleString()}}</span>
        <select v-model.number="size" class="input" :aria-label="m('perPage')"><option v-for="n in [10,20,50,100]" :key="n" :value="n">{{m('perPage')}} {{n}}</option></select>
        <span class="flex-1"></span>
        <button class="ss-button" :disabled="page<=1 || busy" :aria-label="m('prev')" @click="page--"><Icon name="chevronLeft" size="sm"/></button>
        {{page}} / {{pages}}
        <button class="ss-button" :disabled="page>=pages || busy" :aria-label="m('next')" @click="page++"><Icon name="chevronRight" size="sm"/></button>
      </footer>
    </section>
  </div>
</template>
<script setup lang="ts">
import { computed, reactive, ref, shallowRef, watch, onUnmounted, onMounted, nextTick } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { getUserSessions, type SessionView, type SessionRow, type SessionPage, type SessionUser } from '@/api/admin/userSessions'
import { getById } from '@/api/admin/users'
import UserSessionList from './UserSessionList.vue'
import UserSessionPaths from './UserSessionPaths.vue'
import UserSessionRequests from './UserSessionRequests.vue'
import UserSessionTrend from './UserSessionTrend.vue'
import UserSessionChanges from './UserSessionChanges.vue'

const props=defineProps<{
  range:{from:number;to:number}
  initialView:SessionView
  initialUser?:number
  initialAccount?:number
  session?:SessionRow
  focusId?:string
  scopedUser?:boolean
}>()
const emit=defineEmits<{profile:[row:SessionUser];access:[row:SessionRow];detail:[row:SessionRow, focus?:boolean];filterUser:[id:number]}>()
const {t}=useI18n()
const m=(k:string)=>t('admin.userSessions.'+k)
const view=ref(props.initialView)
const uid=ref(props.initialUser || 0)
const selectedUser=shallowRef<SessionUser>()
const userLabel=computed(()=>selectedUser.value?.name && selectedUser.value.name!=='#'+uid.value ? selectedUser.value.name : m('user'))
watch(uid,id=>{
  selectedUser.value=undefined
  emit('filterUser',id)
})
const page=ref(1)
const size=ref(20)
const result=ref('')
const search=ref('')
const exactIP=ref('')
const group=ref(0)
const account=ref(props.initialAccount || 0)
const model=ref('')
const keyId=ref<number | ''>('')
const sort=ref(view.value==='users'?'sessions':'recent')
const more=ref(!!account.value)
const data=shallowRef<SessionPage>()
const busy=ref(false)
const error=ref(false)
const focus=ref('')
const focusMiss=ref(false)
const scroller=ref<HTMLDivElement>()
const stats=computed(()=>data.value?.summary)
const pages=computed(()=>Math.max(1,Math.ceil((data.value?.total||0)/size.value)))
const filterCount=computed(()=>[account.value,group.value,keyId.value,model.value].filter(Boolean).length)
const tabs: SessionView[]=props.scopedUser?['sessions','access']:['users','sessions','access']
const date=(v:string|number)=>new Date(v).toLocaleString([],{month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit'})
const percent=(v:number,total:number)=>total?(100*v/total).toFixed(1)+'%':'—'
const money=(v:number)=>'$'+v.toFixed(v>0&&v<0.01?5:2)
const results=computed(()=>['bad','queue_timeout','retry','compact','unmatched',
  ...(view.value==='sessions'||view.value==='detail'?['changed']:[]),
  ...(view.value==='access'?['unknown',...(!uid.value?['blocked']:[])]:[]),
  ...(view.value==='sessions'?['cross']:[])])
const columns=[
  {label:'identity'},{label:'source'},{label:'ns',sort:'sessions'},{label:'nr',sort:'requests'},
  {label:'errorCount',sort:'errors'},{label:'account'},{label:'cache'},{label:'cost',sort:'cost'},
  {label:'recent',sort:'recent'},{label:'actions'}
]
interface Metric {
  label:string; value:string|number; icon:InstanceType<typeof Icon>['$props']['name']
  tone?:string; action?:()=>void; hint?:string
}
const metrics=computed<Metric[]>(()=>{
  const g=stats.value!
  const d=data.value!
  if(props.session) return [
    {label:'requests',value:g.requests,icon:'grid',action:()=>result.value=''},
    {label:'retries',value:g.retries,icon:'sync',tone:g.retries?'amber':'',action:()=>result.value='retry',hint:m('retriesHint')},
    {label:'peak',value:g.billed?g.peak.toLocaleString():'—',icon:'trendingUp'},
    {label:'cache',value:percent(g.cache,g.input),icon:'database'},
    {label:'errors',value:g.errors,icon:'exclamationCircle',tone:g.errors?'red':'',action:()=>result.value='bad'}
  ]
  return [
    props.scopedUser ? {label:'account',value:g.accounts?.length||'—',icon:'server',hint:m('actualHint')}
      : {label:'userCount',value:d.users,icon:'users',action:()=>jump('users')},
    {label:'sessionCount',value:g.sessions,icon:'chat',action:()=>jump('sessions')},
    {label:'requests',value:g.requests.toLocaleString(),icon:'chartBar',action:()=>jump('access')},
    {label:'cross',value:d.cross,icon:'swap',tone:d.cross?'amber':'',action:()=>jump('sessions','cross'),hint:m('crossHint')},
    {label:'coverage',value:percent(g.matched,g.cpr),icon:'link',hint:m('coverageHint')}
  ]
})
const shortcuts=computed(()=>{
  const s=stats.value
  return [
    {key:'bad',label:'errorCount',tone:'red',count:s?.errors},
    {key:'retry',label:'retryCount',tone:'amber',count:s?.retries}
  ].filter(chip=>chip.count||chip.key===result.value)
})
const related=computed(()=>[
  {label:m('sourceIPs'),prefix:'',values:stats.value?.ips?.slice(0,6),go:(v:string|number)=>byIP(String(v))},
  {label:'API Key',prefix:'#',values:stats.value?.keys?.slice(0,8),go:(v:string|number)=>byKey(Number(v))}
].filter(b=>b.values?.length))
function jump(next:SessionView, filter=''){
  view.value=next
  result.value=filter
  sort.value=next==='users'?'sessions':'recent'
  page.value=1
}
function changeView(next:SessionView){
  if(next!==view.value) jump(next,['cross','changed','unknown','blocked'].includes(result.value)?'':result.value)
}
function reset(){
  search.value='';exactIP.value='';model.value='';group.value=0;account.value=0;keyId.value=''
  if(!props.scopedUser && !props.session) uid.value=0
  more.value=false
  jump(view.value)
}
function userErrors(id:number){uid.value=id;jump('access','bad')}
function pinUser(){
  const query=search.value.trim()
  if(props.scopedUser || !/^#[1-9]\d*$/.test(query)) return
  const id=Number(query.slice(1))
  if(!Number.isSafeInteger(id)) return
  uid.value=id
  search.value=''
  if(result.value==='blocked') result.value=''
}
function byIP(ip:string){
  if(props.session) return
  search.value=''
  exactIP.value=ip
  jump('access')
}
function byKey(id:number){
  if(props.session) return
  keyId.value=id
  more.value=true
  jump('access')
}
let controller:AbortController|undefined
let debounce:ReturnType<typeof setTimeout>
let initialFocus=props.focusId
function locate(id:string) {
  const points=data.value?.points || []
  const i=points.findIndex(p=>p.id===id)
  focusMiss.value=i<0
  if(i<0) return
  const target=Math.floor((points.length-1-i)/size.value)+1
  focus.value=id
  if(result.value || target!==page.value){
    result.value=''
    page.value=target
    pendingFocus=id
  } else {
    focus.value=''
    void nextTick(()=>{focus.value=id})
  }
}
const expandedUsers=reactive(new Set<number>())
function toggleUser(id:number) {
  if(expandedUsers.has(id)) expandedUsers.delete(id)
  else expandedUsers.add(id)
}
let pendingFocus=''
async function load(){
  clearTimeout(debounce)
  controller?.abort()
  const request=new AbortController()
  controller=request
  busy.value=true
  error.value=false
  try {
    const snapshot=await getUserSessions({
      ...props.range,view:view.value,page:page.value,page_size:size.value,
      user_id:uid.value||undefined,ref:props.session?.ref,sort:sort.value,
      account_id:account.value||undefined,group_id:group.value||undefined,key_id:keyId.value||undefined,
      model:model.value||undefined,result:result.value||undefined,
      search:exactIP.value?'ip:'+exactIP.value:search.value.trim()||undefined
    },request.signal)
    if(request.signal.aborted)return
    data.value=snapshot
    if(uid.value && !props.scopedUser && !props.session){
      const row=snapshot.summary.latest
      if(row.user===uid.value) selectedUser.value=row
      else if(!selectedUser.value) {
        // A direct link may open a time range with no requests at all.
        const id=uid.value
        getById(id).then(user=>{
          if(!request.signal.aborted && uid.value===id) selectedUser.value={user:id,name:user.username||user.email,group_name:''}
        }).catch(()=>{if(!request.signal.aborted) selectedUser.value={user:id,name:m('user'),group_name:''}})
      }
    }
    if(page.value>pages.value){page.value=pages.value;return}
    if(initialFocus){
      const id=initialFocus
      initialFocus=undefined
      locate(id)
    }
  } catch {
    if(!request.signal.aborted) {error.value=true;data.value=undefined}
  } finally {
    if(!request.signal.aborted) busy.value=false
  }
}
watch([view,uid,search,exactIP,group,account,keyId,model,result,sort,size],(_,prev)=>{
  expandedUsers.clear()
  if(!pendingFocus) {page.value=1;focus.value='';focusMiss.value=false}
  if(prev[0]!==view.value) data.value=undefined
  if(scroller.value) scroller.value.scrollTop=0
})
watch([view,uid,search,exactIP,group,account,keyId,model,result,sort,size,page,()=>props.range],(_,prev)=>{
  controller?.abort()
  clearTimeout(debounce)
  busy.value=true
  if(page.value!==prev[11] && scroller.value) scroller.value.scrollTop=0
  if(!pendingFocus) focus.value=''
  pendingFocus=''
  if(search.value!==prev[2] || model.value!==prev[7] || keyId.value!==prev[6]){
    debounce=setTimeout(load,250)
  }else void load()
})
onMounted(load)
onUnmounted(()=>{clearTimeout(debounce);controller?.abort()})
</script>
