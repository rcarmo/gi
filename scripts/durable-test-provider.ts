// Offline test provider. It binds only to IPv4 loopback on a free port.
const state = process.argv[2];
if (!state) throw new Error('test state directory required');
let requests = 0;
const server = Bun.serve({
    hostname: '127.0.0.1',
    port: 0,
    async fetch(request) {
        if (request.method !== 'POST' || !new URL(request.url).pathname.endsWith('/chat/completions')) {
            return new Response('Not found', { status: 404 });
        }
        const body = await request.json() as { messages?: { role?: string; content?: unknown }[] };
        await Bun.write(`${state}/requests`, String(++requests));
        const lastUser = body.messages?.findLast(msg => msg.role === 'user');
        const last = JSON.stringify(lastUser?.content ?? '');
        if (last.includes('Fail visual fixture')) {
            return new Response('deterministic visual failure', { status: 500 });
        }
        if (last.includes('Abort durable PTY')) {
            await Bun.write(`${state}/streaming`, '1');
            const stream = new ReadableStream({
                start(controller) {
                    const chunk = { choices: [{ index: 0, delta: { role: 'assistant', content: 'Waiting for Escape.' }, finish_reason: null }] };
                    controller.enqueue(new TextEncoder().encode(`data: ${JSON.stringify(chunk)}\n\n`));
                },
                async cancel() { await Bun.write(`${state}/aborted`, '1'); },
            });
            return new Response(stream, {headers: {'Content-Type': 'text/event-stream'}});
        }
        const shellCheck = last.includes('Check durable shell context');
        const shellIncluded = body.messages?.some(msg => JSON.stringify(msg.content).includes('Ran `printf durable-shell-context`'));
        const shellExcluded = body.messages?.some(msg => JSON.stringify(msg.content).includes('durable-shell-hidden'));
        const clone = last.includes('Verify durable clone');
        const expected = body.messages?.some(msg => JSON.stringify(msg.content).includes('Verify durable terminal'));
        const visual = last.includes('Visual fixture prompt');
        const tool = body.messages?.some(msg => JSON.stringify(msg.content).includes('Verify durable tool'));
        const result = body.messages?.some(msg => JSON.stringify(msg.content).includes('Durable tool output.'));
        const chunks = !shellCheck && !clone && tool && !result ? [
            { choices: [{ index: 0, delta: { role: 'assistant', tool_calls: [{ index: 0, id: 'tool-pty-1', type: 'function', function: { name: 'bash', arguments: JSON.stringify({ command: "printf 'Durable tool output.'" }) } }] }, finish_reason: null }] },
            { choices: [{ index: 0, delta: {}, finish_reason: 'tool_calls' }] },
        ] : [
            { choices: [{ index: 0, delta: { role: 'assistant', content: shellCheck ? (shellIncluded && !shellExcluded ? 'Durable shell context retained.' : 'Durable shell context failed.') : clone ? (expected && result ? 'Durable clone kept context.' : 'Durable clone lost context.') : tool ? 'Durable tool answer.' : expected ? 'Durable terminal answer.' : visual ? 'The workbench is ready.' : 'Unexpected fixture request.' }, finish_reason: null }] },
            { choices: [{ index: 0, delta: {}, finish_reason: 'stop' }] },
        ];
        return new Response(chunks.map(chunk => `data: ${JSON.stringify(chunk)}\n\n`).join('') + 'data: [DONE]\n\n', {
            headers: { 'Content-Type': 'text/event-stream' },
        });
    },
});
await Bun.write(`${state}/provider-port`, String(server.port));
