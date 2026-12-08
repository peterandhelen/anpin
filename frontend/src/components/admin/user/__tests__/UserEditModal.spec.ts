import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

import UserEditModal from '../UserEditModal.vue'

const { update, updateUserAttributeValues, showSuccess, showError } = vi.hoisted(() => ({
  update: vi.fn(),
  updateUserAttributeValues: vi.fn(),
  showSuccess: vi.fn(),
  showError: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    users: { update },
    userAttributes: { updateUserAttributeValues }
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showSuccess, showError })
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({ copyToClipboard: vi.fn() })
}))

// useStepUp pulls in the API client, which needs the real i18n instance.
vi.mock('vue-i18n', async (importOriginal) => ({
  ...(await importOriginal<typeof import('vue-i18n')>()),
  useI18n: () => ({
    t: (key: string, params?: Record<string, unknown>) =>
      params ? `${key}:${JSON.stringify(params)}` : key
  })
}))

const mountModal = (concurrency: number) => mount(UserEditModal, {
  props: {
    show: true,
    user: { id: 7, email: 'user@example.test', username: 'user', notes: '', role: 'user', concurrency, rpm_limit: 0 } as never
  },
  global: {
    stubs: {
      BaseDialog: {
        props: ['show', 'title'],
        template: '<div v-if="show"><slot /><slot name="footer" /></div>'
      },
      Select: true,
      Icon: true,
      UserAttributeForm: true,
      TotpStepUpDialog: true
    }
  }
})

describe('UserEditModal concurrency', () => {
  beforeEach(() => {
    update.mockReset()
    updateUserAttributeValues.mockReset()
    showSuccess.mockReset()
    showError.mockReset()
    update.mockResolvedValue({})
  })

  // Regression coverage for issue #5977: the gateway treats concurrency <= 0 as
  // unlimited (AcquireUserSlot) and both the batch limits endpoint and the bulk
  // edit modal accept 0, so this dialog must not be the only place that rejects
  // it — doing so blocked every other edit on such a user.
  it('saves an unlimited (0) concurrency instead of blocking the whole form', async () => {
    const wrapper = mountModal(0)

    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(showError).not.toHaveBeenCalled()
    expect(update).toHaveBeenCalledWith(7, expect.objectContaining({ concurrency: 0 }))
    expect(wrapper.emitted('success')).toBeTruthy()
  })

  it('still rejects a negative concurrency', async () => {
    const wrapper = mountModal(3)

    await wrapper.get('[data-test="concurrency-input"]').setValue('-1')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(showError).toHaveBeenCalledWith('admin.users.concurrencyNonNegative')
    expect(update).not.toHaveBeenCalled()
  })
})

describe('UserEditModal membership toggle', () => {
  const mountWithUser = (overrides: Record<string, unknown> = {}) => mount(UserEditModal, {
    props: {
      show: true,
      user: { id: 7, email: 'user@example.test', username: 'user', notes: '', role: 'user', concurrency: 1, rpm_limit: 0, ...overrides } as never
    },
    global: {
      stubs: {
        BaseDialog: {
          props: ['show', 'title'],
          template: '<div v-if="show"><slot /><slot name="footer" /></div>'
        },
        Select: true,
        Icon: true,
        UserAttributeForm: true,
        TotpStepUpDialog: true
      }
    }
  })

  beforeEach(() => {
    update.mockReset()
    updateUserAttributeValues.mockReset()
    showSuccess.mockReset()
    showError.mockReset()
    update.mockResolvedValue({})
  })

  it('defaults to enabled when membership_exempt is missing and submits membership_exempt: false', async () => {
    const wrapper = mountWithUser()

    expect(wrapper.get('[data-test="membership-toggle"]').attributes('aria-checked')).toBe('true')
    expect(wrapper.text()).toContain('admin.users.form.membershipEnabledHint')

    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(update).toHaveBeenCalledWith(7, expect.objectContaining({ membership_exempt: false }))
  })

  it('reflects an exempt user as disabled', () => {
    const wrapper = mountWithUser({ membership_exempt: true })

    expect(wrapper.get('[data-test="membership-toggle"]').attributes('aria-checked')).toBe('false')
  })

  it('submits membership_exempt: true after switching membership off', async () => {
    const wrapper = mountWithUser({ membership_exempt: false })

    await wrapper.get('[data-test="membership-toggle"]').trigger('click')
    expect(wrapper.get('[data-test="membership-toggle"]').attributes('aria-checked')).toBe('false')

    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(showError).not.toHaveBeenCalled()
    expect(update).toHaveBeenCalledWith(7, expect.objectContaining({ membership_exempt: true }))
    expect(wrapper.emitted('success')).toBeTruthy()
  })

  it('shows the current tier and total recharged read-only when provided', () => {
    const wrapper = mountWithUser({ membership_tier_name: '', total_recharged: 12.5 })

    const info = wrapper.get('[data-test="membership-info"]').text()
    expect(info).toContain('admin.users.membershipNormalTier')
    expect(info).toContain('¥12.50')
  })
})
