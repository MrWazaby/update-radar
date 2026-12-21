# Update Radar design system

## Visual authority

The companion Update Radar Design Board is the source of truth. This document records its implementation tokens and responsive behavior.

## Themes

Light mode uses canvas #F4F6F5, surface #FFFFFF, secondary surface #EAF0ED, ink #17211F, muted text #56645F, lines #D5DEDA, and action teal #0F766E. Dark mode uses canvas #101614, surface #17211F, secondary surface #1D2926, ink #ECF3F0, muted text #A7B5AF, lines #2C3A36, and action teal #5EEAD4. The sidebar is deep ink in both themes.

## Semantic roles

Critical, high, medium, and low severity have independent foreground and background tokens. To check, In progress, Done, and Won't do use a separate workflow vocabulary. Every state includes a text label; color is never the only carrier. Mistral assessment uses its own advisory treatment and never borrows deterministic severity styling.

## Typography

IBM Plex Sans carries interface text. IBM Plex Mono carries versions, CVE identifiers, commands, hashes, and measurements. Font files are bundled locally through pinned Fontsource packages. The type scale is fixed rather than fluid: 27px page titles, 20px detail titles, 16px panel titles, 15px body copy, 13px supporting copy, and 12px dense data labels.

## Layout

A 220px persistent sidebar and 64px header frame wide screens. The sidebar collapses to icons at intermediate widths and becomes an accessible drawer below 768px. Main content has equal inline edges and a 4px spacing base. Dense tables become stacked records below 720px without removing actions or evidence.

## Components

Buttons, inputs, selects, badges, alerts, tables, tabs, and slideovers share one radius and focus system. Controls have default, hover, active, focus, disabled, loading, and error states. Touch targets are at least 44px. Focus uses a visible 3px teal outline with 2px offset.

## Motion

Motion is limited to 150–250ms detail transitions and decision feedback. Content remains visible by default. Reduced-motion preferences remove transforms and animation without hiding content.

## Content voice

Use direct operations language. Name the record and the action. Errors state the problem and recovery. Empty states explain the next useful step. Do not invent customer proof, live host status, successful delivery, or analysis availability.

## Review status

Reviewed on 2026-12-21 against the restored companion Update Radar Design Board and the Operate craft floor.

- The actual embedded binary was exercised in Chromium 141 with real registration/login and clearly synthetic source, host, and delivery fixtures.
- Captures covered 1440, 1024, 820, 768, 390, and 320 pixel widths, light and dark themes, mobile slideover, login, and both mobile settings forms.
- Axe reported zero WCAG A/AA violations on all scanned routes, including the mobile custom-product and notification-channel forms.
- DOM measurements found no document or element overflow after the final fixes. No external requests, CSP errors, page errors, or unnamed controls remained. The only console error was the intentional mocked Mistral 503.
- The skip link was first in tab order, visible at the top of the viewport, and had a 3px focus outline. Long hashes and URLs wrap without losing evidence.
- Review captures were temporary artifacts and are not shipped. No capture contains real customer data or a claim of live host telemetry, successful delivery, or available analysis.

The installed `impeccable` launcher and `design-taste-frontend` checker scripts were unavailable, so the official automated gate did not run and is not claimed as `GATE: PASS`. The design-board comparison, Operate craft-floor review, responsive captures, DOM measurements, network audit, keyboard check, and axe scans provide the recorded substitute evidence.
