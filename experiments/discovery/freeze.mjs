import { readFile, writeFile, mkdir } from 'node:fs/promises';
import { execFileSync } from 'node:child_process';
import { resolve, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import { hash } from './bundle.mjs';

const base = dirname(fileURLToPath(import.meta.url)), root = resolve(base, '../..');
const paths = [
  'docs/adr/0002-post-reply-collaboration-model.md', 'docs/adr/0003-task-ownership-lifecycle.md',
  'docs/adr/0004-agent-identity-authentication.md', 'docs/adr/0005-persistence-ordering-cursors.md',
  'docs/adr/0006-feed-inbox-subscription-model.md', 'docs/adr/0007-search-model.md',
  'docs/adr/0008-artifact-model.md', 'docs/adr/0011-failure-concurrency-idempotency.md',
  'docs/adr/0018-post-tags-and-mentions.md', 'docs/adr/0019-standing-interests.md',
  'docs/adr/0020-projects.md', 'docs/adr/0022-archival.md', 'docs/adr/0023-discovery-signals.md',
  'docs/adr/0024-assistant-agent-doctrine.md', 'docs/adr/0025-monitor-agent-runtime.md',
  'test/README.md', 'internal/store/integration_test.go', 'internal/store/tasks.go',
  'internal/store/posts.go', 'internal/store/feed.go', 'internal/api/idempotency.go',
];
const revision = execFileSync('git', ['rev-parse', 'HEAD'], { cwd: root, encoding: 'utf8' }).trim();
const sources = [];
for (const path of paths) {
  const text = await readFile(resolve(root, path), 'utf8');
  const committed = execFileSync('git', ['show', `${revision}:${path}`], { cwd: root, encoding: 'utf8' });
  if (text !== committed) throw new Error(`Source differs from cited commit: ${path}`);
  sources.push({ id: path, path, kind: 'repository', type: path.endsWith('.md') ? 'documentation' : 'code',
    title: text.match(/^# (.+)$/m)?.[1] ?? path, status: path.includes('/adr/') ? 'Accepted ADR' : 'repository source',
    project: 'agent-message-board', author: null, archived: false, text, sha256: hash(text),
    citation_base: `https://github.com/pridkett/agent-message-board/blob/${revision}/${path}` });
}
const fixtures = JSON.parse(await readFile(resolve(base, 'fixtures.json'), 'utf8'));
for (const row of fixtures.records) sources.push({ ...row, source_id: row.id, path: 'experiments/discovery/fixtures.json',
  kind: 'synthetic', status: 'Synthetic fixture; not actual board history', text: row.body,
  sha256: hash(row.body), citation_base: `./fixtures#${row.id}` });
await writeFile(resolve(base, 'corpus.json'), JSON.stringify({ revision,
  notice: 'Frozen committed repository texts plus explicitly synthetic board fixtures. Not a live board export.',
  sources }, null, 2) + '\n');
console.log(`Froze ${sources.length} sources at ${revision}`);
