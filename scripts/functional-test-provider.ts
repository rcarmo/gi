// Loopback provider for the legacy browser matrix. Gi still runs its real
// durable engine, tool dispatch, provider adapter and SSE projection.
const state = process.argv[2];
if (!state) throw new Error('test state directory required');

type Message = { role?: string; content?: string | { text?: string }[] };
const text = (message?: Message) => typeof message?.content === 'string'
  ? message.content : message?.content?.map(part => part.text || '').join('') || '';

const server = Bun.serve({
  hostname: '127.0.0.1',
  port: 0,
  async fetch(request) {
    if (request.method !== 'POST' || !new URL(request.url).pathname.endsWith('/chat/completions')) {
      return new Response('Not found', { status: 404 });
    }
    const { messages = [] } = await request.json() as { messages?: Message[] };
    const userIndex = messages.findLastIndex(msg => msg.role === 'user');
    const prompt = text(messages[userIndex]);
    const results = messages.slice(userIndex + 1).filter(msg => msg.role === 'tool');
    const projection = prompt === 'Inspect conversation projection';
    const tool = projection || prompt === 'tool timing proof';
    const chunk = (delta: object, reason: string | null = null) => ({ choices: [{ index: 0, delta, finish_reason: reason }] });
    let chunks: object[];
    if (prompt === 'Fail conversation projection') {
      return new Response('conversation fixture failure', { status: 500 });
    }
    if (prompt === 'Fail after a streamed prefix') {
      // OpenAI Completions reports stream failures as an SSE error event.
      const prefix = chunk({ role: 'assistant', content: 'Retained streamed prefix after error' });
      return new Response(`data: ${JSON.stringify(prefix)}\n\nevent: error\ndata: deterministic stream failure\n\n`, {
        headers: { 'Content-Type': 'text/event-stream' },
      });
    }
    if (tool && !results.length) {
      chunks = [chunk({ role: 'assistant', ...(projection && { content: 'Let me inspect.' }),
        tool_calls: [{ index: 0, id: 'tool-browser-fixture', type: 'function', function: { name: 'bash',
          arguments: JSON.stringify({ command: projection ? "printf 'PRIVATE TOOL OUTPUT\\nfile listing\\n'" : "printf 'Tool timing result\\n'" }) } }] }), chunk({}, 'tool_calls')];
    } else {
      const answer = projection ? '**Visible reply**\n\n- ordered item' : `Gi received: ${prompt}`;
      chunks = [chunk({ role: 'assistant', content: answer }), chunk({}, 'stop')];
    }
    return new Response(chunks.map(part => `data: ${JSON.stringify(part)}\n\n`).join('') + 'data: [DONE]\n\n', {
      headers: { 'Content-Type': 'text/event-stream' },
    });
  },
});
await Bun.write(`${state}/provider-port`, String(server.port));
