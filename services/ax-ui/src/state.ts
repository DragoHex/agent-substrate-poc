export type UIState = 'Queued' | 'Running' | 'Suspended' | 'Resumed' | 'Done' | 'Error';
export type TablerIconName = 'clock' | 'player-play' | 'player-pause' | 'refresh' | 'check' | 'x';
export type SpeedMode = '1x' | '0.5x' | 'live';

export interface RunEvent {
  seq: number;
  run_id: string;
  task_name?: string;
  ax_state: string;
  ui_state: UIState;
  component: string;
  source?: string;
  target?: string;
  detail?: string;
  timestamp: string;
  duration_ms: number;
}

export interface VisualStateSpec {
  uiState: UIState;
  label: string;
  icon: TablerIconName;
  borderStyle: 'solid' | 'dashed';
  borderWidth: '1.5px';
  colorVar: string;
}

export interface ActorSnapshot {
  taskName: string;
  axState: string;
  uiState: UIState;
  updatedAt: string;
}

export interface TraceState {
  history: RunEvent[];
  nodeHistory: Record<string, RunEvent[]>;
  actors: Record<string, ActorSnapshot>;
  activeEdge: string | null;
  activeComponent: string | null;
}

export const DARK_TOKENS = {
  bg: '#0F172A',
  surface: '#1E293B',
  text: '#E2E8F0',
  textMuted: '#94A3B8',
  border: '#334155',
  stateRunning: '#38BDF8',
  stateSuspended: '#FBBF24',
  stateResumed: '#A78BFA',
  stateDone: '#34D399',
  stateError: '#F87171',
  onRunning: '#0F172A',
} as const;

export const LIGHT_TOKENS = {
  bg: '#F8FAFC',
  surface: '#FFFFFF',
  text: '#0F172A',
  textMuted: '#475569',
  border: '#E2E8F0',
  stateRunning: '#0369A1',
  stateSuspended: '#B45309',
  stateResumed: '#6D28D9',
  stateDone: '#047857',
  stateError: '#B91C1C',
  onRunning: '#FFFFFF',
} as const;

export function mapAXStateToVisual(axState: string): VisualStateSpec {
  switch (axState) {
    case 'TASK_STATE_RUNNING':
      return {
        uiState: 'Running',
        label: 'Running',
        icon: 'player-play',
        borderStyle: 'solid',
        borderWidth: '1.5px',
        colorVar: 'var(--state-running)',
      };
    case 'TASK_STATE_SUSPENDED':
    case 'TASK_STATE_SUSPENDING':
      return {
        uiState: 'Suspended',
        label: 'Suspended',
        icon: 'player-pause',
        borderStyle: 'dashed',
        borderWidth: '1.5px',
        colorVar: 'var(--state-suspended)',
      };
    case 'TASK_STATE_RESUMING':
    case 'TASK_STATE_REVERTING':
      return {
        uiState: 'Resumed',
        label: 'Resumed',
        icon: 'refresh',
        borderStyle: 'solid',
        borderWidth: '1.5px',
        colorVar: 'var(--state-resumed)',
      };
    case 'TASK_STATE_DELETING':
    case 'RUN_STATE_COMPLETED':
      return {
        uiState: 'Done',
        label: 'Done',
        icon: 'check',
        borderStyle: 'solid',
        borderWidth: '1.5px',
        colorVar: 'var(--state-done)',
      };
    case 'TASK_STATE_CRASHED':
      return {
        uiState: 'Error',
        label: 'Error',
        icon: 'x',
        borderStyle: 'solid',
        borderWidth: '1.5px',
        colorVar: 'var(--state-error)',
      };
    default:
      return {
        uiState: 'Queued',
        label: 'Idle',
        icon: 'clock',
        borderStyle: 'solid',
        borderWidth: '1.5px',
        colorVar: 'var(--text-muted)',
      };
  }
}

export function createInitialTraceState(): TraceState {
  return {
    history: [],
    nodeHistory: {},
    actors: {},
    activeEdge: null,
    activeComponent: null,
  };
}

export function applyTraceEvent(prev: TraceState, ev: RunEvent): TraceState {
  if (prev.history.some((item) => item.run_id === ev.run_id && item.seq === ev.seq)) {
    return prev;
  }
  const normalized: RunEvent = {
    ...ev,
    duration_ms: ev.duration_ms < 0 ? 0 : ev.duration_ms,
  };
  const existingNode = prev.nodeHistory[normalized.component] ?? [];
  const nextActors = { ...prev.actors };
  if (normalized.task_name) {
    nextActors[normalized.task_name] = {
      taskName: normalized.task_name,
      axState: normalized.ax_state,
      uiState: normalized.ui_state,
      updatedAt: normalized.timestamp,
    };
  }
  return {
    history: [...prev.history, normalized],
    nodeHistory: {
      ...prev.nodeHistory,
      [normalized.component]: [...existingNode, normalized],
    },
    actors: nextActors,
    activeEdge:
      normalized.source && normalized.target ? `${normalized.source}->${normalized.target}` : null,
    activeComponent: normalized.component,
  };
}

export function buildTraceState(events: readonly RunEvent[], count = events.length): TraceState {
  const limit = Math.max(0, Math.min(count, events.length));
  let state = createInitialTraceState();
  for (let i = 0; i < limit; i++) {
    state = applyTraceEvent(state, events[i]);
  }
  return state;
}

export function getHopDelayMs(speed: SpeedMode, prefersReducedMotion: boolean): number {
  if (prefersReducedMotion || speed === 'live') {
    return 0;
  }
  return speed === '0.5x' ? 1300 : 700;
}

function relativeLuminance(hex: string): number {
  const clean = hex.replace('#', '');
  const r = parseInt(clean.slice(0, 2), 16) / 255;
  const g = parseInt(clean.slice(2, 4), 16) / 255;
  const b = parseInt(clean.slice(4, 6), 16) / 255;
  const toLinear = (c: number) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4);
  return 0.2126 * toLinear(r) + 0.7152 * toLinear(g) + 0.0722 * toLinear(b);
}

export function contrastRatio(fgHex: string, bgHex: string): number {
  const l1 = relativeLuminance(fgHex);
  const l2 = relativeLuminance(bgHex);
  const lighter = Math.max(l1, l2);
  const darker = Math.min(l1, l2);
  return (lighter + 0.05) / (darker + 0.05);
}
