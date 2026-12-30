export default defineAppConfig({
  ui: {
    primary: 'teal',
    gray: 'slate',
    notifications: { position: 'top-0 bottom-auto right-0' },
    button: {
      default: { size: 'md', color: 'primary', variant: 'solid' },
      font: 'font-semibold',
      rounded: 'rounded-lg',
      padding: { md: 'px-4 py-2.5' }
    },
    input: {
      rounded: 'rounded-lg',
      padding: { md: 'px-3 py-2.5' },
      color: { white: { outline: 'bg-[var(--surface)] text-[var(--ink)] ring-[var(--line)] focus:ring-[var(--primary)]' } }
    },
    select: {
      rounded: 'rounded-lg',
      padding: { md: 'px-3 py-2.5' },
      color: { white: { outline: 'bg-[var(--surface)] text-[var(--ink)] ring-[var(--line)] focus:ring-[var(--primary)]' } }
    },
    textarea: {
      rounded: 'rounded-lg',
      padding: { md: 'px-3 py-2.5' },
      color: { white: { outline: 'bg-[var(--surface)] text-[var(--ink)] ring-[var(--line)] focus:ring-[var(--primary)]' } }
    },
    alert: { rounded: 'rounded-lg', padding: 'p-4' },
    badge: { rounded: 'rounded-full', font: 'font-semibold' },
    card: { rounded: 'rounded-xl', ring: 'ring-1 ring-[var(--line)]', background: 'bg-[var(--surface)]', body: { padding: 'p-5' } },
    modal: {
      overlay: { background: 'bg-black/50 dark:bg-black/70' },
      base: 'bg-[var(--surface)] text-[var(--ink)]',
      width: 'max-w-3xl'
    },
    slideover: {
      overlay: { background: 'bg-black/50 dark:bg-black/70' },
      base: 'bg-[var(--surface)] text-[var(--ink)] overflow-y-auto'
    },
    notification: {
      background: 'bg-[var(--surface)] text-[var(--ink)]',
      ring: 'ring-1 ring-[var(--line)]',
      title: 'text-[var(--ink)]',
      description: 'text-[var(--muted)]'
    }
  }
})
