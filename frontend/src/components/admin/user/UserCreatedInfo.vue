<template>
  <BaseDialog :show="true" :title="t('admin.users.userCreated')" width="wide" @close="$emit('close')">
    <div v-if="groups.length" class="mb-5 flex flex-wrap items-center gap-2 rounded-xl bg-primary-50 p-3 text-sm text-primary-800 dark:bg-primary-900/25 dark:text-primary-200">
      <Icon name="checkCircle" size="md" />
      <span class="font-medium">{{ t('admin.users.provision.activated') }}</span>
      <span v-for="group in groups" :key="group.id"
        class="rounded-md bg-white px-2 py-1 text-xs [overflow-wrap:anywhere] dark:bg-dark-800">
        {{ group.name }}
        <template v-if="terms.has(group.id)"> · {{ terms.get(group.id) }} {{ t('admin.users.provision.days') }}</template>
      </span>
    </div>
    <div class="grid gap-5 md:grid-cols-2">
      <section class="order-last min-w-0 space-y-5 md:order-first">
        <div>
          <label for="share-url" class="input-label">{{ t('admin.users.provision.urls') }}</label>
          <input id="share-url" v-model="urlText" type="text" autocomplete="off" class="input" :spellcheck="false"
            :placeholder="t('admin.users.provision.urlHint')" :aria-invalid="invalidUrl" />
          <p v-if="invalidUrl" role="alert" class="mt-1 text-xs text-red-600">{{ t('admin.users.provision.invalidUrl') }}</p>
          <div class="mt-2 flex flex-wrap gap-1.5">
            <button v-for="url in addressOptions" :key="url" type="button" class="share-option"
              :aria-pressed="addresses.includes(url)" @click="urlText = toggle(addresses, url)">
              <Icon v-if="addresses.includes(url)" name="check" size="xs" />
              {{ url }}
            </button>
          </div>
        </div>
        <div>
          <label for="share-model" class="input-label">{{ t('admin.users.provision.models') }}</label>
          <input id="share-model" v-model="modelText" type="text" autocomplete="off" class="input" :spellcheck="false"
            :placeholder="t('admin.users.provision.modelHint')" />
          <div v-if="modelOptions.length" class="mt-2 flex max-h-32 flex-wrap gap-1.5 overflow-y-auto">
            <button v-for="id in modelOptions" :key="id" type="button" class="share-option"
              :aria-pressed="models.includes(id)" @click="modelText = toggle(models, id)">
              <Icon v-if="models.includes(id)" name="check" size="xs" />
              {{ id }}
            </button>
          </div>
        </div>
        <p class="text-xs leading-relaxed text-gray-500 dark:text-dark-300">{{ t('admin.users.provision.optionalHint') }}</p>
      </section>
      <section class="min-w-0 rounded-xl border border-gray-200 bg-gray-50 p-4 dark:border-dark-600 dark:bg-dark-800">
        <div class="flex items-center justify-between gap-2">
          <h4 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.users.provision.preview') }}</h4>
          <button class="inline-flex items-center gap-1 text-xs text-primary-700 dark:text-primary-300"
            type="button" :aria-pressed="visible" @click="visible = !visible">
            <Icon :name="visible ? 'eyeOff' : 'eye'" size="sm" />
            {{ t(visible ? 'admin.users.provision.hide' : 'admin.users.provision.show') }}
          </button>
        </div>
        <pre class="my-4 whitespace-pre-wrap break-words rounded-lg bg-white p-3 font-mono text-sm leading-7 text-gray-800 dark:bg-dark-900 dark:text-dark-100">{{ formatMessage(visible) }}</pre>
        <p class="text-xs leading-relaxed text-gray-500 dark:text-dark-300">{{ t('admin.users.provision.passwordHint') }}</p>
      </section>
    </div>
    <template #footer>
      <div class="flex w-full flex-wrap items-center justify-end gap-2">
        <button type="button" class="btn btn-secondary mr-auto" @click="$emit('again')">
          {{ t('admin.users.provision.again') }}
        </button>
        <button type="button" class="btn btn-secondary hidden sm:inline-flex" @click="$emit('close')">{{ t('common.close') }}</button>
        <button type="button" class="btn btn-primary" data-testid="copy-user-info" :disabled="invalidUrl"
          @click="copyToClipboard(formatMessage(true))">
          <Icon :name="copied ? 'check' : 'copy'" size="sm" />
          {{ t(copied ? 'common.copied' : 'admin.users.provision.copy') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { DefaultSubscriptionSetting } from '@/api/admin/settings'
import type { AdminGroup } from '@/types'
import { useAppStore } from '@/stores/app'
import { useClipboard } from '@/composables/useClipboard'
import { getModelsByPlatform } from '@/composables/useModelWhitelist'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'

const props = defineProps<{
  email: string
  password: string
  groups: AdminGroup[]
  subscriptions: DefaultSubscriptionSetting[]
}>()
defineEmits<{ close: []; again: [] }>()
const { t } = useI18n()
const app = useAppStore()
const { copyToClipboard, copied } = useClipboard()
const visible = ref(false)
const urlText = ref('')
const modelText = ref('')
const terms = computed(() => new Map(props.subscriptions.map(item => [item.group_id, item.validity_days])))
const split = (text: string) => [...new Set(text.split(/[\s,，;；]+/).filter(Boolean))]
const addresses = computed(() => split(urlText.value))
const models = computed(() => split(modelText.value))
watch([urlText, modelText], () => { copied.value = false })

function validAddress(value: string) {
  try {
    const url = new URL(value)
    return ['http:', 'https:'].includes(url.protocol) && !url.username && !url.password
  } catch {
    return false
  }
}

const invalidUrl = computed(() => addresses.value.some(url => !validAddress(url)))
const addressOptions = computed(() => {
  const endpoints = app.cachedPublicSettings?.custom_endpoints?.map(item => item.endpoint) ?? []
  return [...new Set([
    ...split(import.meta.env.VITE_USER_INVITE_URLS || ''),
    ...endpoints,
    app.apiBaseUrl,
    window.location.origin
  ].filter(validAddress))]
})

const modelOptions = computed(() => {
  const candidates = props.groups.length
    ? props.groups.flatMap(group => group.model_allowlist?.enabled
      ? group.model_allowlist.models
      : getModelsByPlatform(group.platform))
    : getModelsByPlatform('openai')
  const quick = ['gpt-6.2-sol', 'gpt-6.3-astra'].filter(id => candidates.includes(id))
  return [...new Set([...quick, ...candidates.filter(id => id && !id.includes('*'))])]
})

function toggle(values: string[], item: string) {
  return (values.includes(item) ? values.filter(v => v !== item) : [...values, item]).join(' ')
}

function formatMessage(showPassword: boolean) {
  const lines: string[] = []
  if (addresses.value.length) lines.push(t('admin.users.provision.address') + ':' + addresses.value.join('    '))
  if (models.value.length) lines.push(t('admin.users.provision.modelId') + ':' + models.value.join(' '))
  lines.push(t('admin.users.provision.account') + ':' + props.email)
  lines.push(t('admin.users.password') + ':' + (showPassword ? props.password : '••••••••'))
  return lines.join('\n')
}
</script>

<style scoped>
.share-option {
  @apply inline-flex min-w-0 max-w-full items-center gap-1 rounded-lg border border-gray-200 px-2 py-1 text-left text-xs text-gray-600 transition-colors hover:border-primary-400 dark:border-dark-600 dark:text-dark-200;
  overflow-wrap: anywhere;
}
.share-option[aria-pressed='true'] {
  @apply border-primary-400 bg-primary-50 text-primary-700 dark:border-primary-600 dark:bg-primary-900/30 dark:text-primary-300;
}
</style>
