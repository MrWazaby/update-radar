<script setup lang="ts">
defineProps<{ title?: string; message: string; retryLabel?: string }>()
defineEmits<{ retry: [] }>()
</script>

<template>
  <div class="notice notice-error" role="alert">
    <AppIcon name="alert" :size="17" />
    <div class="stack-sm" style="flex: 1">
      <p><strong>{{ title ?? 'Something went wrong' }}</strong></p>
      <p>{{ message }}</p>
      <button v-if="retryLabel" type="button" class="text-button error-text" @click="$emit('retry')">{{ retryLabel }}</button>
    </div>
  </div>
</template>
