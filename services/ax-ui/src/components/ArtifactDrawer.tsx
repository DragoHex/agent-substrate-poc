import { For, Show } from 'solid-js';
import { IconDownload, IconTrash, IconX } from '@tabler/icons-solidjs';
import type { ArtifactMeta } from '../api';

export function ArtifactDrawer(props: {
  open: boolean;
  artifacts: ArtifactMeta[];
  selectedKey: string | null;
  previewText: string;
  onClose: () => void;
  onSelect: (key: string) => void;
  onDownload: (key: string) => void;
  onDelete: (key: string) => void;
}) {
  return (
    <Show when={props.open}>
      <aside class="drawer" aria-label="Central Artifact Store">
        <div style={{ display: 'flex', 'justify-content': 'space-between', 'align-items': 'center' }}>
          <strong>Central Artifacts (RustFS)</strong>
          <button type="button" class="btn" onClick={props.onClose} aria-label="Close artifacts drawer">
            <IconX size={14} />
          </button>
        </div>

        <Show when={props.artifacts.length === 0}>
          <div class="muted">No artifacts stored yet.</div>
        </Show>

        <div style={{ display: 'flex', 'flex-direction': 'column', gap: '6px' }}>
          <For each={props.artifacts}>
            {(item) => (
              <div
                class="artifact-item"
                style={{
                  display: 'flex',
                  'align-items': 'center',
                  'justify-content': 'space-between',
                  gap: '8px',
                  ...(props.selectedKey === item.key
                    ? { border: '1.5px solid var(--state-done)' }
                    : {}),
                }}
              >
                <button
                  type="button"
                  onClick={() => props.onSelect(item.key)}
                  style={{
                    flex: 1,
                    'min-width': 0,
                    background: 'transparent',
                    border: 'none',
                    padding: 0,
                    color: 'inherit',
                    'text-align': 'left',
                    cursor: 'pointer',
                  }}
                >
                  <div style={{ 'font-weight': 600, overflow: 'hidden', 'text-overflow': 'ellipsis' }}>
                    {item.key}
                  </div>
                  <div class="muted">
                    {item.agent} · {item.topic || 'untitled'} · {item.size_bytes} B
                  </div>
                </button>
                <div style={{ display: 'flex', gap: '4px', 'flex-shrink': 0 }}>
                  <button
                    type="button"
                    class="btn"
                    title={`Download ${item.key}`}
                    aria-label={`Download ${item.key}`}
                    onClick={() => props.onDownload(item.key)}
                  >
                    <IconDownload size={14} />
                  </button>
                  <button
                    type="button"
                    class="btn"
                    title={`Delete ${item.key}`}
                    aria-label={`Delete ${item.key}`}
                    onClick={() => props.onDelete(item.key)}
                  >
                    <IconTrash size={14} style={{ color: 'var(--state-error)' }} />
                  </button>
                </div>
              </div>
            )}
          </For>
        </div>

        <Show when={props.selectedKey}>
          <hr class="divider" />
          <div class="muted">Preview: {props.selectedKey}</div>
          <pre class="artifact-preview">{props.previewText || 'Loading...'}</pre>
        </Show>
      </aside>
    </Show>
  );
}
