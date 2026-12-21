<script setup lang="ts">
import { computed } from 'vue'
import { confidenceLabel, severityLabel, statusLabel } from '~/utils/format'

const props = defineProps<{ kind: 'severity' | 'status' | 'confidence' | 'health' | 'applicability' | 'import'; value: string }>()

const label = computed(() => {
  if (props.kind === 'severity') return severityLabel(props.value)
  if (props.kind === 'status') return statusLabel(props.value)
  if (props.kind === 'confidence') return confidenceLabel(props.value)
  const labels: Record<string, string> = {
    affected: 'Affected',
    not_affected: 'Not affected',
    review: 'Review required',
    unknown: 'Not assessed',
    healthy: 'Healthy',
    failed: 'Failed',
    stale: 'Stale',
    running: 'Running',
    pending: 'Pending',
    disabled: 'Disabled',
    not_configured: 'Not configured',
    imported: 'Imported',
    rejected: 'Rejected',
    delivered: 'Delivered',
    retrying: 'Retrying'
  }
  return labels[props.value] ?? props.value.replaceAll('_', ' ')
})

const tone = computed(() => {
  if (props.kind === 'confidence') {
    return { high: 'done', medium: 'review', low: 'medium', unmatched: 'unknown' }[props.value] ?? 'unknown'
  }
  if (props.kind === 'applicability' && props.value === 'review') return 'review'
  if (props.kind === 'applicability' && props.value === 'unknown') return 'unknown'
  return props.value
})

const icon = computed(() => {
  if (props.kind === 'confidence') {
    if (props.value === 'high') return 'check'
    if (props.value === 'low' || props.value === 'medium') return 'alert'
    if (props.value === 'unmatched') return 'x'
    return 'shield'
  }
  if (['done', 'healthy', 'delivered', 'imported', 'not_affected'].includes(props.value)) return 'check'
  if (['affected', 'critical', 'high', 'failed', 'rejected', 'review'].includes(props.value)) return 'alert'
  if (props.value === 'to_check' || props.value === 'pending') return 'clock'
  if (props.value === 'in_progress' || props.value === 'running' || props.value === 'retrying') return 'refresh'
  if (props.value === 'wont_do') return 'x'
  return 'circle'
})
</script>

<template>
  <span class="badge" :class="`badge-${tone}`" :data-state="value">
    <AppIcon :name="icon" :size="12" :stroke-width="2" />
    <span>{{ label }}</span>
  </span>
</template>
