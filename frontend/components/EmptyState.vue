<script setup lang="ts">
withDefaults(defineProps<{ title: string; description: string; icon?: string }>(), { icon: 'radar' })
</script>

<template>
  <section class="empty-state">
    <span class="empty-state-icon"><AppIcon :name="icon" :size="22" /></span>
    <h2>{{ title }}</h2>
    <p>{{ description }}</p>
    <slot />
  </section>
</template>
