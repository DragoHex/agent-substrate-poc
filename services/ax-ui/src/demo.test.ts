import test from 'node:test';
import assert from 'node:assert/strict';
import {
  demoCreateRun,
  demoDeleteArtifact,
  demoGetArtifactContent,
  demoGetRun,
  demoListArtifacts,
  demoSubscribeRunEvents,
  demoTaskLifecycleAction,
  resetDemoState,
} from './demo.ts';
import type { RunEvent } from './state.ts';

test('demo transport runs full end-to-end flow and persists artifact', async () => {
  resetDemoState();
  const initialArtifacts = await demoListArtifacts();
  assert.equal(initialArtifacts.length, 2);

  const { run_id } = await demoCreateRun({
    agent: 'writer',
    topic: 'gVisor Isolation',
    prompt: 'Explain gVisor in ax-pool',
    provider: 'google',
    dry_run: false,
    keep_warm: true,
  });

  const events: RunEvent[] = [];
  const unsub = demoSubscribeRunEvents(run_id, (ev) => events.push(ev));

  for (let i = 0; i < 60; i++) {
    const rec = await demoGetRun(run_id);
    if (rec.status === 'succeeded') {
      assert.ok(rec.task_name);
      assert.ok(rec.artifact_key);
      break;
    }
    await new Promise((r) => setTimeout(r, 35));
  }
  unsub();

  const components = new Set(events.map((e) => e.component));
  for (const required of [
    'ax-ui',
    'ax-facade',
    'ax-server',
    'ax-postgres',
    'ate-api-server',
    'ate-idp-server',
    'ate-registry',
    'ax-pool',
    'atenet-router',
    'atenet-egress',
    'llm',
    'rustfs',
  ]) {
    assert.ok(components.has(required), `missing component ${required}`);
  }

  const edges = events.map((e) => `${e.source}->${e.target}`);
  for (const requiredEdge of [
    'ate-api-server->ax-pool',
    'ax-pool->ate-registry',
    'ate-registry->ax-pool',
    'atenet-egress->llm',
    'llm->atenet-egress',
    'atenet-egress->ax-pool',
    'ax-pool->atenet-router',
    'atenet-router->ax-facade',
    'ax-facade->ax-ui',
  ]) {
    assert.ok(edges.includes(requiredEdge), `missing return edge ${requiredEdge}`);
  }
  const idpIdx = edges.indexOf('ate-idp-server->ate-api-server');
  assert.equal(edges[idpIdx + 1], 'ate-api-server->ax-pool');
  assert.equal(edges[idpIdx + 2], 'ax-pool->ate-registry');
  assert.equal(edges[idpIdx + 3], 'ate-registry->ax-pool');

  const ingressIdx = edges.indexOf('ax-facade->atenet-router');
  assert.ok(ingressIdx > 0, 'missing ax-facade->atenet-router');
  assert.equal(edges[ingressIdx + 1], 'ate-idp-server->atenet-router');
  assert.equal(edges[ingressIdx + 2], 'atenet-router->ax-pool');

  const lastEv = events[events.length - 1];
  assert.equal(lastEv.ax_state, 'RUN_STATE_COMPLETED');
  assert.equal(lastEv.task_name, undefined);
  const finalActorStates = new Map(events.filter((e) => e.task_name).map((e) => [e.task_name, e.ui_state]));
  assert.equal(finalActorStates.get('demo-writer-1'), 'Suspended');

  const llmIdx = edges.indexOf('atenet-egress->llm');
  assert.equal(edges[llmIdx + 1], 'llm->atenet-egress');
  assert.equal(edges[llmIdx + 2], 'atenet-egress->ax-pool');
  assert.equal(edges[llmIdx + 3], 'ax-pool->atenet-router');
  assert.equal(edges[llmIdx + 4], 'atenet-router->ax-facade');

  const afterArtifacts = await demoListArtifacts();
  assert.equal(afterArtifacts.length, 3);
  const createdKey = afterArtifacts.find((a) => a.run_id === run_id)!.key;
  const content = await demoGetArtifactContent(createdKey);
  assert.match(content, /gVisor Isolation/);

  await demoDeleteArtifact(createdKey);
  await assert.rejects(() => demoGetArtifactContent(createdKey), /404/);
});

test('demo transport supports warm reuse and pipeline handoff', async () => {
  resetDemoState();
  const first = await demoCreateRun({
    agent: 'researcher',
    topic: 'Warm Pool',
    prompt: 'First run',
    provider: 'openrouter',
    dry_run: false,
    keep_warm: true,
  });
  for (let i = 0; i < 60; i++) {
    if ((await demoGetRun(first.run_id)).status === 'succeeded') break;
    await new Promise((r) => setTimeout(r, 35));
  }

  const second = await demoCreateRun({
    agent: 'researcher',
    topic: 'Warm Pool',
    prompt: 'Second run',
    provider: 'openrouter',
    dry_run: false,
    keep_warm: true,
  });
  const secondEvents: RunEvent[] = [];
  const unsub = demoSubscribeRunEvents(second.run_id, (ev) => secondEvents.push(ev));
  for (let i = 0; i < 60; i++) {
    if ((await demoGetRun(second.run_id)).status === 'succeeded') break;
    await new Promise((r) => setTimeout(r, 35));
  }
  unsub();

  assert.ok(secondEvents.some((e) => e.component === 'rustfs' && e.ui_state === 'Resumed'));
  assert.ok(!secondEvents.some((e) => e.component === 'ate-registry'));

  const res = await demoTaskLifecycleAction('demo-researcher-1', 'suspend');
  assert.equal(res.ax_state, 'TASK_STATE_SUSPENDED');
  assert.equal(res.ui_state, 'Suspended');
});
