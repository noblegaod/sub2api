<template>
  <div class="min-w-0">
    <table class="ss-sessions">
      <thead>
        <tr><th>{{ m('id') }}</th><th>{{ m('nr') }}</th><th>{{ m('models') }}</th><th>{{ m('channel') }}</th>
          <th>{{ m('account') }}</th><th>{{ m('latest') }} / {{ m('peak') }}</th><th>{{ m('status') }}</th><th>{{ m('actions') }}</th></tr>
      </thead>
      <tbody>
        <template v-for="{g,primary,count} in entries" :key="g.latest.user+':'+g.latest.ref">
        <tr :class="{chosen:expanded.has(g.latest.ref),'ss-changed':g.change}">
          <td>
            <button class="link font-mono" @click="$emit('detail',g.latest)">S-{{ g.latest.ref.slice(0, 8) }}</button>
            <small v-if="!nested"><button class="link max-w-44 truncate" @click="$emit('profile',g.latest)">{{ g.latest.name }} · #{{ g.latest.user }}</button></small>
            <small :title="m('timeRange') + ': ' + new Date(g.start).toLocaleString() + ' – ' + new Date(g.latest.at).toLocaleString()">{{ new Date(g.latest.at).toLocaleString() }}</small></td>
          <td :data-label="m('nr')"><strong>{{ g.requests }}</strong><small v-if="g.retries" class="ss-amber">{{m('retryCount')}} ×{{g.retries}}</small></td>
          <td class="ss-wrap" :data-label="m('models')">{{ g.models?.join(', ') || '—' }}</td>
          <td :data-label="m('channel')">
            <template v-if="primary?.channel">
              <div class="flex items-center gap-1">
                <RouterLink class="link" target="_blank" :to="{path:'/admin/account-monitor',query:{account_id:primary.channel}}">
                  {{ primary.cpr ? 'CPR ' : '' }}#{{ primary.channel }} <Icon name="externalLink" size="xs"/>
                </RouterLink>
                <button v-if="g.channels && g.channels.length>1" class="route-more" :aria-expanded="expanded.has(g.latest.ref)" :aria-label="m('channel')+' '+g.channels.length" @click="toggle(g)">+{{ g.channels.length-1 }}</button>
              </div>
              <small class="max-w-36 truncate" :title="directory.channels[primary.channel]">{{ directory.channels[primary.channel] }}</small>
            </template>
            <span v-else>—</span>
          </td>
          <td :data-label="m('account')" class="ss-wide">
            <button v-if="primary" class="route-toggle" :aria-expanded="expanded.has(g.latest.ref)" :title="primary.account ? accountID(primary.account) : m('path')" @click="toggle(g)">
              <span class="h-2 w-2 shrink-0 rounded-full" :class="primary.account?'bg-teal-500':'bg-slate-300'"/>
              <span class="max-w-48 truncate">{{ primary.account ? accountName(primary.account,directory) : m(primary.state || 'unknownRoute') }}</span>
              <span v-if="g.accounts && g.accounts.length>1" class="route-more">+{{g.accounts.length-1}}</span>
              <Icon :name="expanded.has(g.latest.ref)?'chevronUp':'chevronDown'" size="xs"/>
            </button>
            <span v-else>—</span>
            <small v-if="primary">
              {{ count.toLocaleString() }} {{ m('times') }}
              <span v-if="primary.account && g.unmatched" class="ml-1">· {{ m('missing') }} {{ g.unmatched }}</span>
            </small>
          </td>
          <td :data-label="m('latest')+' / '+m('peak')">{{ g.latest.billed ? compact.format(g.latest.input) : '—' }} / {{ g.input ? compact.format(g.peak) : '—' }}
            <small v-if="g.compact">{{ m('compact') }} × {{ g.compact }}</small></td>
          <td class="ss-wide"><button v-if="g.change" class="ss-chip amber" :title="m('locateChange')" @click="$emit('detail',{...g.latest,id:g.change.id},true)">
              <Icon name="swap" size="xs"/>{{g.switches ? m('between')+' '+g.switches : ''}} {{g.retry_switches ? m('retryChange')+' '+g.retry_switches : ''}} ›
            </button>
            <span v-else-if="g.historical === g.requests" class="text-gray-500">{{ m('usage') }}</span>
            <span v-else-if="(g.accounts?.length || 0)>1" class="ss-chip amber" :title="m('crossHint')">{{m('cross')}}</span>
            <span v-else-if="g.unmatched || !g.accounts?.length" class="text-gray-500">{{ m('unknownRoute') }}</span>
            <span v-else class="text-teal-600">{{ m('unchanged') }}</span>
            <small v-if="g.change" class="max-w-48 truncate ss-amber" :title="accountName(g.change.from,directory)+' → '+accountName(g.change.to,directory)">{{accountName(g.change.from,directory)}} → {{accountName(g.change.to,directory)}}</small>
            <small v-if="g.errors" class="ss-red">{{ m('errors') }} {{ g.errors }}</small>
          </td>
          <td><button class="link" @click="$emit('detail',g.latest)">{{ m('view') }} ›</button></td>
        </tr>
        <tr v-if="expanded.has(g.latest.ref)" class="chosen">
          <td colspan="8"><UserSessionPaths :group="g" :directory="directory" @collapse="toggle(g)"/></td>
        </tr>
        </template>
      </tbody>
    </table>
  </div>
</template>
<script setup lang="ts">
import { computed, reactive } from 'vue'
import { useI18n } from 'vue-i18n'
import type { SessionGroup, SessionRow } from '@/api/admin/userSessions'
import Icon from '@/components/icons/Icon.vue'
import UserSessionPaths from './UserSessionPaths.vue'
import { accountName, accountID, type SessionDirectory } from './sessionAccounts'
const props = defineProps<{ items: SessionGroup[]; nested?: boolean; directory: SessionDirectory }>()
defineEmits<{ detail: [row: SessionRow, focus?:boolean]; profile: [row: SessionRow] }>()
const expanded = reactive(new Set<string>())
const entries = computed(() => props.items.map(g => {
  const paths=g.paths || []
  const primary=paths.find(p => p.account) ?? paths[0]
  const count=primary?.account ? paths.reduce((n,p)=>n+(p.account===primary.account?p.requests:0),0) : primary?.requests || 0
  return { g, primary, count }
}))
function toggle(g:SessionGroup) {
  const id = g.latest.ref
  if(expanded.has(id)) expanded.delete(id)
  else expanded.add(id)
}
const { t } = useI18n()
const m = (k: string) => t('admin.userSessions.' + k)
const compact = new Intl.NumberFormat('en', { notation: 'compact', maximumFractionDigits: 1 })
</script>

<style scoped>
.route-toggle { @apply inline-flex items-center gap-1.5 rounded font-medium hover:text-teal-700 dark:hover:text-teal-300; }
.route-more { @apply rounded-md bg-teal-50 px-1.5 py-0.5 text-xs font-semibold text-teal-700 dark:bg-teal-900/40 dark:text-teal-300; }
</style>
