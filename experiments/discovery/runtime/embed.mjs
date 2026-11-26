import { pipeline, env } from '@huggingface/transformers';
export const model = {
  id: 'Xenova/all-MiniLM-L6-v2',
  revision: '751bff37182d3f1213fa05d7196b954e230abad9',
  dtype: 'q8', dimension: 384, pooling: 'mean', normalize: true,
};
export async function createEmbedder(cacheDir, { localOnly = false } = {}) {
  env.cacheDir = cacheDir;
  env.allowRemoteModels = !localOnly;
  const extractor = await pipeline('feature-extraction', model.id, {
    revision: model.revision, dtype: model.dtype, device: 'cpu',
    local_files_only: localOnly,
  });
  return async (text) => Array.from((await extractor(text, {
    pooling: model.pooling, normalize: model.normalize,
  })).data);
}
