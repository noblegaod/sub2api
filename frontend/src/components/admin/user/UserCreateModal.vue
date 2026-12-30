<template>
  <BaseDialog
    :show="show && !created"
    :title="t('admin.users.createUser')"
    :width="auth.isSimpleMode ? 'normal' : 'wide'"
    :close-on-escape="!loading"
    :show-close-button="!loading"
    @close="close"
  >
    <form id="create-user-form" @submit.prevent="submit">
      <fieldset class="grid min-w-0 gap-6" :class="{ 'md:grid-cols-2': !auth.isSimpleMode }" :disabled="loading">
        <section class="min-w-0 space-y-4">
          <div>
            <label for="new-user-email" class="input-label">{{ t('admin.users.email') }}</label>
            <input id="new-user-email" v-model.trim="form.email" type="email" required class="input"
              autocomplete="off" :placeholder="t('admin.users.enterEmail')" />
          </div>
          <div>
            <label for="new-user-password" class="input-label">{{ t('admin.users.password') }}</label>
            <div class="flex gap-2">
              <div class="relative min-w-0 flex-1">
                <input id="new-user-password" v-model="form.password" :type="visible ? 'text' : 'password'"
                  required minlength="6" autocomplete="new-password" class="input pr-11" :placeholder="t('admin.users.enterPassword')" />
                <button type="button" class="absolute inset-y-0 right-0 px-3 text-gray-500 hover:text-primary-600"
                  :aria-label="t(visible ? 'admin.users.provision.hide' : 'admin.users.provision.show')" @click="visible = !visible">
                  <Icon :name="visible ? 'eyeOff' : 'eye'" size="md" />
                </button>
              </div>
              <button type="button" class="btn btn-secondary px-3" :title="t('admin.users.generatePassword')"
                :aria-label="t('admin.users.generatePassword')" @click="generateRandomPassword">
                <Icon name="refresh" size="md" />
              </button>
            </div>
          </div>
          <div class="grid grid-cols-2 gap-3">
            <div>
              <label for="new-user-name" class="input-label">{{ t('admin.users.username') }}</label>
              <input id="new-user-name" v-model="form.username" class="input" :placeholder="t('common.optional')" />
            </div>
            <div>
              <label for="new-user-role" class="input-label">{{ t('admin.users.form.roleLabel') }}</label>
              <select id="new-user-role" v-model="form.role" class="input">
                <option value="user">{{ t('admin.users.roles.user') }}</option>
                <option value="observer">{{ t('admin.users.roles.observer') }}</option>
                <option value="admin">{{ t('admin.users.roles.admin') }}</option>
              </select>
            </div>
          </div>
          <ObserverGroupSelector v-if="form.role === 'observer'" v-model="form.observer_group_ids" />
          <div class="grid grid-cols-3 gap-3">
            <div>
              <label for="new-user-balance" class="input-label">{{ t('admin.users.columns.balance') }}</label>
              <input id="new-user-balance" v-model="form.balance" type="number" step="any" class="input" />
            </div>
            <div>
              <label for="new-user-concurrency" class="input-label">{{ t('admin.users.columns.concurrency') }}</label>
              <input id="new-user-concurrency" v-model.number="form.concurrency" type="number" class="input" />
            </div>
            <div>
              <label for="new-user-rpm" class="input-label" :title="t('admin.users.form.rpmLimit')">RPM</label>
              <input id="new-user-rpm" v-model.number="form.rpm_limit" type="number" min="0" step="1" class="input"
                :placeholder="t('admin.users.form.rpmLimitPlaceholder')" />
            </div>
          </div>
          <p class="input-hint">{{ t('admin.users.provision.rpmHint') }}</p>
        </section>
        <UserCreateGroups v-if="!auth.isSimpleMode" v-model:subscriptions="subscriptions" v-model:allowed="allowed"
          :groups="availableGroups" :loading="loadingGroups" :failed="groupsFailed" @retry="loadGroups" />
      </fieldset>
    </form>
    <template #footer>
      <div class="flex w-full flex-wrap items-center justify-end gap-3">
        <p class="mr-auto hidden text-xs text-gray-500 sm:block dark:text-dark-300">{{ t('admin.users.provision.copyHint') }}</p>
        <button type="button" :disabled="loading" class="btn btn-secondary" @click="close">{{ t('common.cancel') }}</button>
        <button type="submit" form="create-user-form" :disabled="loading" class="btn btn-primary">
          {{ loading ? t('admin.users.creating') : subscriptions.length ? t('admin.users.provision.createWithPlan') : t('common.create') }}
        </button>
      </div>
    </template>
  </BaseDialog>
  <UserCreatedInfo v-if="created && show" :email="created.email" :password="created.password"
    :groups="selectedGroups" :subscriptions="subscriptions" @close="close" @again="reset" />
  <TotpStepUpDialog :controller="stepUp" />
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { DefaultSubscriptionSetting } from '@/api/admin/settings'
import type { AdminGroup } from '@/types'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { useStepUp, isStepUpBlocked, isStepUpCancelled, stepUpBlockReason } from '@/composables/useStepUp'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import ObserverGroupSelector from './ObserverGroupSelector.vue'
import UserCreateGroups from './UserCreateGroups.vue'
import UserCreatedInfo from './UserCreatedInfo.vue'

const props = defineProps<{ show: boolean; groups?: AdminGroup[] }>()
const emit = defineEmits<{ close: []; success: [] }>()
const { t } = useI18n()
const appStore = useAppStore()
const auth = useAuthStore()
const stepUp = useStepUp()
const initial = () => ({
  email: '', password: '', username: '', notes: '', role: 'user' as 'user' | 'admin' | 'observer',
  observer_group_ids: [] as number[], balance: '', concurrency: 1, rpm_limit: 0
})
const form = reactive(initial())
const subscriptions = ref<DefaultSubscriptionSetting[]>([])
const allowed = ref<number[]>([])
const created = ref<{ email: string; password: string } | null>(null)
const visible = ref(false)
const loading = ref(false)
const availableGroups = ref<AdminGroup[]>([])
const loadingGroups = ref(false)
const groupsFailed = ref(false)
const selectedGroups = computed(() => availableGroups.value.filter(g =>
  allowed.value.includes(g.id) || subscriptions.value.some(s => s.group_id === g.id)
))
let groupRequest: AbortController | undefined

async function loadGroups() {
  const request = new AbortController()
  groupRequest = request
  loadingGroups.value = true
  groupsFailed.value = false
  try {
    const list = await adminAPI.groups.getAll(undefined, request.signal)
    if (!request.signal.aborted) availableGroups.value = list
  } catch {
    if (!request.signal.aborted) groupsFailed.value = true
  } finally {
    if (!request.signal.aborted) loadingGroups.value = false
  }
}

function reset() {
  Object.assign(form, initial())
  created.value = null
  visible.value = false
  subscriptions.value = []
  allowed.value = []
}

function close() {
  if (!loading.value) emit('close')
}

watch(() => props.show, (show, _, onCleanup) => {
  reset()
  availableGroups.value = props.groups ?? []
  groupsFailed.value = false
  loadingGroups.value = false
  if (show && !auth.isSimpleMode && availableGroups.value.length === 0) void loadGroups()
  onCleanup(() => groupRequest?.abort())
}, { immediate: true })

async function submit() {
  if (loading.value || created.value) return
  loading.value = true
  try {
    const { balance, ...rest } = form
    const payload = {
      ...rest,
      ...(String(balance).trim() !== '' && { balance: Number(balance) }),
      ...(allowed.value.length && { allowed_groups: allowed.value }),
      ...(subscriptions.value.length && { subscriptions: subscriptions.value })
    }
    const user = await stepUp.run(() => adminAPI.users.create(payload))
    created.value = { email: user.email, password: payload.password }
    form.password = ''
    emit('success')
  } catch (e: unknown) {
    if (isStepUpCancelled(e)) return
    if (isStepUpBlocked(e)) {
      appStore.showError(stepUpBlockReason(e) === 'STEP_UP_ADMIN_API_KEY_FORBIDDEN'
        ? t('stepUp.adminApiKeyForbidden') : t('stepUp.notEnabled'))
    } else {
      const error = e as { message?: string }
      appStore.showError(error.message || t('admin.users.failedToCreate'))
    }
  } finally {
    loading.value = false
  }
}

function generateRandomPassword() {
  const chars = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghjkmnpqrstuvwxyz23456789!@#$%^&*?'
  form.password = Array.from(crypto.getRandomValues(new Uint8Array(16)), byte => chars[byte % chars.length]).join('')
}
</script>
