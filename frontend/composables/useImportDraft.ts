import type { ImportPreview } from '~/types/radar'

const draftFile = shallowRef<File | null>(null)

export function useImportDraft() {
  const preview = useState<ImportPreview | null>('update-radar-import-preview', () => null)
  const refreshKey = useState<number>('update-radar-import-refresh', () => 0)

  function setDraft(file: File, value: ImportPreview) {
    draftFile.value = file
    preview.value = value
  }

  function clearDraft() {
    draftFile.value = null
    preview.value = null
  }

  function markImported() {
    clearDraft()
    refreshKey.value++
  }

  return { file: draftFile, preview, refreshKey, setDraft, clearDraft, markImported }
}
