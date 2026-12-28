import { fireEvent, screen } from '@testing-library/react';
import { Modal } from 'antd';
import { afterEach, describe, expect, it, vi } from 'vitest';

import PanelUpdateModal from '@/pages/index/PanelUpdateModal';
import { HttpUtil } from '@/utils';
import { renderWithProviders } from './test-utils';

let restoreUseModal = () => {};

describe('panel update modal', () => {
  afterEach(() => {
    restoreUseModal();
    restoreUseModal = () => {};
    vi.mocked(HttpUtil.post).mockReset();
  });

  it('lets the confirmation close before the update request finishes', () => {
    const confirm = vi.fn();
    const useModal = vi.spyOn(Modal, 'useModal').mockReturnValue([
      {
        confirm,
        error: vi.fn(),
        warning: vi.fn(),
      } as unknown as ReturnType<typeof Modal.useModal>[0],
      <span key="modal-context" />,
    ]);
    restoreUseModal = () => useModal.mockRestore();
    vi.mocked(HttpUtil.post).mockReturnValue(new Promise(() => {}));
    const onClose = vi.fn();
    const onBusy = vi.fn();
    renderWithProviders(
      <PanelUpdateModal
        open
        info={{
          channel: 'dev',
          currentVersion: 'dev+old',
          latestVersion: 'dev+new',
          currentCommit: 'old',
          latestCommit: 'new',
          updateAvailable: true,
        }}
        devChannelEnable
        onClose={onClose}
        onBusy={onBusy}
      />,
    );

    fireEvent.click(screen.getByRole('button', { name: /Update Panel/ }));
    expect(confirm).toHaveBeenCalledOnce();
    const config = confirm.mock.calls[0]?.[0];
    if (!config?.onOk) throw new Error('Confirmation onOk handler was not registered');

    expect(config.onOk()).toBeUndefined();
    expect(onClose).toHaveBeenCalledOnce();
    expect(HttpUtil.post).toHaveBeenCalledWith('/panel/api/server/updatePanel');
    expect(onBusy).toHaveBeenCalledWith({
      busy: true,
      tip: 'Installation is in progress, please do not refresh this page (dev+new)',
    });
  });
});

it('does not expose upstream controls for Life manual releases', () => {
  renderWithProviders(
    <PanelUpdateModal
      open
      info={{
        channel: 'manual',
        currentVersion: '3.3.0',
        latestVersion: '',
        updateAvailable: false,
        reason: 'Verified package required',
      }}
      onClose={vi.fn()}
      onBusy={vi.fn()}
    />,
  );
  expect(screen.getByText('Verified package required')).toBeTruthy();
  expect(screen.queryByRole('switch')).toBeNull();
  expect(screen.queryByRole('button', { name: /Update Panel/ })).toBeNull();
});

it('Life stable uses the explicit selected version without exposing upstream channel controls', () => {
  const confirm = vi.fn();
  const useModal = vi
    .spyOn(Modal, 'useModal')
    .mockReturnValue([
      { confirm, error: vi.fn(), warning: vi.fn() } as unknown as ReturnType<
        typeof Modal.useModal
      >[0],
      <span key="life-modal-context" />,
    ]);
  try {
    vi.mocked(HttpUtil.post).mockReturnValue(new Promise(() => {}));
    renderWithProviders(
      <PanelUpdateModal
        open
        info={{
          channel: 'life-stable',
          currentVersion: '3.4.0',
          latestVersion: '3.4.1',
          updateAvailable: true,
          supported: true,
        }}
        devChannelEnable
        onClose={vi.fn()}
        onBusy={vi.fn()}
      />,
    );
    expect(screen.queryByRole('switch')).toBeNull();
    expect(screen.getByText('3.4.1')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: /Update Panel/ }));
    expect(confirm).toHaveBeenCalledOnce();
    confirm.mock.calls[0]?.[0].onOk();
    expect(HttpUtil.post).toHaveBeenCalledWith('/panel/api/server/updatePanel', {
      version: '3.4.1',
    });
  } finally {
    useModal.mockRestore();
    vi.mocked(HttpUtil.post).mockReset();
  }
});
