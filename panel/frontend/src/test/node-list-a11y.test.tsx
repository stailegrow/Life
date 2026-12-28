import { screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';

import NodeList, { NodeConfigStatus } from '@/pages/nodes/NodeList';
import type { NodeRecord } from '@/schemas/node';

import { renderWithProviders } from './test-utils';

const noop = () => {};

const failing: NodeRecord = {
  id: 1,
  name: 'edge',
  guid: 'e1',
  transitive: false,
  enable: true,
  status: 'offline',
  lastError: 'dial tcp 10.0.0.2:2053: i/o timeout',
};

function renderList(isMobile: boolean) {
  renderWithProviders(
    <NodeList
      nodes={[failing]}
      isMobile={isMobile}
      selectedIds={[]}
      onSelectionChange={noop}
      onAdd={noop}
      onMtls={noop}
      onEdit={noop}
      onDelete={noop}
      onProbe={noop}
      onToggleEnable={noop}
      onUpdateNode={noop}
      onUpdateSelected={noop}
    />,
  );
}

// The error lived only in a hover tooltip and the enable switch had no name, so a
// screen reader heard "exclamation-circle" and "switch" (s-ui#1293).
describe('NodeList screen-reader names', () => {
  it('announces the node error from the status column', () => {
    renderList(false);

    expect(screen.getByRole('img', { name: failing.lastError }).tagName).toBe('SPAN');
  });

  it.each([false, true])('names the enable switch (mobile=%s)', (isMobile) => {
    renderList(isMobile);

    expect(screen.getByRole('switch', { name: 'Enabled' }).getAttribute('aria-checked')).toBe(
      'true',
    );
  });
});

describe('Node configuration status', () => {
  it('distinguishes paused sync and running core held-back report', () => {
    renderWithProviders(
      <NodeConfigStatus
        node={{
          id: 1,
          enable: false,
          configDirty: true,
          status: 'online',
          xrayState: 'running',
          xrayError: 'Refused configuration',
        }}
      />,
    );
    expect(screen.getByText('Config sync paused')).toBeTruthy();
    expect(screen.getByText('Xray apply not confirmed')).toBeTruthy();
  });
  it('does not claim applied config from a clear master queue', () => {
    renderWithProviders(
      <NodeConfigStatus node={{ id: 1, enable: true, configDirty: false, status: 'online' }} />,
    );
    expect(screen.getByText('Master sync clear')).toBeTruthy();
    expect(screen.queryByText('Applied')).toBeNull();
  });
  it('does not infer sync state for old or transitive nodes', () => {
    renderWithProviders(
      <NodeConfigStatus node={{ id: 0, transitive: true, configDirty: false }} />,
    );
    expect(screen.getByText('Config status unknown')).toBeTruthy();
  });
});

describe('corporate per-node rollout controls', () => {
  it.each([false, true])('hides remote updater actions (mobile=%s)', (isMobile) => {
    renderWithProviders(
      <NodeList
        nodes={[{ ...failing, status: 'online' }]}
        isMobile={isMobile}
        allowRemoteUpdate={false}
        selectedIds={[1]}
        onSelectionChange={noop}
        onAdd={noop}
        onMtls={noop}
        onEdit={noop}
        onDelete={noop}
        onProbe={noop}
        onToggleEnable={noop}
        onUpdateNode={noop}
        onUpdateSelected={noop}
      />,
    );
    expect(screen.queryByRole('button', { name: 'Update Panel' })).toBeNull();
    expect(
      screen.getByText(
        'Central panel updates are disabled. Install verified Life VPN packages separately.',
      ),
    ).toBeTruthy();
  });
});
