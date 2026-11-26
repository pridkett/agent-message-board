import { SelfLearningRvfBackend } from 'agentdb/backends/self-learning';
const [phase, storagePath] = process.argv.slice(2);
const b = await SelfLearningRvfBackend.create({ dimension: 4, storagePath,
  learning: false, rvfBackend: 'node' });
const q = new Float32Array([1, 0, 0, 0]);
if (phase === 'write') {
  await b.insertAsync('source-alpha', q, { project: 'alpha', archived: false });
  await b.insertAsync('source-beta', new Float32Array([0, 1, 0, 0]), { project: 'beta', archived: false });
  await b.flush();
  await b.save(storagePath);
} else {
  const hits = await b.searchAsync(q, 2);
  let filter = [], reversed = [], filterError = null, compoundError = null;
  try { filter = await b.searchAsync(q, 2, { filter: { project: 'alpha' } }); }
  catch (error) { filterError = error.message; }
  try { reversed = await b.searchAsync(q, 2, { filter: { archived: false, project: 'alpha' } }); }
  catch (error) { compoundError = error.message; }
  console.log(JSON.stringify({ reopened_ids: hits.map((h) => h.id),
    string_ids_survived: hits.some((h) => h.id === 'source-alpha') && hits.some((h) => h.id === 'source-beta'),
    project_filter: filter.map((h) => h.id), compound_filter: reversed.map((h) => h.id),
    project_filter_error: filterError, compound_filter_error: compoundError,
    project_filter_correct: filter.length === 1 && filter[0].id === 'source-alpha',
    compound_filter_correct: reversed.length === 1 && reversed[0].id === 'source-alpha' }));
}
b.close();
