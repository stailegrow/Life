import { createContext, useCallback, useContext, useLayoutEffect, useMemo, useState } from 'react';
import type { ReactNode } from 'react';
import { theme as antdTheme } from 'antd';
import type { ThemeConfig } from 'antd';

const STORAGE_DARK = 'dark-mode';
const STORAGE_ULTRA = 'isUltraDarkThemeEnabled';

function readBool(key: string, fallback: boolean): boolean {
  const raw = localStorage.getItem(key);
  if (raw === null) return fallback;
  return raw === 'true';
}

function applyDom(isDark: boolean, isUltra: boolean) {
  document.body.classList.remove('dark', 'light');
  document.body.classList.add(isDark ? 'dark' : 'light');
  // Native scrollbars read color-scheme, not the body class.
  document.documentElement.style.colorScheme = isDark ? 'dark' : 'light';
  if (isUltra) {
    document.documentElement.setAttribute('data-theme', 'ultra-dark');
  } else {
    document.documentElement.removeAttribute('data-theme');
  }
  const msg = document.getElementById('message');
  if (msg) {
    msg.classList.remove('dark', 'light');
    msg.classList.add(isDark ? 'dark' : 'light');
  }
}

// module load so the document is in the right theme before React mounts.
// Glass is dark-only; the stored light preference from upstream is ignored.
const initialDark = true;
const initialUltra = readBool(STORAGE_ULTRA, false);
applyDom(initialDark, initialUltra);

// Graphite + lime palette (custom fork). Ultra = same accent on pure black.
// Life Panel "Glass" (ported from NetPulse): warm blurred backdrop, frosted
// translucent surfaces, orange accent. Ultra is the same glass on black.
const ACCENT = '#ff7a1f';
const GLASS_FONT =
  "-apple-system, BlinkMacSystemFont, 'Segoe UI Variable', 'Segoe UI', 'Inter Variable', Inter, Roboto, sans-serif";
const GLASS_MONO =
  "'SF Mono', 'JetBrains Mono Variable', 'JetBrains Mono', Menlo, Consolas, monospace";
const GLASS_TOKENS = {
  colorPrimary: ACCENT,
  colorPrimaryHover: '#ff8d3d',
  colorPrimaryActive: '#e8680f',
  colorPrimaryBg: 'rgba(255, 122, 31, 0.16)',
  colorPrimaryBgHover: 'rgba(255, 122, 31, 0.24)',
  colorPrimaryBorder: 'rgba(255, 122, 31, 0.45)',
  colorLink: '#ff9a52',
  colorLinkHover: '#ffb27a',
  colorLinkActive: ACCENT,
  colorInfo: '#6db9ff',
  colorSuccess: '#43dc98',
  colorWarning: '#f7cb4a',
  colorError: '#ff4d6a',
  colorTextLightSolid: '#ffffff',
  colorText: '#f6f1ec',
  colorTextSecondary: '#cfc5bc',
  colorTextTertiary: '#9c9188',
  colorTextQuaternary: '#62584f',
  colorBorder: 'rgba(255, 255, 255, 0.15)',
  colorBorderSecondary: 'rgba(255, 255, 255, 0.09)',
  colorSplit: 'rgba(255, 255, 255, 0.09)',
  colorFill: 'rgba(255, 255, 255, 0.12)',
  colorFillSecondary: 'rgba(255, 255, 255, 0.08)',
  colorFillTertiary: 'rgba(255, 255, 255, 0.055)',
  colorFillQuaternary: 'rgba(255, 255, 255, 0.035)',
  colorBgMask: 'rgba(10, 7, 5, 0.6)',
  fontFamily: GLASS_FONT,
  fontFamilyCode: GLASS_MONO,
  fontSize: 13,
  borderRadius: 9,
  borderRadiusLG: 14,
  borderRadiusSM: 8,
  borderRadiusXS: 6,
  controlHeight: 30,
  controlHeightLG: 36,
  controlHeightSM: 24,
  padding: 14,
  paddingLG: 18,
  margin: 14,
  marginLG: 18,
  boxShadow: '0 10px 30px rgba(0, 0, 0, 0.18)',
  boxShadowSecondary: '0 18px 50px rgba(0, 0, 0, 0.45)',
  wireframe: false,
};
const DARK_TOKENS = {
  ...GLASS_TOKENS,
  colorBgBase: '#16120f',
  colorBgLayout: 'transparent',
  colorBgContainer: 'rgba(255, 255, 255, 0.055)',
  colorBgElevated: '#2a221d',
  colorBgSpotlight: '#3a2f28',
};
const ULTRA_DARK_TOKENS = {
  ...GLASS_TOKENS,
  colorBgBase: '#050505',
  colorBgLayout: 'transparent',
  colorBgContainer: 'rgba(255, 255, 255, 0.045)',
  colorBgElevated: '#1a1716',
  colorBgSpotlight: '#2a2624',
};
const LAYOUT_TOKENS = {
  bodyBg: 'transparent',
  headerBg: 'transparent',
  headerColor: '#f6f1ec',
  footerBg: 'transparent',
  siderBg: 'transparent',
  triggerBg: 'rgba(255, 255, 255, 0.06)',
  triggerColor: '#f6f1ec',
};
const MENU_TOKENS = {
  itemBg: 'transparent',
  subMenuItemBg: 'transparent',
  popupBg: '#2a221d',
  itemColor: '#f6f1ec',
  itemHoverColor: '#ffffff',
  itemHoverBg: 'rgba(255, 255, 255, 0.08)',
  itemSelectedBg: ACCENT,
  itemSelectedColor: '#ffffff',
  horizontalItemSelectedColor: '#ffffff',
  horizontalItemSelectedBg: ACCENT,
  horizontalItemHoverBg: 'rgba(255, 255, 255, 0.1)',
  horizontalItemHoverColor: '#ffffff',
  darkItemBg: 'transparent',
  darkSubMenuItemBg: 'transparent',
  darkPopupBg: '#2a221d',
  darkItemSelectedBg: ACCENT,
  darkItemSelectedColor: '#ffffff',
  darkItemColor: '#cfc5bc',
  darkItemHoverColor: '#ffffff',
};
const CARD_TOKENS = {
  colorBorderSecondary: 'rgba(255, 255, 255, 0.12)',
  bodyPadding: 16,
  headerHeight: 44,
};
const DARK_LAYOUT_TOKENS = LAYOUT_TOKENS;
const ULTRA_DARK_LAYOUT_TOKENS = LAYOUT_TOKENS;
const DARK_MENU_TOKENS = MENU_TOKENS;
const ULTRA_DARK_MENU_TOKENS = { ...MENU_TOKENS, popupBg: '#1a1716', darkPopupBg: '#1a1716' };
const DARK_CARD_TOKENS = CARD_TOKENS;
const ULTRA_DARK_CARD_TOKENS = CARD_TOKENS;
const DARK_EXTRA_COMPONENTS = {
  Table: {
    headerBg: 'transparent',
    headerColor: '#9c9188',
    headerSplitColor: 'transparent',
    rowHoverBg: 'rgba(255, 255, 255, 0.05)',
    rowSelectedBg: 'rgba(255, 122, 31, 0.12)',
    rowSelectedHoverBg: 'rgba(255, 122, 31, 0.18)',
    borderColor: 'rgba(255, 255, 255, 0.08)',
    cellPaddingBlock: 8,
    cellPaddingInline: 9,
    cellPaddingBlockMD: 7,
    cellPaddingInlineMD: 8,
    cellFontSize: 13,
  },
  Modal: { contentBg: 'rgba(36, 29, 24, 0.94)', headerBg: 'transparent', footerBg: 'transparent' },
  Drawer: { colorBgElevated: 'rgba(30, 24, 20, 0.92)' },
  Input: { activeBg: 'rgba(0, 0, 0, 0.3)', hoverBg: 'rgba(0, 0, 0, 0.26)' },
  Select: { selectorBg: 'rgba(0, 0, 0, 0.22)', optionSelectedBg: 'rgba(255, 122, 31, 0.18)' },
  Segmented: {
    itemSelectedBg: ACCENT,
    itemSelectedColor: '#ffffff',
    trackBg: 'rgba(0, 0, 0, 0.22)',
  },
  Tooltip: { colorBgSpotlight: '#3a2f28' },
  Tag: { defaultBg: 'rgba(255, 255, 255, 0.06)' },
  Tabs: { horizontalItemPadding: '5px 12px', titleFontSize: 13 },
};
const STATISTIC_TOKENS = {
  contentFontSize: 17,
  titleFontSize: 11,
};
const LIGHT_CONTRAST_TOKENS = {
  colorTextDescription: 'rgba(0, 0, 0, 0.58)',
  colorTextTertiary: 'rgba(0, 0, 0, 0.58)',
  colorTextPlaceholder: '#767676',
  colorError: '#cf1322',
  colorErrorText: '#cf1322',
  colorSuccessText: '#237804',
};
const LIGHT_BUTTON_TOKENS = {
  colorPrimary: '#0958d9',
  colorPrimaryHover: '#2468e5',
  colorPrimaryActive: '#073ea8',
};

// hashed:false drops the `:where(.css-<hash>)` wrapper antd puts around every
// rule. It costs nothing in specificity — `:where()` contributes zero, so the
// panel's own `.ant-*` overrides still win — and it removes roughly 5,700
// wrappers, 16% of the generated stylesheet, from what the browser has to parse.
//
// cssVar.key pins the CSS-variable scope. Every panel page mounts its own
// ConfigProvider (there is no root one), and without a fixed key each mints a
// fresh useId-derived scope, so navigating re-serialises and re-injects the whole
// token block under a new class instead of reusing the one already in the head.
const SHARED_STYLE_CONFIG = {
  hashed: false,
  cssVar: { key: 'xui' },
} as const;

export function buildAntdThemeConfig(isDark: boolean, isUltra: boolean): ThemeConfig {
  if (!isDark) {
    return {
      ...SHARED_STYLE_CONFIG,
      algorithm: antdTheme.defaultAlgorithm,
      token: LIGHT_CONTRAST_TOKENS,
      components: {
        Statistic: STATISTIC_TOKENS,
        Button: LIGHT_BUTTON_TOKENS,
      },
    };
  }
  return {
    ...SHARED_STYLE_CONFIG,
    algorithm: antdTheme.darkAlgorithm,
    token: isUltra ? ULTRA_DARK_TOKENS : DARK_TOKENS,
    components: {
      Layout: isUltra ? ULTRA_DARK_LAYOUT_TOKENS : DARK_LAYOUT_TOKENS,
      Menu: isUltra ? ULTRA_DARK_MENU_TOKENS : DARK_MENU_TOKENS,
      Card: isUltra ? ULTRA_DARK_CARD_TOKENS : DARK_CARD_TOKENS,
      Statistic: STATISTIC_TOKENS,
      ...DARK_EXTRA_COMPONENTS,
    },
  };
}

export function pauseAnimationsUntilLeave(elementId: string): void {
  document.documentElement.setAttribute('data-theme-animations', 'off');
  const el = document.getElementById(elementId);
  if (!el) return;
  const restore = () => {
    document.documentElement.removeAttribute('data-theme-animations');
    el.removeEventListener('mouseleave', restore);
    el.removeEventListener('touchend', restore);
  };
  el.addEventListener('mouseleave', restore);
  el.addEventListener('touchend', restore);
}

interface ThemeContextValue {
  isDark: boolean;
  isUltra: boolean;
  toggleTheme: () => void;
  toggleUltra: () => void;
  antdThemeConfig: ThemeConfig;
}

const ThemeContext = createContext<ThemeContextValue | null>(null);

export function ThemeProvider({ children }: { children: ReactNode }) {
  const isDark = initialDark;
  const [isUltra, setIsUltra] = useState<boolean>(initialUltra);

  useLayoutEffect(() => {
    applyDom(isDark, isUltra);
    localStorage.setItem(STORAGE_DARK, String(isDark));
    localStorage.setItem(STORAGE_ULTRA, String(isUltra));
  }, [isDark, isUltra]);

  // Theme buttons switch between warm glass and black glass.
  const toggleTheme = useCallback(() => setIsUltra((v) => !v), []);
  const toggleUltra = useCallback(() => setIsUltra((v) => !v), []);

  const antdThemeConfig = useMemo(() => buildAntdThemeConfig(isDark, isUltra), [isDark, isUltra]);

  const value = useMemo<ThemeContextValue>(
    () => ({ isDark, isUltra, toggleTheme, toggleUltra, antdThemeConfig }),
    [isDark, isUltra, toggleTheme, toggleUltra, antdThemeConfig],
  );

  return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>;
}

export function useTheme(): ThemeContextValue {
  const ctx = useContext(ThemeContext);
  if (!ctx) throw new Error('useTheme must be used inside <ThemeProvider>');
  return ctx;
}
