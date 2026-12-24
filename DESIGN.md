---
version: alpha
name: Signalbox
description: A calm control room for one MCP gateway, where every colored lamp reports an observed state.
colors:
  primary: "#1F63E6"
  primary-press: "#1A54C4"
  on-primary: "#FFFFFF"
  selection-blue: "#2F74F5"
  clear-green: "#2FA35A"
  caution-amber: "#E59A0B"
  stop-red: "#E0453A"
  stop-red-deep: "#C8372D"
  stop-red-press: "#AE2E25"
  light:
    canvas: "#F5F6F8"
    panel: "#FFFFFF"
    glass: "rgba(255, 255, 255, 0.9)"
    inset-fill: "#F3F5F8"
    pressed-fill: "#EBEEF2"
    ink-1: "#1D1F23"
    ink-2: "#4B5059"
    ink-3: "#666C75"
    ink-4: "#A9AEB6"
    hairline: "rgba(17, 24, 39, 0.08)"
    hairline-strong: "rgba(17, 24, 39, 0.14)"
    hairline-hover: "rgba(17, 24, 39, 0.22)"
    selection-blue-soft: "rgba(47, 116, 245, 0.10)"
    selection-blue-ring: "rgba(47, 116, 245, 0.35)"
    selection-blue-text: "#1F63E6"
    clear-green-soft: "rgba(47, 163, 90, 0.10)"
    clear-green-text: "#23743F"
    caution-amber-soft: "rgba(229, 154, 11, 0.12)"
    caution-amber-text: "#8A5A00"
    stop-red-soft: "rgba(224, 69, 58, 0.10)"
    stop-red-text: "#C0362C"
    series-gray: "#8E939A"
    ansi-magenta: "#8A3FD1"
  dark:
    canvas: "#141518"
    panel: "#1C1E22"
    glass: "rgba(28, 30, 34, 0.9)"
    inset-fill: "#25282D"
    pressed-fill: "#2D3137"
    ink-1: "#ECEDEF"
    ink-2: "#B9BDC4"
    ink-3: "#959BA4"
    ink-4: "#5E646D"
    hairline: "rgba(255, 255, 255, 0.08)"
    hairline-strong: "rgba(255, 255, 255, 0.14)"
    hairline-hover: "rgba(255, 255, 255, 0.24)"
    selection-blue-soft: "rgba(47, 116, 245, 0.20)"
    selection-blue-ring: "rgba(47, 116, 245, 0.50)"
    selection-blue-text: "#6E9EF8"
    clear-green-soft: "rgba(47, 163, 90, 0.16)"
    clear-green-text: "#4CC47A"
    caution-amber-soft: "rgba(229, 154, 11, 0.16)"
    caution-amber-text: "#F0B44C"
    stop-red-soft: "rgba(224, 69, 58, 0.16)"
    stop-red-text: "#F07167"
    series-gray: "#7D838C"
    ansi-magenta: "#B78BF0"
typography:
  headline:
    fontFamily: '-apple-system, BlinkMacSystemFont, "SF Pro Text", "Inter Variable", "Segoe UI", system-ui, sans-serif'
    fontSize: 20px
    fontWeight: 600
    lineHeight: 26px
  metric:
    fontFamily: '-apple-system, BlinkMacSystemFont, "SF Pro Text", "Inter Variable", "Segoe UI", system-ui, sans-serif'
    fontSize: 20px
    fontWeight: 600
    lineHeight: 26px
    fontFeature: '"tnum"'
  title:
    fontFamily: '-apple-system, BlinkMacSystemFont, "SF Pro Text", "Inter Variable", "Segoe UI", system-ui, sans-serif'
    fontSize: 15px
    fontWeight: 600
    lineHeight: 20px
  body:
    fontFamily: '-apple-system, BlinkMacSystemFont, "SF Pro Text", "Inter Variable", "Segoe UI", system-ui, sans-serif'
    fontSize: 13px
    fontWeight: 400
    lineHeight: 1.45
  button:
    fontFamily: '-apple-system, BlinkMacSystemFont, "SF Pro Text", "Inter Variable", "Segoe UI", system-ui, sans-serif'
    fontSize: 13px
    fontWeight: 500
    lineHeight: 1
  label:
    fontFamily: '-apple-system, BlinkMacSystemFont, "SF Pro Text", "Inter Variable", "Segoe UI", system-ui, sans-serif'
    fontSize: 12px
    fontWeight: 400
    lineHeight: 16px
  label-strong:
    fontFamily: '-apple-system, BlinkMacSystemFont, "SF Pro Text", "Inter Variable", "Segoe UI", system-ui, sans-serif'
    fontSize: 12px
    fontWeight: 500
    lineHeight: 16px
  caption:
    fontFamily: '-apple-system, BlinkMacSystemFont, "SF Pro Text", "Inter Variable", "Segoe UI", system-ui, sans-serif'
    fontSize: 11px
    fontWeight: 500
    lineHeight: 16px
  mono:
    fontFamily: '"SF Mono", "JetBrains Mono Variable", ui-monospace, Menlo, monospace'
    fontSize: 12px
    fontWeight: 400
    lineHeight: 16px
  code:
    fontFamily: '"SF Mono", "JetBrains Mono Variable", ui-monospace, Menlo, monospace'
    fontSize: 12px
    fontWeight: 400
    lineHeight: 1.6
rounded:
  xs: 6px
  sm: 8px
  md: 12px
  lg: 16px
  pill: 999px
spacing:
  s-1: 4px
  s-2: 8px
  s-3: 12px
  s-4: 16px
  s-6: 24px
  control: 32px
  control-small: 28px
  row: 36px
  row-two-line: 48px
  settings-row: 44px
  header: 52px
  sidebar: 224px
  rail: 56px
  page-max: 1440px
  page-gutter: 24px
  page-gutter-phone: 16px
motion:
  state-change:
    duration: 150ms
    delay: 0ms
    timingFunction: cubic-bezier(0.2, 0.8, 0.2, 1)
  surface-enter:
    duration: 150ms
    delay: 0ms
    timingFunction: cubic-bezier(0.2, 0.8, 0.2, 1)
  sheet-enter:
    duration: 200ms
    delay: 0ms
    timingFunction: cubic-bezier(0.2, 0.8, 0.2, 1)
  fold:
    duration: 180ms
    delay: 0ms
    timingFunction: ease-in-out
  row-highlight:
    duration: 1000ms
    delay: 0ms
    timingFunction: ease-out
  edge-pulse:
    duration: 800ms
    delay: 0ms
    timingFunction: linear
  spinner:
    duration: 1000ms
    delay: 0ms
    timingFunction: linear
components:
  button-primary:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.on-primary}"
    typography: "{typography.button}"
    rounded: "{rounded.sm}"
    padding: 0 12px
    height: 32px
  button-primary-hover:
    backgroundColor: "{colors.primary-press}"
  button-secondary:
    backgroundColor: "{colors.light.panel}"
    textColor: "{colors.light.ink-1}"
    typography: "{typography.button}"
    rounded: "{rounded.sm}"
    padding: 0 12px
    height: 32px
  button-secondary-hover:
    backgroundColor: "{colors.light.inset-fill}"
  button-secondary-pressed:
    backgroundColor: "{colors.light.pressed-fill}"
  button-ghost:
    backgroundColor: transparent
    textColor: "{colors.light.ink-2}"
    rounded: "{rounded.sm}"
    height: 32px
  button-ghost-hover:
    backgroundColor: "{colors.light.inset-fill}"
    textColor: "{colors.light.ink-1}"
  button-danger:
    backgroundColor: "{colors.light.panel}"
    textColor: "{colors.light.stop-red-text}"
    rounded: "{rounded.sm}"
    height: 32px
  button-danger-hover:
    backgroundColor: "{colors.light.stop-red-soft}"
  button-destroy:
    backgroundColor: "{colors.stop-red-deep}"
    textColor: "{colors.on-primary}"
    typography: "{typography.button}"
    rounded: "{rounded.sm}"
    padding: 0 12px
    height: 32px
  button-destroy-hover:
    backgroundColor: "{colors.stop-red-press}"
  button-small:
    typography: "{typography.label-strong}"
    padding: 0 10px
    height: 28px
  link:
    textColor: "{colors.light.selection-blue-text}"
  brand-tile:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.on-primary}"
    rounded: "{rounded.sm}"
    size: 28px
  chip:
    backgroundColor: "{colors.light.pressed-fill}"
    textColor: "{colors.light.ink-2}"
    typography: "{typography.caption}"
    rounded: "{rounded.xs}"
    padding: 0 7px
    height: 20px
  chip-caution:
    backgroundColor: "{colors.light.caution-amber-soft}"
    textColor: "{colors.light.caution-amber-text}"
  pill:
    backgroundColor: "{colors.light.pressed-fill}"
    textColor: "{colors.light.ink-3}"
    typography: "{typography.caption}"
    rounded: "{rounded.pill}"
    padding: 0 8px
    height: 22px
  stamp-pass:
    textColor: "{colors.light.clear-green-text}"
    typography: "{typography.label-strong}"
  stamp-progress:
    textColor: "{colors.light.ink-2}"
    typography: "{typography.label-strong}"
  stamp-idle:
    textColor: "{colors.light.ink-3}"
    typography: "{typography.label-strong}"
  stamp-caution:
    textColor: "{colors.light.caution-amber-text}"
    typography: "{typography.label-strong}"
  stamp-fail:
    textColor: "{colors.light.stop-red-text}"
    typography: "{typography.label-strong}"
  state-pill-caution:
    backgroundColor: "{colors.light.caution-amber-soft}"
    textColor: "{colors.light.caution-amber-text}"
    typography: "{typography.label-strong}"
    rounded: "{rounded.pill}"
    padding: 0 8px 0 6px
    height: 22px
  state-pill-fail:
    backgroundColor: "{colors.light.stop-red-soft}"
    textColor: "{colors.light.stop-red-text}"
    typography: "{typography.label-strong}"
    rounded: "{rounded.pill}"
    padding: 0 8px 0 6px
    height: 22px
  nav-attention-badge:
    backgroundColor: "{colors.light.caution-amber-soft}"
    textColor: "{colors.light.caution-amber-text}"
    typography: "{typography.caption}"
    rounded: "{rounded.pill}"
    padding: 0 6px
    height: 20px
  card:
    backgroundColor: "{colors.light.panel}"
    textColor: "{colors.light.ink-1}"
    rounded: "{rounded.md}"
    padding: 16px
  inset-group:
    backgroundColor: "{colors.light.panel}"
    textColor: "{colors.light.ink-1}"
    rounded: "{rounded.md}"
  kpi-cell:
    backgroundColor: "{colors.light.panel}"
    textColor: "{colors.light.ink-1}"
    typography: "{typography.metric}"
    padding: 16px
  input-field:
    backgroundColor: "{colors.light.panel}"
    textColor: "{colors.light.ink-1}"
    typography: "{typography.body}"
    rounded: "{rounded.sm}"
    padding: 0 10px
    height: 32px
  palette-trigger:
    backgroundColor: "{colors.light.inset-fill}"
    textColor: "{colors.light.ink-3}"
    typography: "{typography.body}"
    rounded: "{rounded.sm}"
    height: 32px
  switch-on:
    backgroundColor: "{colors.selection-blue}"
  segmented-track:
    backgroundColor: "{colors.light.pressed-fill}"
    textColor: "{colors.light.ink-2}"
    typography: "{typography.button}"
    rounded: "{rounded.sm}"
    height: 32px
  segmented-thumb:
    backgroundColor: "{colors.light.panel}"
    textColor: "{colors.light.ink-1}"
    rounded: "{rounded.xs}"
  tab:
    textColor: "{colors.light.ink-2}"
    typography: "{typography.button}"
    height: 36px
  tab-selected:
    textColor: "{colors.light.selection-blue-text}"
  header:
    backgroundColor: "{colors.light.panel}"
    textColor: "{colors.light.ink-1}"
    height: 52px
  sidebar:
    backgroundColor: "{colors.light.panel}"
    textColor: "{colors.light.ink-2}"
    width: 224px
  sidebar-item:
    textColor: "{colors.light.ink-2}"
    typography: "{typography.button}"
    rounded: "{rounded.sm}"
    height: 32px
  sidebar-item-hover:
    backgroundColor: "{colors.light.inset-fill}"
    textColor: "{colors.light.ink-1}"
  sidebar-item-current:
    backgroundColor: "{colors.light.selection-blue-soft}"
    textColor: "{colors.light.selection-blue-text}"
  table-header:
    backgroundColor: "{colors.light.panel}"
    textColor: "{colors.light.ink-3}"
    typography: "{typography.label-strong}"
    height: 32px
  table-row:
    backgroundColor: "{colors.light.panel}"
    textColor: "{colors.light.ink-1}"
    typography: "{typography.body}"
    height: 36px
  table-row-hover:
    backgroundColor: "{colors.light.inset-fill}"
  table-row-selected:
    backgroundColor: "{colors.light.selection-blue-soft}"
  meter-track:
    backgroundColor: "{colors.light.pressed-fill}"
    rounded: "{rounded.pill}"
    height: 4px
  meter-fill:
    backgroundColor: "{colors.light.ink-3}"
  meter-fill-caution:
    backgroundColor: "{colors.caution-amber}"
  meter-fill-stop:
    backgroundColor: "{colors.stop-red}"
  chart-series:
    backgroundColor: "{colors.light.series-gray}"
  chart-errors:
    backgroundColor: "{colors.stop-red}"
  presence-active:
    backgroundColor: "{colors.clear-green}"
    rounded: "{rounded.pill}"
    size: 8px
  diagram-well:
    backgroundColor: "{colors.light.canvas}"
    rounded: "{rounded.md}"
  topology-node:
    backgroundColor: "{colors.light.panel}"
    textColor: "{colors.light.ink-1}"
    typography: "{typography.body}"
    rounded: "{rounded.md}"
    padding: 8px 12px
    width: 240px
  topology-node-selected:
    backgroundColor: "{colors.light.selection-blue-soft}"
  gateway-node:
    backgroundColor: "{colors.light.panel}"
    textColor: "{colors.light.ink-1}"
    typography: "{typography.title}"
    rounded: "{rounded.pill}"
    height: 36px
  edge-label:
    backgroundColor: "{colors.light.panel}"
    textColor: "{colors.light.ink-2}"
    typography: "{typography.caption}"
    rounded: "{rounded.xs}"
    height: 20px
  floating-controls:
    backgroundColor: "{colors.light.glass}"
    rounded: "{rounded.md}"
  banner:
    backgroundColor: "{colors.light.inset-fill}"
    textColor: "{colors.light.ink-2}"
    typography: "{typography.label}"
    rounded: "{rounded.sm}"
    padding: 10px 8px 10px 12px
  banner-info:
    backgroundColor: "{colors.light.selection-blue-soft}"
    textColor: "{colors.light.ink-1}"
  banner-pass:
    backgroundColor: "{colors.light.clear-green-soft}"
    textColor: "{colors.light.clear-green-text}"
  banner-caution:
    backgroundColor: "{colors.light.caution-amber-soft}"
    textColor: "{colors.light.caution-amber-text}"
  banner-fail:
    backgroundColor: "{colors.light.stop-red-soft}"
    textColor: "{colors.light.stop-red-text}"
  dialog:
    backgroundColor: "{colors.light.panel}"
    textColor: "{colors.light.ink-1}"
    rounded: "{rounded.lg}"
    width: 448px
  wizard-dialog:
    backgroundColor: "{colors.light.panel}"
    textColor: "{colors.light.ink-1}"
    rounded: "{rounded.lg}"
    width: 896px
  sheet:
    backgroundColor: "{colors.light.panel}"
    textColor: "{colors.light.ink-1}"
    width: 448px
  menu:
    backgroundColor: "{colors.light.panel}"
    textColor: "{colors.light.ink-1}"
    typography: "{typography.body}"
    rounded: "{rounded.md}"
    padding: 4px
  menu-item:
    rounded: "{rounded.xs}"
    height: 32px
  menu-item-highlighted:
    backgroundColor: "{colors.light.inset-fill}"
  tooltip:
    backgroundColor: "{colors.light.panel}"
    textColor: "{colors.light.ink-1}"
    typography: "{typography.label}"
    rounded: "{rounded.xs}"
    padding: 6px 10px
  toast:
    backgroundColor: "{colors.light.panel}"
    textColor: "{colors.light.ink-1}"
    typography: "{typography.body}"
    rounded: "{rounded.md}"
  kbd:
    backgroundColor: "{colors.light.panel}"
    textColor: "{colors.light.ink-3}"
    typography: "{typography.caption}"
    rounded: "{rounded.xs}"
    height: 20px
  code-block:
    backgroundColor: "{colors.light.inset-fill}"
    textColor: "{colors.light.ink-1}"
    typography: "{typography.code}"
    rounded: "{rounded.sm}"
    padding: 12px
  log-viewer:
    backgroundColor: "{colors.light.inset-fill}"
    textColor: "{colors.light.ink-1}"
    typography: "{typography.code}"
    rounded: "{rounded.sm}"
  log-line-magenta:
    textColor: "{colors.light.ansi-magenta}"
  skeleton:
    backgroundColor: "{colors.light.pressed-fill}"
    rounded: "{rounded.xs}"
  empty-state:
    backgroundColor: "{colors.light.inset-fill}"
    textColor: "{colors.light.ink-2}"
    typography: "{typography.body}"
    rounded: "{rounded.md}"
    padding: 24px
---

# Design System: Signalbox

This file is the visual system of the Signalbox web UI (`web/`): tokens, themes, type, layout look, depth, shapes, motion, and the look of each component. `docs/TDS.md` section 6 holds the screens, their content, and their behavior. For a question about how something looks, this file wins. For a question about what a screen shows or does, the TDS wins.

**Status:** the UI implements this design. `web/src/styles.css` holds the verified token values. If this file and the CSS disagree, the CSS records the last verified state, and this file must be updated to match.

**Token groups:** the tokens that do not change with the theme are at the top level of `colors`. Each themed token has one value in `colors.light` and one in `colors.dark`. The component tokens name the light value. In the dark theme, use the token with the same name from `colors.dark`. In CSS, each pair becomes one custom property with `light-dark(<light>, <dark>)`.

**Contrast values:** every ratio in this file was measured after the alpha colors were blended over Panel. The `npx @google/design.md lint` check does not blend alpha colors, so it reports false contrast warnings for the `-soft` fills and for transparent backgrounds. To check the dark theme with the linter, lint a copy of this file in which `{colors.light.` is replaced by `{colors.dark.`.

## Overview

**Creative North Star: "The Quiet Signal Box"**

A railway signal box is a quiet room with a track diagram on the wall and a row of lamps. The operator reads the whole line at a glance, because a lamp lights only when it has something to report. Signalbox looks like that room. It is a calm, native-feeling admin application for one MCP gateway. The live topology is the track diagram. The tables, cards, and forms around it are quiet equipment.

Density is high but not cramped: 13px UI text, 32px controls, 36px table rows, 16px card padding, and hairline dividers in place of heavy borders. Hierarchy comes from weight, spacing, and contrast, never from uppercase labels or decoration. Selection Blue is the only accent. It marks the operator's hand: the current selection, the focus, and the one primary action. Green, amber, and red are the signal lamps. They appear only when the gateway reports an observed state, so a color on screen is always information.

**Key characteristics:**

- One neutral family, one accent, and three signal colors (green, amber, red).
- Panels separate by tone and hairlines first, and small soft shadows confirm the layer.
- System UI type at small sizes, with weight as the main hierarchy tool.
- Tabular numerals for every number that the operator compares. Mono type only for machine text.
- Light and dark themes from one token set.
- No decorative color. A healthy fleet looks calm, and the one server that needs the admin stands out.

## Colors

A cool neutral family with one confident blue, and signal colors that stay off until the gateway observes something.

**Themes:** the theme menu in the header offers System, Light, and Dark (TDS 6.2). `<meta name="color-scheme">` holds the choice, and `web/src/styles.css` maps it to `color-scheme`, so every `light-dark()` pair follows it.

### Accent

- **Selection Blue** (`selection-blue`): the hue of the operator's hand. Use it for the selected tab underline, a switch or a checkbox that is on, a dragged divider, a selected topology edge, and in-progress spinners. It is never a fill under white text: white reaches only 4.25:1 on it.
- **Primary** (`primary`, prose name Selection Blue Deep): the fill of the one primary button of a view and of the brand tile. White text reaches 5.27:1 on it.
- **Primary Press** (`primary-press`): the hover, pressed, and open state of the primary fill. White text reaches 6.75:1.
- **Selection Blue Soft** and **Ring** (`selection-blue-soft`, `selection-blue-ring`): the current sidebar item, a selected table row, a selected topology node, the info banner, text selection, search matches in the log viewer, and the 3px focus ring.
- **Selection Blue Text** (`selection-blue-text`): blue words, such as links and the selected tab label. It reaches 4.5:1 on Panel, Canvas, Inset Fill, Pressed Fill, and Selection Blue Soft in each theme.

### Neutrals

- **Canvas** (`canvas`): the page background behind the cards, and the topology diagram well.
- **Panel** (`panel`): the header, the sidebar, cards, tables, inputs, dialogs, sheets, menus, and toasts.
- **Glass** (`glass`): 90% Panel with a 12px backdrop blur. Only for controls that float over the topology diagram.
- **Inset Fill** (`inset-fill`): hover rows, highlighted menu rows, the command palette trigger, code blocks, the log viewer, and empty states.
- **Pressed Fill** (`pressed-fill`): pressed buttons, segmented-control tracks, meter tracks, chips, neutral pills, and skeletons.
- **Ink 1 to 4** (`ink-1` to `ink-4`): primary text; secondary text; labels, metadata, placeholders, and hints; disabled text and decoration. Ink 3 reaches 4.5:1 on Panel, Canvas, Inset Fill, Pressed Fill, Selection Blue Soft, and Glass in each theme. Ink 4 stays below 4.5:1, so it never carries text that the operator must read.
- **Hairline, Strong, and Hover** (`hairline`, `hairline-strong`, `hairline-hover`): dividers and card edges; input and button borders; the hover border of a field.

### Signal colors

- **Clear Green** (`clear-green`): a state or a result that the gateway observed as good.
- **Caution Amber** (`caution-amber`): a state that needs the admin but still works, an advisory, or an estimate over a limit.
- **Stop Red** (`stop-red`): a failure, an error, and a destructive action.
- Each one has a `-soft` background (10 to 16% alpha) and a `-text` variant. The `-text` variant reaches 4.5:1 on Panel, Canvas, Inset Fill, and its own `-soft` background in each theme.
- Use the `-text` variant for words and for glyphs next to words. Use the base color only for dots, meter fills, chart marks, and topology edges, where a text label carries the meaning. The amber base reaches only 2.34:1 on the light Panel.
- **Stop Red Deep** and **Press** (`stop-red-deep`, `stop-red-press`): the fill of the Destroy button and its hover. White text reaches 5.20:1 and 6.53:1. White on the Stop Red base reaches only 4.13:1, so no white text sits on it.

### Status semantics

This table decides when a signal color appears. `docs/TDS.md` section 6.2 gives the state names and icons. "Stamp" and "state pill" are defined under Components.

| Subject | Value | Look |
|---|---|---|
| Server state | `Ready` | Pass stamp: `circle-check` and "Ready" in Clear Green Text |
| | `Ready` with a failing health check | The Ready stamp, then a caution state pill with `triangle-alert` and "Unhealthy" |
| | `Starting`, `Connecting` | Progress stamp: a `loader` glyph that spins in Selection Blue, and the label in Ink 2 |
| | `NeedsConfig`, `NeedsAuth` | Caution state pill: `key-round` or `log-in`, and "Needs config" or "Needs auth" |
| | `Failed` | Fail state pill: `circle-x` and "Failed" |
| | `Disabled`, `Stopping`, an unknown state | Idle stamp: `circle-pause` and the label in Ink 3 |
| Call outcome | `ok` | Pass stamp with `circle-check` |
| | `denied` | Caution stamp with `ban` |
| | Any other outcome | Fail stamp with `circle-x` |
| Client presence | Active | 8px Clear Green dot and "Active" |
| | Idle | 8px Ink 3 dot and "Idle" |
| | Offline | 8px hollow ring in Ink 3 and "Offline" |
| Live connection (header) | Connecting, Reconnecting | Caution Amber dot and the label |
| | Live | Clear Green dot and "Live" |
| | Offline | Fail state pill look on the button, with a Stop Red dot and "Offline" |
| Docker engine (header) | Reachable | Pass stamp glyph with "Docker" and the engine version |
| | Offline | Fail stamp glyph with the label |
| Error rate (`errorRateTone`) | Below 1% | Ink 1 |
| | 1% to below 5% | Caution Amber Text |
| | 5% and above | Stop Red Text |
| Container CPU and memory meter | Below 80% | Ink 3 fill |
| | 80% to below 95% | Caution Amber fill |
| | 95% and above | Stop Red fill |
| Context budget (an estimate) | No tools, Optimal | Neutral pill and Ink 3 fill |
| | Moderate, Heavy | Caution chip and Caution Amber fill |
| Tool annotations | Read-only, idempotent, open world | Neutral chip |
| | Destructive | Caution chip, and a 6px Caution Amber dot in compact rows |
| Wizard test step | Waiting | 16px hollow circle in Ink 4 and the label in Ink 3 |
| | Running | Selection Blue spinner and the label in Ink 1 |
| | Passed | Pass stamp |
| | Failed | Fail stamp, then the reason and the last stderr lines in a fail banner |
| Environment row status | Set, missing, invalid name | Pass, caution, or fail stamp glyph with its tooltip text |

### Data colors

- **Volume** (`series-gray`): call counts in bar charts and the Top tools bars. It reaches 3:1 on Panel in each theme.
- **Errors:** Stop Red, stacked on the volume bar.
- **Latency:** a 1.5px Ink 2 line.
- **Chart frame:** Hairline grid lines, Ink 3 caption ticks, and a Pressed Fill hover band.
- **Legend:** an 8px square swatch with 2px corners, and a caption label in Ink 3.
- **Topology edges:** see Components, Topology diagram.

### Code and log colors

- Code blocks keep the Shiki themes `github-light` and `github-dark-default` (`web/src/components/code-block.tsx`) on Inset Fill.
- The log viewer maps ANSI colors to tokens. ANSI backgrounds use the matching `-soft` color.

| ANSI color (normal and bright) | Token |
|---|---|
| Red | Stop Red Text |
| Green | Clear Green Text |
| Yellow | Caution Amber Text |
| Blue, cyan | Selection Blue Text |
| Magenta | `ansi-magenta` (5.18:1 or more on Inset Fill) |
| Black | Ink 3 |
| White | Ink 1 |

- The colors in code and logs come from the source text. The named rules of this section do not apply inside them.

### Named rules

**The One Voice Rule.** Selection Blue is the only accent. Add no second brand color. Never use blue to mean "healthy", "ok", or "live".

**The Earned Green Rule.** Green appears only for a state or a result that the gateway observed. Examples are `Ready`, an `ok` call, a live stream, a reachable engine, an active client, and a passed test step. Green never decorates. An estimate or an upstream claim never turns green.

**The Fill Means Attention Rule.** A soft signal fill marks only what the admin must act on. That is a state that `needsAttention()` in `web/src/lib/state-display.ts` counts, an offline stream, or a banner that asks for an action. Healthy, idle, and in-progress states are stamps without a fill. Thus the one server that needs the admin stands out in a calm list.

**The Advice Is Amber Rule.** An estimate (the context budget) or an upstream hint (the destructive annotation) uses a neutral or an amber look. It is never green and never red, because the gateway did not observe a result.

## Typography

**UI font:** the platform system face (`-apple-system`, `SF Pro Text`), then Inter Variable (loaded from `@fontsource-variable/inter`), `Segoe UI`, and `system-ui`.
**Mono font:** `SF Mono`, then JetBrains Mono Variable (loaded from `@fontsource-variable/jetbrains-mono`), `ui-monospace`, and `Menlo`.

**Character:** a native application voice. The system face reads as part of the operating system. The mono face marks machine text.

### Hierarchy

- **Headline** (600, 20px, 26px line height): page titles, and the entity name on a detail page.
- **Metric** (600, 20px, 26px, tabular): the values of the Dashboard KPI strip.
- **Title** (600, 15px, 20px): card titles, section headings, dialog and sheet titles, the brand name, and empty-state titles.
- **Body** (400, 13px, 1.45): the UI default: table cells, field values, rows, and dialog text.
- **Button** (500, 13px, line height 1): button labels, tab labels, and sidebar items.
- **Label** (400, 12px, 16px): hints and help lines, KPI labels, banners, and tooltips.
- **Label strong** (500, 12px, 16px): form labels, table headers, stamps, state pills, and small buttons.
- **Caption** (500, 11px, 16px): chips, pills, badges, chart ticks, edge labels, and keyboard keys.
- **Mono** (400, 12px, 16px): machine text inside rows and fields.
- **Code** (400, 12px, 1.6): code blocks, JSON views, and the log viewer.

Text that the operator must read is never lighter than Ink 3. Ink 4 is for disabled text only.

### Named rules

**The Weight-Not-Case Rule.** Hierarchy comes from weight (400, 500, 600), size, and contrast. Never use uppercase tracked labels, and never set letter-spacing on UI text.

**The Tabular Numbers Rule.** Every number that the operator compares uses tabular numerals in the UI face. This includes counts, rates, durations, percents, sizes, versions in tables, and times of day.

**The Mono Is Machine Text Rule.** Use the mono face only for machine text: text that a machine reads or that the operator copies. Machine text includes tool names, slugs, URLs, image references, package names, and environment variable and header names. It also includes token prefixes, JSON, code, and logs. Numbers and times are not machine text, so they use the UI face with tabular numerals.

## Layout

The app is a sidebar and a header around a scrolling page of cards. The Topology page is the one full-height canvas.

### Platform

- **Browsers:** the current stable releases of Chrome, Edge, Firefox, and Safari on desktop, and Safari and Chrome on phones and tablets. Use any CSS feature that these releases support, such as `light-dark()`, anchor positioning, and `field-sizing`. Do not add polyfills or prefixes.
- **Width:** every screen must work from 390px wide. The breakpoints are the Tailwind defaults: `sm` 640px, `md` 768px, `lg` 1024px, and `xl` 1280px.
- **Input:** support a mouse or a trackpad with a keyboard, and touch. Do not make a control work only on hover.
- **Text fields on phones:** below 640px, inputs, selects, and text areas use 16px text, so that iOS Safari does not zoom the page on focus.

### App shell

- **Header:** 52px high, Panel, with a hairline under it. At the left it holds the menu button (below 768px only) and the command palette trigger. At the right it holds the endpoint chip (from 1024px), the gateway runtime chip, the live chip, the theme menu, and the user menu. TDS 6.3 gives their behavior.
- **Sidebar:** Panel, with a hairline at its right edge. The brand row is 52px high, so it lines up with the header. From 1280px the sidebar is 224px wide with labels, and the admin can collapse it to the rail. From 768px to 1279px it is the 56px icon rail. Below 768px it opens as a left sheet from the menu button. The footer holds the version and the collapse button.
- **Page:** Canvas, at most 1440px wide and centered, with 24px padding from 640px and 16px below.

### Page structure

- **Page header:** the headline, then a pill with the count on list pages, and the actions at the right. A detail page puts a small ghost back link ("Servers") above the headline, and the entity icon tile and its state stamp beside it. Tabs follow under the header, with a hairline under the tab row.
- **Rhythm:** a 4px base. Card padding is 16px (`s-4`). Rows inside a card are 12px apart (`s-3`). Related controls are 8px apart (`s-2`). Cards are 16px apart, and page sections are 24px apart (`s-6`).
- **Controls:** 32px high, or 28px for the small size. Settings rows are at least 44px high.
- **Dashboard grid:** the KPI strip is one card with four cells divided by hairlines: 4 columns from 1024px, 2 columns from 640px, and 1 column below. From 1280px, Server fleet and Recent calls share a row at 1.45 to 1. From 1024px, Active routes and Top tools share a row in 2 equal columns.
- **Toolbars:** a filter bar sits under the page header: search field, selects, and segmented filters at 8px gaps. Below 640px it becomes a two-column grid. A ghost "Clear filters" button shows when a filter differs from its default; a bar with only a search field relies on the field's own clear button. The search field takes `/`.

### Tables

- Single-line rows are 36px high. Rows with a secondary line (a name over its slug) are 48px high, and 52px in a feed on a phone.
- The header row is 32px high, with Label strong text in Ink 3 and a hairline under it. A sort control is a ghost icon after the label.
- Rows have hairline dividers, Inset Fill on hover, and Selection Blue Soft when a side inspector shows them (`aria-current`).
- Numbers align right with tabular numerals. A missing value is a hyphen in Ink 3.
- Row actions sit at the right as ghost icon buttons, with the rest in a row menu.
- On narrow screens, columns hide by priority (`hideBelow` in `web/src/components/data-table.tsx`). The name and the state never hide.

### Split views and sheets

- The Servers page splits the table and the inspector with a draggable divider (`react-resizable-panels`). The divider is a 1px hairline with an 8px hit area. It shows a 2px Selection Blue line on hover and while the admin drags it.
- Below 1024px, the inspector opens as a right sheet.
- Sheets (call details, try tool, tool settings, preset, topology selection) attach to the right edge and scroll inside. They are 448px wide, and full width below 640px. The Run bar of the try sheets sticks to the bottom of the sheet with a keyboard key hint.

### Forms

- Settings forms sit in inset groups at most 672px wide. A compact control (switch, segmented control, number field, button) sits at the right of its label and hint. A text field or a text area sits under its label at the full row width. Below 640px every control moves under its label.
- The server settings are longer forms: each section sits in a card with 16px padding under its heading. Rarely changed fields sit in a disclosure "Advanced" (`web/src/components/disclosure.tsx`).
- The save bar sits under the form with a hairline above it. It shows "Unsaved changes" in Ink 3 when the form is dirty, then Cancel and the primary Save. It sticks to the bottom of the viewport on opaque Canvas, so Save stays in reach on a long form. Below 640px its buttons wrap. Save and Cancel use `aria-disabled` while there is nothing to save, so they keep the focus. A short edit summary can show before "Unsaved changes"; the profile editor shows the tool count and token estimate below 1024px.
- The Add server wizard is a dialog up to 896px wide. From 640px the step list sits in a 208px (13rem) column at the left. Below 640px the step list hides.

### Topology canvas

- The diagram fills the page height under the page header, in a diagram well. The well is Canvas with a 1px dot grid every 16px in Hairline Strong, a hairline frame, and 12px corners.
- Columns sit left to right: clients, the gateway, servers, and the optional tools column. Nodes are 240px wide.
- The zoom controls float over the bottom-left corner of the well in Glass. The legend sits under the well as caption text.
- Below 768px the page shows the table view only.

## Elevation & Depth

Depth is layered. Surfaces separate by tone and hairlines first, and small soft shadows confirm the layer. Surfaces are opaque, except Glass over the topology diagram.

### Shadow vocabulary

- **Resting** (`--shadow-1`: `0 1px 2px light-dark(rgba(16,24,40,.05), rgba(0,0,0,.30)), 0 1px 1px light-dark(rgba(16,24,40,.03), rgba(0,0,0,.20))`): cards, inputs, secondary buttons, the segmented thumb, and topology nodes.
- **Floating** (`--shadow-2`: `0 8px 24px light-dark(rgba(16,24,40,.08), rgba(0,0,0,.40)), 0 2px 6px light-dark(rgba(16,24,40,.05), rgba(0,0,0,.25))`): the controls over the topology diagram.
- **Popover** (`--shadow-pop`: `0 16px 40px light-dark(rgba(16,24,40,.14), rgba(0,0,0,.50)), 0 2px 8px light-dark(rgba(16,24,40,.06), rgba(0,0,0,.30))`): menus, popovers, tooltips, toasts, the command palette, dialogs, and sheets.
- The header, the sidebar, and table headers use a hairline and no shadow.

### Named rules

**The Glass-Over-the-Diagram Rule.** Glass (`backdrop-filter: blur(12px)` over 90% Panel) is only for controls that float over the topology diagram. Ink 3 keeps 4.5:1 on it. Every other surface is opaque.

**The Forced Colors Rule.** In forced-colors mode, shadows disappear. Then cards, inset groups, nodes, and the segmented thumb draw a 1px `CanvasText` border, and the selected segment uses `Highlight`.

## Shapes

Soft, consistent corners at four steps, chosen by the size of the object.

- **6px** (`xs`): chips, menu rows, tooltips, keyboard keys, edge labels, skeletons, the segmented thumb, 24px icon tiles in table rows, and small icon buttons inside rows.
- **8px** (`sm`): buttons, inputs, selects, the command palette trigger, segmented tracks, banners, sidebar items, code blocks, and the 28px brand and entity tiles.
- **12px** (`md`): cards, inset groups, the KPI strip, menus, popovers, toasts, topology nodes, the diagram well, and the floating controls.
- **16px** (`lg`): dialogs, the wizard, and the command palette. A sheet attaches to the screen edge, so its corners are square.
- **Pill** (`pill`): neutral pills, state pills, the nav attention badge, the gateway node, meter tracks, and the tab underline.
- **Circle:** status dots, presence dots, the switch thumb, and avatars.
- **Concentric corners:** an inner corner is the outer radius minus the gap between the edges. The segmented thumb sits 2px inside an 8px track, so it uses 6px.

**Icons:** Lucide line icons in `currentColor`, with a 1.75px stroke at every size. Icons are 16px in rows, buttons, and stamps, 14px in state pills, chips, and small buttons, and 20px in empty states.

**Server icons** (`web/src/features/servers/server-icon.tsx`) are the one place that also uses product logos, because a logo identifies a server faster than a general icon.

- **Legibility:** add an icon only if you can read its shape at 16px on a 1x screen. Do not add wordmarks or finely detailed marks. MySQL uses its dolphin mark for this reason.
- **Automatic:** uses the icon from the MCP server if available, or the default server icon otherwise. A custom icon takes priority; select "Automatic" to clear it.
- **Color:** catalog logos use `currentColor`, the same as line icons. Do not use brand colors in the catalog.
- **Sources:** Lucide for general icons. Simple Icons for filled logos. Tabler Icons for a logo that Simple Icons lacks or draws as a wordmark, with the 1.75px stroke. Keep the Tabler license notice with its paths.
- **Names:** do not rename or remove a stored name, or its server shows the default icon. Logo names start with `brand-`.

## Motion

Each motion has one meaning, and one element never shows two motions. Settled states do not move. A live view stays still until something happens.

| Motion | Meaning | Where | Limit |
|---|---|---|---|
| Spinner (`loader` glyph, one turn in 1 s) | A step runs that the admin waits for | `Starting` and `Connecting` stamps, the running wizard test step, a busy button | One per row, step, or button |
| Edge march (dashes move along the edge) | A call is in flight on this route | Topology edges | While the call runs |
| Edge pulse (an 8px Ink 1 dot crosses the edge in 800ms) | One call finished on this route | Topology edges | At most 4 per second on one edge. Above that, the edge shows a steady halo and the call rate |
| Row highlight (Pressed Fill fades to transparent in 1 s) | A new row arrived in a live list | Activity feeds, Recent calls | Plays once |
| Fold (grid rows 0fr to 1fr and a fade, 180ms) | A disclosure opened or closed | Profile tree rows, expanded table rows, Advanced sections | Plays once |
| Pop (fade and 97% to 100% scale, 150ms) | A floating surface opened | Menus, popovers, tooltips, selects, dialogs, the command palette | Plays once |
| Sheet (fade and a 32px slide from its edge, 200ms) | A sheet opened | Right and left sheets | Plays once |

- State changes on controls (background, border, color, shadow) take 150ms with `cubic-bezier(0.2, 0.8, 0.2, 1)`.
- Animate only `opacity`, `transform`, `translate`, `scale`, and colors. Do not animate layout properties, except the 180ms fold.
- Under `prefers-reduced-motion: reduce`, nothing moves: no spin, march, pulse, slide, scale, or fold. Opacity fades of 150ms or less stay. The text next to a motion still states the state, for example "Starting".

**The One Motion Rule.** Never give one state two motions. A starting server spins its glyph and keeps its label still. A busy edge with a halo stops its pulses.

## Voice & Content Strategy

- **Tone:** neutral, factual, and direct. Write as the gateway reports to an expert operator. No praise, filler, apologies, or exclamation marks.
- **Capitalization:** sentence case for headings, labels, buttons, tabs, menu items, and notices. Keep proper nouns and the exact names of MCP and Docker concepts.
- **Terminology:** use the TDS terms and keep one name for each concept: server, client, profile, tool, preset, prompt, resource, secret, token, upstream. State names are the labels in `web/src/lib/state-display.ts`.
- **Buttons:** name the action or the result ("Add server", "Save & restart", "Rotate token"). Never "OK" or "Submit".
- **Errors:** state what happened, then the recovery action.
- **Confirmations:** state the action and its consequence (TDS 6.1).
- **Empty states:** state what belongs in the list, and offer the action that adds the first item.
- **Numbers and units:** a space between a value and its unit ("848 ms", "369 MiB", "21% of 2 CPU"). Times of day in tables use 24-hour `HH:MM:SS`. Recent events use relative time ("3 hours ago"). A missing value is a hyphen.
- **Punctuation:** no em dashes or en dashes in visible text, and straight quotes only. No emoji in labels.
- **Icons with text:** a status always has a text label. Color and icons support it and never replace it (TDS 6.7).

## Components

### Buttons

Quiet and native: a white key with a hairline edge, and blue only for the one action that matters.

- **Shape:** 8px corners, 32px high with 12px side padding, or 28px high with 10px padding for the small size. Icon buttons are square at the control height. Icons are 16px with a 6px gap.
- **Secondary (default):** Panel, a Hairline Strong border, the resting shadow, and Button text in Ink 1. Hover uses Inset Fill, and pressed or open uses Pressed Fill.
- **Primary:** Primary fill and white text. Hover, pressed, and an open split menu use Primary Press. Use one primary button in each view region: the page header, a dialog, a sheet, or a save bar.
- **Disabled:** a disabled primary, secondary, danger, or Destroy button uses Panel, the Hairline Strong border, Ink 4 text, and no shadow. A disabled ghost button stays transparent with Ink 4 text. A disabled primary button is never pale blue, so blue marks only an action that the admin can take. A destructive menu item that is disabled uses Ink 4.
- **Ghost:** transparent with Ink 2 text, and Inset Fill with Ink 1 text on hover. Use it for icon actions in rows, the back link, and header controls.
- **Danger:** Stop Red Text on a secondary or a ghost button, with a Stop Red Soft hover. A ghost danger button in a row stays Ink 2 until hover.
- **Destroy:** the Stop Red Deep fill with white text, and Stop Red Press on hover. Use it only for the confirm button of a delete, a rotate, a leave-without-saving, or a discard dialog.
- **Busy:** a button that runs its action keeps its label, shows the spinner in place of its icon, and sets `aria-disabled` and a progress cursor. It keeps the focus.
- **Focus:** the 3px Selection Blue Ring on `:focus-visible`.
- **Link:** Selection Blue Text, underlined on hover. Card header links ("All servers", "Open topology") use it.

### Chips, pills, and stamps

- **Chip:** 20px high, 6px corners, Pressed Fill, and Caption text in Ink 2. Use it for annotations, profile names, and short facts in rows. The caution chip uses Caution Amber Soft and Caution Amber Text.
- **Pill:** 22px high, fully round, Pressed Fill, and Caption text in Ink 3. Use it for counts beside a page title, the era (`modern`, `legacy`), and neutral labels such as "Optimal".
- **Stamp:** the signature component of the status semantics. A 16px glyph and a Label strong text, 6px apart, without a background. The glyph and the text use the same `-text` color, or Ink 2 or Ink 3 for the progress and idle stamps. Stamps are the default look of every state and outcome.
- **State pill:** a stamp on a soft signal fill: 22px high, fully round, 6px start padding and 8px end padding, with a 14px glyph. Use it only under The Fill Means Attention Rule.
- **Nav attention badge:** a 20px Caution Amber Soft pill with the count in Caution Text at the right of the Servers item. On the rail it is a 6px Caution Amber dot on the icon.

### Cards and inset groups

- **Card:** Panel, a hairline, the resting shadow, and 12px corners.
- **Card header:** at least 48px high with 16px side padding: the Title, an optional caption or pill, and a link or a control at the right. A hairline separates it from a table or a list body. Other bodies use 16px padding.
- **KPI cell:** a Label in Ink 3, then the Metric value with a Label unit or context after it ("of 6"). One Label line follows: Selection Blue Text when it names the cause that the cell opens, the signal `-text` color when it reports attention, or Ink 3. The whole cell is one link (TDS 6.4.1).
- **Inset group:** Panel, a hairline, 12px corners, and rows divided by hairlines (`.sb-inset-group`, `.sb-inset-row`). Rows are at least 44px high with 12px by 16px padding. Labels use Body in Ink 1 at 500 weight. Hints use Label in Ink 3.
- **Fact grid** (`web/src/components/fact-grid.tsx`): a card with read-only facts. The label is Body Ink 3 in a 136px column at the left of its value. From a 640px card width the facts take two columns.
- **Entity icon tile:** 28px (24px in rows), Inset Fill, a hairline, 8px corners (6px in rows), and a 16px icon in Ink 2.

### Inputs and fields

- **Text field:** Panel, a Hairline Strong border, 8px corners, 32px high, 10px side padding, Body text, and the resting shadow. Hover darkens the border to Hairline Hover. Focus turns the border Selection Blue with the 3px ring.
- **Placeholder:** Ink 3 at full opacity.
- **Required cue:** admin forms mark optional fields with "(optional)" in Ink 3 after the label. Generated tool argument forms mark required fields with "Required".
- **Read-only:** Inset Fill and Ink 2 text, with the text still selectable.
- **Error:** a Stop Red Text border and ring, and a 12px Stop Red Text line under the field.
- **Machine-text fields** (image reference, URL, slug, package name, variable names): the Mono face.
- **Select:** a trigger that looks like a text field, with a 16px chevron in Ink 3. The list is a menu. A pick list that can have more than 8 options has a search field in its popup (`Combobox`).
- **Icon picker:** a square secondary button with the current icon. It opens a popup with a search field over a grid of 8 columns, in titled sections: general icons by topic, then logos. Cells are 32px with 6px corners and a 16px icon. The highlighted cell uses Inset Fill, and the selected cell uses Selection Blue Soft with Selection Blue Text. Each cell uses the icon label as its tooltip and accessible name.
- **Switch:** a 32px by 18px track, Pressed Fill with an Ink 3 border when off (3:1 against Panel), Selection Blue when on, and a white 14px thumb with the resting shadow.
- **Checkbox:** 16px, 4px corners, a Hairline Strong border, and a Selection Blue fill with a white check when on.
- **Segmented control:** a Pressed Fill track with 8px corners and 2px padding. The selected option sits on a Panel thumb with 6px corners and the resting shadow, and its text is Ink 1. Other options are Ink 2. The selection is neutral, because a filter or a mode is not the operator's current object. Counts inside options are Caption in Ink 3.
- **Number field:** a text field with a unit suffix in Ink 3 and stepper buttons inside the field with 7px inner corners.
- **Token list and key-value editors** (arguments, environment, headers): rows of text fields with move up and move down buttons, a status stamp glyph, a secret toggle, and a ghost remove button. A column header row names the columns. When the list is narrower than 32rem, each row becomes a card.

### Navigation

- **Sidebar item:** 32px high, 8px corners, a 16px icon and Button text in Ink 2. Hover uses Inset Fill with Ink 1. The current page uses Selection Blue Soft with Selection Blue Text for the icon and the label.
- **Brand row:** the 28px brand tile (Primary fill, 8px corners, the white Junction mark: three tracks that join at one node and leave as one line) and "Signalbox" in the Title style. The favicon (`web/public/favicon.svg`) is the same tile and mark.
- **Rail item:** a 40px square with the 16px icon. The label shows in a tooltip.
- **Tabs:** text tabs 36px high and 12px apart. The selected tab uses Selection Blue Text and a 2px Selection Blue underline with round ends. A 6px Caution Amber or Stop Red dot after a label marks a tab whose content needs the admin.
- **Back link:** a small ghost button with an `arrow-left` icon and the parent page name.
- **Skip link:** the first focusable element of the shell, "Skip to content". It is hidden until it gets the keyboard focus, then shows as a secondary button over the top-left corner of the shell and moves the focus to the page canvas.
- **Command palette trigger:** Inset Fill, 32px, 8px corners, a 16px search icon, the placeholder in Ink 3, and the keyboard keys at the right.

### Header chips

- **Endpoint chip:** Inset Fill, 28px high, 8px corners, the MCP endpoint URL in Mono Ink 2, and a ghost copy button.
- **Runtime chip and live chip:** small ghost buttons that hold a stamp or a dot and a label. The runtime chip opens the runtime popover. The live chip takes the fail state pill look only while it is Offline, when it is the reconnect button.

### Tables and feeds

- **Data table** (`web/src/components/data-table.tsx`) and **feed table** (`web/src/components/feed-table.tsx`): the table layout under Layout, inside a card.
- **Name cell:** the entity icon tile, the display name in Body Ink 1 at 500 weight, and the slug or the tool name under it in Mono Ink 3.
- **Time cell:** `HH:MM:SS` in Body with tabular numerals in Ink 2.
- **Feed bar** (`web/src/features/activity/feed-bar.tsx`): the small secondary button "Pause updates" or "Resume updates" and, while items wait, a small secondary button ("3 new calls") that shows them. It sits at the end of the filter toolbar. New rows use the row highlight motion.
- **Expanded row:** an Inset Fill area under the row with 16px padding, opened with the fold motion.
- **Day heading:** a 36px Inset Fill row with the day in Label strong Ink 3, before the first row of each local day in a feed.

### Meters and charts

- **Meter:** a 4px Pressed Fill track with round ends and a fill in Ink 3, Caution Amber, or Stop Red (status semantics). A summary card, such as the context budget, uses a 6px track. The value text sits beside the meter, so the color is never the only signal.
- **Bar and line charts** (`web/src/components/calls-chart.tsx`, recharts): bars are Series Gray, with errors in Stop Red stacked on top. The p95 line is Ink 2 and breaks where no calls ran; a value between two breaks is a 3px dot, and the chart frame comes from Data colors. The tooltip is a popover with Label text and tabular values.
- **Top tools:** each row shows the tool name in Mono and the count at the right, over a 4px Series Gray bar on a Pressed Fill track.

### Topology diagram

The signature screen: the track diagram of the signal box.

- **Diagram well:** Canvas, the 16px dot grid, a hairline frame, and 12px corners. On the Dashboard, the compact diagram sits in the same well inside its card.
- **Client and server nodes:** Panel buttons, 240px wide and at least 56px high, with a hairline, the resting shadow, 12px corners, and 8px by 12px padding. The name is Body Ink 1 at 500 weight. The second line is Label Ink 3 (the agent label or the tool count) with the presence dot, era pill, or state stamp at the right. Hover uses Inset Fill. A selected node uses Selection Blue Soft and a 1px Selection Blue border.
- **Gateway node:** a 36px Panel pill with a hairline, the 20px brand tile, and "Signalbox" in Title text.
- **Signalbox tools node:** a server node with the 16px brand tile in place of the server icon, the name "Signalbox tools", and "Built-in" on its second line.
- **Tool nodes:** compact nodes with the tool name in Mono.
- **Edges:** an allowed idle route is a 1px Hairline Strong line. An active route is Ink 3, with its width from the call rate (`strokeWidth` in `web/src/features/topology/topology-model.ts`). A route with errors in the last minute is Stop Red. A hovered route is Ink 2. While the pointer or the keyboard focus is on a node, its routes without errors are Ink 2, and every other client, server, and tool node, edge, label, and pulse dot fades to 20% opacity in 150 ms. The selected route is Selection Blue. A busy route above 4 pulses per second shows a 4px halo in Hairline Hover.
- **Edge labels:** Panel chips with a hairline, Caption text in Ink 2, and tabular numerals ("3 calls").
- **Floating controls:** zoom in, zoom out, and fit as ghost icon buttons in one Glass group with a hairline, the floating shadow, and 12px corners.
- **Selection sheet:** a right sheet with the details, per-tool counts, recent calls, and links (TDS 6.4.2).

### Banners and the attention strip

- **Banner:** 8px corners, Label text on a soft background, an optional 16px icon, a Label strong title, and optional small buttons at the right. Info uses Selection Blue Soft, pass uses Clear Green Soft, caution uses Caution Amber Soft, and failure uses Stop Red Soft. The title takes the `-text` color of the banner. The body text stays Ink 1 or Ink 2.
- **Attention strip** (Dashboard): one caution or fail banner for each server that needs the admin. The title holds the server name. Its actions ("Sign in", "Update secret", "Server settings") are small secondary buttons.
- **Status block** (server Overview): the caution or fail banner with 12px by 16px padding. It holds the problem in Body at 500 weight, the reason in Mono, the start time, and the action that fixes the problem at the right.
- **Offline banner** (Topology): a caution banner "Live data stopped. Reconnecting..." with a small secondary "Reconnect" button.

### Dialogs, sheets, and floating surfaces

- **Dialog:** Panel, 16px corners, the popover shadow, and 24px padding. It is at most 448px wide, or the full width minus 32px on phones. It holds a Title, Body text, and the buttons at the bottom right: secondary Cancel first, then the primary or the Destroy action. An async confirm stays open and busy until the action ends; a failure shows as a fail banner in the dialog. A dialog or sheet with unsaved input ignores outside clicks and asks before Escape or Close discards it.
- **Wizard:** the dialog look, up to 896px wide, with the step list at the left. The current step uses Selection Blue Text and a Selection Blue step number circle. A finished step shows a pass stamp glyph. Step 1 has the snippet field above the source cards, with the detected source in a Label line under it.
- **Sheet:** Panel, the popover shadow, a hairline on its inner edge, 448px wide, and a header with the Title, a Label description, and a ghost close button.
- **Menu and popover:** Panel, 12px corners, a hairline, the popover shadow, and 4px padding. Menu rows are 32px high with 6px corners, a 16px icon in Ink 3, and Body text. The highlighted row uses Inset Fill. A destructive menu item uses Stop Red Text.
- **Tooltip:** Panel, 6px corners, a hairline, the popover shadow, and Label text in Ink 1, at most 320px wide.
- **Toast** (`sonner`): Panel, 12px corners, a hairline, the popover shadow, Body text, and a 16px stamp glyph in its signal color. An error toast stays open until the admin closes it with a 24px ghost close button at its end.
- **Command palette:** a dialog 512px wide, 12% of the viewport height from the top, with a borderless search field over the result list. Result rows are 36px high with a 24px icon tile, the label, and a detail in Ink 3. The keyboard row uses Inset Fill. Matched text in a label is bold, an empty query shows a Recent group, and a status line states the result count.
- **Keyboard key:** 20px high, 6px corners, Panel with a hairline, and Caption text in Ink 3 (`.sb-kbd`).

### Code, JSON, and logs

- **Code block** (`web/src/components/code-block.tsx`): Inset Fill, a hairline, 8px corners, and Code text. An optional header row shows the title in Mono Label Ink 3 and a ghost copy button.
- **JSON view:** a read-only code block with a copy button (TDS 6.1). Long JSON wraps. A cut payload shows the note "Truncated at 64 KiB." in Label Ink 3 under it.
- **Log viewer** (`web/src/features/server-detail/logs-tab.tsx`): Inset Fill, Code text, the ANSI mapping under Colors, and a toolbar above it with search, the "Auto-scroll" switch, "Pause updates", and "Download logs".

### Loading, empty, and error states

- **Skeleton:** Pressed Fill blocks with 6px corners in the shape of the content. They do not shimmer.
- **First-run steps** (Dashboard): an inset group at most 672px wide. The current step has a Selection Blue number circle and the only button, a primary. Later steps are Ink 3, and a finished step shows a pass stamp glyph with "Done".
- **Empty state:** Inset Fill, 12px corners, and 24px padding. It holds a 20px icon in Ink 3, a Title, one Body line in Ink 2, and the action that adds the first item.
- **Load error** (`web/src/components/load-error.tsx`): a fail banner with the error and a small secondary "Retry" button.

## Do's and Don'ts

### Do

- **Do** take every color, radius, shadow, and spacing value from the tokens in this file, through the custom properties in `web/src/styles.css`.
- **Do** restyle the shadcn and Base UI primitives in `web/src/components/ui/` to this radius scale, these shadows, and these heights.
- **Do** keep the healthy steady state calm, so that the one item that needs the admin stands out.
- **Do** use the `-text` variant of a signal or an accent color for words and for glyphs next to words.
- **Do** show the 3px Selection Blue Ring on `:focus-visible` for every control.
- **Do** follow the Motion section: one motion for each meaning, and `prefers-reduced-motion`.
- **Do** check every new surface in the light and the dark theme, and at 390px and 1440px wide.
- **Do** keep the axe check in `web/e2e/a11y.spec.ts` clean in both themes.

### Do not

- **Do not** add a second accent color. Violet, teal, or a brand gradient breaks The One Voice Rule.
- **Do not** use green, amber, or red for decoration, for chart volume, or for a count that reports no state.
- **Do not** put a soft signal fill on a healthy or an idle state.
- **Do not** put white text on Selection Blue or on the Stop Red base.
- **Do not** use the mono face for numbers, times, or labels.
- **Do not** use uppercase tracked labels or letter-spacing.
- **Do not** use glass, gradients, or blur anywhere except Glass over the topology diagram.
- **Do not** add decorative motion, shimmer, or a pulsing live dot.
- **Do not** ask the admin to edit JSON. JSON views are read-only (TDS 6.1).

## Implementation

### Token mapping

`web/src/styles.css` defines each token as a CSS custom property and exposes it to Tailwind through `@theme inline`. The shadcn names stay where their meaning matches, so the existing utilities keep working.

| Design token | Custom property | Tailwind utility |
|---|---|---|
| `canvas` | `--background` | `bg-background` |
| `panel` | `--card`, `--popover` | `bg-card`, `bg-popover` |
| `glass` | `--glass` | `bg-glass` |
| `inset-fill` | `--muted`, `--accent` | `bg-muted`, `bg-accent` |
| `pressed-fill` | `--secondary`, `--pressed` | `bg-secondary`, `bg-pressed` |
| `ink-1` | `--foreground` and every `*-foreground` on a neutral surface | `text-foreground` |
| `ink-2` | `--ink-2` | `text-ink-2` |
| `ink-3` | `--muted-foreground` | `text-muted-foreground` |
| `ink-4` | `--ink-4` | `text-ink-4` |
| `hairline` | `--border` | `border-border` |
| `hairline-strong` | `--input` | `border-input` |
| `hairline-hover` | `--input-hover` | `border-input-hover` |
| `primary` | `--primary` | `bg-primary` |
| `primary-press` | `--primary-press` | `bg-primary-press` |
| `on-primary` | `--primary-foreground` | `text-primary-foreground` |
| `selection-blue` | `--selection` | `bg-selection`, `border-selection`, `stroke-selection` |
| `selection-blue-soft` | `--selection-soft` | `bg-selection-soft` |
| `selection-blue-ring` | `--ring` | `ring-ring` (no alpha modifier: the alpha is in the token) |
| `selection-blue-text` | `--link` | `text-link` |
| `clear-green`, `caution-amber`, `stop-red` | `--signal-green`, `--signal-amber`, `--signal-red` | `bg-signal-green`, `stroke-signal-red` |
| `clear-green-text`, `caution-amber-text`, `stop-red-text` | `--success`, `--warning`, `--destructive` | `text-success`, `text-warning`, `text-destructive` |
| `clear-green-soft`, `caution-amber-soft`, `stop-red-soft` | `--success-soft`, `--warning-soft`, `--destructive-soft` | `bg-success-soft` |
| `stop-red-deep`, `stop-red-press` | `--destructive-fill`, `--destructive-press` | `bg-destructive-fill` |
| `series-gray` | `--series` | `fill-series`, `bg-series` |
| `ansi-magenta` | `--ansi-magenta` | `text-ansi-magenta` |
| `rounded.xs` to `rounded.lg` | `--radius-xs`, `--radius-sm`, `--radius-md`, `--radius-lg` | `rounded-xs` to `rounded-lg` |
| Typography sizes | `--text-xs: 12px`, `--text-sm: 13px`, `--text-2xs: 11px`, and line heights | `text-xs`, `text-sm`, `text-2xs` |
| Shadows | `--shadow-1`, `--shadow-2`, `--shadow-pop` | `shadow-1`, `shadow-2`, `shadow-pop` |
