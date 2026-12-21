// Isolated private experiment. This runner never writes into docs/.
import { readFile, writeFile, mkdir, rename, chmod, realpath } from 'node:fs/promises';
import { resolve, dirname, basename, relative, sep } from 'node:path';
import { fileURLToPath } from 'node:url';
import { parseArgs } from 'node:util';
import { performance } from 'node:perf_hooks';
import { PGlite } from '@electric-sql/pglite';
import { vector } from '@electric-sql/pglite-pgvector';
import { SelfLearningRvfBackend } from 'agentdb/backends/self-learning';
import { createEmbedder, model } from './runtime/embed.mjs';
import { sha, policy, queries, chunkSnapshot, eligibleSnapshot, assembleSnapshot, fuseSnapshot } from './private_snapshot.mjs';

process.umask(0o077);
const base = dirname(fileURLToPath(import.meta.url)), root = resolve(base, '../..');
const { values } = parseArgs({ options: { input: { type: 'string' }, out: { type: 'string' } } });
if (!values.input || !values.out) throw new Error('Expected --input FROZEN_DIRECTORY --out NEW_PRIVATE_DIRECTORY');
const input = resolve(values.input), requestedOutput = resolve(values.out);
// Resolve existing parents so a symlink cannot route private output into docs/.
const output = resolve(await realpath(dirname(requestedOutput)), basename(requestedOutput));
const published = await realpath(resolve(root, 'docs'));
const pathInDocs = relative(published, output);
if (pathInDocs === '' || (!pathInDocs.startsWith('..' + sep) && pathInDocs !== '..' && !pathInDocs.startsWith(sep))) {
  throw new Error('Private output must remain outside the documentation tree');
}
await mkdir(output, { mode: 0o700 }); // refuse an existing or partial run
async function json(path, value) {
  await writeFile(path, JSON.stringify(value, null, 2) + '\n', { mode: 0o600 });
}
const manifest = JSON.parse(await readFile(resolve(input, 'manifest.json'), 'utf8'));
const corpusBytes = await readFile(resolve(input, 'corpus.json')), casesBytes = await readFile(resolve(input, 'cases.json'));
if (sha(corpusBytes) !== manifest.corpus_sha256 || sha(casesBytes) !== manifest.cases_sha256) throw new Error('Frozen input hash mismatch');
const corpus = JSON.parse(corpusBytes), cases = JSON.parse(casesBytes);
const screening = manifest.whole_vector_bundle_gate;
if (screening && (screening.version !== 'min_top_cosine_keep_whole_vector_bundle_v1' ||
  typeof screening.min_top_score !== 'number' || screening.min_top_score < 0 || screening.min_top_score > 1)) {
  throw new Error('Unsupported frozen bundle-gate policy');
}
const sources = new Map(corpus.sources.map((s) => [s.source_id, s]));
const docs = corpus.sources.flatMap(chunkSnapshot), documents = new Map(docs.map((d) => [d.id, d]));
if (docs.length > 5000) throw new Error('Observed-pool work cap exceeded: at most 5000 chunks');
const run = { generated_at: new Date().toISOString(), source_mode: corpus.mode, model, policy,
  input_hashes: manifest, screening_policy: screening ?? null, source_count: sources.size, chunk_count: docs.length,
  archive_unknown_sources: corpus.sources.filter((s) => typeof s.record.archived !== 'boolean').length,
  source_sha256: {}, packages: JSON.parse(await readFile(resolve(base, 'package.json'), 'utf8')).dependencies,
  runtime_packages: JSON.parse(await readFile(resolve(base, 'runtime/package.json'), 'utf8')).dependencies,
  lock_sha256: sha(await readFile(resolve(base, 'package-lock.json'))),
  runtime_lock_sha256: sha(await readFile(resolve(base, 'runtime/package-lock.json'))),
  remote_model_loading: false, http_requests_after_input_load: 0, results: [],
  limitations: [...corpus.limitations,
    'Same fixed embedding space and common cached assembler across engines; not the production mixed-entity search endpoint.',
    'FTS rewrites the full intent into disclosed AND/OR queries; vectors embed the identical full intent.',
    'Vector cutoff 0.35 and RRF constant 60 are fixed screening settings, not calibrated abstention.',
    'Known direct-source hits use incomplete pooled development judgments, not exhaustive relevance labels.',
    'No population-quality, current-status, production ANN, or task-productivity claim.'] };
await mkdir(resolve(output, 'source-snapshot'), { mode: 0o700 });
for (const name of ['private_run.mjs', 'private_snapshot.mjs', 'runtime/embed.mjs']) {
  const bytes = await readFile(resolve(base, name));
  run.source_sha256[name] = sha(bytes);
  await writeFile(resolve(output, 'source-snapshot', name.replaceAll('/', '__')), bytes, { mode: 0o600 });
}
await json(resolve(output, 'policy.json'), policy);
await json(resolve(output, 'started.json'), { ...run, results: undefined });

// Private text stays local. Fail explicitly on accidental JavaScript HTTP use.
const originalFetch = globalThis.fetch;
globalThis.fetch = async (resource, ...args) => {
  const url = typeof resource === 'string' ? resource : resource?.url ?? String(resource);
  if (/^https?:\/\//i.test(url)) {
    run.http_requests_after_input_load++;
    throw new Error('Private offline experiment forbids HTTP requests');
  }
  return originalFetch(resource, ...args);
};

let db, agent;
try {
  const start = performance.now();
  const embed = await createEmbedder(resolve(base, '.cache/models'), { localOnly: true });
  const cachePath = resolve(dirname(output), 'private-embeddings.json');
  let cache = {};
  try { cache = JSON.parse(await readFile(cachePath, 'utf8')); } catch (e) { if (e.code !== 'ENOENT') throw e; }
  async function embedText(text) {
    const key = sha(JSON.stringify(model) + '\0' + text);
    if (!cache[key]) cache[key] = await embed(text);
    const embedding = cache[key];
    if (embedding.length !== model.dimension || embedding.some((v) => !Number.isFinite(v))) throw new Error('Malformed local embedding');
    return embedding;
  }
  async function saveCache() {
    await json(cachePath + '.tmp', cache);
    await rename(cachePath + '.tmp', cachePath);
    await chmod(cachePath, 0o600);
  }
  console.log(`Embedding private observed pool: ${sources.size} records, ${docs.length} field chunks`);
  for (const [i, d] of docs.entries()) {
    d.embedding = await embedText(d.title && d.title !== d.text ? d.title + '\n' + d.text : d.text);
    if (i % 100 === 0) { console.log(`Embedded ${i}/${docs.length}`); await saveCache(); }
  }
  const requests = [...cases.development, ...cases.heldout];
  const queryEmbeddings = new Map();
  for (const request of requests) queryEmbeddings.set(request.case_id, await embedText(request.intent));
  await saveCache();
  run.embedding_setup_ms = performance.now() - start;
  db = new PGlite({ extensions: { vector } });
  await db.exec(`CREATE EXTENSION vector;
    CREATE TABLE chunks(id text PRIMARY KEY, source_id text, title text, body text,
      embedding vector(384), search_vector tsvector);`);
  run.postgres = (await db.query("SELECT version(), extversion FROM pg_extension WHERE extname='vector'")).rows[0];
  agent = await SelfLearningRvfBackend.create({ dimension: model.dimension,
    storagePath: resolve(output, 'agentdb.rvf'), learning: false, rvfBackend: 'node', metric: 'cosine' });
  for (const d of docs) {
    const weight = d.type === 'artifact' ? 'C' : d.type === 'task' ? 'B' : 'A';
    await db.query(`INSERT INTO chunks VALUES($1,$2,$3,$4,$5::vector,
      setweight(to_tsvector('english',$3),'A') || setweight(to_tsvector('simple',$3),'A') ||
      setweight(to_tsvector('english',$4),$6::"char") || setweight(to_tsvector('simple',$4),$6::"char"))`,
      [d.id, d.source_id, d.title, d.text, JSON.stringify(d.embedding), weight]);
    await agent.insertAsync(d.id, new Float32Array(d.embedding), { source_id: d.source_id, project: d.project });
  }
  await agent.flush(); await agent.save(resolve(output, 'agentdb.rvf'));
  run.agentdb_stats = await agent.getStatsAsync();
  const equality = { vector_candidate_order: 0, vector_evidence_order: 0, hybrid_evidence_order: 0, requests: requests.length };
  for (const [requestIndex, request] of requests.entries()) {
    const begin = performance.now();
    const eligibleIds = docs.filter((d) => eligibleSnapshot(sources.get(d.source_id), request, sources)).map((d) => d.id);
    const eligibleSet = new Set(eligibleIds), query = queryEmbeddings.get(request.case_id);
    const lexicalQueries = queries(request.intent), lexicalLists = [];
    for (const [i, q] of lexicalQueries.entries()) {
      const rows = (await db.query(`WITH q AS (SELECT websearch_to_tsquery('english',$1) || websearch_to_tsquery('simple',$1) AS query)
        SELECT id,ts_rank(search_vector,q.query) AS score FROM chunks,q
        WHERE id IN (SELECT jsonb_array_elements_text($2::jsonb)) AND search_vector @@ q.query
        ORDER BY score DESC,id LIMIT $3`, [q, JSON.stringify(eligibleIds), policy.candidate_limit])).rows;
      lexicalLists.push({ channel: `fts_query_${i + 1}`, ranking: rows });
    }
    const lexical = fuseSnapshot(lexicalLists).slice(0, policy.candidate_limit);
    const pg = (await db.query(`SELECT id,1-(embedding <=> $1::vector) AS score FROM chunks
      WHERE id IN (SELECT jsonb_array_elements_text($2::jsonb)) AND 1-(embedding <=> $1::vector)>=$3
      ORDER BY embedding <=> $1::vector,id LIMIT $4`,
      [JSON.stringify(query), JSON.stringify(eligibleIds), policy.min_similarity, policy.candidate_limit])).rows;
    const native = await agent.searchAsync(new Float32Array(query), docs.length, { efSearch: Math.max(100, docs.length) });
    if (native.some((h) => !documents.has(h.id))) throw new Error('AgentDB returned unresolved chunk identity');
    const av = native.filter((h) => eligibleSet.has(h.id) && h.similarity >= policy.min_similarity)
      .map((h) => ({ id: h.id, score: h.similarity }))
      .sort((a, b) => b.score - a.score || a.id.localeCompare(b.id)).slice(0, policy.candidate_limit);
    const rankings = { fts: lexical, pgvector: pg, agentdb: av,
      fts_pgvector: fuseSnapshot([{ channel: 'fts', ranking: lexical }, { channel: 'vector', ranking: pg }]),
      fts_agentdb: fuseSnapshot([{ channel: 'fts', ranking: lexical }, { channel: 'vector', ranking: av }]) };
    const topVectorScore = av.length ? Math.max(...av.map((h) => h.score)) : null;
    if (screening) rankings.agentdb_top_gate = topVectorScore !== null && topVectorScore >= screening.min_top_score ? av : [];
    const bundles = {};
    for (const [mode, ranking] of Object.entries(rankings)) {
      const bundle = assembleSnapshot(request, ranking, documents, sources);
      if (mode === 'agentdb_top_gate') {
        bundle.screening_policy = { ...screening, top_score: topVectorScore, calibrated: false };
        bundle.notices.push('Experimental whole-bundle cosine gate; threshold chosen on prior development judgments, not a relevance probability.');
      }
      bundles[mode] = bundle;
      const selected = new Set(bundle.evidence.map((e) => e.source_id));
      const known = request.known_direct_source_ids ?? [];
      const row = { case_id: request.case_id, group: request.group, mode, lexical_queries: lexicalQueries,
        eligible_chunk_count: eligibleIds.length, native_returned_count: native.length,
        ranking, bundle, known_direct_source_found: known.length ? known.some((id) => selected.has(id)) : null };
      run.results.push(row);
    }
    const signature = (bundle) => bundle.evidence.map((e) => [e.source_id, e.excerpt.field, e.excerpt.start_char]);
    if (JSON.stringify(pg.map((h) => h.id)) === JSON.stringify(av.map((h) => h.id))) equality.vector_candidate_order++;
    if (JSON.stringify(signature(bundles.pgvector)) === JSON.stringify(signature(bundles.agentdb))) equality.vector_evidence_order++;
    if (JSON.stringify(signature(bundles.fts_pgvector)) === JSON.stringify(signature(bundles.fts_agentdb))) equality.hybrid_evidence_order++;
    console.log(`${request.group} ${request.case_id.slice(0, 12)}: ${Object.entries(bundles).map(([m, b]) => m + '=' + b.evidence.length).join(' ')}`);
    // Retain progress if a later request/backend fails; never fabricate a fallback.
    await json(resolve(output, `case-${String(requestIndex + 1).padStart(3, '0')}.json`), run.results.slice(-5));
    await json(resolve(output, 'progress.json'), { completed_cases: run.results.length / 5, elapsed_ms: performance.now() - begin });
  }
  run.backend_agreement = equality;
  run.completed_at = new Date().toISOString();
  run.development_screening = {};
    for (const mode of ['fts', 'pgvector', 'agentdb', 'fts_pgvector', 'fts_agentdb', ...(screening ? ['agentdb_top_gate'] : [])]) {
    const rows = run.results.filter((r) => r.group === 'development' && r.mode === mode && r.known_direct_source_found !== null);
    run.development_screening[mode] = { cases_with_pooled_known_sources: rows.length,
      known_source_found: rows.filter((r) => r.known_direct_source_found).length,
      notice: 'Incomplete pooled development labels; not population recall or held-out quality.' };
  }
  await json(resolve(output, 'run.json'), run);
  await json(resolve(output, 'documents.json'), docs.map(({ embedding, ...d }) => d));
  await json(resolve(output, 'query-embeddings.json'), Object.fromEntries(queryEmbeddings));
  await json(resolve(output, 'summary.json'), { source_count: sources.size, chunks: docs.length,
    archive_unknown_sources: run.archive_unknown_sources, requests: requests.length, bundles: run.results.length,
    backend_agreement: equality, development_screening: run.development_screening,
    heldout_review: 'Not yet judged; do not infer usefulness from selected counts.' });
  console.log(JSON.stringify({ completed_requests: requests.length, bundles: run.results.length,
    backend_agreement: equality, development_screening: run.development_screening }));
} catch (error) {
  await json(resolve(output, 'failure.json'), { error: error.message, completed_results: run.results.length,
    http_requests_after_input_load: run.http_requests_after_input_load });
  throw error;
} finally {
  if (agent) agent.close(); // save/flush acknowledged above; not a crash-durability claim
  if (db) await db.close();
  globalThis.fetch = originalFetch;
}
