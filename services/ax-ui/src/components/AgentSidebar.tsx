import { For, Show, createSignal } from 'solid-js';
import { IconChevronDown, IconChevronUp, IconMessage, IconPlayerPause, IconPlayerPlay, IconSend, IconSettings } from '@tabler/icons-solidjs';

export interface ChatMessage {
  id: string;
  role: 'user' | 'agent' | 'system';
  text: string;
  artifactKey?: string;
}

const AGENTS: Array<{ id: 'researcher' | 'writer' | 'pipeline'; desc: string }> = [
  { id: 'researcher', desc: 'ADK web/research agent (egress LLM)' },
  { id: 'writer', desc: 'Pi markdown synthesis agent' },
  { id: 'pipeline', desc: 'Researcher -> Writer chained actors' },
];

export function AgentSidebar(props: {
  selectedAgent: 'researcher' | 'writer' | 'pipeline';
  onSelectAgent: (a: 'researcher' | 'writer' | 'pipeline') => void;
  provider: 'openrouter' | 'google';
  onProviderChange: (p: 'openrouter' | 'google') => void;
  token: string;
  onTokenChange: (t: string) => void;
  dryRun: boolean;
  onDryRunChange: (v: boolean) => void;
  keepWarm: boolean;
  onKeepWarmChange: (v: boolean) => void;
  messages: ChatMessage[];
  busy: boolean;
  warmTaskName: string | null;
  onSend: (topic: string, prompt: string) => void;
  onTaskAction: (action: 'suspend' | 'resume') => void;
  onOpenArtifact: (key: string) => void;
  demoMode?: boolean;
}) {
  const [topic, setTopic] = createSignal('Agent Substrate');
  const [prompt, setPrompt] = createSignal('Explain zero-secret egress');
  const [showSettings, setShowSettings] = createSignal(false);
  const [showChat, setShowChat] = createSignal(false);

  const submit = (e: Event) => {
    e.preventDefault();
    if (!prompt().trim()) return;
    props.onSend(topic().trim() || 'Demo Run', prompt().trim());
    setPrompt('');
  };

  return (
    <aside class="sidebar" aria-label="Agents and Chat">
      <div class="sidebar-header" style={{ display: 'flex', 'justify-content': 'space-between', 'align-items': 'center', gap: '6px' }}>
        <strong class="sidebar-title desktop-only">Agents</strong>
        <span class="select-wrap mobile-only">
          <select
            class="select select-compact"
            aria-label="Select agent"
            value={props.selectedAgent}
            onChange={(e) => props.onSelectAgent(e.currentTarget.value as 'researcher' | 'writer' | 'pipeline')}
          >
            <For each={AGENTS}>
              {(agent) => <option value={agent.id}>{agent.id}</option>}
            </For>
          </select>
          <IconChevronDown size={14} class="select-chevron" aria-hidden="true" />
        </span>
        <div style={{ display: 'flex', 'align-items': 'center', gap: '6px' }}>
          <button
            type="button"
            class="btn mobile-only"
            aria-expanded={showChat()}
            aria-label="Toggle chat history"
            onClick={() => setShowChat((v) => !v)}
          >
            <IconMessage size={14} />
            <span>History ({props.messages.length})</span>
            {showChat() ? <IconChevronDown size={14} /> : <IconChevronUp size={14} />}
          </button>
          <button
            type="button"
            class="btn"
            aria-label="Toggle run settings"
            onClick={() => setShowSettings((v) => !v)}
          >
            <IconSettings size={14} />
            <span class="desktop-only">Options</span>
          </button>
        </div>
      </div>

      <Show when={showSettings()}>
        <div style={{ display: 'flex', 'flex-direction': 'column', gap: '6px', padding: '8px', border: '1px solid var(--border)', 'border-radius': '6px' }}>
          <label class="muted mobile-only" style={{ 'flex-direction': 'column', 'align-items': 'stretch', gap: '4px' }}>
            Run Topic
            <input
              class="input"
              aria-label="Run Topic"
              placeholder="Topic"
              value={topic()}
              onInput={(e) => setTopic(e.currentTarget.value)}
            />
          </label>
          <label class="muted">
            LLM Provider
            <span class="select-wrap" style={{ display: 'block', width: '100%' }}>
              <select
                class="select"
                value={props.provider}
                onChange={(e) => props.onProviderChange(e.currentTarget.value as 'openrouter' | 'google')}
              >
                <option value="openrouter">OpenRouter (Nemotron Free)</option>
                <option value="google">Google Gemini (gemini-3.5-flash-lite)</option>
              </select>
              <IconChevronDown size={14} class="select-chevron" aria-hidden="true" />
            </span>
          </label>
          <Show when={!props.demoMode}>
            <label class="muted">
              Bearer Token
              <input
                class="input"
                type="password"
                value={props.token}
                onInput={(e) => props.onTokenChange(e.currentTarget.value)}
              />
            </label>
            <label style={{ display: 'flex', 'align-items': 'center', gap: '6px', 'font-size': '12px' }}>
              <input
                type="checkbox"
                checked={props.dryRun}
                onChange={(e) => props.onDryRunChange(e.currentTarget.checked)}
              />
              <span>dry_run (no external LLM)</span>
            </label>
          </Show>
          <label style={{ display: 'flex', 'align-items': 'center', gap: '6px', 'font-size': '12px' }}>
            <input
              type="checkbox"
              checked={props.keepWarm}
              onChange={(e) => props.onKeepWarmChange(e.currentTarget.checked)}
            />
            <span>keep_warm (suspend after run)</span>
          </label>
        </div>
      </Show>

      <div class="sidebar-agents">
        <For each={AGENTS}>
          {(agent) => (
            <button
              type="button"
              class={`agent-card ${props.selectedAgent === agent.id ? 'selected' : ''}`}
              onClick={() => props.onSelectAgent(agent.id)}
            >
              <div style={{ 'font-weight': 600 }}>{agent.id}</div>
              <div class="muted agent-desc">{agent.desc}</div>
            </button>
          )}
        </For>
      </div>

      <Show when={props.warmTaskName}>
        {(taskName) => (
          <div style={{ display: 'flex', 'flex-direction': 'column', gap: '6px', padding: '8px', border: '1px solid var(--border)', 'border-radius': '6px' }}>
            <div class="muted">Warm task: {taskName()}</div>
            <div style={{ display: 'flex', gap: '6px' }}>
              <button type="button" class="btn" onClick={() => props.onTaskAction('suspend')}>
                <IconPlayerPause size={13} />
                <span>Suspend</span>
              </button>
              <button type="button" class="btn" onClick={() => props.onTaskAction('resume')}>
                <IconPlayerPlay size={13} />
                <span>Resume</span>
              </button>
            </div>
          </div>
        )}
      </Show>

      <hr class="divider desktop-only" />
      <div class="muted desktop-only">Chat</div>

      <div class={`chat-log ${showChat() ? 'mobile-open' : ''}`}>
        <For each={props.messages}>
          {(msg) => (
            <div class="chat-msg">
              <div class="muted" style={{ 'margin-bottom': '2px' }}>
                {msg.role}
              </div>
              <div>{msg.text}</div>
              <Show when={msg.artifactKey}>
                {(key) => (
                  <button
                    type="button"
                    class="btn"
                    style={{ 'margin-top': '6px' }}
                    onClick={() => props.onOpenArtifact(key())}
                  >
                    Open {key()}
                  </button>
                )}
              </Show>
            </div>
          )}
        </For>
      </div>

      <form onSubmit={submit} class="chat-form">
        <div class="chat-inputs">
          <label class="chat-topic-row">
            <span class="muted" style={{ 'white-space': 'nowrap' }}>Topic:</span>
            <input
              class="input"
              aria-label="Topic"
              placeholder="Topic"
              value={topic()}
              onInput={(e) => setTopic(e.currentTarget.value)}
            />
          </label>
          <textarea
            class="textarea"
            rows={2}
            placeholder="Ask the agent... (Cmd/Ctrl+Enter to send)"
            value={prompt()}
            onInput={(e) => setPrompt(e.currentTarget.value)}
            onKeyDown={(e) => {
              if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
                e.preventDefault();
                e.currentTarget.form?.requestSubmit();
              }
            }}
          />
        </div>
        <button type="submit" class="btn btn-send">
          <IconSend size={14} />
          <span>{props.busy ? 'Send (Active)' : 'Send'}</span>
        </button>
      </form>
    </aside>
  );
}
