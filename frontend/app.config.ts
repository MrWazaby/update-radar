export default defineAppConfig({
  ui: {
    colors: {
      primary: 'teal',
      neutral: 'slate'
    },
    icons: {
      loading: 'i-heroicons-arrow-path-20-solid'
    },
    button: {
      slots: { base: 'rounded-lg font-semibold' },
      variants: { size: { md: { base: 'px-4 py-2.5' } } },
      defaultVariants: { size: 'md', color: 'primary', variant: 'solid' }
    },
    select: {
      slots: { base: 'rounded-lg', content: 'rounded-lg' },
      defaultVariants: { size: 'md', color: 'primary', variant: 'outline' }
    },
    modal: {
      slots: {
        overlay: 'bg-black/50 dark:bg-black/70',
        content: 'divide-y-0 bg-transparent p-0 shadow-none ring-0'
      }
    },
    slideover: {
      slots: {
        overlay: 'bg-black/50 dark:bg-black/70',
        content: 'divide-y-0 overflow-y-auto shadow-none ring-0'
      }
    },
    toast: {
      slots: {
        root: 'bg-[var(--surface)] text-[var(--ink)] ring-1 ring-[var(--line)]',
        title: 'text-[var(--ink)]',
        description: 'text-[var(--muted)]'
      }
    }
  }
})
