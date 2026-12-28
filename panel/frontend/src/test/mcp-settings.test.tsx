import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { AllSetting } from '@/models/setting';
import SecurityTab from '@/pages/settings/SecurityTab';
import { ClipboardManager, HttpUtil } from '@/utils';

afterEach(() => {
  vi.restoreAllMocks();
  delete window.X_UI_BASE_PATH;
});

describe('MCP opt-in and endpoint', () => {
  it('reflects persisted disabled state, copies the scoped URL, and only enables after a successful explicit change', async () => {
    window.X_UI_BASE_PATH = '/private-panel/';
    vi.spyOn(HttpUtil, 'get').mockImplementation(
      async (path) =>
        ({
          success: true,
          msg: '',
          obj: path.endsWith('/mcp') ? { enabled: false } : [],
        }) as never,
    );
    const post = vi
      .spyOn(HttpUtil, 'post')
      .mockResolvedValue({ success: true, msg: '', obj: { enabled: true } });
    const copy = vi.spyOn(ClipboardManager, 'copyText').mockResolvedValue(true);
    render(
      <SecurityTab allSetting={{} as AllSetting} updateSetting={vi.fn()} saveSetting={vi.fn()} />,
    );
    fireEvent.click(screen.getByRole('tab', { name: /API Token/ }));
    const toggle = await screen.findByRole('switch', { name: 'MCP diagnostics' });
    await waitFor(() => expect(toggle.getAttribute('aria-checked')).toBe('false'));
    await waitFor(() => expect(screen.getByText('Disabled')).toBeTruthy());
    expect(post).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Copy MCP URL' }));
    expect(copy).toHaveBeenCalledWith(`${window.location.origin}/private-panel/panel/api/mcp`);
    fireEvent.click(toggle);
    await waitFor(() =>
      expect(post).toHaveBeenCalledWith('/panel/api/setting/mcp', { enabled: true }),
    );
    await waitFor(() => expect(toggle.getAttribute('aria-checked')).toBe('true'));
  });
});
