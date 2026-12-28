<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { getAll } from '@/api/admin/groups'
import { connectCPR, type CPRLink } from '@/api/admin/accountMonitor'
import { extractApiErrorMessage } from '@/utils/apiError'
import type { AdminGroup } from '@/types'

const emit = defineEmits<{ linked: [id: number] }>()
const { t } = useI18n()
const m = (key: string) => t('admin.accountMonitor.' + key)
const props = defineProps<{ autoOpen: boolean }>()
const cpr = 'https://codex.qidiandev.cn'
const show = ref(false)
const busy = ref(false)
const code = ref('')
const result = ref<CPRLink>()
const groups = ref<AdminGroup[]>([])
const selected = ref<number[]>([])
const syncConcurrency = ref(false)
const done = ref(false)
const error = ref('')
const search = ref('')
const filtered = computed(() => groups.value.filter(g => g.name.toLowerCase().includes(search.value.trim().toLowerCase())))
const canApply = computed(() => !!result.value && (result.value.group_ids.length > 0 || selected.value.length > 0))
const canSync = computed(() => result.value && result.value.channel_id > 0 && result.value.concurrency > 0 && result.value.current_concurrency !== result.value.concurrency)
const submitLabel = computed(() => !result.value?.channel_id ? m('linkConnect') : result.value.needs_sync || syncConcurrency.value || selected.value.length ? m('linkSync') : m('linkKeep'))
function reset() {
  code.value = ''
  search.value = ''
  error.value = ''
  result.value = undefined
  done.value = false
  selected.value = []
  syncConcurrency.value = false
}
function close() {
  if (busy.value) return
  reset()
  show.value = false
}
async function submit(apply: boolean) {
  if (busy.value || !code.value.trim() || (apply && !canApply.value)) return
  busy.value = true
  error.value = ''
  try {
    if (!apply) groups.value = await getAll('openai')
    const row = await connectCPR({
      code: code.value.trim(), apply, existing_id: result.value?.channel_id || 0,
      group_ids: selected.value, sync_concurrency: syncConcurrency.value
    })
    result.value = row
    if (apply) {
      code.value = ''
      done.value = true
      emit('linked', row.channel_id)
      if (props.autoOpen) window.opener?.postMessage({ type: 'sub2api:linked', accountId: row.account_id, id: row.channel_id }, cpr)
    }
  } catch (cause) {
    error.value = extractApiErrorMessage(cause, m('linkError')) + (apply ? ' ' + m('linkRetry') : '')
  } finally { busy.value = false }
}
function receive(event: MessageEvent) {
  if (event.origin !== cpr || !window.opener || event.source !== window.opener || event.data?.type !== 'cpr:pair') return
  if (!show.value || result.value || busy.value || typeof event.data.code !== 'string') return
  code.value = event.data.code
  void submit(false)
}
onMounted(() => {
  if (!props.autoOpen) return
  show.value = true
  window.addEventListener('message', receive)
  window.opener?.postMessage({ type: 'sub2api:ready' }, cpr)
})
onUnmounted(() => window.removeEventListener('message', receive))
</script>

<template>
  <button class="btn btn-primary" type="button" @click="show = true">+ {{ m('linkTitle') }}</button>
  <BaseDialog :show="show" :title="m('linkTitle')" width="normal" @close="close">
    <div class="space-y-4 text-sm">
      <template v-if="!result">
        <p class="text-gray-500 dark:text-gray-400">{{ m('linkHint') }}</p>
        <input v-model="code" type="password" autocomplete="off" :disabled="busy" class="input w-full" :placeholder="m('linkCode')" :aria-label="m('linkCode')" @keydown.enter.prevent="submit(false)" />
        <a :href="cpr+'/accounts'" target="_blank" rel="noopener" class="text-primary-600">{{ m('linkBack') }} ↗</a>
      </template>
      <template v-else>
        <div v-if="done" class="rounded-lg bg-emerald-50 p-3 text-emerald-800 dark:bg-emerald-900/20 dark:text-emerald-300" role="status">{{ m('linkCreated') }}</div>
        <div class="space-y-2 rounded-xl bg-gray-50 p-4 dark:bg-dark-800">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <strong class="break-all text-base">{{ result.channel_name }}</strong>
            <span class="text-primary-600">{{result.channel_id ? m('linkCurrent')+' #'+result.channel_id : m('linkNew')}}</span>
          </div>
          <p class="break-all">{{ m('linkSource') }} · {{result.name}}</p>
          <p class="break-all">{{m('linkSourceGroup')}} · {{result.group}}</p>
          <p>{{m('linkConcurrency')}} · CPR {{result.concurrency || m('linkDefault')}} / Sub2API {{result.channel_id ? result.current_concurrency : result.concurrency || 10}}</p>
          <p v-if="result.channel_id">{{m('linkMap')}} · {{result.mappings}}</p>
          <p v-if="result.channel_id" :class="result.needs_sync ? 'text-amber-600' : 'text-emerald-600'">{{result.needs_sync ? m('linkDifferent') : m('linkMatched')}}</p>
          <p v-if="result.channel_id && (!result.schedulable || result.status !== 'active')" class="text-amber-600">{{m('linkOff')}}</p>
        </div>
        <div v-if="result.group_ids.length" class="flex flex-wrap items-center gap-2">
          <span>{{m('linkCurrentGroups')}}</span>
          <span v-for="id in result.group_ids" :key="id" class="rounded-md bg-primary-50 px-2 py-1 text-primary-700 dark:bg-primary-950 dark:text-primary-300">{{ groups.find(g=>g.id===id)?.name || '#'+id }}</span>
        </div>
        <template v-if="!done">
          <label v-if="canSync" class="flex items-center gap-2">
            <input v-model="syncConcurrency" type="checkbox" :disabled="busy" />{{ m('linkUpdate') }} · {{result.current_concurrency}} → {{result.concurrency}}
          </label>
          <div>
            <p class="mb-2 font-medium">{{m('linkGroup')}}</p>
            <input v-model="search" class="input mb-2 w-full" :placeholder="m('linkSearch')" :aria-label="m('linkSearch')" />
            <div class="grid max-h-40 gap-1 overflow-y-auto sm:grid-cols-2">
              <label v-for="g in filtered" :key="g.id" class="flex items-center gap-2 rounded-lg px-2 py-2 hover:bg-gray-50 dark:hover:bg-dark-800">
                <input v-if="result.group_ids.includes(g.id)" type="checkbox" checked disabled />
                <input v-else v-model="selected" :value="g.id" type="checkbox" :disabled="busy" />
                <span class="truncate" :title="g.name">{{g.name}}</span>
                <span v-if="g.account_count" class="ml-auto text-xs text-gray-500">{{g.account_count}}</span>
              </label>
              <span v-if="!filtered.length">{{m('linkEmpty')}}</span>
            </div>
          </div>
          <p class="text-xs leading-5 text-gray-500 dark:text-gray-400">{{ canApply ? m('linkExisting') : m('linkRequire') }} {{m('linkExplain')}}</p>
        </template>
      </template>
      <p v-if="error" class="text-rose-600" role="alert">{{error}}</p>
    </div>
    <template #footer>
      <div class="flex flex-wrap justify-end gap-2">
        <button type="button" class="btn btn-secondary" :disabled="busy" @click="close">{{m('linkClose')}}</button>
        <RouterLink v-if="done && result" class="btn btn-primary" :to="{path:'/admin/accounts', query:{monitor_test:result.channel_id}}">{{m('linkTest')}}</RouterLink>
        <template v-else>
          <button v-if="result" type="button" class="btn btn-secondary" :disabled="busy" @click="reset">{{m('linkAgain')}}</button>
          <button type="button" class="btn btn-primary" :disabled="busy || !code.trim() || (!!result && !canApply)" @click="submit(!!result)">{{busy ? m('linkWait') : result ? submitLabel : m('linkCheck')}}</button>
        </template>
      </div>
    </template>
  </BaseDialog>
</template>
