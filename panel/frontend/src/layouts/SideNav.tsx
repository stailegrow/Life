import { useCallback, useMemo, useState } from 'react';
import type { ComponentType } from 'react';
import { useLocation, useNavigate } from 'react-router';
import { useTranslation } from 'react-i18next';
import { Drawer, Menu, Tooltip } from 'antd';
import type { MenuProps } from 'antd';
import {
  ApiOutlined,
  ApartmentOutlined,
  CloseOutlined,
  CloudServerOutlined,
  ClusterOutlined,
  CodeOutlined,
  DashboardOutlined,
  DatabaseOutlined,
  DiscordOutlined,
  ExportOutlined,
  GlobalOutlined,
  ImportOutlined,
  LineChartOutlined,
  LogoutOutlined,
  MailOutlined,
  MenuOutlined,
  MessageOutlined,
  MoonFilled,
  MoonOutlined,
  SafetyOutlined,
  SearchOutlined,
  SettingOutlined,
  SwapOutlined,
  TagsOutlined,
  TeamOutlined,
  ToolOutlined,
} from '@ant-design/icons';

import { HttpUtil } from '@/utils';
import { formatPanelVersion } from '@/lib/panel-version';
import { pauseAnimationsUntilLeave, useTheme } from '@/hooks/useTheme';
import { useAllSettings } from '@/api/queries/useAllSettings';
import { useMediaQuery } from '@/hooks/useMediaQuery';
import { useCommandPalette } from '@/components/command-palette/useCommandPalette';
import LifeMark, { LIFE_PANEL_NAME } from '@/components/brand/LifeMark';
import './SideNav.css';

// The palette listens for Ctrl as well as Cmd, so the chip must not show a
// Mac glyph to the Linux and Windows operators who are most of this panel's.
const SHORTCUT_MODIFIER = /Mac|iPhone|iPad|iPod/.test(navigator.userAgent) ? '⌘' : 'Ctrl';

interface Section {
  key: string;
  icon: ComponentType;
  title: string;
}

// Below this width the sidebar collapses to an icon rail.
const RAIL_BREAKPOINT_PX = 1365;

export default function SideNav() {
  const { t } = useTranslation();
  const { isUltra, toggleUltra } = useTheme();
  const { open: openCommandPalette } = useCommandPalette();
  const navigate = useNavigate();
  const { pathname, hash } = useLocation();
  const { allSetting } = useAllSettings();
  const showSubFormats = !!(allSetting.subJsonEnable || allSetting.subClashEnable);
  const showSubBalancers = !!allSetting.subJsonEnable;
  const [drawerOpen, setDrawerOpen] = useState(false);
  const { isMobile: railMode } = useMediaQuery(RAIL_BREAKPOINT_PX);
  const panelVersion = window.X_UI_CUR_VER || '';

  const sections = useMemo<Section[]>(
    () => [
      { key: '/', icon: DashboardOutlined, title: t('menu.dashboard') },
      { key: '/inbounds', icon: ImportOutlined, title: t('menu.inbounds') },
      { key: '/clients', icon: TeamOutlined, title: t('menu.clients') },
      { key: '/nodes', icon: ClusterOutlined, title: t('menu.nodes') },
      { key: '/routing', icon: SwapOutlined, title: t('menu.routing') },
      { key: '/traffic', icon: LineChartOutlined, title: t('menu.traffic') },
      { key: '/outbound', icon: ExportOutlined, title: t('menu.outbounds') },
      { key: '/xray', icon: ToolOutlined, title: 'Xray' },
      { key: '/settings', icon: SettingOutlined, title: t('menu.settings') },
      { key: '/groups', icon: TagsOutlined, title: t('menu.groups') },
      { key: '/hosts', icon: GlobalOutlined, title: t('menu.hosts') },
      { key: '/api-docs', icon: ApiOutlined, title: t('menu.apiDocs') },
    ],
    [t],
  );

  const settingsChildren = useMemo<NonNullable<MenuProps['items']>>(() => {
    const children: NonNullable<MenuProps['items']> = [
      {
        key: '/settings#general',
        icon: <SettingOutlined aria-hidden />,
        label: t('pages.settings.panelSettings'),
      },
      {
        key: '/settings#security',
        icon: <SafetyOutlined aria-hidden />,
        label: t('pages.settings.securitySettings'),
      },
      {
        key: '/settings#telegram',
        icon: <MessageOutlined aria-hidden />,
        label: t('pages.settings.TGBotSettings'),
      },
      {
        key: '/settings#email',
        icon: <MailOutlined aria-hidden />,
        label: t('pages.settings.emailSettings'),
      },
      {
        key: '/settings#discord',
        icon: <DiscordOutlined aria-hidden />,
        label: t('pages.settings.discordSettings'),
      },
      {
        key: '/settings#subscription',
        icon: <CloudServerOutlined aria-hidden />,
        label: t('pages.settings.subSettings'),
      },
    ];
    if (showSubFormats) {
      children.push({
        key: '/settings#subscription-formats',
        icon: <CodeOutlined aria-hidden />,
        label: t('menu.subFormats'),
      });
    }
    if (showSubBalancers) {
      children.push({
        key: '/settings#subscription-balancers',
        icon: <ApartmentOutlined aria-hidden />,
        label: t('pages.settings.subBalancers.menu'),
      });
    }
    return children;
  }, [t, showSubFormats, showSubBalancers]);

  const xrayChildren = useMemo<NonNullable<MenuProps['items']>>(
    () => [
      {
        key: '/xray#basic',
        icon: <SettingOutlined aria-hidden />,
        label: t('pages.xray.basicTemplate'),
      },
      {
        key: '/xray#balancer',
        icon: <ClusterOutlined aria-hidden />,
        label: t('pages.xray.Balancers'),
      },
      { key: '/xray#dns', icon: <DatabaseOutlined aria-hidden />, label: 'DNS' },
      {
        key: '/xray#advanced',
        icon: <CodeOutlined aria-hidden />,
        label: t('pages.xray.advancedTemplate'),
      },
    ],
    [t],
  );

  const selectedKey =
    pathname === '/settings'
      ? `/settings${hash || '#general'}`
      : pathname === '/xray'
        ? `/xray${hash || '#basic'}`
        : pathname === ''
          ? '/'
          : pathname;
  const selectedKeys = [selectedKey];
  const activeSection = selectedKey.split('#')[0];
  const [openKeys, setOpenKeys] = useState<string[]>(() =>
    activeSection === '/settings' || activeSection === '/xray' ? [activeSection] : [],
  );

  const toItems = useCallback(
    (withIcons: boolean): MenuProps['items'] =>
      sections.map((s) => {
        const Icon = s.icon;
        const icon = withIcons ? <Icon /> : undefined;
        if (s.key === '/settings')
          return {
            key: s.key,
            icon,
            label: s.title,
            children: settingsChildren,
            popupClassName: 'lp-nav-popup',
          };
        if (s.key === '/xray')
          return {
            key: s.key,
            icon,
            label: s.title,
            children: xrayChildren,
            popupClassName: 'lp-nav-popup',
          };
        return { key: s.key, icon, label: s.title };
      }),
    [sections, settingsChildren, xrayChildren],
  );

  const onMenuClick = useCallback<NonNullable<MenuProps['onClick']>>(
    ({ key }) => {
      setDrawerOpen(false);
      navigate(String(key));
    },
    [navigate],
  );

  const logout = useCallback(async () => {
    await HttpUtil.post('/logout');
    window.location.href = window.X_UI_BASE_PATH || '/';
  }, []);

  const switchGlass = useCallback(
    (id: string) => {
      pauseAnimationsUntilLeave(id);
      toggleUltra();
    },
    [toggleUltra],
  );

  const glassLabel = t('menu.theme');

  return (
    <aside className={`lp-sidenav${railMode ? ' is-rail' : ''}`}>
      <div className="lp-sidenav-panel">
        <button type="button" className="lp-brand" onClick={() => navigate('/')}>
          <LifeMark size={24} />
          {!railMode && <span className="lp-brand-name">{LIFE_PANEL_NAME}</span>}
        </button>

        <Tooltip title={railMode ? t('commandPalette.search') : undefined} placement="right">
          <button
            type="button"
            className="lp-search"
            onClick={openCommandPalette}
            aria-label={t('commandPalette.title') || 'Command Palette (Ctrl + K)'}
          >
            <SearchOutlined aria-hidden />
            {!railMode && (
              <>
                <span className="lp-search-text">{t('commandPalette.search') || 'Search...'}</span>
                <span className="lp-kbd">
                  <span className="kbd-cmd">{SHORTCUT_MODIFIER}</span>
                  <span className="kbd-key">K</span>
                </span>
              </>
            )}
          </button>
        </Tooltip>

        <Menu
          mode="inline"
          className="lp-nav"
          inlineCollapsed={railMode}
          selectedKeys={selectedKeys}
          openKeys={railMode ? undefined : openKeys}
          onOpenChange={(keys) => setOpenKeys(keys as string[])}
          items={toItems(true)}
          onClick={onMenuClick}
        />

        <div className="lp-sidenav-foot">
          {panelVersion && !railMode && (
            <span className="lp-version">{formatPanelVersion(panelVersion)}</span>
          )}
          <Tooltip title={glassLabel} placement="right">
            <button
              id="lp-glass-switch"
              type="button"
              className="lp-icon-btn"
              aria-label={glassLabel}
              onClick={() => switchGlass('lp-glass-switch')}
            >
              {isUltra ? <MoonFilled aria-hidden /> : <MoonOutlined aria-hidden />}
            </button>
          </Tooltip>
          <Tooltip title={t('logout')} placement="right">
            <button
              type="button"
              className="lp-icon-btn lp-logout"
              aria-label={t('logout')}
              onClick={logout}
            >
              <LogoutOutlined aria-hidden />
            </button>
          </Tooltip>
        </div>
      </div>

      <button
        type="button"
        className="lp-burger"
        aria-label={t('menu.openMenu')}
        onClick={() => setDrawerOpen(true)}
      >
        <MenuOutlined aria-hidden />
      </button>

      <Drawer
        placement="left"
        closable={false}
        open={drawerOpen}
        rootClassName="lp-drawer"
        size="min(82vw, 320px)"
        styles={{
          wrapper: { padding: 0 },
          body: { padding: 0, display: 'flex', flexDirection: 'column', height: '100%' },
          header: { display: 'none' },
        }}
        onClose={() => setDrawerOpen(false)}
      >
        <div className="lp-drawer-head">
          <span className="lp-brand">
            <LifeMark size={24} />
            <span className="lp-brand-name">{LIFE_PANEL_NAME}</span>
          </span>
          <button
            className="lp-icon-btn"
            type="button"
            aria-label={t('close')}
            onClick={() => setDrawerOpen(false)}
          >
            <CloseOutlined aria-hidden />
          </button>
        </div>
        <Menu
          mode="inline"
          className="lp-drawer-menu"
          selectedKeys={selectedKeys}
          defaultOpenKeys={[activeSection]}
          items={toItems(true)}
          onClick={onMenuClick}
        />
        <div className="lp-drawer-foot">
          <button
            type="button"
            className="lp-icon-btn"
            aria-label={glassLabel}
            onClick={toggleUltra}
          >
            {isUltra ? <MoonFilled aria-hidden /> : <MoonOutlined aria-hidden />}
          </button>
          {panelVersion && <span className="lp-version">{formatPanelVersion(panelVersion)}</span>}
          <button type="button" className="lp-drawer-logout" onClick={logout}>
            <LogoutOutlined aria-hidden /> {t('logout')}
          </button>
        </div>
      </Drawer>
    </aside>
  );
}
