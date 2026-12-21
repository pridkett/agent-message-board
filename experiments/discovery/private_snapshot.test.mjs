import test from 'node:test';
import assert from 'node:assert/strict';
import { sha, policy, chunkSnapshot, eligibleSnapshot, assembleSnapshot, fuseSnapshot } from './private_snapshot.mjs';

function source(type, id, record = {}) {
  return { source_id: `http://board/api/v1/${type}s/${id}`, origin: 'http://board', type, id,
    record: { id, archived: false, created_at: '2026-01-01T00:00:00Z', ...record },
    record_sha256: 'captured-record-hash', captured_no_later_than: '2026-10-23T00:00:00Z' };
}
function setup(rows) {
  return { sources: new Map(rows.map((s) => [s.source_id, s])),
    docs: new Map(rows.flatMap(chunkSnapshot).map((d) => [d.id, d])) };
}
test('Unicode field offsets/hash remain exact across overlapping chunks and final budget truncation', () => {
  const s = source('post', 'p', { body: '🌌'.repeat(900) + '海の世界' });
  const chunks = chunkSnapshot(s);
  assert.equal(chunks[1].start_char, 680);
  for (const c of chunks) assert.equal([...s.record.body].slice(c.start_char, c.end_char).join(''), c.text);
  const { sources, docs } = setup([s]);
  const b = assembleSnapshot({ intent: 'galaxy' }, [{ id: chunks[0].id }], docs, sources, { ...policy, char_budget: 7 });
  assert.equal(b.excerpt_chars, 7); assert.equal(b.evidence[0].excerpt.text, '🌌'.repeat(7));
  assert.equal(b.evidence[0].excerpt.field_sha256, sha(s.record.body));
});
test('unknown archive state cannot qualify primary evidence but is explicit in linked context', () => {
  const root = source('post', 'p', { body: 'connection retry release' });
  const artifact = source('artifact', 'a', { kind: 'inline', media_type: 'text/plain', content: 'correction connection retry', origin_post_id: 'p' });
  delete artifact.record.archived;
  const { sources, docs } = setup([root, artifact]);
  assert.equal(eligibleSnapshot(artifact, {}, sources), false);
  const b = assembleSnapshot({ intent: 'connection retry' }, [...docs.values()].filter((d) => d.source_id === root.source_id).map((d) => ({ id: d.id })), docs, sources);
  assert.equal(b.evidence.length, 2); assert.equal(b.evidence[1].archived, null); assert.equal(b.evidence[1].archive_state_known, false);
});
test('task family exclusion follows origin post even if artifact task_id is absent', () => {
  const post = source('post', 'p', { body: 'self answer', task_id: 'own' });
  const artifact = source('artifact', 'a', { title: 'self patch', origin_post_id: 'p' });
  const { sources } = setup([post, artifact]);
  assert.equal(eligibleSnapshot(artifact, { exclude_task_id: 'own' }, sources), false);
  assert.equal(eligibleSnapshot(artifact, { exclude_task_id: 'own' }, new Map()), false);
});
test('a task UUID in another board is a different source identity', () => {
  const row = source('task', 'same-id', { title: 'other board evidence' });
  assert.equal(eligibleSnapshot(row, { exclude_task_id: 'same-id', exclude_task_origin: 'http://different-board' }, new Map()), true);
  assert.equal(eligibleSnapshot(row, { exclude_task_id: 'same-id', exclude_task_origin: 'http://board' }, new Map()), false);
});
test('conservative cutoffs reject later task versions and sources at the boundary', () => {
  const task = source('task', 't', { title: 'future answer', updated_at: '2026-02-01T00:00:00Z' });
  assert.equal(eligibleSnapshot(task, { created_before: '2026-01-15T00:00:00Z' }, new Map()), false);
  assert.equal(eligibleSnapshot(source('post', 'p'), { created_before: '2026-01-01T00:00:00Z' }, new Map()), false);
});
test('default cross-project sources remain eligible and explicit project filters every context source', () => {
  const post = source('post', 'p', { body: 'connection release', project_id: 'one' });
  const reply = source('post', 'q', { body: 'cross project reply', parent_post_id: 'p', project_id: 'two' });
  const { sources, docs } = setup([post, reply]);
  const ranking = [{ id: [...docs.values()].find((d) => d.source_id === post.source_id).id }];
  assert.equal(assembleSnapshot({ intent: 'connection' }, ranking, docs, sources).evidence.length, 2);
  assert.equal(assembleSnapshot({ intent: 'connection', project: 'one' }, ranking, docs, sources).evidence.length, 1);
});
test('ranked field mutation and unresolved source fail rather than fabricate cached evidence', () => {
  const row = source('post', 'p', { body: 'original' });
  const { sources, docs } = setup([row]);
  const id = [...docs.keys()][0]; row.record.body = 'changed';
  assert.throws(() => assembleSnapshot({ intent: 'work' }, [{ id }], docs, sources), /integrity/);
  assert.throws(() => assembleSnapshot({ intent: 'work' }, [{ id }], docs, new Map()), /Unresolvable/);
});
test('RRF ignores incomparable score scales and limits repeated source evidence', () => {
  const ranking = fuseSnapshot([{ channel: 'fts', ranking: [{ id: 'a', score: 1e12 }, { id: 'b', score: 0.1 }] },
    { channel: 'vector', ranking: [{ id: 'b', score: 0.9 }] }]);
  assert.equal(ranking[0].id, 'b');
  const { sources, docs } = setup([source('post', 'p', { body: 'long '.repeat(400) })]);
  const b = assembleSnapshot({ intent: 'long' }, [...docs.keys()].map((id) => ({ id })), docs, sources);
  assert.equal(b.evidence.length, 1);
});
test('non-text artifacts expose title/ref only, without decoding or fetching external bytes', () => {
  const binary = source('artifact', 'a', { title: 'ROM', kind: 'inline', media_type: 'application/octet-stream', content: 'binary bytes' });
  assert.deepEqual(chunkSnapshot(binary).map((d) => d.field), ['title']);
  const external = source('artifact', 'b', { kind: 'url', title: 'source', ref: 'https://example.invalid/a' });
  assert.deepEqual(chunkSnapshot(external).map((d) => d.field), ['title', 'ref']);
});
