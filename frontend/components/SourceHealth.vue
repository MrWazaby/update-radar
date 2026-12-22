<script setup lang="ts">
import type { SourceHealth } from '~/types/radar'
import { relativeTime, sourceLabel } from '~/utils/format'

withDefaults(defineProps<{ sources: SourceHealth[]; showDigest?: boolean }>(), { showDigest: false })
</script>

<template>
  <section v-if="sources.length" class="source-strip" aria-label="Source health">
    <div v-for="source in sources.filter(item => showDigest || item.name !== 'digest')" :key="source.name" class="source-item">
      <span class="source-dot" :class="source.state" aria-hidden="true" />
      <div>
        <strong>{{ sourceLabel(source.name) }}</strong>
        <small>{{ source.state.replaceAll('_', ' ') }} / {{ relativeTime(source.last_success || source.last_attempt) }}</small>
        <small v-if="source.error" class="error-text">{{ source.error }}</small>
        <small v-else-if="source.next_run">Next {{ relativeTime(source.next_run) }}</small>
      </div>
    </div>
  </section>
</template>
