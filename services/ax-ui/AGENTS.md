# UI Theme & Design Rules (`ax-ui`)

Apply the **Slate signal** theme across all components in `services/ax-ui`. Support both dark and light modes, defaulting to `prefers-color-scheme` with a manual toggle override.

## Color Tokens

Define all tokens as CSS variables in `src/index.css`. Use CSS variables in components rather than hardcoded hex values.

| Token | Dark | Light | Use |
|---|---|---|---|
| `--bg` | `#0F172A` | `#F8FAFC` | Page background |
| `--surface` | `#1E293B` | `#FFFFFF` | Cards, nodes, chat panel |
| `--text` | `#E2E8F0` | `#0F172A` | Primary text |
| `--text-muted` | `#94A3B8` | `#475569` | Timestamps, IDs, metadata, queued/idle states |
| `--border` | `#334155` | `#E2E8F0` | Decorative dividers only |
| `--state-running` | `#38BDF8` | `#0369A1` | Running, primary action |
| `--state-suspended` | `#FBBF24` | `#B45309` | Suspended |
| `--state-resumed` | `#A78BFA` | `#6D28D9` | Resumed |
| `--state-done` | `#34D399` | `#047857` | Completed |
| `--state-error` | `#F87171` | `#B91C1C` | Failed |

## State Encoding

Never rely on color alone (`Running` and `Resumed` look close under simulated deuteranopia), so icon, label, and border style are mandatory on every state badge/node.

| State | Node border | Icon (Tabler) | Label |
|---|---|---|---|
| Running | `1.5px solid` | `player-play` | `Running` |
| Suspended | `1.5px dashed` | `player-pause` | `Suspended` |
| Resumed | `1.5px solid` | `refresh` | `Resumed` |
| Done | `1.5px solid` | `check` | `Done` |
| Error | `1.5px solid` | `x` | `Error` |

## Styling & Behavior Rules

- **Color scoping**: Apply state colors only to node borders, icons, and trace edges. Keep body text `--text` or `--text-muted`.
- **Idle / queued**: Style queued or idle states with `--text-muted`; introduce no new hue.
- **Chat send button**: Use `--state-running` background with label color `#0F172A` in dark mode and `#FFFFFF` in light mode.
- **Outlines**: Use `--text-muted` (not `--border`) for input and button outlines.
- **Trace events**: Display state, component name, timestamp, and duration for each trace event.
- **Suspend/resume history**: Keep suspend and resume visible in trace history; preserve earlier node states without overwriting them.
- **Edge animation**: Animate only the active edge and respect `prefers-reduced-motion`.
- **AX event mapping**: Map UI states strictly from real events emitted by AX/ax-facade (`src/state.ts`); verify against AX docs/source rather than inventing event names.

## Acceptance Criteria

- Text contrast `>= 4.5:1`; icons and state borders `>= 3:1` in both dark and light modes.
- All five states remain distinguishable in grayscale via icon, label, and border style.
