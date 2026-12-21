// Offline source-level probes, not installed-SDK or live IPFS acceptance tests.
// Execute pinned upstream class bodies after stripping TS and replacing imports
// with explicit in-memory collaborators. Native Node crypto remains real.
import * as crypto from 'node:crypto';
import { stripTypeScriptTypes } from 'node:module';
import { readFile, writeFile, mkdir, realpath } from 'node:fs/promises';
import { resolve, dirname, basename } from 'node:path';

process.umask(0o077);
const [sourceArg, outputArg] = process.argv.slice(2);
if (!sourceArg || !outputArg) throw new Error('Expected SOURCE_DIRECTORY NEW_PRIVATE_OUTPUT_DIRECTORY');
const source = await realpath(sourceArg);
const output = resolve(await realpath(dirname(resolve(outputArg))), basename(outputArg));
const docs = await realpath(new URL('../../docs', import.meta.url));
if (output === docs || output.startsWith(docs + '/')) throw new Error('Keep raw probe outputs outside docs');
await mkdir(output, { mode: 0o700 });
const manifest = JSON.parse(await readFile(resolve(source, 'provenance.json')));
const hashes = {};
async function load(name, exported, dependencies) {
  const bytes = await readFile(resolve(source, name + '.ts'));
  hashes[name] = crypto.createHash('sha256').update(bytes).digest('hex');
  if (hashes[name] !== manifest.files[name].sha256) throw new Error('Upstream source hash mismatch');
  const js = stripTypeScriptTypes(bytes.toString(), { mode: 'strip' })
    .replace(/^import[^\n]+;\s*$/gm, '').replace('export class ' + exported, 'class ' + exported);
  return new Function(...Object.keys(dependencies), js + '\nreturn ' + exported)(...Object.values(dependencies));
}
const schemaStub = { string() { return this; }, startsWith() { return this; }, min() { return this; },
  number() { return this; }, positive() { return this; }, parse(value) { return value; } };
const UcanService = await load('ucan', 'UcanService', { z: schemaStub,
  AuthenticationError: Error, ValidationError: Error });
const EncryptionService = await load('encryption', 'EncryptionService', { crypto });
const issuer = 'did:key:synthetic-owner', recipient = 'did:key:synthetic-recipient';
const future = Math.floor(Date.now() / 1000) + 3600;
const token = (overrides = {}) => ({ issuer: { did: () => issuer }, audience: { did: () => recipient },
  capabilities: [{ can: 'agent/read', with: issuer }], expiration: future, ...overrides });
const delegationChecks = [
  ['unsigned_plain_object', token()],
  ['wrong_audience', token({ audience: { did: () => 'did:key:unrelated' } })],
  ['expired_zero_timestamp', token({ expiration: 0 })],
  ['expired_wrapped_object', { root: token({ expiration: 1 }) }],
  ['expired_direct_object', token({ expiration: 1 })],
  ['missing_capability', token({ capabilities: [] })],
  ['wrong_resource', token({ capabilities: [{ can: 'agent/read', with: 'did:key:other' }] })],
].map(([name, delegation]) => ({ name, observed: UcanService.verifyDelegation(delegation, issuer, 'agent/read') }));

// No network, real identities, ambient credentials or private board text.
globalThis.fetch = async () => { throw new Error('Offline source probe forbids HTTP'); };
const store = new Map();
let nextCid = 0, revision = { sequence: 0, cid: 'initial' };
const clone = (value) => structuredClone(value);
store.set('initial', { index: { existing: 'existing-cid' } });
const StorachaService = {
  async uploadMemory(value) { const cid = 'synthetic-' + ++nextCid; store.set(cid, clone(value)); return cid; },
  async fetchMemory(cid) { return clone(store.get(cid)); },
  async resolveIpns() { return revision.cid; },
  async getLatestRevision() { return clone(revision); },
  async publishToIpns(name, cid, previous) {
    if (previous.sequence !== revision.sequence) throw new Error('Synthetic strict-CAS publisher rejects stale revision');
    revision = { sequence: revision.sequence + 1, cid }; return clone(revision);
  },
};
const AgentRuntime = await load('runtime', 'AgentRuntime', { StorachaService, UcanService, EncryptionService,
  crypto, z: schemaStub, AuthenticationError: Error, ValidationError: Error, StorageError: Error,
  ConcurrencyError: Error, NetworkError: Error });
const signer = (did, seed) => ({ did: () => did, signer: {
  async sign(bytes) { return crypto.createHmac('sha256', seed).update(bytes).digest(); } } });
const owner = new AgentRuntime(signer(issuer, 'synthetic-owner-key'));
const other = new AgentRuntime(signer(recipient, 'synthetic-recipient-key'));
const privateCid = await owner.storePrivateMemory({ message: 'synthetic handoff' });
const ownerRoundtrip = await owner.retrievePrivateMemory(privateCid);
const recoveredOwner = new AgentRuntime(signer(issuer, 'synthetic-owner-key'));
const syntheticKeyRecovery = await recoveredOwner.retrievePrivateMemory(privateCid);
other.receivedDelegations.set(issuer, token());
const delegatedResult = await other.retrieveWithDelegation(privateCid, issuer);
let recipientDecryption;
try { await other.retrievePrivateMemory(privateCid); recipientDecryption = 'unexpected success'; }
catch { recipientDecryption = 'fails with distinct recipient key'; }

// Controlled stale-index interleaving: B reads, A commits, then B syncs the latest
// revision and publishes its stale map. Strict compare-and-set still accepts it.
const priorCwd = process.cwd();
process.chdir(output); // upstream saveRegistry writes local cache under cwd
let registry;
try {
  const a = new AgentRuntime(signer(issuer, 'synthetic-owner-key'));
  const b = new AgentRuntime(signer(issuer, 'synthetic-owner-key'));
  a.rootIpnsName = b.rootIpnsName = { toString: () => 'synthetic-root' };
  let signalLoaded, releaseRead;
  const loaded = new Promise((resolve) => { signalLoaded = resolve; });
  const release = new Promise((resolve) => { releaseRead = resolve; });
  const originalLoad = b.loadRegistry.bind(b);
  b.loadRegistry = async () => { const index = await originalLoad(); signalLoaded(); await release; return index; };
  const bWrite = b.setNamespaceCid('session-b', 'cid-b');
  await loaded;
  await a.setNamespaceCid('session-a', 'cid-a');
  releaseRead();
  await bWrite;
  const finalIndex = store.get(revision.cid).index;
  registry = { both_writes_acknowledged: true, final_index: finalIndex,
    both_session_entries_preserved: finalIndex['session-a'] === 'cid-a' && finalIndex['session-b'] === 'cid-b',
    mechanism: 'B reads old map; A commits; B refreshes revision but not map, then strict-CAS accepts B stale map' };
} finally { process.chdir(priorCwd); }
const result = { generated_at: new Date().toISOString(), upstream: manifest, executed_sha256: hashes,
  scope: 'Pinned upstream class bodies with imports replaced by explicit mocks; Node crypto real; no installed SDK or network.',
  limitations: ['Synthetic signer matches expected nested shape; does not validate actual UCAN signer compatibility or identity/IPNS recovery.',
    'Plain-object verification tests inspect this helper, not CAR parser/signature-validation behavior of other libraries.',
    'Mock storage/publisher exposes a source-level interleaving, not real IPNS consistency or Storacha availability.',
    'No private data uploaded, no actual delegation issued, no real identities or credentials used.'],
  delegation_checks: delegationChecks,
  private_memory: { owner_roundtrip: ownerRoundtrip, same_synthetic_key_recovery: syntheticKeyRecovery,
    delegated_fetch_returns_ciphertext: delegatedResult?._encrypted === true,
    recipient_decryption: recipientDecryption }, registry };
await writeFile(resolve(output, 'results.json'), JSON.stringify(result, null, 2) + '\n', { mode: 0o600 });
console.log(JSON.stringify(result, null, 2));
