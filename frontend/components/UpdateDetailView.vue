<script setup lang="ts">
import type { Assessment, UpdateDetailResponse, UpdateStatus } from '~/types/radar'
import { apiFetch, ApiError } from '~/composables/useApi'
import { formatDate, statusLabel, statusOptions } from '~/utils/format'

interface AIReference {
  title: string
  url: string
  source?: string
}

interface AIQuestion {
  id: string
  question: string
  answer: string
  model: string
  timestamp: string
  internet_search: boolean
  references: AIReference[]
}

interface AIPreferences {
  ai_provider: string
  server_provider_configured: boolean
}

const props = withDefaults(defineProps<{ updateId: string; inSlideover?: boolean }>(), { inSlideover: false })
const emit = defineEmits<{ changed: []; close: [] }>()
const toast = useToast()

const loading = ref(true)
const loadError = ref('')
const detail = ref<UpdateDetailResponse | null>(null)
const activeTab = ref<'evidence' | 'history'>('evidence')
const decisionStatus = ref<UpdateStatus>('to_check')
const note = ref('')
const decisionError = ref('')
const saving = ref(false)
const bumping = ref(false)
const analysisLoading = ref(false)
const analysisError = ref('')
const questionText = ref('')
const questionLoading = ref(false)
const questionError = ref('')
const questions = ref<AIQuestion[]>([])
const questionsLoaded = ref(false)
const searchInternet = ref(false)
const aiPreferences = ref<AIPreferences | null>(null)
const canSearchInternet = computed(() => {
  const preferences = aiPreferences.value
  if (!preferences?.server_provider_configured) return false
  return (preferences.ai_provider || 'mistral') === 'mistral'
})

const statusDescriptions: Record<UpdateStatus, string> = {
  to_check: 'Needs review',
  in_progress: 'Being worked on',
  done: 'Completed',
  wont_do: 'Accepted risk (note required)'
}

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    detail.value = await apiFetch<UpdateDetailResponse>(`/api/v1/updates/${props.updateId}`)
    decisionStatus.value = detail.value.update.status
    note.value = detail.value.update.note
  } catch (cause) {
    loadError.value = cause instanceof ApiError ? cause.message : 'The update could not be loaded.'
  } finally {
    loading.value = false
  }
}

async function saveDecision() {
  if (saving.value) return
  decisionError.value = ''
  if (decisionStatus.value === 'wont_do' && !note.value.trim()) {
    decisionError.value = 'Add a reason before accepting the risk.'
    return
  }
  if (note.value.length > 2000) {
    decisionError.value = 'The decision note must not exceed 2000 characters.'
    return
  }
  saving.value = true
  try {
    await apiFetch(`/api/v1/updates/${props.updateId}/state`, {
      method: 'PATCH',
      body: { status: decisionStatus.value, note: note.value.trim() }
    })
    toast.add({ title: 'Decision saved', description: `Marked as ${statusLabel(decisionStatus.value)}.`, color: 'success' })
    await load()
    emit('changed')
  } catch (cause) {
    decisionError.value = cause instanceof ApiError ? cause.message : 'The decision could not be saved.'
  } finally {
    saving.value = false
  }
}

async function bumpVersion() {
  if (bumping.value || !detail.value) return
  const target = detail.value.update.target_version.trim()
  if (!target) return
  bumping.value = true
  decisionError.value = ''
  try {
    await apiFetch(`/api/v1/products/${detail.value.update.product.id}/bump`, {
      method: 'POST',
      body: { version: target }
    })
    toast.add({ title: `Bumped to ${target}`, description: 'All older updates were resolved. Current version updated.', color: 'success' })
    await load()
    emit('changed')
  } catch (cause) {
    decisionError.value = cause instanceof ApiError ? cause.message : 'The version bump could not be saved.'
  } finally {
    bumping.value = false
  }
}

async function runAnalysis() {
  if (analysisLoading.value) return
  analysisLoading.value = true
  analysisError.value = ''
  try {
    const result = await apiFetch<{ assessment: Assessment; cached: boolean }>(`/api/v1/updates/${props.updateId}/analysis`, { method: 'POST', body: {} })
    if (detail.value) detail.value.assessment = result.assessment
    toast.add({ title: result.cached ? 'Loaded cached analysis' : 'Analysis complete', description: 'Advisory only — no severity or status was changed.', color: 'success' })
  } catch (cause) {
    analysisError.value = cause instanceof ApiError ? cause.message : 'AI analysis is unavailable right now. The evidence on this page is still available.'
  } finally {
    analysisLoading.value = false
  }
}

async function loadQuestions() {
  if (questionsLoaded.value) return
  try {
    const result = await apiFetch<{ questions: AIQuestion[] }>(`/api/v1/updates/${props.updateId}/questions`)
    questions.value = result.questions
    questionsLoaded.value = true
  } catch {
    questions.value = []
    questionsLoaded.value = true
  }
}

async function loadAIPreferences() {
  try {
    aiPreferences.value = await apiFetch<AIPreferences>('/api/v1/preferences')
  } catch {
    aiPreferences.value = null
  }
}

function loadQuestionOptions() {
  loadQuestions()
  loadAIPreferences()
}

async function askQuestion() {
  if (questionLoading.value) return
  const question = questionText.value.trim()
  if (!question) return
  questionLoading.value = true
  questionError.value = ''
  try {
    const result = await apiFetch<AIQuestion>(`/api/v1/updates/${props.updateId}/questions`, {
      method: 'POST',
      body: { question, search_internet: searchInternet.value }
    })
    questions.value.push(result)
    questionText.value = ''
    searchInternet.value = false
    questionsLoaded.value = true
  } catch (cause) {
    questionError.value = cause instanceof ApiError ? cause.message : 'The AI assistant is unavailable right now. The evidence on this page is still available.'
  } finally {
    questionLoading.value = false
  }
}

onMounted(loadAIPreferences)

watch(() => props.updateId, () => {
  questions.value = []
  questionsLoaded.value = false
  questionText.value = ''
  questionError.value = ''
  searchInternet.value = false
  load()
}, { immediate: true })
</script>

<template>
  <div>
    <LoadingRows v-if="loading" :rows="5" label="Loading update evidence" />
    <ErrorAlert v-else-if="loadError" title="Update unavailable" :message="loadError" retry-label="Try loading again" @retry="load" />
    <article v-else-if="detail" class="panel view-enter">
      <header class="detail-header">
        <div>
          <button v-if="inSlideover" type="button" class="icon-button" style="float: right; margin-left: 12px" aria-label="Close detail" @click="emit('close')"><AppIcon name="x" :size="18" /></button>
          <h2>{{ detail.update.product.name }}</h2>
          <p>{{ detail.update.title }}</p>
          <p class="mono">{{ detail.update.previous_version || 'Not recorded' }} → {{ detail.update.target_version || 'Review required' }}</p>
        </div>
        <div class="detail-badges">
          <StateBadge kind="severity" :value="detail.update.severity" />
          <StateBadge kind="status" :value="detail.update.status" />
          <span class="badge badge-neutral">{{ detail.update.kind }}</span>
        </div>
      </header>
      <div class="detail-grid">
        <div class="evidence-column">
          <div class="tabs" role="tablist" aria-label="Update information">
            <button type="button" role="tab" class="tab" :class="{ active: activeTab === 'evidence' }" :aria-selected="activeTab === 'evidence'" @click="activeTab = 'evidence'">Evidence</button>
            <button type="button" role="tab" class="tab" :class="{ active: activeTab === 'history' }" :aria-selected="activeTab === 'history'" @click="activeTab = 'history'">History ({{ detail.history.length }})</button>
          </div>
          <div v-if="activeTab === 'evidence'">
            <section v-if="detail.release" class="evidence-block">
              <div class="evidence-head">
                <span class="evidence-icon"><AppIcon name="products" :size="18" /></span>
                <div>
                  <h3>Release evidence</h3>
                  <p>{{ detail.release.source }} / {{ detail.release.tag }} / published {{ formatDate(detail.release.published) }}</p>
                </div>
              </div>
              <div class="evidence-body">
                <p><strong>Target version {{ detail.release.normalized_version }}</strong></p>
                <div class="inline" style="margin-bottom: 10px">
                  <span v-if="detail.release.prerelease" class="badge badge-medium">Prerelease</span>
                  <span v-if="detail.release.draft" class="badge badge-neutral">Draft</span>
                </div>
                <pre v-if="detail.release.notes" class="release-notes">{{ detail.release.notes }}</pre>
                <p v-else>No release notes were supplied by the source.</p>
                <p v-if="detail.release.url"><a :href="detail.release.url" target="_blank" rel="noopener noreferrer nofollow">Open source release <AppIcon name="external" :size="12" /></a></p>
                <p class="mono">Payload SHA-256: {{ detail.release.payload_hash }}</p>
              </div>
            </section>
            <section v-for="vulnerability in detail.vulnerabilities" :key="vulnerability.id" class="evidence-block">
              <div class="evidence-head">
                <span class="evidence-icon"><AppIcon name="shield" :size="18" /></span>
                <div>
                  <h3 class="mono">{{ vulnerability.cve_id }}</h3>
                  <p>{{ vulnerability.source }} / {{ vulnerability.confidence || 'high' }} confidence / modified {{ formatDate(vulnerability.modified) }}</p>
                </div>
              </div>
              <div class="evidence-body">
                <div class="inline" style="margin-bottom: 10px">
                  <StateBadge kind="severity" :value="vulnerability.severity" />
                  <StateBadge kind="confidence" :value="vulnerability.confidence || 'high'" />
                </div>
                <p>{{ vulnerability.summary || 'No summary was supplied by the source.' }}</p>
                <p v-if="vulnerability.cvss_score"><strong>CVSS {{ vulnerability.cvss_version }}: {{ vulnerability.cvss_score }}</strong><br><span class="mono">{{ vulnerability.cvss_vector }}</span></p>
                <p v-if="vulnerability.affected_range"><strong>Affected range:</strong> <span class="mono">{{ vulnerability.affected_range }}</span></p>
                <p v-if="vulnerability.fixed_version"><strong>Fixed version:</strong> <span class="mono">{{ vulnerability.fixed_version }}</span></p>
                <div v-if="vulnerability.confidence === 'low'" class="notice notice-warning"><AppIcon name="alert" :size="16" /><p>Keyword-only match. This is not confirmed applicability.</p></div>
                <ul v-if="vulnerability.references?.length" class="stack-sm" style="padding-left: 18px">
                  <li v-for="reference in vulnerability.references.slice(0, 5)" :key="reference"><a :href="reference" target="_blank" rel="noopener noreferrer nofollow" class="mono break-anywhere">{{ reference }}</a></li>
                </ul>
              </div>
            </section>
            <section v-for="finding in detail.debian" :key="finding.id" class="evidence-block">
              <div class="evidence-head">
                <span class="evidence-icon"><AppIcon name="shield" :size="18" /></span>
                <div>
                  <h3 class="mono">{{ finding.finding_id }}</h3>
                  <p>Debian Security Tracker / {{ finding.release }} / {{ finding.status }} / {{ formatDate(finding.source_time) }}</p>
                </div>
              </div>
              <div class="evidence-body">
                <div class="inline" style="margin-bottom: 10px">
                  <span class="badge badge-neutral">Debian urgency: {{ finding.urgency || 'not supplied' }}</span>
                  <span class="badge badge-neutral">{{ finding.status }}</span>
                </div>
                <p>{{ finding.description }}</p>
                <p><strong>Fixed version:</strong> <span class="mono">{{ finding.fixed_version || 'Not supplied' }}</span></p>
                <div v-if="finding.fixed_version_zero" class="notice notice-warning"><AppIcon name="alert" :size="16" /><p><span class="mono">fixed_version: "0"</span> means no fixed version is recorded. Repository package versions are not treated as fixes.</p></div>
                <div v-if="finding.repositories && Object.keys(finding.repositories).length">
                  <p><strong>Repository package versions (not fixed versions)</strong></p>
                  <div v-for="(version, repository) in finding.repositories" :key="repository" class="spread mono" style="padding: 5px 0; border-bottom: 1px solid var(--line)">
                    <span>{{ repository }}</span><span>{{ version }}</span>
                  </div>
                </div>
                <p><a :href="finding.tracker_url" target="_blank" rel="noopener noreferrer nofollow">Open Debian tracker finding <AppIcon name="external" :size="12" /></a></p>
                <p class="mono">Payload SHA-256: {{ finding.payload_hash }}</p>
              </div>
            </section>
            <section v-if="detail.update.inventory.length" class="evidence-block">
              <div class="evidence-head">
                <span class="evidence-icon"><AppIcon name="host" :size="18" /></span>
                <div><h3>Imported inventory applicability</h3><p>Manual server snapshots / report and import times / no live host status</p></div>
              </div>
              <div class="evidence-body stack">
                <div v-for="impact in detail.update.inventory" :key="`${impact.host_id}-${impact.installed_version}`" class="impact-record">
                  <div class="spread"><strong>{{ impact.display_name }}</strong><StateBadge kind="applicability" :value="impact.applicability_status" /></div>
                  <p class="mono">Installed {{ impact.installed_version }} / {{ impact.confidence }} match</p>
                  <p>{{ impact.applicability_note }}</p>
                  <p class="mono">Report {{ formatDate(impact.report_generated) }}<br>Imported {{ formatDate(impact.last_import) }}</p>
                </div>
              </div>
            </section>
            <section class="evidence-block ai-block">
              <div class="evidence-head">
                <span class="evidence-icon"><AppIcon name="code" :size="18" /></span>
                <div><h3>AI analysis</h3><p>Advisory only — does not change severity or status</p></div>
              </div>
              <div class="evidence-body">
                <template v-if="detail.assessment">
                  <div class="inline" style="margin-bottom: 10px">
                    <span class="badge badge-ai">Urgency {{ detail.assessment.urgency }}</span>
                    <span class="badge badge-ai">Confidence {{ detail.assessment.confidence }}</span>
                  </div>
                  <MarkdownText :text="detail.assessment.rationale" />
                  <p><strong>Recommended action:</strong></p>
                  <MarkdownText :text="detail.assessment.recommended_action" />
                  <p v-if="detail.assessment.evidence_refs?.length" class="mono">Evidence: {{ detail.assessment.evidence_refs.join(', ') }}</p>
                  <p class="mono">{{ detail.assessment.model }} / {{ detail.assessment.prompt_version }} / {{ formatDate(detail.assessment.timestamp) }}</p>
                </template>
                <template v-else>
                  <p><strong>No analysis yet.</strong></p>
                  <p>Run an AI assessment to get an advisory summary of this update. Only minimal product, version, and security evidence is sent.</p>
                  <UButton type="button" color="primary" variant="soft" class="ai-action" :loading="analysisLoading" :disabled="analysisLoading" @click="runAnalysis">{{ analysisLoading ? 'Analyzing…' : 'Run AI analysis' }}</UButton>
                </template>
                <div v-if="analysisError" class="notice notice-warning" role="alert"><AppIcon name="alert" :size="16" /><p>{{ analysisError }}</p></div>
                <p class="advisory-note">AI output is advisory only. It cannot change severity, applicability, or workflow status.</p>
              </div>
            </section>
            <section v-if="detail.assessment" class="evidence-block ai-block">
              <div class="evidence-head">
                <span class="evidence-icon"><AppIcon name="code" :size="18" /></span>
                <div><h3>Ask about this update</h3><p>Follow-up questions answered from the evidence on this page</p></div>
              </div>
              <div class="evidence-body">
                <div v-if="questions.length" class="stack-sm" style="margin-bottom:14px">
                  <div v-for="item in questions" :key="item.id" class="ai-qa-item">
                    <p class="ai-qa-question"><strong>Q:</strong> {{ item.question }}</p>
                    <MarkdownText :text="item.answer" class="ai-qa-answer" />
                    <div v-if="item.references?.length" class="ai-sources">
                      <strong>Web sources</strong>
                      <ul class="ai-source-list">
                        <li v-for="reference in item.references" :key="reference.url"><a :href="reference.url" target="_blank" rel="noopener noreferrer nofollow">{{ reference.title || reference.url }}</a><span v-if="reference.source" class="muted"> · {{ reference.source }}</span></li>
                      </ul>
                    </div>
                    <p class="mono" style="font-size:11px;margin-top:4px">{{ item.model }} / {{ formatDate(item.timestamp) }} <span v-if="item.internet_search" class="badge badge-ai">Internet search enabled</span></p>
                  </div>
                </div>
                <label v-if="canSearchInternet" class="check-row" :class="{ selected: searchInternet }" for="ai-search-internet" style="margin-bottom:12px">
                  <input id="ai-search-internet" v-model="searchInternet" type="checkbox" :disabled="questionLoading">
                  <span>Ask AI to search the internet<small>Allow Mistral to send search queries with your question and update context. Web citations appear when returned.</small></span>
                </label>
                <form class="inline" style="align-items:flex-start" @submit.prevent="askQuestion">
                  <div class="field" style="flex:1;margin:0">
                    <label for="ai-question" class="sr-only">Ask a question about this update</label>
                    <textarea id="ai-question" v-model="questionText" maxlength="2000" placeholder="e.g. Does this CVE affect Debian bookworm?" rows="2" style="min-height:60px" @focus="loadQuestionOptions" />
                  </div>
                  <UButton type="submit" color="primary" variant="soft" class="ai-action" :loading="questionLoading" :disabled="questionLoading || !questionText.trim()" style="margin-top:2px">{{ questionLoading ? 'Asking…' : 'Ask' }}</UButton>
                </form>
                <div v-if="questionError" class="notice notice-warning" role="alert" style="margin-top:10px"><AppIcon name="alert" :size="16" /><p>{{ questionError }}</p></div>
                <p class="advisory-note">Answers use the evidence on this page and, only when you opt in, internet sources. They cannot change severity, applicability, or workflow status.</p>
              </div>
            </section>
          </div>
          <div v-else>
            <EmptyState v-if="!detail.history.length" title="No decision history" description="Status transitions and notes will appear here after your first decision." icon="history" />
            <ol v-else class="history-list">
              <li v-for="item in detail.history" :key="item.id" class="history-item">
                <time :datetime="item.timestamp">{{ formatDate(item.timestamp) }}</time>
                <div>
                  <p><strong>{{ item.previous_status ? statusLabel(item.previous_status) : 'Detected' }} → {{ statusLabel(item.new_status) }}</strong></p>
                  <small>{{ item.note || 'No note attached' }}</small>
                </div>
              </li>
            </ol>
          </div>
        </div>
        <aside class="decision-panel" aria-labelledby="decision-title">
          <h2 id="decision-title">Your decision</h2>
          <p>Your call, always reversible. Update Radar never applies changes automatically.</p>
          <div role="radiogroup" aria-label="Update status">
            <label v-for="option in statusOptions" :key="option.value" class="radio-row" :class="{ selected: decisionStatus === option.value }">
              <input v-model="decisionStatus" type="radio" name="decision-status" :value="option.value">
              <span>{{ option.label }}<small>{{ statusDescriptions[option.value] }}</small></span>
            </label>
          </div>
          <div class="field" style="margin-top: 16px">
            <label for="decision-note">Decision note <span v-if="decisionStatus === 'wont_do'" class="error-text">(required)</span></label>
            <textarea id="decision-note" v-model="note" maxlength="2000" placeholder="Evidence, ownership, or reason" :aria-invalid="decisionStatus === 'wont_do' && !note.trim() ? 'true' : undefined" />
            <p class="field-hint">Required for Won't do. Notes are kept in the history.</p>
          </div>
          <p v-if="decisionError" class="field-error" role="alert">{{ decisionError }}</p>
          <UButton v-if="detail.update.kind === 'release' && detail.update.target_version" type="button" block color="primary" variant="soft" :loading="bumping" :disabled="bumping || saving" style="margin-bottom: 10px" @click="bumpVersion">{{ bumping ? 'Bumping…' : `Done — bumped to ${detail.update.target_version}` }}</UButton>
          <UButton type="button" block :loading="saving" :disabled="saving || bumping" @click="saveDecision">{{ saving ? 'Saving…' : 'Save decision' }}</UButton>
          <p v-if="detail.update.kind === 'release' && detail.update.target_version" class="field-hint" style="margin-top: 8px">Bumping marks this and all older versions as done, and sets your current version to {{ detail.update.target_version }}.</p>
          <p class="field-hint" style="margin-top: 14px">Last transition: {{ formatDate(detail.update.status_updated) }}</p>
          <NuxtLink v-if="inSlideover" :to="`/updates/${detail.update.id}`" class="button button-secondary button-full" style="margin-top: 12px">Open full detail</NuxtLink>
        </aside>
      </div>
    </article>
  </div>
</template>
