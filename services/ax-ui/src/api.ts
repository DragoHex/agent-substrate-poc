import type { RunEvent } from './state';
import {
  demoCreateRun,
  demoDeleteArtifact,
  demoGetArtifactContent,
  demoGetRun,
  demoListArtifacts,
  demoSubscribeRunEvents,
  demoTaskLifecycleAction,
} from './demo';

export function isDemoMode(): boolean {
  return import.meta.env?.VITE_DEMO_MODE !== 'false';
}

export interface RunRequest {
  agent: 'researcher' | 'writer' | 'pipeline';
  topic: string;
  prompt: string;
  provider?: 'openrouter' | 'google';
  dry_run: boolean;
  keep_warm: boolean;
  task_name?: string;
}

export interface RunRecord {
  run_id: string;
  status: 'pending' | 'running' | 'succeeded' | 'failed';
  agent: string;
  task_name?: string;
  output?: string;
  artifact_key?: string;
  error?: string;
}

export interface ArtifactMeta {
  key: string;
  run_id: string;
  agent: string;
  topic: string;
  size_bytes: number;
  created_at: string;
}

export async function createRun(token: string, req: RunRequest): Promise<{ run_id: string }> {
  if (isDemoMode()) return demoCreateRun(req);
  const res = await fetch('/api/runs', {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${token}`,
    },
    body: JSON.stringify(req),
  });
  if (!res.ok) {
    throw new Error(`POST /runs failed (${res.status}): ${await res.text()}`);
  }
  return res.json();
}

export async function getRun(token: string, runId: string): Promise<RunRecord> {
  if (isDemoMode()) return demoGetRun(runId);
  const res = await fetch(`/api/runs/${encodeURIComponent(runId)}`, {
    headers: { Authorization: `Bearer ${token}` },
  });
  if (!res.ok) {
    throw new Error(`GET /runs/${runId} failed (${res.status})`);
  }
  return res.json();
}

export async function listArtifacts(token: string): Promise<ArtifactMeta[]> {
  if (isDemoMode()) return demoListArtifacts();
  const res = await fetch('/api/artifacts', {
    headers: { Authorization: `Bearer ${token}` },
  });
  if (!res.ok) {
    throw new Error(`GET /artifacts failed (${res.status})`);
  }
  return res.json();
}

export async function getArtifactContent(token: string, key: string): Promise<string> {
  if (isDemoMode()) return demoGetArtifactContent(key);
  const res = await fetch(`/api/artifacts/${encodeURIComponent(key)}`, {
    headers: { Authorization: `Bearer ${token}` },
  });
  if (!res.ok) {
    throw new Error(`GET /artifacts/${key} failed (${res.status})`);
  }
  return res.text();
}

export async function deleteArtifact(token: string, key: string): Promise<void> {
  if (isDemoMode()) return demoDeleteArtifact(key);
  const res = await fetch(`/api/artifacts/${encodeURIComponent(key)}`, {
    method: 'DELETE',
    headers: { Authorization: `Bearer ${token}` },
  });
  if (!res.ok) {
    throw new Error(`DELETE /artifacts/${key} failed (${res.status})`);
  }
}

export async function taskLifecycleAction(
  token: string,
  taskName: string,
  action: 'suspend' | 'resume',
  runId?: string,
): Promise<{ task: string; ax_state: string; ui_state: string }> {
  if (isDemoMode()) return demoTaskLifecycleAction(taskName, action);
  const qs = runId ? `?run_id=${encodeURIComponent(runId)}` : '';
  const res = await fetch(`/api/tasks/${encodeURIComponent(taskName)}/${action}${qs}`, {
    method: 'POST',
    headers: { Authorization: `Bearer ${token}` },
  });
  if (!res.ok) {
    throw new Error(`POST /tasks/${taskName}/${action} failed (${res.status}): ${await res.text()}`);
  }
  return res.json();
}

export function subscribeRunEvents(
  token: string,
  runId: string,
  onEvent: (ev: RunEvent) => void,
  onError: () => void,
): () => void {
  if (isDemoMode()) return demoSubscribeRunEvents(runId, onEvent);
  const url = `/api/runs/${encodeURIComponent(runId)}/events?token=${encodeURIComponent(token)}`;
  const es = new EventSource(url);
  es.addEventListener('run_event', (msg) => {
    try {
      const ev = JSON.parse((msg as MessageEvent).data) as RunEvent;
      onEvent(ev);
    } catch {
      // ignore malformed frame
    }
  });
  es.onerror = () => {
    es.close();
    onError();
  };
  return () => es.close();
}
