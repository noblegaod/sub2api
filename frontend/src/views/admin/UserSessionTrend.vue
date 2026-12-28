<template>
  <section class="ss-surface min-w-0 p-4">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <button class="flex items-center gap-2 font-semibold" :aria-expanded="!folded" @click="folded=!folded">
        <Icon :name="folded?'chevronRight':'chevronDown'" size="sm"/>{{ m('trend') }}
        <small v-if="!folded" class="hidden md:inline">{{m('compare')}}</small>
      </button>
      <div class="flex flex-wrap gap-4 text-xs">
        <span class="text-blue-600">● {{ m('tokens') }}</span>
        <span class="text-teal-600">● {{ m('cache') }}</span>
        <span class="text-violet-600">◆ {{ m('compact') }}</span>
        <span class="text-amber-600">▲ {{ m('switch') }}</span>
      </div>
    </div>
    <div v-if="!folded" class="relative mt-3 h-40 cursor-crosshair"><Line :data="data" :options="options" /></div>
    <div class="mt-2 flex gap-px overflow-hidden rounded-md text-center text-xs">
      <button v-for="(part,i) in segments" @click="$emit('locate',part.id)" :key="i" class="min-w-0 truncate py-1.5"
        :class="!part.account ? 'bg-gray-100 text-gray-600' : i % 2 ? 'bg-teal-100 text-teal-800' : 'bg-blue-100 text-blue-800'"
        :style="{ flex: part.n }" :title="part.account ? accountName(part.account,directory)+' · '+part.n+' · '+part.account : m('unknownRoute')">
        {{ accountName(part.account,directory) }}
      </button>
    </div>
    <p v-if="!folded" class="mt-2 text-xs text-gray-500">{{ m('note') }}</p>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { useI18n } from 'vue-i18n'
import { Line } from 'vue-chartjs'
import { Chart, CategoryScale, LinearScale, LineElement, PointElement, Tooltip, Filler, type ChartOptions } from 'chart.js'
import type { SessionPoint } from '@/api/admin/userSessions'
import { accountName, type SessionDirectory } from './sessionAccounts'

Chart.register(CategoryScale, LinearScale, LineElement, PointElement, Tooltip, Filler)
const folded=ref(false)
const emit=defineEmits<{locate:[id:string]}>()
const props = defineProps<{ points: SessionPoint[]; directory:SessionDirectory }>()
const { t } = useI18n()
const m = (k: string) => t('admin.userSessions.' + k)
const segments = computed(() => {
  const items: { account: string; n: number; id:string }[] = []
  for (const p of props.points) {
    const last = items[items.length - 1]
    if (last && last.account === p.Account) last.n++
    else items.push({ account: p.Account, n: 1, id:p.id })
  }
  return items
})
const data = computed(() => ({
  labels: props.points.map(p => new Date(p.at).toLocaleString()),
  datasets: [{
    label: m('tokens'), data: props.points.map(p => p.Billed ? p.Input : null),
    borderColor: '#397bea', backgroundColor: '#397bea18', fill: true, borderWidth: 2,
    pointRadius: props.points.map(p => p.Switch || p.Compact ? 6 : props.points.length < 15 ? 3 : 0),
    pointStyle: props.points.map(p => p.Switch ? 'triangle' as const : p.Compact ? 'rectRot' as const : 'circle' as const),
    pointBackgroundColor: props.points.map(p => p.Switch ? '#f59e0b' : p.Compact ? '#8b5cf6' : '#397bea')
  }, {
    label: m('cache') + ' %', yAxisID: 'percent', borderWidth: 2, borderColor: '#059874',
    data: props.points.map(p => p.Billed && p.Input ? Math.round(p.Cache * 1000 / p.Input) / 10 : null),
    pointRadius: props.points.length < 15 ? 3 : 0
  }]
}))
const options: ChartOptions<'line'> = {
  onClick(_event, active) {
    const point = props.points[active[0]?.index]
    if(point) emit('locate',point.id)
  },
  responsive: true, maintainAspectRatio: false, animation: false, interaction: { mode: 'index', intersect: false },
  plugins: { legend: { display: false }, tooltip: { callbacks: { afterBody(items) {
    const p = props.points[items[0]?.dataIndex]
    if (!p) return ''
    return [accountName(p.Account,props.directory), m(p.outcome), p.Compact && m('compact'), p.Switch && m('switch')].filter(Boolean).join(' · ')
  } } } },
  scales: {
    x: { grid: { display: false }, ticks: { maxTicksLimit: 6, maxRotation: 0, callback(_, i) {
      return new Date(props.points[i].at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
    } } },
    y: { beginAtZero: true, grid: { color: '#94a3b82b' }, ticks: { maxTicksLimit: 5 } },
    percent: { position: 'right', min: 0, max: 100, grid: { display: false }, ticks: { stepSize: 25, callback: v => v + '%' } }
  }
}
</script>
