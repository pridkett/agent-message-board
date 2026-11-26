// Synthetic-only acceptance probe. Each stage opens the saved index in a fresh
// process; normal process exit is not a power-loss/crash durability guarantee.
import { SelfLearningRvfBackend } from 'agentdb/backends/self-learning';
import { readFile, writeFile, mkdir, realpath } from 'node:fs/promises';
import { resolve, dirname, basename } from 'node:path';
import { fileURLToPath } from 'node:url';
import { spawnSync } from 'node:child_process';
import { createHash } from 'node:crypto';

process.umask(0o077);
const here = dirname(fileURLToPath(import.meta.url));
const [phase, target] = process.argv.slice(2);
const x = new Float32Array([1, 0, 0, 0]);
const y = new Float32Array([0, 1, 0, 0]);
const z = new Float32Array([0, 0, 1, 0]);
const hash = (bytes) => createHash('sha256').update(bytes).digest('hex');
if (phase === 'run') {
  if (!target) throw new Error('Expected run NEW_PRIVATE_DIRECTORY');
  const output = resolve(await realpath(dirname(resolve(target))), basename(target));
  const docs = await realpath(resolve(here, '../../docs'));
  if (output === docs || output.startsWith(docs + '/')) throw new Error('Keep probe output outside docs');
  await mkdir(output, { mode: 0o700 });
  const result = { generated_at: new Date().toISOString(), fixture: 'three orthogonal synthetic vectors',
    config: { dimension: 4, learning: false, rvfBackend: 'node', metric: 'cosine' },
    package: JSON.parse(await readFile(resolve(here, 'package.json'))).dependencies.agentdb,
    lock_sha256: hash(await readFile(resolve(here, 'package-lock.json'))),
    source_sha256: hash(await readFile(fileURLToPath(import.meta.url))),
    limitations: ['Normal separate-process reopen after acknowledged save, not crash/power-loss durability.',
      'Tiny synthetic index, no concurrency, no feed checkpoint implementation, no production scale claim.'], stages: [] };
  for (const stage of ['seed', 'replay', 'replace', 'retire', 'reopen']) {
    const child = spawnSync(process.execPath, ['--import', resolve(here, 'runtime-path.mjs'),
      fileURLToPath(import.meta.url), stage, resolve(output, 'index.rvf')],
    { cwd: here, encoding: 'utf8', timeout: 30000, maxBuffer: 1024 * 1024 });
    await writeFile(resolve(output, stage + '.stdout'), child.stdout ?? '', { mode: 0o600 });
    await writeFile(resolve(output, stage + '.stderr'), child.stderr ?? '', { mode: 0o600 });
    let observation;
    try { observation = JSON.parse(child.stdout.trim().split('\n').at(-1)); }
    catch { observation = { error: 'No parseable stage observation' }; }
    result.stages.push({ stage, exit_code: child.status, signal: child.signal,
      execution_error: child.error?.message ?? null, observation });
    await writeFile(resolve(output, 'results.json'), JSON.stringify(result, null, 2) + '\n', { mode: 0o600 });
    // Continue after an observed invariant failure, but not a failed process.
    if (child.status !== 0) break;
  }
  console.log(JSON.stringify(result, null, 2));
} else {
  if (!['seed', 'replay', 'replace', 'retire', 'reopen'].includes(phase) || !target) throw new Error('Unknown probe stage');
  const b = await SelfLearningRvfBackend.create({ dimension: 4, storagePath: target,
    learning: false, rvfBackend: 'node', metric: 'cosine' });
  try {
    const before = await b.getStatsAsync();
    let removed;
    if (phase === 'seed') {
      await b.insertAsync('source-alpha:chunk-1', x, { project: 'alpha', archived: false, revision: 1 });
      await b.insertAsync('source-beta:chunk-1', y, { project: 'beta', archived: false, revision: 1 });
      await b.insertAsync('source-null:chunk-1', z, { project: null, archived: true, revision: 1 });
    }
    if (phase === 'replay') {
      for (let replay = 0; replay < 3; replay++) {
        await b.insertAsync('source-alpha:chunk-1', x, { project: 'alpha', archived: false, revision: 1 });
      }
    }
    if (phase === 'replace') {
      await b.insertAsync('source-alpha:chunk-1', z, { project: 'alpha', archived: true, revision: 2 });
    }
    if (phase === 'retire') removed = await b.removeAsync('source-beta:chunk-1');
    await b.flush();
    await b.save(target);
    const stats = await b.getStatsAsync();
    const hits = {};
    for (const [name, query] of Object.entries({ x, y, z })) {
      hits[name] = (await b.searchAsync(query, 50)).map(({ id, similarity, metadata }) => ({ id, similarity, metadata }));
    }
    const filters = [];
    for (const filter of [{ project: 'alpha' }, { project: 'alpha', archived: true },
      { archived: true, project: 'alpha' }, { project: null }, { project: 'no-such-project' }]) {
      try { filters.push({ filter, hits: await b.searchAsync(x, 50, { filter }) }); }
      catch (error) { filters.push({ filter, error: error.message }); }
    }
    const expectedCount = ['retire', 'reopen'].includes(phase) ? 2 : 3;
    const alphaX = hits.x.filter((h) => h.id === 'source-alpha:chunk-1');
    const alphaZ = hits.z.filter((h) => h.id === 'source-alpha:chunk-1');
    const changed = ['replace', 'retire', 'reopen'].includes(phase);
    const expected = { 'source-alpha:chunk-1': changed ? z : x,
      'source-beta:chunk-1': y, 'source-null:chunk-1': z };
    const cosineErrors = [];
    for (const [name, query] of Object.entries({ x, y, z })) {
      for (const hit of hits[name]) {
        const vector = expected[hit.id];
        const cosine = vector && query.reduce((sum, v, i) => sum + v * vector[i], 0);
        if (!vector || Math.abs(hit.similarity - cosine) > 0.00001) {
          cosineErrors.push({ query: name, id: hit.id, expected_cosine: cosine, actual_similarity: hit.similarity });
        }
      }
    }
    console.log(JSON.stringify({ phase, before, stats, removed, hits, filters,
      cosine_errors: cosineErrors,
      checks: { expected_live_count: stats.count === expectedCount,
        unique_ids: Object.values(hits).every((list) => new Set(list.map((h) => h.id)).size === list.length),
        string_id_survived: alphaX.length === 1,
        cosine_scores_preserved: cosineErrors.length === 0,
        replacement_observed: changed ? alphaX.length === 1 && alphaX[0].similarity < 0.01 && alphaZ[0]?.similarity > 0.99 : null,
        retired_chunk_absent: ['retire', 'reopen'].includes(phase) ? Object.values(hits).every((list) => list.every((h) => h.id !== 'source-beta:chunk-1')) : null } }));
  } finally { b.close(); }
}
