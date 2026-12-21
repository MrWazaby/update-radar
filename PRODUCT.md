# Update Radar product contract

## Product

Update Radar is a multi-user maintenance console for software subscriptions and manually imported Linux package snapshots. It collects release and security evidence, preserves deterministic severity, and leaves every remediation decision with the signed-in user.

## Audience and scene

A maintainer triages updates during a desktop work session and checks the same queue on a phone between maintenance windows. Light and dark themes support bright offices and low-light operations rooms.

## Primary task

Decide what happens to each detected update: To check, In progress, Done, or Won't do. Evidence and source freshness stay beside that decision.

## Privacy boundary

The Bash inventory script and Update Radar never communicate. A user moves a JSON report manually. Imported hosts are snapshots, never enrolled agents or live telemetry. The application never installs updates or executes remediation.

## Advisory boundary

Mistral returns advisory urgency only. Deterministic severity, applicability, and workflow state never change from model output without human review.

## Surface brief

- Mode: Operate.
- Routes: login, triage queue, update index and detail, products, hosts, notification settings, integration settings.
- Proof: real source records, import previews, decision history, redacted delivery logs, and source health from the API.
- Constraints: dense scanning, labeled states, keyboard operation, 44px touch targets, stacked mobile records, no runtime CDN requests.

## Direction contract

THESIS: The queue is the product. Evidence and ownership lead; charts and decorative metrics stay out.

OWN-WORLD: Deep ink navigation, mineral canvas, white raised work surfaces, one teal action color, semantic severity and workflow tokens, 8/12px radii, IBM Plex Sans and IBM Plex Mono.

STORY: A maintainer sees what changed, checks exposure and source freshness, opens evidence, records a reversible decision, and manually imports a snapshot only after match review.

FIRST VIEWPORT: A persistent sidebar and compact header frame a page heading and action row. The update queue fills the working area; source health and the manual import band sit directly beneath it.

FORM: seed: none (pinned). The supplied Update Radar Design Board pins the world and first-surface experience: "A maintenance console built for decisions" and "The queue is the home screen."

FINISH: "unreviewed and undocumented is unfinished; this build ends with the finish review, the verdict, DESIGN.md, and every shipping raster carrying its provenance"
