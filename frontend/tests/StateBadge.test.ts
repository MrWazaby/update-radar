import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import StateBadge from '~/components/StateBadge.vue'

const AppIcon = {
  props: ['name'],
  template: '<svg :data-icon="name" aria-hidden="true" />'
}

function badge(kind: 'severity' | 'status' | 'confidence' | 'applicability', value: string) {
  return mount(StateBadge, { props: { kind, value }, global: { stubs: { AppIcon } } })
}

describe('StateBadge', () => {
  it('always pairs deterministic severity with text and an icon', () => {
    const wrapper = badge('severity', 'critical')
    expect(wrapper.text()).toBe('Critical')
    expect(wrapper.classes()).toContain('badge-critical')
    expect(wrapper.find('[data-icon="alert"]').exists()).toBe(true)
  })

  it('does not present high confidence as a severe alert', () => {
    const wrapper = badge('confidence', 'high')
    expect(wrapper.text()).toBe('High confidence')
    expect(wrapper.classes()).toContain('badge-done')
    expect(wrapper.find('[data-icon="check"]').exists()).toBe(true)
  })

  it('treats affected inventory as exposure, not successful completion', () => {
    const wrapper = badge('applicability', 'affected')
    expect(wrapper.text()).toBe('Affected')
    expect(wrapper.classes()).toContain('badge-affected')
    expect(wrapper.classes()).not.toContain('badge-done')
    expect(wrapper.find('[data-icon="alert"]').exists()).toBe(true)
  })
})
