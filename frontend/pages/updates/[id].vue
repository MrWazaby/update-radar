<script setup lang="ts">
useHead({ title: 'Update evidence · Update Radar' })
const route = useRoute()
const updateId = computed(() => typeof route.params.id === 'string' ? route.params.id : '')
</script>

<template>
  <div class="page-stack">
    <PageHeader title="Update evidence" description="Source evidence, imported applicability, advisory analysis, and your reversible decision history.">
      <template #actions><NuxtLink to="/updates" class="button button-secondary"><AppIcon name="arrow" :size="15" /> Back to all updates</NuxtLink></template>
    </PageHeader>
    <UpdateDetailView v-if="updateId" :update-id="updateId" />
    <ErrorAlert v-else title="Invalid update" message="The update identifier is missing." />
  </div>
</template>
