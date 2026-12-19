import { readFileSync } from 'node:fs';

// Run plugin code only for workspaces registered by webkit-plugin sync.
const { workspaces } = JSON.parse(readFileSync(new URL('../package.json', import.meta.url), 'utf8'));
export const pluginDirs = workspaces.filter((dir) => /^\.\.\/plugins\/[a-z][a-z0-9_]*\/frontend$/.test(dir));
