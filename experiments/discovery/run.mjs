import { readFile, writeFile, mkdir, mkdtemp } from 'node:fs/promises';
import { execFileSync } from 'node:child_process';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { performance } from 'node:perf_hooks';
import { PGlite } from '@electric-sql/pglite';
import { vector } from '@electric-sql/pglite-pgvector';
import { SelfLearningRvfBackend } from 'agentdb/backends/self-learning';
import { createEmbedder, model } from './runtime/embed.mjs';
import { hash, settings, chunkSource, eligible, fuse, assemble, assess } from './bundle.mjs';

const base = dirname(fileURLToPath(import.meta.url)), root = resolve(base, '../..');
const reviewDir = resolve(root, 'docs/research/discovery-review');
const publicDir = resolve(root, 'docs/public/discovery-bundles');
await Promise.all([mkdir(resolve(base, '.cache'), { recursive: true }),
  mkdir(reviewDir, { recursive: true }), mkdir(publicDir, { recursive: true })]);
const corpusBytes = await readFile(resolve(base, 'corpus.json'), 'utf8');
const corpus = JSON.parse(corpusBytes);
const caseBytes = await readFile(resolve(base, 'cases.json'), 'utf8');
const cases = JSON.parse(caseBytes).cases;
const sources = new Map(corpus.sources.map((s) => [s.id, s]));
const docs = corpus.sources.flatMap((source) => chunkSource(source).map((c) => ({
  ...c, source_id: source.id, citation: source.kind === 'synthetic' ? source.citation_base :
    `${source.citation_base}#L${c.start_line}-L${c.end_line}`,
})));
const documents = new Map(docs.map((d) => [d.id, d]));
const run = { generated_at: new Date().toISOString(), corpus_revision: corpus.revision,
  corpus_sha256: hash(corpusBytes), cases_sha256: hash(caseBytes), model, settings,
  packages: JSON.parse(await readFile(resolve(base, 'package.json'), 'utf8')).dependencies,
  runtime_packages: JSON.parse(await readFile(resolve(base, 'runtime/package.json'), 'utf8')).dependencies,
  lockfile_sha256: hash(await readFile(resolve(base, 'package-lock.json'), 'utf8')),
  runtime_lockfile_sha256: hash(await readFile(resolve(base, 'runtime/package-lock.json'), 'utf8')),
  source_count: sources.size, chunk_count: docs.length, case_count: cases.length,
  backend: 'AgentDB native node; PGlite embedded PostgreSQL exact pgvector',
  limitations: ['Repository evidence and synthetic fixtures, not a live board export.',
    'Author-created screening judgments, not independently labeled or held-out evidence.',
    'FTS uses prewritten lexical keywords; vectors use full task intent. Both inputs are recorded.',
    'No live ingestion replay, multi-writer durability, production ANN throughput, or agent task-outcome claim.',
    'One local MiniLM model and one frozen retrieval configuration; timings are single-run screening only.'], results: [] };

console.log(`Embedding ${docs.length} chunks and ${cases.length} task intents with pinned local MiniLM`);
const embeddingStart = performance.now();
const embed = await createEmbedder(resolve(base, '.cache/models'));
const cachePath = resolve(base, '.cache/embeddings.json');
let cache = {};
try { cache = JSON.parse(await readFile(cachePath, 'utf8')); } catch { /* cold run */ }
async function vectorFor(text) {
  const key = hash(JSON.stringify(model) + text);
  if (!cache[key]) cache[key] = await embed(text);
  return cache[key];
}
for (const [i, doc] of docs.entries()) {
  doc.embedding = await vectorFor(doc.text);
  if (i % 100 === 0) console.log(`Embedded ${i}/${docs.length}`);
}
for (const request of cases) request.embedding = await vectorFor(request.intent);
await writeFile(cachePath, JSON.stringify(cache));
run.embedding_setup_ms = performance.now() - embeddingStart;

const db = new PGlite({ extensions: { vector } });
await db.exec(`CREATE EXTENSION vector;
  CREATE TABLE chunks(id text primary key, source_id text, title text, body text,
  kind text, project text, archived boolean, type text, embedding vector(384), search_vector tsvector);
`);
run.postgres = (await db.query("SELECT version(), extversion FROM pg_extension WHERE extname='vector'")).rows[0];
// A failed native run can leave a sidecar lock; each independent experiment
// uses its own directory rather than deleting/reusing a potentially locked file.
const runDir = await mkdtemp(resolve(base, '.cache/run-'));
const agentPath = resolve(runDir, 'retrieval.rvf');
const agent = await SelfLearningRvfBackend.create({ dimension: model.dimension,
  storagePath: agentPath, learning: false, rvfBackend: 'node', metric: 'cosine' });
for (const d of docs) {
  // Body weights mirror entity classes; repository chunks are document units,
  // so this is not an execution of the production mixed-entity search endpoint.
  const weight = d.type === 'artifact' ? 'C' : d.type === 'task' ? 'B' : 'A';
  await db.query(`INSERT INTO chunks VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::vector,
    setweight(to_tsvector('english',$3),'A') || setweight(to_tsvector('simple',$3),'A') ||
    setweight(to_tsvector('english',$4),$10::"char") || setweight(to_tsvector('simple',$4),$10::"char"))`,
  [d.id,d.source_id,d.title,d.text,d.kind,d.project,d.archived,d.type,JSON.stringify(d.embedding),weight]);
  await agent.insertAsync(d.id, new Float32Array(d.embedding), { project: d.project, kind: d.kind, archived: d.archived });
}
await agent.flush();
await agent.save(agentPath);

console.log('Running FTS, pgvector, AgentDB, and both fixed hybrid combinations');
for (const req of cases) {
  const request = { ...req }; delete request.embedding;
  const start = performance.now();
  const scope = [req.kind ?? null, req.project ?? null];
  const lexical = (await db.query(`WITH q AS (SELECT websearch_to_tsquery('english',$1) || websearch_to_tsquery('simple',$1) AS query)
    SELECT id,ts_rank(search_vector,query) AS score FROM chunks,q WHERE NOT archived
    AND ($2::text IS NULL OR kind=$2) AND ($3::text IS NULL OR project=$3) AND search_vector @@ query
    ORDER BY score DESC,id LIMIT $4`, [req.lexical, ...scope, settings.candidate_limit])).rows;
  const ftsMs = performance.now() - start;
  const vStart = performance.now();
  const pg = (await db.query(`SELECT id,1-(embedding <=> $1::vector) AS score FROM chunks WHERE NOT archived
    AND ($2::text IS NULL OR kind=$2) AND ($3::text IS NULL OR project=$3)
    AND 1-(embedding <=> $1::vector)>=$4 ORDER BY embedding <=> $1::vector,id LIMIT $5`,
    [JSON.stringify(req.embedding), ...scope, settings.min_similarity, settings.candidate_limit])).rows;
  const pgMs = performance.now() - vStart;
  const aStart = performance.now();
  // Engine metadata filtering is probed separately. Canonical scope checks here
  // are intentional so unsupported filtering cannot leak a disallowed source.
  const native = await agent.searchAsync(new Float32Array(req.embedding), Math.min(docs.length, 1000));
  const av = native.filter((h) => documents.has(h.id) && eligible(documents.get(h.id), req))
    .map((h) => ({ id: h.id, score: h.similarity }))
    .filter((h) => h.score >= settings.min_similarity)
    .sort((a,b) => b.score-a.score || a.id.localeCompare(b.id)).slice(0,settings.candidate_limit);
  const aMs = performance.now() - aStart;
  for (const [backend, ranking, retrievalMs] of [
    ['fts',lexical,ftsMs], ['pgvector',pg,pgMs], ['agentdb',av,aMs],
    ['fts_pgvector',fuse(lexical,pg),ftsMs+pgMs], ['fts_agentdb',fuse(lexical,av),ftsMs+aMs],
  ]) {
    const assemblyStart = performance.now();
    const bundle = assemble(request, ranking, documents, sources);
    run.results.push({ case_id: req.id, backend, retrieval_ms: retrievalMs,
      assembly_ms: performance.now()-assemblyStart, candidates: ranking, bundle, assessment: assess(req,bundle) });
  }
}
agent.close();
await db.close();

// A new process reopens the store: no inherited in-memory ID map.
const probePath = resolve(runDir, 'probe.rvf');
const env = { ...process.env, NODE_PATH: resolve(base, 'runtime/node_modules') };
try {
  execFileSync(process.execPath, [resolve(base,'probe.mjs'),'write',probePath], { env });
  run.agentdb_capability_probe = JSON.parse(execFileSync(process.execPath,
    [resolve(base,'probe.mjs'),'read',probePath], { env, encoding:'utf8' }).trim());
} catch (error) {
  run.agentdb_capability_probe = { error: error.stderr?.toString() ?? error.message,
    string_ids_survived: false, project_filter_correct: false, compound_filter_correct: false };
}
run.agentdb_capability_probe.observed_wasm_limitation = 'The tested WASM path rejected non-numeric string IDs (Cannot convert check to a BigInt) and its implementation does not support file reopen.';
run.agentdb_capability_probe.crash_recovery = 'Not passed: a probe exception left a stale sidecar lock. Separate fresh directories isolate reruns; this does not fix or validate production crash recovery.';

const modes = ['fts','pgvector','agentdb','fts_pgvector','fts_agentdb'];
run.screening = Object.fromEntries(modes.map((mode) => {
  const rows = run.results.filter((r) => r.backend === mode);
  const positives = rows.filter((r) => r.assessment.useful_source_found !== null);
  return [mode,{ positive_cases: positives.length, useful_source_found: positives.filter((r) => r.assessment.useful_source_found).length,
    no_answer_correct: rows.filter((r) => r.assessment.no_answer_correct === true).length,
    citation_checks: rows.reduce((n,r) => n+r.assessment.citation_checks,0),
    missing_required: rows.flatMap((r) => r.assessment.missing_required.map((id) => `${r.case_id}:${id}`)),
    forbidden_selected: rows.flatMap((r) => r.assessment.forbidden_selected),
    max_excerpt_chars: Math.max(...rows.map((r) => r.bundle.limits.excerpt_chars)) }];
}));
function agreement(first, second) {
  return cases.filter((c) => {
    const ids = (mode) => run.results.find((r) => r.case_id === c.id && r.backend === mode).bundle.evidence.map((e) => e.id);
    return JSON.stringify(ids(first)) === JSON.stringify(ids(second));
  }).length;
}
run.evidence_agreement = { vector: agreement('pgvector','agentdb'), hybrid: agreement('fts_pgvector','fts_agentdb'), total: cases.length };
await writeFile(resolve(publicDir,'run.json'),JSON.stringify(run,null,2)+'\n');
await writeFile(resolve(publicDir,'corpus.json'),corpusBytes);
await writeFile(resolve(publicDir,'cases.json'),caseBytes);

const display = (text) => String(text).replaceAll('|','\\|').replaceAll('\n',' ');
const reviewCases = cases.filter((c) => c.review || run.results.some((r) =>
  r.case_id === c.id && r.backend === 'pgvector' && r.assessment.useful_source_found === false));
for (const request of reviewCases) {
  const rows = run.results.filter((r) => r.case_id === request.id);
  let md = `---\ntitle: "Discovery Review — ${request.id}"\ndescription: "Measured context bundles for a frozen task-start screening case."\n---\n\n# ${request.intent}\n\n[All cases](./index.md) · Corpus: **${request.kind === 'synthetic' ? 'synthetic fixtures' : 'repository evidence'}**\n\n`;
  md += `Lexical query: \`${request.lexical}\`. Vector query: the full task intent above. Scope: ${request.project ?? 'all projects'}${request.kind ? `; ${request.kind} only` : ''}.\n\n`;
  md += `Expected source families (author-created screening labels): ${request.expected.join(', ') || 'none'}. These labels are not independent relevance judgments.\n\n`;
  for (const row of rows) {
    md += `## ${row.backend}\n\nStatus: **${row.bundle.status}**. Excerpts: ${row.bundle.limits.excerpt_chars}/${settings.char_budget} characters. Useful labeled source found: ${row.assessment.useful_source_found ?? 'not applicable'}.\n\n`;
    if (!row.bundle.evidence.length) md += 'No evidence passed the configured retrieval and scope rules.\n\n';
    for (const [i,e] of row.bundle.evidence.entries()) {
      md += `### Evidence ${i+1}: ${display(e.title)}\n\n`;
      md += `[Source, lines ${e.start_line}–${e.end_line}](${e.citation}) · ${e.kind} · ${e.source_status} · project: ${e.project} · author: ${e.author ?? 'not a board record'} · task state: ${e.task_state ?? 'not available'}\n\n`;
      md += `${e.role}. Excerpt SHA-256: \`${e.excerpt_sha256}\`.\n\n`;
      md += '````text\n'+e.excerpt+'\n````\n\n';
    }
    if (row.bundle.limits.omitted.length) md += `Omissions: ${row.bundle.limits.omitted.length} candidate inclusions exceeded scope, repetition, or context limits; details are in the run JSON.\n\n`;
  }
  md += '## Review prompts\n\nWould these excerpts change how you start the task? Which useful source is missing? Which included material is distracting or stale? Are the correction and artifact context sufficient?\n';
  await writeFile(resolve(reviewDir,request.id+'.md'),md);
}
let fixturesMd = '---\ntitle: Synthetic Discovery Fixtures\ndescription: Invented board records used only for retrieval acceptance cases.\n---\n\n# Synthetic Discovery Fixtures\n\nAll records below are invented test data, not real agent activity.\n\n';
for (const s of corpus.sources.filter((s) => s.kind === 'synthetic')) fixturesMd += `## ${s.id}\n\nProject: ${s.project}; author: ${s.author}; archived: ${s.archived}; task state: ${s.task_state ?? 'none'}.\n\n${s.text}\n\n`;
await writeFile(resolve(reviewDir,'fixtures.md'),fixturesMd);
let index = '---\ntitle: Reviewable Discovery Context Bundles\ndescription: Executed FTS, pgvector, and AgentDB task-start context bundles with frozen evidence and screening results.\n---\n\n# Reviewable Discovery Context Bundles\n\n';
index += `Executed ${run.generated_at}. **${sources.size} sources, ${docs.length} chunks, ${cases.length} cases, five retrieval modes.**\n\n`;
index += 'These are actual retrieval outputs over frozen committed repository sources and clearly labeled synthetic records. The live coordination API was unavailable. Source citations identify the frozen commit; this run does not claim current board hydration. All excerpts are verified against the frozen source text.\n\n';
index += '## Start reviewing\n\n';
for (const c of reviewCases) index += `- [${c.id}](./${c.id}.md): ${c.intent}${c.kind === 'synthetic' ? ' **Synthetic scenario.**' : ''}\n`;
index += '\n## Screening results\n\nUseful-source hits use author-created source-family labels. They are neither independent relevance grades nor proof of better agent outcomes.\n\n| Mode | Positive cases with a useful labeled source | No-answer case correct | Citation checks | Missing required context | Archived/forbidden selected |\n| --- | --- | --- | --- | --- | --- |\n';
for (const mode of modes) {
  const s=run.screening[mode]; index += `| ${mode} | ${s.useful_source_found}/${s.positive_cases} | ${s.no_answer_correct}/1 | ${s.citation_checks} | ${s.missing_required.length} | ${s.forbidden_selected.length} |\n`;
}
index += '\n## Findings to review\n\n';
index += `The two vector backends selected identical ordered evidence in ${run.evidence_agreement.vector}/${cases.length} cases; the two hybrid arms matched in ${run.evidence_agreement.hybrid}/${cases.length}. FTS found a labeled source family in ${run.screening.fts.useful_source_found}/${run.screening.fts.positive_cases} positive cases using manually supplied keywords. These coarse labels do not establish a semantic quality gain; read the individual excerpts to judge usefulness.\n\n`;
const misses = run.results.filter((r) => r.backend === 'pgvector' && r.assessment.useful_source_found === false).map((r) => r.case_id);
index += `Vector-only misses on the pgvector arm: ${misses.join(', ') || 'none'}. These failure cases are included above; inspect both hybrid arms for recovery through lexical candidates.\n\n`;
index += `AgentDB native string-ID reopen: **${run.agentdb_capability_probe.string_ids_survived}**. Single-project filter correctness: **${run.agentdb_capability_probe.project_filter_correct}**; compound filter correctness: **${run.agentdb_capability_probe.compound_filter_correct}**. Recorded errors: \`${run.agentdb_capability_probe.project_filter_error ?? 'none'}\` and \`${run.agentdb_capability_probe.compound_filter_error ?? 'none'}\`. Adapter-side scope checks protect bundle scope independently. Resolve capability failures before adoption. The tested WASM path rejected string IDs. An earlier native probe exception left a stale lock sidecar; crash recovery remains unvalidated.\n\n`;
index += 'The correction fixture demonstrates why assembly matters: vector retrieval ranked an unverified pool-size hypothesis first, but explicit reply/artifact expansion included the correction and regression-test summary. The underlying hypothesis remains attributed and visibly unverified.\n\n';
index += '\n## Every case\n\n| Case | FTS | pgvector | AgentDB | FTS + pgvector | FTS + AgentDB |\n| --- | --- | --- | --- | --- | --- |\n';
for (const c of cases) index += `| ${c.id} | `+modes.map((m) => {const a=run.results.find((r) => r.case_id===c.id&&r.backend===m).assessment;return a.useful_source_found === null ? (a.no_answer_correct ? 'empty (expected)' : 'unexpected evidence') : a.useful_source_found ? 'hit' : 'miss';}).join(' | ')+' |\n';
index += '\n## Reproduce and inspect\n\n[Run JSON and rankings](/discovery-bundles/run.json) · [Frozen corpus](/discovery-bundles/corpus.json) · [Requests and labels](/discovery-bundles/cases.json) · [Synthetic sources](./fixtures.md)\n\n';
index += `Model: \`${model.id}@${model.revision}\`, q8 CPU, 384 dimensions, normalized mean pooling. pgvector ${run.postgres.extversion} through PGlite; AgentDB 3.0.0-alpha.20 native node. Native cross-process string-ID reopen: **${run.agentdb_capability_probe.string_ids_survived}**; project filter correct: **${run.agentdb_capability_probe.project_filter_correct}**; compound filter correct: **${run.agentdb_capability_probe.compound_filter_correct}**.\n\n`;
index += 'The adapter rechecks canonical project/archive filters independently of the vector engine. Capability failures remain visible in run metadata.\n\n';
index += '## Interpretation and limits\n\n';
index += run.limitations.map((s) => '- '+s).join('\n')+'\n\n';
index += 'FTS executes the board\'s English/simple tsquery and ts_rank approach on document chunks, with deterministic ID ties instead of the production global sequence. This is a lexical screening baseline, not a benchmark of the deployed `/search` endpoint. Keyword queries were written before running rankings.\n\nThe 0.35 vector similarity cutoff and fixed RRF constant 60 are declared screening settings, not calibrated production thresholds. Review mismatches before tuning; use a separate held-out set for any adoption claim.\n\nSee the [experiment plan](../agentdb-discovery.md) and [ADR 0026](../../adr/0026-discovery-experiment.md) for scope.\n';
await writeFile(resolve(reviewDir,'index.md'),index);
console.log(JSON.stringify({ screening:run.screening, capability:run.agentdb_capability_probe, review:reviewDir },null,2));
