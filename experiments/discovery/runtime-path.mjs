import Module from 'node:module';
import { dirname, resolve, delimiter } from 'node:path';
import { fileURLToPath } from 'node:url';
// Only the small runtime tree installs platform optional dependencies. This
// avoids installing every optional learning backend bundled by AgentDB.
const runtime = resolve(dirname(fileURLToPath(import.meta.url)), 'runtime/node_modules');
process.env.NODE_PATH = [runtime, process.env.NODE_PATH].filter(Boolean).join(delimiter);
Module._initPaths();
