import { readFile } from 'node:fs/promises';
import { resolve, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import assert from 'node:assert/strict';
import { hash, settings } from './bundle.mjs';
const base = dirname(fileURLToPath(import.meta.url));
const output = resolve(base,'../../docs/public/discovery-bundles');
const corpusText = await readFile(resolve(output,'corpus.json'),'utf8');
const caseText = await readFile(resolve(output,'cases.json'),'utf8');
const corpus = JSON.parse(corpusText), run = JSON.parse(await readFile(resolve(output,'run.json'),'utf8'));
const sources = new Map(corpus.sources.map((s) => [s.id,s]));
assert.equal(hash(corpusText),run.corpus_sha256);
assert.equal(hash(caseText),run.cases_sha256);
assert.equal(run.results.length,JSON.parse(caseText).cases.length*5);
let excerpts = 0;
for (const result of run.results) {
  const bundle = result.bundle;
  assert.ok(bundle.evidence.length <= settings.evidence_limit);
  const ids = new Set();
  let chars = 0;
  for (const e of bundle.evidence) {
    assert.ok(!ids.has(e.id)); ids.add(e.id);
    const s = sources.get(e.source_id); assert.ok(s);
    assert.equal(hash(s.text),e.source_sha256);
    assert.equal(s.text.split('\n').slice(e.start_line-1,e.end_line).join('\n'),e.excerpt);
    assert.equal(hash(e.excerpt),e.excerpt_sha256);
    assert.equal(e.archived,false);
    if (bundle.request.project) assert.equal(e.project,bundle.request.project);
    if (bundle.request.kind) assert.equal(e.kind,bundle.request.kind);
    assert.ok(e.citation);
    chars += e.excerpt.length; excerpts++;
  }
  assert.equal(chars,bundle.limits.excerpt_chars);
  assert.ok(chars <= settings.char_budget);
  assert.deepEqual(result.assessment.forbidden_selected,[]);
  assert.deepEqual(result.assessment.missing_required,[]);
  if (result.case_id==='no-answer') assert.equal(bundle.status,'no_evidence');
}
console.log(`Verified ${run.results.length} bundles and ${excerpts} exact source excerpts; scope, archive, correction-context, no-answer and budget checks passed.`);
