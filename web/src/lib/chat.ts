import { ApiError } from '../api/client';
import { getToken } from './auth';
import { apiBase } from './config';

export type ChatEvent =
  | { type: 'text'; text: string }
  | { type: 'tool_start'; tool: string }
  | { type: 'tool_end'; tool: string; ok: boolean }
  | { type: 'approval'; callId: string; tool: string; args: Record<string, unknown> }
  | { type: 'done'; outcome: string }
  | { type: 'error'; code: string };

export function parseSSE(buffer: string): { events: ChatEvent[]; rest: string } {
  const events: ChatEvent[] = [];
  const blocks = buffer.split('\n\n');
  const rest = blocks.pop() ?? '';
  for (const block of blocks) {
    let name = '';
    let data = '';
    for (const line of block.split('\n')) {
      if (line.startsWith('event: ')) name = line.slice(7);
      else if (line.startsWith('data: ')) data += line.slice(6);
    }
    if (!name || !data) continue;
    try {
      events.push({ type: name, ...JSON.parse(data) } as ChatEvent);
    } catch {
      events.push({ type: 'error', code: 'error.generic' });
    }
  }
  return { events, rest };
}

export async function streamChat(path: string, body: unknown, onEvent: (e: ChatEvent) => void, signal?: AbortSignal): Promise<void> {
  const token = await getToken();
  const res = await fetch(`${apiBase}/api${path}`, {
    method: 'POST',
    body: JSON.stringify(body),
    signal,
    headers: { 'Content-Type': 'application/json', Accept: 'text/event-stream', ...(token ? { Authorization: `Bearer ${token}` } : {}) },
  });
  if (!res.ok || !res.body) {
    const err = (await res.json().catch(() => ({}))) as { code?: string };
    throw new ApiError(err.code ?? 'error.generic', res.status);
  }
  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';
  for (;;) {
    const { value, done } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true }).replace(/\r\n/g, '\n');
    const parsed = parseSSE(buffer);
    buffer = parsed.rest;
    parsed.events.forEach(onEvent);
  }
}
