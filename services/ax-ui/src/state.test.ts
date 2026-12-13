import test from 'node:test';
import assert from 'node:assert/strict';
import {
  applyTraceEvent,
  buildTraceState,
  createInitialTraceState,
  getHopDelayMs,
  mapAXStateToVisual,
  contrastRatio,
  DARK_TOKENS,
  LIGHT_TOKENS,
  type RunEvent,
} from './state.ts';

test('mapAXStateToVisual maps all real AX TaskState values and unknown fallback', () => {
  // Positive cases
  assert.deepEqual(mapAXStateToVisual('TASK_STATE_RUNNING'), {
    uiState: 'Running',
    label: 'Running',
    icon: 'player-play',
    borderStyle: 'solid',
    borderWidth: '1.5px',
    colorVar: 'var(--state-running)',
  });
  assert.deepEqual(mapAXStateToVisual('TASK_STATE_SUSPENDED'), {
    uiState: 'Suspended',
    label: 'Suspended',
    icon: 'player-pause',
    borderStyle: 'dashed',
    borderWidth: '1.5px',
    colorVar: 'var(--state-suspended)',
  });
  assert.deepEqual(mapAXStateToVisual('TASK_STATE_SUSPENDING'), {
    uiState: 'Suspended',
    label: 'Suspended',
    icon: 'player-pause',
    borderStyle: 'dashed',
    borderWidth: '1.5px',
    colorVar: 'var(--state-suspended)',
  });
  assert.deepEqual(mapAXStateToVisual('TASK_STATE_RESUMING'), {
    uiState: 'Resumed',
    label: 'Resumed',
    icon: 'refresh',
    borderStyle: 'solid',
    borderWidth: '1.5px',
    colorVar: 'var(--state-resumed)',
  });
  assert.deepEqual(mapAXStateToVisual('TASK_STATE_DELETING'), {
    uiState: 'Done',
    label: 'Done',
    icon: 'check',
    borderStyle: 'solid',
    borderWidth: '1.5px',
    colorVar: 'var(--state-done)',
  });
  assert.deepEqual(mapAXStateToVisual('RUN_STATE_COMPLETED'), {
    uiState: 'Done',
    label: 'Done',
    icon: 'check',
    borderStyle: 'solid',
    borderWidth: '1.5px',
    colorVar: 'var(--state-done)',
  });
  assert.deepEqual(mapAXStateToVisual('TASK_STATE_CRASHED'), {
    uiState: 'Error',
    label: 'Error',
    icon: 'x',
    borderStyle: 'solid',
    borderWidth: '1.5px',
    colorVar: 'var(--state-error)',
  });

  // Negative / Edge cases: unknown or unspecified uses --text-muted with no new hue
  for (const raw of ['', 'TASK_STATE_UNSPECIFIED', 'INVENTED_EVENT']) {
    const v = mapAXStateToVisual(raw);
    assert.equal(v.uiState, 'Queued');
    assert.equal(v.colorVar, 'var(--text-muted)');
  }
});

test('all 5 states are distinguishable in grayscale by icon, label, and borderStyle', () => {
  const states = [
    mapAXStateToVisual('TASK_STATE_RUNNING'),
    mapAXStateToVisual('TASK_STATE_SUSPENDED'),
    mapAXStateToVisual('TASK_STATE_RESUMING'),
    mapAXStateToVisual('TASK_STATE_DELETING'),
    mapAXStateToVisual('TASK_STATE_CRASHED'),
  ];
  const icons = new Set(states.map((s) => s.icon));
  const labels = new Set(states.map((s) => s.label));
  assert.equal(icons.size, 5);
  assert.equal(labels.size, 5);
  assert.equal(states[1].borderStyle, 'dashed');
});

test('applyTraceEvent preserves suspend and resume history without overwriting earlier states', () => {
  let state = createInitialTraceState();

  const ev1: RunEvent = {
    seq: 1,
    run_id: 'r1',
    ax_state: 'TASK_STATE_SUSPENDED',
    ui_state: 'Suspended',
    component: 'ax-pool',
    source: 'ax-server',
    target: 'ax-pool',
    detail: 'Created run-r1-wri',
    timestamp: '2026-12-12T10:00:00Z',
    duration_ms: 120,
  };
  const ev2: RunEvent = {
    seq: 2,
    run_id: 'r1',
    ax_state: 'TASK_STATE_RESUMING',
    ui_state: 'Resumed',
    component: 'ax-pool',
    source: 'ax-server',
    target: 'ax-pool',
    detail: 'Resuming actor',
    timestamp: '2026-12-12T10:00:01Z',
    duration_ms: 450,
  };
  const ev3: RunEvent = {
    seq: 3,
    run_id: 'r1',
    ax_state: 'TASK_STATE_RUNNING',
    ui_state: 'Running',
    component: 'ax-pool',
    source: 'ax-server',
    target: 'ax-pool',
    detail: 'Actor ready',
    timestamp: '2026-12-12T10:00:02Z',
    duration_ms: -10, // Edge: negative duration clamped to 0
  };

  state = applyTraceEvent(state, ev1);
  state = applyTraceEvent(state, ev2);
  state = applyTraceEvent(state, ev3);
  // Edge: duplicate seq ignored
  state = applyTraceEvent(state, ev2);

  assert.equal(state.history.length, 3);
  assert.deepEqual(
    state.nodeHistory['ax-pool'].map((e) => e.ui_state),
    ['Suspended', 'Resumed', 'Running'],
  );
  assert.equal(state.history[2].duration_ms, 0);
  assert.equal(state.activeEdge, 'ax-server->ax-pool');
});

test('applyTraceEvent tracks multiple concurrent actors in ax-pool simultaneously', () => {
  let state = createInitialTraceState();
  state = applyTraceEvent(state, {
    seq: 1,
    run_id: 'r1',
    task_name: 'run-r1-res',
    ax_state: 'TASK_STATE_RUNNING',
    ui_state: 'Running',
    component: 'ax-pool',
    source: 'ax-server',
    target: 'ax-pool',
    timestamp: '2026-12-12T10:00:00Z',
    duration_ms: 10,
  });
  state = applyTraceEvent(state, {
    seq: 1,
    run_id: 'r2',
    task_name: 'run-r2-wri',
    ax_state: 'TASK_STATE_RUNNING',
    ui_state: 'Running',
    component: 'ax-pool',
    source: 'ax-server',
    target: 'ax-pool',
    timestamp: '2026-12-12T10:00:01Z',
    duration_ms: 15,
  });

  assert.equal(Object.keys(state.actors).length, 2);
  assert.equal(state.actors['run-r1-res'].uiState, 'Running');
  assert.equal(state.actors['run-r2-wri'].uiState, 'Running');
});

test('applyTraceEvent reuses existing actor entry when subsequent run targets same task_name', () => {
  let state = createInitialTraceState();
  state = applyTraceEvent(state, {
    seq: 1,
    run_id: 'r1',
    task_name: 'run-r1-wri',
    ax_state: 'TASK_STATE_SUSPENDED',
    ui_state: 'Suspended',
    component: 'ax-pool',
    source: 'ax-server',
    target: 'ax-pool',
    timestamp: '2026-12-12T10:00:00Z',
    duration_ms: 10,
  });
  state = applyTraceEvent(state, {
    seq: 1,
    run_id: 'r2',
    task_name: 'run-r1-wri',
    ax_state: 'TASK_STATE_RESUMING',
    ui_state: 'Resumed',
    component: 'ax-pool',
    source: 'ax-server',
    target: 'ax-pool',
    timestamp: '2026-12-12T10:00:05Z',
    duration_ms: 20,
  });

  assert.equal(Object.keys(state.actors).length, 1);
  assert.equal(state.actors['run-r1-wri'].uiState, 'Resumed');
  assert.deepEqual(
    state.nodeHistory['ax-pool'].map((e) => e.ui_state),
    ['Suspended', 'Resumed'],
  );
});

test('getHopDelayMs respects speed and prefers-reduced-motion', () => {
  assert.equal(getHopDelayMs('1x', false), 700);
  assert.equal(getHopDelayMs('0.5x', false), 1300);
  assert.equal(getHopDelayMs('live', false), 0);
  assert.equal(getHopDelayMs('0.5x', true), 0);
});

test('WCAG contrast ratios meet >= 4.5:1 for text and >= 3:1 for state borders/icons in dark and light', () => {
  for (const [mode, t] of [
    ['dark', DARK_TOKENS],
    ['light', LIGHT_TOKENS],
  ] as const) {
    assert.ok(contrastRatio(t.text, t.bg) >= 4.5, `${mode} text on bg`);
    assert.ok(contrastRatio(t.text, t.surface) >= 4.5, `${mode} text on surface`);
    assert.ok(contrastRatio(t.textMuted, t.surface) >= 4.5, `${mode} text-muted on surface`);
    assert.ok(contrastRatio(t.onRunning, t.stateRunning) >= 4.5, `${mode} send button text`);
    for (const key of ['stateRunning', 'stateSuspended', 'stateResumed', 'stateDone', 'stateError'] as const) {
      assert.ok(contrastRatio(t[key], t.surface) >= 3.0, `${mode} ${key} on surface >= 3:1`);
    }
  }
});

test('buildTraceState reconstructs exact trace at any step cursor and clamps bounds', () => {
  const events: RunEvent[] = [
    {
      seq: 1,
      run_id: 'r1',
      ax_state: 'TASK_STATE_RUNNING',
      ui_state: 'Running',
      component: 'ax-facade',
      source: 'ax-ui',
      target: 'ax-facade',
      timestamp: '2026-12-13T10:00:00Z',
      duration_ms: 5,
    },
    {
      seq: 2,
      run_id: 'r1',
      task_name: 'run-r1-res',
      ax_state: 'TASK_STATE_RUNNING',
      ui_state: 'Running',
      component: 'ax-pool',
      source: 'ax-server',
      target: 'ax-pool',
      timestamp: '2026-12-13T10:00:01Z',
      duration_ms: 10,
    },
    {
      seq: 3,
      run_id: 'r1',
      task_name: 'run-r1-res',
      ax_state: 'TASK_STATE_SUSPENDED',
      ui_state: 'Suspended',
      component: 'ax-pool',
      source: 'ax-server',
      target: 'ax-pool',
      timestamp: '2026-12-13T10:00:02Z',
      duration_ms: 15,
    },
  ];

  const empty = buildTraceState(events, 0);
  assert.equal(empty.history.length, 0);
  assert.equal(empty.activeEdge, null);
  assert.equal(Object.keys(empty.actors).length, 0);

  const clampedNeg = buildTraceState(events, -3);
  assert.deepEqual(clampedNeg, empty);

  const stepTwo = buildTraceState(events, 2);
  assert.equal(stepTwo.history.length, 2);
  assert.equal(stepTwo.activeEdge, 'ax-server->ax-pool');
  assert.equal(stepTwo.actors['run-r1-res'].uiState, 'Running');
  assert.equal(stepTwo.nodeHistory['ax-pool'].length, 1);

  const full = buildTraceState(events, 99);
  assert.equal(full.history.length, 3);
  assert.equal(full.actors['run-r1-res'].uiState, 'Suspended');
});
