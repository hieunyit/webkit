// Local, read-only MCP server. Its root is fixed at process startup and never
// exposed as a tool parameter. Keep stdout exclusively for the stdio transport.
import { McpServer } from '@modelcontextprotocol/sdk/server/mcp.js';
import { StdioServerTransport } from '@modelcontextprotocol/sdk/server/stdio.js';
import { z } from 'zod';
import { lookup, markdown, tools } from './context.mjs';
import { CliError } from './util.mjs';

export async function serve(root) {
  const server = new McpServer({ name: 'webkit-developer', version: '1.0.0' });
  for (const [kind, [name, description]] of Object.entries(tools)) {
    server.registerTool(name, {
      description: description + ' Omit query to list. Read the next chunk with offset.',
      inputSchema: z.strictObject({
        query: z.string().max(200).optional(),
        maxChars: z.number().int().min(256).max(16000).optional(),
        offset: z.number().int().nonnegative().optional(),
      }),
      annotations: { readOnlyHint: true, destructiveHint: false, openWorldHint: false },
    }, async ({ query, maxChars, offset }) => {
      try {
        const result = await lookup(root, kind, query, maxChars, offset);
        return { content: [{ type: 'text', text: markdown(result) }] };
      } catch (err) {
        // Avoid leaking local paths, parser excerpts or stack traces to the client.
        const text = err instanceof CliError ? err.message : 'Source unavailable or malformed. Check the Webkit checkout.';
        return { isError: true, content: [{ type: 'text', text }] };
      }
    });
  }
  await server.connect(new StdioServerTransport());
}
