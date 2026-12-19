import assert from 'node:assert/strict';
import { afterEach, test } from 'node:test';

import { ApiError, unwrap } from '../src/api/client';
import { parseSSE, streamChat, type ChatEvent } from '../src/lib/chat';

const realFetch = globalThis.fetch;
afterEach(() => {
  globalThis.fetch = realFetch;
});

test('parseSSE returns complete events and keeps the unfinished rest', () => {
  const { events, rest } = parseSSE(
    'event: text\ndata: {"text":"Hal"}\ndata: {"x":1}\n\nevent: tool_start\ndata: {"tool":"search"}\n\nevent: done\ndata: {"outc',
  );
  assert.deepEqual(events, [{ type: 'error', code: 'error.generic' }, { type: 'tool_start', tool: 'search' }]);
  assert.equal(rest, 'event: done\ndata: {"outc');
});

test('parseSSE joins multi-line data and skips blocks without name or data', () => {
  const { events, rest } = parseSSE('event: text\ndata: {"text":\ndata: "lo"}\n\n: keepalive\n\nevent: ping\n\ndata: {"a":1}\n\n');
  assert.deepEqual(events, [{ type: 'text', text: 'lo' }]);
  assert.equal(rest, '');
});

const sse = (chunks: string[], status = 200) =>
  new Response(
    new ReadableStream({
      start(c) {
        const enc = new TextEncoder();
        chunks.forEach((s) => c.enqueue(enc.encode(s)));
        c.close();
      },
    }),
    { status, headers: { 'Content-Type': 'text/event-stream' } },
  );

test('streamChat posts JSON and emits events split across chunks and CRLF lines', async () => {
  let seen: { url: string; init?: RequestInit } | undefined;
  globalThis.fetch = (async (url: string, init?: RequestInit) => {
    seen = { url, init };
    return sse(['event: text\r\ndata: {"text":"Gu', 'ten Tag"}\r\n\r\nevent: approval\r\n', 'data: {"callId":"c1","tool":"set_status","args":{"status":"won"}}\r\n\r\n', 'event: done\ndata: {"outcome":"ok"}\n\n']);
  }) as typeof fetch;
  const events: ChatEvent[] = [];
  await streamChat('/chat', { message: 'Hallo' }, (e) => events.push(e));
  assert.equal(seen?.url, '/api/chat');
  assert.equal(seen?.init?.method, 'POST');
  assert.equal(seen?.init?.body, '{"message":"Hallo"}');
  assert.deepEqual(seen?.init?.headers, { 'Content-Type': 'application/json', Accept: 'text/event-stream' });
  assert.deepEqual(events, [
    { type: 'text', text: 'Guten Tag' },
    { type: 'approval', callId: 'c1', tool: 'set_status', args: { status: 'won' } },
    { type: 'done', outcome: 'ok' },
  ]);
});

test('streamChat turns an error response into ApiError with the server code', async () => {
  globalThis.fetch = (async () => Response.json({ code: 'error.chat_unavailable' }, { status: 503 })) as typeof fetch;
  await assert.rejects(streamChat('/chat', {}, () => undefined), (e: unknown) => e instanceof ApiError && e.code === 'error.chat_unavailable' && e.status === 503);
  globalThis.fetch = (async () => new Response('<html>', { status: 502 })) as typeof fetch;
  await assert.rejects(streamChat('/chat', {}, () => undefined), (e: unknown) => e instanceof ApiError && e.code === 'error.generic' && e.status === 502);
});

test('unwrap returns data or throws ApiError', () => {
  const ok = new Response(null, { status: 200 });
  assert.deepEqual(unwrap({ data: { a: 1 }, response: ok }), { a: 1 });
  assert.throws(() => unwrap({ error: { code: 'error.not_found' }, response: new Response(null, { status: 404 }) }),
    (e: unknown) => e instanceof ApiError && e.code === 'error.not_found' && e.status === 404);
  assert.throws(() => unwrap({ data: {}, response: new Response(null, { status: 500 }) }),
    (e: unknown) => e instanceof ApiError && e.code === 'error.generic');
});
