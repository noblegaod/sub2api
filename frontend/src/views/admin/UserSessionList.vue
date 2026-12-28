<template>
  <div class="min-w-0">
    <table>
      <thead>
        <tr><th>{{ m('id') }}</th><th>{{ m('nr') }}</th><th>{{ m('models') }}</th><th>{{ m('channel') }}</th>
          <th>{{ m('account') }}</th><th>{{ m('latest') }} / {{ m('peak') }}</th><th>{{ m('status') }}</th><th>{{ m('actions') }}</th></tr>
      </thead>
      <tbody>
        <tr v-for="g in items" :key="g.latest.ref">
          <td>
            <button class="link font-mono" @click="$emit('detail',g.latest)">S-{{ g.latest.ref.slice(0, 8) }}</button>
            <small v-if="!nested"><button class="link max-w-44 truncate" @click="$emit('profile',g.latest)">{{ g.latest.name }} · #{{ g.latest.user }}</button></small>
            <small :title="m('timeRange') + ': ' + new Date(g.start).toLocaleString() + ' – ' + new Date(g.latest.at).toLocaleString()">{{ new Date(g.latest.at).toLocaleString() }}</small></td>
          <td><strong>{{ g.requests }}</strong><small v-if="g.retries" class="ss-amber">{{m('retryCount')}} ×{{g.retries}}</small></td>
          <td class="ss-wrap">{{ g.models?.join(', ') || '—' }}</td>
          <td><RouterLink v-for="id in g.channels" :key="id" class="link block" target="_blank" :to="{path:'/admin/account-monitor',query:{account_id:id}}">{{ g.latest.cpr && g.latest.account === id ? 'CPR ' : '' }}#{{ id }}</RouterLink></td>
          <td class="ss-wrap">
            <span v-for="a in g.accounts" :key="a" class="block"><span class="text-teal-500">●</span> {{ a }}</span>
            <small v-if="g.unmatched">{{ m('missing') }} {{ g.unmatched }}</small>
            <span v-else-if="!g.accounts?.length">—</span>
          </td>
          <td>{{ g.latest.billed ? compact.format(g.latest.input) : '—' }} / {{ g.input ? compact.format(g.peak) : '—' }}
            <small v-if="g.compact">{{ m('compact') }} × {{ g.compact }}</small></td>
          <td><span v-if="g.switches" class="ss-chip amber">● {{ m('switches') }} {{ g.switches }}</span>
            <span v-else-if="g.historical === g.requests" class="text-gray-500">{{ m('usage') }}</span>
            <span v-else-if="(g.accounts?.length || 0)>1" class="ss-chip amber" :title="m('crossHint')">{{m('cross')}}</span>
            <span v-else-if="g.unmatched || !g.accounts?.length" class="text-gray-500">{{ m('unknownRoute') }}</span>
            <span v-else class="text-teal-600">{{ m('unchanged') }}</span>
            <small v-if="g.errors" class="ss-red">{{ m('errors') }} {{ g.errors }}</small>
          </td>
          <td><button class="link" @click="$emit('detail',g.latest)">{{ m('view') }} ›</button></td>
        </tr>
      </tbody>
    </table>
  </div>
</template>
<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { SessionGroup, SessionRow } from '@/api/admin/userSessions'
defineProps<{ items: SessionGroup[]; nested?: boolean }>()
defineEmits<{ detail: [row: SessionRow]; profile: [row: SessionRow] }>()
const { t } = useI18n()
const m = (k: string) => t('admin.userSessions.' + k)
const compact = new Intl.NumberFormat('en', { notation: 'compact', maximumFractionDigits: 1 })
</script>
