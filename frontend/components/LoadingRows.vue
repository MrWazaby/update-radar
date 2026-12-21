<script setup lang="ts">
withDefaults(defineProps<{ rows?: number; label?: string }>(), { rows: 4, label: 'Loading records' })
</script>

<template>
  <div class="panel" role="status" :aria-label="label">
    <span class="sr-only">{{ label }}</span>
    <div v-for="row in rows" :key="row" class="stack-sm" :class="{ 'mt-4': row > 1 }" aria-hidden="true">
      <USkeleton class="h-4 w-1/3" />
      <USkeleton class="h-3 w-full" />
      <USkeleton class="h-3 w-2/3" />
    </div>
  </div>
</template>
