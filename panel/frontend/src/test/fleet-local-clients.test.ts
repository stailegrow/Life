import { expect, test } from 'vitest';

import { countLocalClients } from '@/pages/index/fleet';

test('counts each local client once and ignores clients on node inbounds', () => {
  const inbounds = [
    { settings: { clients: [{ email: 'anna' }, { email: 'boris' }] } },
    { settings: JSON.stringify({ clients: [{ email: 'anna' }, { email: 'vera' }] }) },
    { nodeId: 4, settings: { clients: [{ email: 'gleb' }, { email: 'anna' }] } },
  ];
  expect(countLocalClients(inbounds)).toBe(3);
});

test('treats unreadable settings as an inbound without clients', () => {
  expect(countLocalClients([{ settings: '{broken' }, { settings: null }])).toBe(0);
});
