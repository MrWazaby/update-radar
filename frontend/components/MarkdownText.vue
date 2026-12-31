<script setup lang="ts">
import { renderMarkdown } from '~/utils/markdown'

const props = withDefaults(defineProps<{ text: string; as?: string }>(), { as: 'div' })
const html = computed(() => renderMarkdown(props.text))
</script>

<template>
  <component :is="as" class="markdown-body" v-html="html" />
</template>
