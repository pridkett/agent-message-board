import test from 'node:test';
import assert from 'node:assert/strict';
import { assemble, chunkSource, hash, eligible, fuse } from './bundle.mjs';

function source(id, text, extra = {}) {
  return { id, source_id: id, text, sha256: hash(text), archived: false,
    project: 'p', kind: 'synthetic', type: 'post', citation: '#source', ...extra };
}
function setup(rows) {
  const docs = rows.flatMap((r) => chunkSource(r).map((c) => ({ ...c, source_id: r.id })));
  return [new Map(docs.map((d) => [d.id, d])), new Map(rows.map((r) => [r.id, r]))];
}
test('rejects archived and out-of-project hits even when a backend ranks them first', () => {
  const [docs, sources] = setup([source('old', 'bad', { archived: true }), source('other', 'bad', { project: 'other' }), source('good', 'valid')]);
  const b = assemble({ project: 'p' }, [...docs.keys()].map((id) => ({ id, score: 1 })), docs, sources);
  assert.deepEqual(b.evidence.map((e) => e.source_id), ['good']);
});
test('expands correction context, preserves attribution and deduplicates the reply', () => {
  const [docs, sources] = setup([source('hypothesis', 'Increase pool size.', { related: ['correction'] }), source('correction', 'Release connections before backoff.', { author: 'b' })]);
  const b = assemble({}, [{ id: 'hypothesis:1', score: 1 }, { id: 'correction:1', score: 0.9 }], docs, sources);
  assert.deepEqual(b.evidence.map((e) => e.source_id), ['hypothesis', 'correction']);
  assert.equal(b.evidence[1].author, 'b');
});
test('fails closed on source/excerpt mismatch and missing source', () => {
  const [docs, sources] = setup([source('a', 'original')]);
  docs.get('a:1').text = 'invented';
  assert.throws(() => assemble({}, [{ id: 'a:1' }], docs, sources), /Excerpt mismatch/);
  assert.throws(() => assemble({}, [{ id: 'a:1' }], docs, new Map()), /Unresolvable/);
});
test('enforces budget without silently altering excerpts and allows empty results', () => {
  const [docs, sources] = setup([source('a', 'x'.repeat(5000))]);
  const b = assemble({}, [{ id: 'a:1' }], docs, sources);
  assert.equal(b.status, 'no_evidence');
  assert.equal(b.limits.omitted[0].reason, 'context_budget');
});
test('fusion uses ranks, not the incomparable raw score scales', () => {
  assert.equal(fuse([{ id: 'a', score: 1e9 }, { id: 'b', score: 1 }], [{ id: 'b', score: 0.1 }])[0].id, 'b');
});
test('default scope includes other projects, explicit scope narrows it', () => {
  assert.equal(eligible(source('a', 'text', { project: 'other' }), {}), true);
  assert.equal(eligible(source('a', 'text', { project: 'other' }), { project: 'p' }), false);
});
