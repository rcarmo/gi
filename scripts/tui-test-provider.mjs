// Use a disposable loopback model with the real terminal's durable engine.
import { mkdirSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';

export function tuiTestProvider(home) {
  const server = Bun.serve({ hostname: '127.0.0.1', port: 0, fetch(request) {
    if (request.method !== 'POST' || !new URL(request.url).pathname.endsWith('/chat/completions')) {
      return new Response('Not found', { status: 404 });
    }
    const chunk = { choices: [{ index: 0, delta: { role: 'assistant', content: 'Terminal fixture reply.' }, finish_reason: 'stop' }] };
    return new Response(`data: ${JSON.stringify(chunk)}\n\ndata: [DONE]\n\n`, { headers: { 'Content-Type': 'text/event-stream' } });
  } });
  const agent = join(home, 'agent');
  try {
    mkdirSync(agent);
    const model = { id: 'test-model', name: 'test-model', provider: 'openai', api: 'openai-completions', baseUrl: server.url.origin, contextWindow: 8192, maxTokens: 256, input: ['text'] };
    writeFileSync(join(agent, 'models-store.json'), JSON.stringify({ openai: { models: [model] } }));
    writeFileSync(join(agent, 'auth.json'), JSON.stringify({ openai: { type: 'api_key', key: 'tui-fixture-only' } }));
    return { agent, stop: () => server.stop(true) };
  } catch (error) {
    server.stop(true);
    throw error;
  }
}
