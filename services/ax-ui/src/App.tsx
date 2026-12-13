import { createEffect, createSignal, onCleanup, onMount } from 'solid-js';
import { IconFiles, IconMoon, IconSun } from '@tabler/icons-solidjs';
import {
  createRun,
  deleteArtifact,
  getArtifactContent,
  getRun,
  isDemoMode,
  listArtifacts,
  subscribeRunEvents,
  taskLifecycleAction,
  type ArtifactMeta,
} from './api';
import {
  applyTraceEvent,
  createInitialTraceState,
  getHopDelayMs,
  type RunEvent,
  type SpeedMode,
} from './state';
import { AgentSidebar, type ChatMessage } from './components/AgentSidebar';
import { ArchCanvas } from './components/ArchCanvas';
import { ArtifactDrawer } from './components/ArtifactDrawer';

export function App() {
  const demoMode = isDemoMode();
  const [selectedAgent, setSelectedAgent] = createSignal<'researcher' | 'writer' | 'pipeline'>('writer');
  const [provider, setProvider] = createSignal<'openrouter' | 'google'>('google');
  const [token, setToken] = createSignal('poc-facade-token');
  const [dryRun, setDryRun] = createSignal(!demoMode);
  const [keepWarm, setKeepWarm] = createSignal(true);
  const [speed, setSpeed] = createSignal<SpeedMode>(demoMode ? '0.5x' : '1x');
  const [theme, setTheme] = createSignal<'light' | 'dark'>(
    typeof window !== 'undefined' && window.matchMedia('(prefers-color-scheme: dark)').matches
      ? 'dark'
      : 'light',
  );
  const [trace, setTrace] = createSignal(createInitialTraceState());
  const [messages, setMessages] = createSignal<ChatMessage[]>([
    { id: 'intro', role: 'system', text: 'Select an agent and send a prompt to watch live AX execution.' },
  ]);
  const [busy, setBusy] = createSignal(false);
  const [currentRunId, setCurrentRunId] = createSignal<string | null>(null);
  const [warmTasks, setWarmTasks] = createSignal<Record<string, string>>({});
  const warmTaskName = () => warmTasks()[selectedAgent()] ?? null;

  const [drawerOpen, setDrawerOpen] = createSignal(false);
  const [artifacts, setArtifacts] = createSignal<ArtifactMeta[]>([]);
  const [selectedArtifact, setSelectedArtifact] = createSignal<string | null>(null);
  const [artifactPreview, setArtifactPreview] = createSignal('');

  const eventQueue: RunEvent[] = [];
  let draining = false;
  let unsubSSE: (() => void) | null = null;

  const prefersReducedMotion = () =>
    typeof window !== 'undefined' && window.matchMedia('(prefers-reduced-motion: reduce)').matches;

  createEffect(() => {
    document.documentElement.setAttribute('data-theme', theme());
  });

  const refreshArtifacts = async () => {
    try {
      const items = await listArtifacts(token());
      setArtifacts(items);
    } catch {
      // ignore if facade unreachable on initial load
    }
  };

  onMount(() => {
    void refreshArtifacts();
  });

  onCleanup(() => {
    unsubSSE?.();
  });

  const drainQueue = async () => {
    if (draining) return;
    draining = true;
    while (eventQueue.length > 0) {
      const next = eventQueue.shift()!;
      setTrace((prev) => applyTraceEvent(prev, next));
      const delay = getHopDelayMs(speed(), prefersReducedMotion());
      if (delay > 0) {
        await new Promise((r) => setTimeout(r, delay));
      }
    }
    draining = false;
  };

  const enqueueEvent = (ev: RunEvent) => {
    eventQueue.push(ev);
    void drainQueue();
  };

  const openArtifact = async (key: string) => {
    setSelectedArtifact(key);
    setDrawerOpen(true);
    setArtifactPreview('Loading...');
    try {
      const md = await getArtifactContent(token(), key);
      setArtifactPreview(md);
    } catch (err) {
      setArtifactPreview(String(err));
    }
  };

  const downloadArtifact = async (key: string) => {
    try {
      const md = await getArtifactContent(token(), key);
      const blob = new Blob([md], { type: 'text/markdown;charset=utf-8' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = key;
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
    } catch (err) {
      setArtifactPreview(String(err));
    }
  };

  const removeArtifact = async (key: string) => {
    try {
      await deleteArtifact(token(), key);
      if (selectedArtifact() === key) {
        setSelectedArtifact(null);
        setArtifactPreview('');
      }
      await refreshArtifacts();
    } catch (err) {
      setArtifactPreview(String(err));
    }
  };

  const handleSend = async (topic: string, prompt: string) => {
    const agent = selectedAgent();
    const reuseTask = keepWarm() && agent !== 'pipeline' ? warmTasks()[agent] : undefined;
    setBusy(true);
    setMessages((m) => [...m, { id: String(Date.now()), role: 'user', text: `[${agent}] ${topic}: ${prompt}` }]);
    unsubSSE?.();

    try {
      const accepted = await createRun(token(), {
        agent,
        topic,
        prompt,
        provider: provider(),
        dry_run: dryRun(),
        keep_warm: keepWarm(),
        ...(reuseTask ? { task_name: reuseTask } : {}),
      });
      setCurrentRunId(accepted.run_id);

      unsubSSE = subscribeRunEvents(
        token(),
        accepted.run_id,
        enqueueEvent,
        () => {
          // stream closed or errored
        },
      );

      // Poll run record for final markdown output & warm task_name
      const deadline = Date.now() + 180_000;
      while (Date.now() < deadline) {
        const rec = await getRun(token(), accepted.run_id);
        if (rec.task_name) {
          setWarmTasks((prev) => {
            const next = { ...prev };
            if (keepWarm()) {
              next[agent] = rec.task_name!;
            } else {
              delete next[agent];
            }
            return next;
          });
        }
        if (rec.status === 'succeeded') {
          setMessages((m) => [
            ...m,
            {
              id: `${accepted.run_id}-done`,
              role: 'agent',
              text: rec.output || '(empty output)',
              artifactKey: rec.artifact_key,
            },
          ]);
          void refreshArtifacts();
          break;
        }
        if (rec.status === 'failed') {
          setMessages((m) => [
            ...m,
            { id: `${accepted.run_id}-err`, role: 'system', text: `Error: ${rec.error || 'run failed'}` },
          ]);
          break;
        }
        await new Promise((r) => setTimeout(r, 400));
      }
    } catch (err) {
      setMessages((m) => [...m, { id: String(Date.now()), role: 'system', text: String(err) }]);
    } finally {
      setBusy(false);
    }
  };

  const handleTaskAction = async (action: 'suspend' | 'resume') => {
    const task = warmTaskName();
    if (!task) return;
    try {
      const res = await taskLifecycleAction(token(), task, action, currentRunId() ?? undefined);
      enqueueEvent({
        seq: Date.now(),
        run_id: currentRunId() ?? 'manual',
        ax_state: res.ax_state,
        ui_state: res.ui_state as RunEvent['ui_state'],
        component: 'ax-pool',
        source: 'ax-server',
        target: 'ax-pool',
        detail: `Manual ${action}: ${res.task} -> ${res.ax_state}`,
        timestamp: new Date().toISOString(),
        duration_ms: 0,
      });
    } catch (err) {
      setMessages((m) => [...m, { id: String(Date.now()), role: 'system', text: String(err) }]);
    }
  };

  return (
    <div class="layout">
      <AgentSidebar
        selectedAgent={selectedAgent()}
        onSelectAgent={setSelectedAgent}
        provider={provider()}
        onProviderChange={setProvider}
        token={token()}
        onTokenChange={setToken}
        dryRun={dryRun()}
        onDryRunChange={setDryRun}
        keepWarm={keepWarm()}
        onKeepWarmChange={setKeepWarm}
        messages={messages()}
        busy={busy()}
        warmTaskName={warmTaskName()}
        onSend={handleSend}
        onTaskAction={handleTaskAction}
        onOpenArtifact={openArtifact}
        demoMode={demoMode}
      />

      <main class="canvas-pane">
        <header class="header-bar">
          <div>
            <strong>Agent Substrate + AX Live Flow</strong>
            {demoMode && <span class="muted" style={{ 'margin-left': '8px' }}>(Static Demo)</span>}
            <span class="muted" style={{ 'margin-left': '10px' }}>
              {currentRunId() ? `run: ${currentRunId()}` : 'idle'}
            </span>
          </div>

          <div class="header-actions">
            <label class="muted" style={{ display: 'inline-flex', 'align-items': 'center', gap: '6px' }}>
              <span>Pace</span>
              <select
                class="select"
                style={{ width: 'auto' }}
                value={speed()}
                onChange={(e) => setSpeed(e.currentTarget.value as SpeedMode)}
              >
                <option value="1x">1x (700ms)</option>
                <option value="0.5x">0.5x (1300ms)</option>
                <option value="live">Live (0ms)</option>
              </select>
            </label>

            <button
              type="button"
              class="btn"
              onClick={() => setTheme((t) => (t === 'dark' ? 'light' : 'dark'))}
              aria-label="Toggle color theme"
            >
              {theme() === 'dark' ? <IconSun size={14} /> : <IconMoon size={14} />}
              <span>{theme() === 'dark' ? 'Light' : 'Dark'}</span>
            </button>

            <button
              type="button"
              class="btn"
              onClick={() => {
                void refreshArtifacts();
                setDrawerOpen((o) => !o);
              }}
            >
              <IconFiles size={14} />
              <span>Artifacts ({artifacts().length})</span>
            </button>
          </div>
        </header>

        <ArchCanvas trace={trace()} warmTaskName={warmTaskName()} />

        <ArtifactDrawer
          open={drawerOpen()}
          artifacts={artifacts()}
          selectedKey={selectedArtifact()}
          previewText={artifactPreview()}
          onClose={() => setDrawerOpen(false)}
          onSelect={openArtifact}
          onDownload={downloadArtifact}
          onDelete={removeArtifact}
        />
      </main>
    </div>
  );
}
