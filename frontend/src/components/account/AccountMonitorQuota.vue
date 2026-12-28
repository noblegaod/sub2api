<template>
  <div class="space-y-1.5 text-xs tabular-nums" :class="compact ? 'mb-2 min-w-40' : 'min-w-44'">
    <div v-for="w in windows" :key="w.label" :title="w.title" class="flex items-center gap-1">
      <UsageProgressBar
        :label="w.label"
        :color="w.label === '5h' ? 'indigo' : 'emerald'"
        :utilization="w.percent ?? 0"
        :utilization-unknown="w.percent == null"
        :resets-at="w.reset"
        :threshold="w.threshold"
        :precise-percent="w.percent != null && w.percent % 1 !== 0"
        :class="compact ? '' : 'flex-1'"
        :stretch="!compact"
      />
      <span v-if="w.percent == null" class="whitespace-nowrap text-[11px] text-gray-500 dark:text-dark-300">
        {{ m(account.cpr_quota === 'ok' ? 'notProvided' : 'unmeasured') }}
      </span>
    </div>
    <div v-if="account.cpr_quota" class="text-[11px] leading-4" :class="account.cpr_quota === 'ok' ? 'text-gray-500 dark:text-dark-300' : 'text-amber-600'" :title="account.quota_at">
      CPR · {{ account.cpr_quota === 'ok' ? m('syncTime') + ' ' + monitorDate(account.quota_at ?? null) : m('cpr_' + account.cpr_quota) }}
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { MonitorAccount } from '@/api/admin/accountMonitor'
import { monitorDate } from '@/utils/accountMonitor'
import UsageProgressBar from './UsageProgressBar.vue'

const props = defineProps<{ account: MonitorAccount; compact?: boolean }>()
const { t } = useI18n()
const m = (key: string) => t('admin.accountMonitor.' + key)
const windows = computed(() => (['5h', '7d'] as const).map(label => {
  const used = props.account[`used_${label}`]
  const percent = used == null ? null : Number((used * 100).toFixed(4))
  const threshold = props.account[`limit_${label}`] * 100
  const reset = props.account[`reset_${label}`]
  const title = [
    percent != null ? m('used') + ' ' + percent + '%' : '',
    threshold > 0 ? m('threshold') + ' ' + Math.round(threshold) + '%' : '',
    reset ? m('resets') + ' · ' + monitorDate(reset) : ''
  ].filter(Boolean).join(' · ')
  return { label, percent, threshold, reset, title }
}))
</script>
