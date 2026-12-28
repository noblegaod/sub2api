<template>
  <AccountQualityView v-if="editor" :inline-editor="editor" @editor-close="closeEditor" />
  <BaseDialog :show="!!selected" width="wide" :title="selected ? selected.account.name + ' · #' + selected.account.id + ' · ' + m('detail') : m('detail')" @close="closeRound">
    <template v-if="selected">
      <p class="mb-3 text-sm">{{ roundLabel(selected.round, m) }} · {{ monitorRuleName(selected.rule, t) }}</p>
      <select v-if="selected.round.results.length > 1" v-model="resultID" class="input mb-3" :aria-label="m('detail')" @change="readResult">
        <option v-for="id in selected.round.results" :key="id" :value="id">#{{ id }}</option>
      </select>
      <template v-if="result">
        <p class="muted">{{ result.pelican_config?.model_id || selected.rule.model }} · {{ result.status }} · {{ result.latency_ms }} ms · {{ result.quality_action }}</p>
        <p v-if="selected.rule.kind === 'state_probe'" class="muted">{{ m('probeHint') }}</p>
        <p class="my-2 break-words text-sm"><strong>{{ m('judge') }} · </strong>{{ result.quality_judgment?.reason || result.error_message || m(selected.round.status) }}</p>
        <strong class="text-sm">{{ m('answer') }}</strong>
        <pre class="mt-3 whitespace-pre-wrap break-words rounded-lg bg-gray-50 p-3 text-sm dark:bg-dark-800">{{ result.response_text || '—' }}</pre>
      </template>
      <p v-else>{{ m(resultFailed ? 'resultError' : 'loading') }}</p>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores'
import type { MonitorAccount, MonitorRound, MonitorRule } from '@/api/admin/accountMonitor'
import { monitorRuleName, roundLabel } from '@/utils/accountMonitor'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { getResult } from '@/api/admin/scheduledTests'
import { runQualityPlan } from '@/api/admin/accountQuality'
import type { ScheduledTestResult } from '@/types'

const { t } = useI18n()
const m = (key: string) => t('admin.accountMonitor.' + key)
const app = useAppStore()
const emit = defineEmits<{ changed: [] }>()
const AccountQualityView = defineAsyncComponent(() => import('@/views/admin/AccountQualityView.vue'))
const editor = shallowRef<{ account?: MonitorAccount; planId?: number }>()
function edit(account?: MonitorAccount, planId?: number) {
  editor.value = { account, planId }
}
function closeEditor(message: string) {
  editor.value = undefined
  if (message) app.showError(message)
  emit('changed')
}

const running = ref(0)
async function run(account: MonitorAccount, rule: MonitorRule) {
  if (running.value || !rule.enabled || !window.confirm(account.name + ' · #' + account.id + '\n' + monitorRuleName(rule, t) + '\n' + m('confirm'))) return
  running.value = rule.id
  try {
    await runQualityPlan(rule.id)
    app.showSuccess(m('submitted'))
  } catch {
    app.showError(m('runError'))
  } finally {
    running.value = 0
  }
}
const selected = shallowRef<{ account: MonitorAccount; rule: MonitorRule; round: MonitorRound }>()
const resultID = ref(0)
const result = shallowRef<ScheduledTestResult>()
const resultFailed = ref(false)
function showRound(account: MonitorAccount, rule: MonitorRule, round: MonitorRound) {
  selected.value = { account, rule, round }
  if (!round.results.length) {
    result.value = undefined
    resultID.value = 0
    resultFailed.value = true
    return
  }
  resultID.value = round.results[0]
  void readResult()
}
function closeRound() {
  selected.value = undefined
  result.value = undefined
  resultID.value = 0
}
async function readResult() {
  if (!selected.value) return
  const id = resultID.value
  const planID = selected.value.rule.id
  resultFailed.value = false
  result.value = undefined
  try {
    const data = await getResult(planID, id)
    if (resultID.value === id && selected.value?.rule.id === planID) result.value = data
  } catch {
    if (resultID.value === id && selected.value?.rule.id === planID) resultFailed.value = true
  }
}

const opened = computed(() => !!editor.value || !!selected.value)
defineExpose({ running, opened, run, edit, showRound })
</script>

<style scoped>
.muted { @apply text-xs leading-5 text-gray-500 dark:text-dark-300; }
</style>
