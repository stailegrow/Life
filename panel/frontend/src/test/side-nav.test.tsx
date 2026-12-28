import { act, fireEvent, screen, within } from '@testing-library/react';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router';
import { expect, test, vi } from 'vitest';

import AppSidebar from '@/layouts/AppSidebar';
import { renderWithProviders } from './test-utils';

vi.mock('@/api/queries/useAllSettings', () => ({
  useAllSettings: () => ({ allSetting: {} }),
}));

function LocationProbe() {
  const { pathname, hash } = useLocation();
  return <output data-testid="location">{pathname + hash}</output>;
}

// rc-menu registers its items in a microtask after render; settle it inside act().
async function renderNavAt(path: string) {
  const view = renderWithProviders(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route
          path="*"
          element={
            <>
              <AppSidebar />
              <LocationProbe />
            </>
          }
        />
      </Routes>
    </MemoryRouter>,
  );
  await act(async () => {});
  return view;
}

async function openDrawerMenu() {
  fireEvent.click(screen.getByRole('button', { name: 'Open menu' }));
  await act(async () => {});
  return document.querySelector('.lp-drawer-menu') as HTMLElement;
}

test('highlights the section of the current page and nothing else', async () => {
  await renderNavAt('/inbounds');
  const menu = await openDrawerMenu();
  const selected = Array.from(menu.querySelectorAll('.ant-menu-item-selected')).map((el) =>
    el.textContent?.trim(),
  );
  expect(selected).toEqual(['Inbounds']);
});

test('navigates to a section when its item is clicked', async () => {
  await renderNavAt('/');
  const menu = await openDrawerMenu();
  fireEvent.click(within(menu).getByText('Clients'));
  await act(async () => {});
  expect(screen.getByTestId('location').textContent).toBe('/clients');
});

test('opens the settings submenu on a settings sub-page and selects that sub-page', async () => {
  await renderNavAt('/settings#telegram');
  const menu = await openDrawerMenu();
  const selected = menu.querySelector('.ant-menu-item-selected');
  expect(selected?.textContent?.trim()).toBe('Telegram Bot');
});

test('labels the palette shortcut with the modifier the platform actually uses', async () => {
  const view = await renderNavAt('/');
  const chip = view.container.querySelector('.lp-kbd');
  expect(chip?.textContent).toBe('CtrlK');
});
