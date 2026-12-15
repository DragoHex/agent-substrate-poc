import { For, Show, createSignal } from 'solid-js';
import {
  IconChevronDown,
  IconChevronLeft,
  IconChevronRight,
  IconChevronUp,
  IconMinus,
  IconPlayerPause,
  IconPlayerPlay,
  IconPlus,
  IconRefresh,
} from '@tabler/icons-solidjs';
import { mapAXStateToVisual, type RunEvent, type TraceState } from '../state';
import { StateBadge, StateIcon } from './StateBadge';

interface ArchNodeDef {
  id: string;
  title: string;
  subtitle: string;
  x: number;
  y: number;
  w: number;
  h: number;
}

const NODES: ArchNodeDef[] = [
  { id: 'ax-ui', title: 'ax-ui', subtitle: 'SolidJS (:30881)', x: 20, y: 42, w: 145, h: 84 },
  { id: 'ax-facade', title: 'ax-facade', subtitle: 'REST / SSE (:8080)', x: 205, y: 42, w: 175, h: 84 },
  { id: 'ax-server', title: 'ax-server', subtitle: 'Control Plane gRPC', x: 415, y: 42, w: 175, h: 84 },
  { id: 'ax-postgres', title: 'ax-postgres', subtitle: 'Task & Snapshot DB', x: 415, y: 152, w: 175, h: 64 },
  { id: 'ax-pool', title: 'ax-pool Actor', subtitle: 'gVisor Sandbox', x: 650, y: 42, w: 235, h: 112 },
  { id: 'ate-registry', title: 'ate-registry', subtitle: 'OCI Images (:5000)', x: 935, y: 42, w: 175, h: 84 },
  { id: 'atenet-router', title: 'atenet-router', subtitle: 'mTLS :443 Ingress', x: 205, y: 260, w: 175, h: 72 },
  { id: 'ate-idp-server', title: 'ate-idp-server', subtitle: 'SPIFFE / mTLS Certs', x: 205, y: 368, w: 175, h: 68 },
  { id: 'ate-api-server', title: 'ate-api-server', subtitle: 'Substrate + atelet', x: 415, y: 260, w: 175, h: 72 },
  { id: 'rustfs', title: 'rustfs', subtitle: 'Central Artifacts (S3)', x: 415, y: 368, w: 175, h: 68 },
  { id: 'atenet-egress', title: 'atenet-egress', subtitle: 'MITM + Secret Swap', x: 650, y: 260, w: 220, h: 84 },
  { id: 'llm', title: 'External LLM API', subtitle: 'OpenRouter / Gemini', x: 935, y: 260, w: 175, h: 84 },
];

const EDGES: Array<{ id: string; d: string; label: string; lx: number; ly: number }> = [
  { id: 'ax-ui->ax-facade', d: 'M 165 78 L 205 78', label: 'SSE', lx: 185, ly: 70 },
  { id: 'ax-facade->ax-ui', d: 'M 205 98 L 165 98', label: 'Done', lx: 185, ly: 112 },
  { id: 'ax-facade->ax-server', d: 'M 380 84 L 415 84', label: 'gRPC', lx: 397, ly: 76 },
  { id: 'ax-server->ax-postgres', d: 'M 502 126 L 502 152', label: 'SQL', lx: 520, ly: 143 },
  { id: 'ax-server->ate-api-server', d: 'M 590 104 L 616 104 L 616 286 L 590 286', label: 'Schedule', lx: 616, ly: 204 },
  { id: 'ate-idp-server->ate-api-server', d: 'M 380 392 L 396 392 L 396 308 L 415 308', label: 'JWT / CA', lx: 396, ly: 350 },
  { id: 'ate-idp-server->atenet-router', d: 'M 292 368 L 292 332', label: 'SPIFFE', lx: 270, ly: 354 },
  { id: 'ate-api-server->ax-pool', d: 'M 590 274 L 650 132', label: 'atelet', lx: 632, ly: 214 },
  { id: 'ax-server->ax-pool', d: 'M 590 84 L 650 84', label: 'TaskState', lx: 620, ly: 76 },
  { id: 'ax-pool->ate-registry', d: 'M 885 74 L 935 74', label: 'Fetch', lx: 910, ly: 66 },
  { id: 'ate-registry->ax-pool', d: 'M 935 96 L 885 96', label: 'Pull', lx: 910, ly: 110 },
  { id: 'ax-facade->atenet-router', d: 'M 288 126 L 288 260', label: 'mTLS', lx: 268, ly: 196 },
  { id: 'atenet-router->ax-facade', d: 'M 310 260 L 310 126', label: 'Output', lx: 330, ly: 196 },
  { id: 'atenet-router->ax-pool', d: 'M 380 280 Q 516 212 650 116', label: 'ateenv', lx: 516, ly: 204 },
  { id: 'ax-pool->atenet-router', d: 'M 650 132 Q 530 232 380 298', label: 'Reply', lx: 540, ly: 232 },
  { id: 'ax-pool->atenet-egress', d: 'M 750 154 L 750 260', label: 'Egress', lx: 726, ly: 204 },
  { id: 'atenet-egress->ax-pool', d: 'M 774 260 L 774 154', label: 'Resp', lx: 794, ly: 204 },
  { id: 'atenet-egress->llm', d: 'M 870 292 L 935 292', label: 'HTTPS', lx: 902, ly: 284 },
  { id: 'llm->atenet-egress', d: 'M 935 314 L 870 314', label: 'LLM', lx: 902, ly: 328 },
  { id: 'ax-facade->rustfs', d: 'M 355 126 L 355 215 L 404 215 L 404 412 L 415 412', label: 'S3', lx: 376, ly: 208 },
  { id: 'rustfs->ax-facade', d: 'M 415 396 L 372 396 L 372 126', label: 'Read', lx: 386, ly: 230 },
  { id: 'rustfs->ate-api-server', d: 'M 490 368 L 490 332', label: 'Restore', lx: 468, ly: 353 },
  { id: 'ate-api-server->rustfs', d: 'M 514 332 L 514 368', label: 'Snapshot', lx: 538, ly: 353 },
  { id: 'ax-pool->ax-facade', d: 'M 650 106 L 380 106', label: 'Output', lx: 515, ly: 100 },
];

function latestEventFor(trace: TraceState, id: string): RunEvent | undefined {
  const list = trace.nodeHistory[id];
  return list && list.length > 0 ? list[list.length - 1] : undefined;
}

export interface ArchCanvasProps {
  trace: TraceState;
  warmTaskName: string | null;
  demoMode?: boolean;
  paused?: boolean;
  stepIndex?: number;
  totalSteps?: number;
  onTogglePause?: () => void;
  onStepBack?: () => void;
  onStepForward?: () => void;
}

export function ArchCanvas(props: ArchCanvasProps) {
  const [traceOpenMobile, setTraceOpenMobile] = createSignal(false);
  const [zoom, setZoom] = createSignal(1);
  const [pan, setPan] = createSignal({ x: 0, y: 0 });
  const [dragging, setDragging] = createSignal(false);

  let viewportRef: HTMLDivElement | undefined;
  const pointers = new Map<number, { x: number; y: number }>();
  let pinchStart: { dist: number; zoom: number } | null = null;

  const clampZoom = (z: number) => Math.min(3, Math.max(0.5, Number(z.toFixed(2))));

  const applyZoom = (next: number) => {
    const clamped = clampZoom(next);
    const prev = zoom();
    if (clamped === prev) return;
    if (viewportRef) {
      const rect = viewportRef.getBoundingClientRect();
      const cx = rect.width / 2;
      const cy = rect.height / 2;
      const ratio = clamped / prev;
      setPan((p) => ({
        x: cx - (cx - p.x) * ratio,
        y: cy - (cy - p.y) * ratio,
      }));
    }
    setZoom(clamped);
  };

  const zoomBy = (delta: number) => applyZoom(zoom() + delta);
  const resetView = () => {
    setZoom(1);
    setPan({ x: 0, y: 0 });
  };

  const pointerDist = () => {
    const pts = Array.from(pointers.values());
    if (pts.length < 2) return 0;
    return Math.hypot(pts[1].x - pts[0].x, pts[1].y - pts[0].y);
  };

  const canPanZoom = () =>
    (typeof window !== 'undefined' &&
      (window.matchMedia('(max-width: 768px)').matches ||
        window.matchMedia('(hover: none) and (pointer: coarse)').matches)) ||
    zoom() !== 1;

  const onPointerDown = (e: PointerEvent & { currentTarget: HTMLDivElement }) => {
    if (!canPanZoom()) return;
    e.currentTarget.setPointerCapture?.(e.pointerId);
    pointers.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (pointers.size === 1) {
      setDragging(true);
      pinchStart = null;
    } else if (pointers.size === 2) {
      setDragging(false);
      pinchStart = { dist: pointerDist(), zoom: zoom() };
    }
  };

  const onPointerMove = (e: PointerEvent) => {
    const prev = pointers.get(e.pointerId);
    if (!prev) return;
    const dx = e.clientX - prev.x;
    const dy = e.clientY - prev.y;
    pointers.set(e.pointerId, { x: e.clientX, y: e.clientY });

    if (pointers.size === 1) {
      setPan((p) => ({ x: p.x + dx, y: p.y + dy }));
    } else if (pointers.size === 2 && pinchStart && pinchStart.dist > 0) {
      const dist = pointerDist();
      applyZoom(pinchStart.zoom * (dist / pinchStart.dist));
      setPan((p) => ({ x: p.x + dx * 0.5, y: p.y + dy * 0.5 }));
    }
  };

  const onPointerUp = (e: PointerEvent) => {
    pointers.delete(e.pointerId);
    if (pointers.size < 2) pinchStart = null;
    if (pointers.size === 0) setDragging(false);
  };

  const activeVisual = () => {
    const activeComp = props.trace.activeComponent;
    if (!activeComp) return mapAXStateToVisual('');
    const ev = latestEventFor(props.trace, activeComp);
    return mapAXStateToVisual(ev?.ax_state ?? '');
  };

  return (
    <div style={{ display: 'flex', 'flex-direction': 'column', flex: 1, overflow: 'hidden' }}>
      <div class="diagram-wrap">
        <div
          ref={viewportRef}
          class={`diagram-viewport ${dragging() ? 'dragging' : ''}`}
          onPointerDown={onPointerDown}
          onPointerMove={onPointerMove}
          onPointerUp={onPointerUp}
          onPointerCancel={onPointerUp}
        >
          <div
            class="diagram-stage"
            style={{
              width: `${zoom() * 100}%`,
              height: `${zoom() * 100}%`,
              transform: pan().x === 0 && pan().y === 0 ? undefined : `translate3d(${pan().x}px, ${pan().y}px, 0)`,
            }}
          >
            <svg class="arch-svg" viewBox="0 0 1145 462" role="img" aria-label="Live AX Architecture">
          {/* Decorative trust-boundary boxes using --border only */}
          <rect x="190" y="16" width="415" height="210" rx="8" fill="none" stroke="var(--border)" stroke-dasharray="4 4" />
          <text x="200" y="31" fill="var(--text-muted)" font-size="11">ax-system (Control Plane)</text>

          <rect x="635" y="16" width="490" height="210" rx="8" fill="none" stroke="var(--border)" stroke-dasharray="4 4" />
          <text x="645" y="31" fill="var(--text-muted)" font-size="11">default (gVisor Pool &amp; OCI Registry)</text>

          <rect x="190" y="234" width="695" height="214" rx="8" fill="none" stroke="var(--border)" stroke-dasharray="4 4" />
          <text x="200" y="249" fill="var(--text-muted)" font-size="11">ate-system (Substrate Control Plane, mTLS Ingress, Zero-Secret Egress &amp; RustFS)</text>

          <For each={EDGES}>
            {(edge) => {
              const isActive = () => props.trace.activeEdge === edge.id;
              return (
                <g>
                  <path
                    d={edge.d}
                    class={isActive() ? 'edge-active' : 'edge-idle'}
                    style={isActive() ? { stroke: activeVisual().colorVar } : undefined}
                  />
                  <text x={edge.lx} y={edge.ly} text-anchor="middle" fill="var(--text-muted)" font-size="10">
                    {edge.label}
                  </text>
                </g>
              );
            }}
          </For>

          <For each={NODES}>
            {(node) => {
              const ev = () => latestEventFor(props.trace, node.id);
              const spec = () => mapAXStateToVisual(ev()?.ax_state ?? '');
              const trail = () => props.trace.nodeHistory[node.id] ?? [];
              return (
                <foreignObject x={node.x} y={node.y} width={node.w} height={node.h}>
                  <div
                    style={{
                      width: '100%',
                      height: '100%',
                      background: 'var(--surface)',
                      color: 'var(--text)',
                      'border-radius': '8px',
                      padding: '8px 10px',
                      border: `${spec().borderWidth} ${spec().borderStyle} ${spec().colorVar}`,
                      display: 'flex',
                      'flex-direction': 'column',
                      'justify-content': 'space-between',
                    }}
                  >
                    <div style={{ display: 'flex', 'justify-content': 'space-between', 'align-items': 'center' }}>
                      <strong style={{ 'font-size': '13px' }}>{node.title}</strong>
                      <StateIcon spec={spec()} size={15} />
                    </div>
                    <div class="muted">
                      {node.id === 'ax-pool'
                        ? `${Object.keys(props.trace.actors).length || 0} actor(s) tracked`
                        : node.subtitle}
                    </div>
                    <Show when={node.id === 'ax-pool' && Object.keys(props.trace.actors).length > 0}>
                      <div style={{ display: 'flex', 'flex-wrap': 'wrap', gap: '4px' }}>
                        <For each={Object.values(props.trace.actors)}>
                          {(actor) => {
                            const aSpec = mapAXStateToVisual(actor.axState);
                            return (
                              <span
                                class="state-pill"
                                style={{
                                  border: `${aSpec.borderWidth} ${aSpec.borderStyle} ${aSpec.colorVar}`,
                                  padding: '1px 5px',
                                  'font-size': '10px',
                                }}
                              >
                                <StateIcon spec={aSpec} size={10} />
                                <span>{actor.taskName}</span>
                              </span>
                            );
                          }}
                        </For>
                      </div>
                    </Show>
                    <div style={{ display: 'flex', 'align-items': 'center', 'justify-content': 'space-between', 'font-size': '11px' }}>
                      <span>{spec().label}</span>
                      <Show when={trail().length > 1}>
                        <span class="muted">{trail().length} states</span>
                      </Show>
                    </div>
                  </div>
                </foreignObject>
              );
            }}
          </For>
            </svg>
          </div>
        </div>
        <div class="zoom-controls mobile-only" role="region" aria-label="Visualiser zoom controls">
          <button type="button" class="btn" onClick={() => zoomBy(-0.25)} aria-label="Zoom out" title="Zoom out">
            <IconMinus size={14} />
          </button>
          <button type="button" class="btn" onClick={resetView} aria-label="Reset zoom and position" title="Reset view">
            <IconRefresh size={13} />
            <span class="zoom-readout">{Math.round(zoom() * 100)}%</span>
          </button>
          <button type="button" class="btn" onClick={() => zoomBy(0.25)} aria-label="Zoom in" title="Zoom in">
            <IconPlus size={14} />
          </button>
        </div>
        <Show when={props.demoMode}>
          <div class="playback-controls" role="region" aria-label="Flow playback controls">
            <button
              type="button"
              class="btn"
              onClick={() => props.onTogglePause?.()}
              aria-label={props.paused ? 'Resume visualiser (Space)' : 'Pause visualiser (Space)'}
              title={props.paused ? 'Resume visualiser (Space)' : 'Pause visualiser (Space)'}
            >
              {props.paused ? <IconPlayerPlay size={14} /> : <IconPlayerPause size={14} />}
              <span>{props.paused ? 'Resume' : 'Pause'}</span>
            </button>
            <button
              type="button"
              class="btn"
              disabled={(props.stepIndex ?? 0) <= 0}
              onClick={() => props.onStepBack?.()}
              aria-label="Step backward (Left Arrow)"
              title="Step backward (Left Arrow)"
            >
              <IconChevronLeft size={14} />
            </button>
            <button
              type="button"
              class="btn"
              disabled={(props.stepIndex ?? 0) >= (props.totalSteps ?? 0)}
              onClick={() => props.onStepForward?.()}
              aria-label="Step forward (Right Arrow)"
              title="Step forward (Right Arrow)"
            >
              <IconChevronRight size={14} />
            </button>
            <span class="muted playback-counter" aria-label="Playback step counter">
              {props.stepIndex ?? 0} / {props.totalSteps ?? 0}
            </span>
          </div>
        </Show>
      </div>

      <div class={`trace-panel ${traceOpenMobile() ? 'mobile-open' : ''}`} aria-label="Trace History">
        <div class="trace-header" style={{ display: 'flex', 'justify-content': 'space-between', 'align-items': 'center', 'margin-bottom': '6px' }}>
          <strong>Trace History (non-overwriting)</strong>
          <div style={{ display: 'flex', 'align-items': 'center', gap: '6px' }}>
            <span class="muted">{props.trace.history.length} events</span>
            <button
              type="button"
              class="btn mobile-only"
              aria-expanded={traceOpenMobile()}
              aria-label="Toggle trace history"
              onClick={() => setTraceOpenMobile((v) => !v)}
            >
              {traceOpenMobile() ? <IconChevronDown size={14} /> : <IconChevronUp size={14} />}
            </button>
          </div>
        </div>
        <div class="trace-list">
          <Show when={props.trace.history.length === 0}>
            <div class="muted">Send a prompt in the chat window to observe live AX TaskState transitions.</div>
          </Show>
          <For each={[...props.trace.history].reverse()}>
            {(ev) => {
              const spec = mapAXStateToVisual(ev.ax_state);
              return (
                <div class="trace-row">
                  <StateBadge spec={spec} />
                  <strong>{ev.component}</strong>
                  <span class="muted" style={{ overflow: 'hidden', 'text-overflow': 'ellipsis', 'white-space': 'nowrap' }}>
                    {ev.detail || ev.ax_state}
                  </span>
                  <span class="muted trace-time">{new Date(ev.timestamp).toLocaleTimeString()}</span>
                  <span class="muted" style={{ 'text-align': 'right' }}>{ev.duration_ms} ms</span>
                </div>
              );
            }}
          </For>
        </div>
      </div>
    </div>
  );
}
