import createClient, { type Middleware } from 'openapi-fetch';

import type { components, paths } from './schema';
import { getToken } from '../lib/auth';
import { apiBase } from '../lib/config';

export type Schemas = components['schemas'];

const auth: Middleware = {
  async onRequest({ request }) {
    const token = await getToken();
    if (token) request.headers.set('Authorization', `Bearer ${token}`);
    return request;
  },
};

export const api = createClient<paths>({ baseUrl: `${apiBase}/api` });
api.use(auth);

export class ApiError extends Error {
  constructor(public code: string, public status: number) {
    super(code);
  }
}

export function unwrap<T>(res: { data?: T; error?: unknown; response: Response }): T {
  if (res.error !== undefined || !res.response.ok) {
    const code = (res.error as { code?: string } | undefined)?.code ?? 'error.generic';
    throw new ApiError(code, res.response.status);
  }
  return res.data as T;
}

export async function download(path: string, filename: string): Promise<void> {
  const token = await getToken();
  const res = await fetch(`${apiBase}/api${path}`, { headers: token ? { Authorization: `Bearer ${token}` } : {} });
  if (!res.ok) throw new ApiError('error.generic', res.status);
  const blob = await res.blob();
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export async function uploadFiles(path: string, files: { file?: File; name: string }[]): Promise<void> {
  const form = new FormData();
  for (const a of files) {
    if (a.file) form.append('files', a.file, a.name);
  }
  const token = await getToken();
  const r = await fetch(`${apiBase}/api${path}`, { method: 'POST', body: form, headers: token ? { Authorization: `Bearer ${token}` } : {} });
  if (!r.ok) {
    const body = (await r.json().catch(() => ({}))) as { code?: string };
    throw new ApiError(body.code ?? 'error.generic', r.status);
  }
}
