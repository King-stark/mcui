import { theme, type ThemeConfig as AntdThemeConfig } from 'antd';
import { tr, type TxFn } from './i18n';

export type ThemeMode = 'light' | 'dark' | 'system';
export type ThemeStyle = 'flat' | '3d';
export type ThemePaletteId = 'blue' | 'emerald' | 'violet' | 'amber' | 'rose' | 'slate';

export interface ThemeConfig {
  mode: ThemeMode;
  style: ThemeStyle;
  palette: ThemePaletteId;
}

export interface ThemePaletteMeta {
  id: ThemePaletteId;
  name: string;
  description: string;
  lightPrimary: string;
  darkPrimary: string;
  secondaryColor: string;
  gradient: string;
  glowLight: string;
  glowDark: string;
  softLight: string;
  softDark: string;
  softBorderLight: string;
  softBorderDark: string;
  shadowColor: string;
}

export function getThemePalettes(tx: TxFn = tr): ThemePaletteMeta[] {
  return [
    {
      id: 'blue',
      name: tx('晴空蓝', 'Sky Blue'),
      description: tx('经典科技蓝，清爽稳重', 'Classic crisp tech blue'),
      lightPrimary: '#2563eb',
      darkPrimary: '#3b82f6',
      secondaryColor: '#0ea5e9',
      gradient: 'linear-gradient(135deg, #2563eb, #0ea5e9)',
      glowLight: '#e8f0fe',
      glowDark: '#17233b',
      softLight: 'rgba(37, 99, 235, 0.09)',
      softDark: 'rgba(59, 130, 246, 0.16)',
      softBorderLight: 'rgba(37, 99, 235, 0.22)',
      softBorderDark: 'rgba(59, 130, 246, 0.34)',
      shadowColor: 'rgba(37, 99, 235, 0.42)',
    },
    {
      id: 'emerald',
      name: tx('翡翠绿', 'Emerald'),
      description: tx('终端运维风，舒适耐看', 'Terminal ops green, easy on the eyes'),
      lightPrimary: '#059669',
      darkPrimary: '#10b981',
      secondaryColor: '#14b8a6',
      gradient: 'linear-gradient(135deg, #059669, #14b8a6)',
      glowLight: '#e6f7f1',
      glowDark: '#102a24',
      softLight: 'rgba(5, 150, 105, 0.09)',
      softDark: 'rgba(16, 185, 129, 0.16)',
      softBorderLight: 'rgba(5, 150, 105, 0.22)',
      softBorderDark: 'rgba(16, 185, 129, 0.34)',
      shadowColor: 'rgba(5, 150, 105, 0.4)',
    },
    {
      id: 'violet',
      name: tx('星云紫', 'Nebula Violet'),
      description: tx('现代紫罗兰，优雅深邃', 'Modern violet, sleek and deep'),
      lightPrimary: '#7c3aed',
      darkPrimary: '#8b5cf6',
      secondaryColor: '#6366f1',
      gradient: 'linear-gradient(135deg, #7c3aed, #6366f1)',
      glowLight: '#f0eafe',
      glowDark: '#1e1936',
      softLight: 'rgba(124, 58, 237, 0.09)',
      softDark: 'rgba(139, 92, 246, 0.16)',
      softBorderLight: 'rgba(124, 58, 237, 0.22)',
      softBorderDark: 'rgba(139, 92, 246, 0.34)',
      shadowColor: 'rgba(124, 58, 237, 0.4)',
    },
    {
      id: 'amber',
      name: tx('琥珀橙', 'Amber Gold'),
      description: tx('暖调活力橙，醒目清晰', 'Warm vibrant amber, crisp contrast'),
      lightPrimary: '#d97706',
      darkPrimary: '#f59e0b',
      secondaryColor: '#f97316',
      gradient: 'linear-gradient(135deg, #d97706, #f97316)',
      glowLight: '#fef3e2',
      glowDark: '#2b1e10',
      softLight: 'rgba(217, 119, 6, 0.09)',
      softDark: 'rgba(245, 158, 11, 0.16)',
      softBorderLight: 'rgba(217, 119, 6, 0.24)',
      softBorderDark: 'rgba(245, 158, 11, 0.35)',
      shadowColor: 'rgba(217, 119, 6, 0.4)',
    },
    {
      id: 'rose',
      name: tx('绯红玫瑰', 'Crimson Rose'),
      description: tx('高辨识度玫红，个性鲜明', 'Distinctive high-contrast rose'),
      lightPrimary: '#e11d48',
      darkPrimary: '#f43f5e',
      secondaryColor: '#ec4899',
      gradient: 'linear-gradient(135deg, #e11d48, #ec4899)',
      glowLight: '#fde8ee',
      glowDark: '#2e1420',
      softLight: 'rgba(225, 29, 72, 0.09)',
      softDark: 'rgba(244, 63, 94, 0.16)',
      softBorderLight: 'rgba(225, 29, 72, 0.22)',
      softBorderDark: 'rgba(244, 63, 94, 0.34)',
      shadowColor: 'rgba(225, 29, 72, 0.4)',
    },
    {
      id: 'slate',
      name: tx('极简石墨', 'Minimal Slate'),
      description: tx('低饱和灰调，专注数据本身', 'Muted slate gray, focused on data'),
      lightPrimary: '#334155',
      darkPrimary: '#64748b',
      secondaryColor: '#475569',
      gradient: 'linear-gradient(135deg, #334155, #64748b)',
      glowLight: '#e8edf3',
      glowDark: '#171e2b',
      softLight: 'rgba(51, 65, 85, 0.09)',
      softDark: 'rgba(100, 116, 139, 0.2)',
      softBorderLight: 'rgba(51, 65, 85, 0.22)',
      softBorderDark: 'rgba(100, 116, 139, 0.36)',
      shadowColor: 'rgba(51, 65, 85, 0.38)',
    },
  ];
}

export const THEME_PALETTES: ThemePaletteMeta[] = getThemePalettes();

export const DEFAULT_THEME_CONFIG: ThemeConfig = {
  mode: 'system',
  style: 'flat',
  palette: 'blue',
};

const THEME_CONFIG_STORAGE_KEY = 'mcui-theme-config';
const LEGACY_THEME_STORAGE_KEY = 'mcui-theme';

const VALID_MODES = new Set<ThemeMode>(['light', 'dark', 'system']);
const VALID_STYLES = new Set<ThemeStyle>(['flat', '3d']);
const VALID_PALETTES = new Set<ThemePaletteId>(['blue', 'emerald', 'violet', 'amber', 'rose', 'slate']);

export function getPaletteMeta(id: ThemePaletteId, tx: TxFn = tr): ThemePaletteMeta {
  const list = getThemePalettes(tx);
  return list.find((p) => p.id === id) ?? list[0];
}

export function loadThemeConfig(): ThemeConfig {
  try {
    const raw = localStorage.getItem(THEME_CONFIG_STORAGE_KEY);
    if (raw) {
      const parsed = JSON.parse(raw) as Partial<ThemeConfig>;
      return {
        mode: parsed.mode && VALID_MODES.has(parsed.mode) ? parsed.mode : DEFAULT_THEME_CONFIG.mode,
        style: parsed.style && VALID_STYLES.has(parsed.style) ? parsed.style : DEFAULT_THEME_CONFIG.style,
        palette: parsed.palette && VALID_PALETTES.has(parsed.palette) ? parsed.palette : DEFAULT_THEME_CONFIG.palette,
      };
    }
    const legacy = localStorage.getItem(LEGACY_THEME_STORAGE_KEY);
    if (legacy === 'dark' || legacy === 'light') {
      return { ...DEFAULT_THEME_CONFIG, mode: legacy };
    }
  } catch {
    // ignore storage errors and fall back to defaults
  }
  return { ...DEFAULT_THEME_CONFIG };
}

export function saveThemeConfig(config: ThemeConfig, resolvedDark: boolean): void {
  try {
    localStorage.setItem(THEME_CONFIG_STORAGE_KEY, JSON.stringify(config));
    localStorage.setItem(LEGACY_THEME_STORAGE_KEY, resolvedDark ? 'dark' : 'light');
  } catch {
    // ignore storage quota errors
  }
}

export function getSystemPrefersDark(): boolean {
  return window.matchMedia?.('(prefers-color-scheme: dark)').matches ?? false;
}

export function resolveIsDark(mode: ThemeMode, systemPrefersDark: boolean): boolean {
  if (mode === 'dark') return true;
  if (mode === 'light') return false;
  return systemPrefersDark;
}

export function applyThemeToDocument(config: ThemeConfig, resolvedDark: boolean): void {
  const root = document.documentElement;
  const palette = getPaletteMeta(config.palette);

  root.setAttribute('data-theme', resolvedDark ? 'dark' : 'light');
  root.setAttribute('data-theme-style', config.style);
  root.setAttribute('data-theme-palette', config.palette);

  root.style.setProperty('--mcui-accent', resolvedDark ? palette.darkPrimary : palette.lightPrimary);
  root.style.setProperty('--mcui-accent-2', palette.secondaryColor);
  root.style.setProperty('--mcui-accent-soft', resolvedDark ? palette.softDark : palette.softLight);
  root.style.setProperty('--mcui-accent-border', resolvedDark ? palette.softBorderDark : palette.softBorderLight);
  root.style.setProperty('--mcui-accent-gradient', palette.gradient);
  root.style.setProperty('--mcui-accent-shadow', palette.shadowColor);
  root.style.setProperty('--mcui-login-glow', resolvedDark ? palette.glowDark : palette.glowLight);

  const meta = document.querySelector('meta[name="theme-color"]');
  if (meta) {
    const is3d = config.style === '3d';
    meta.setAttribute('content', resolvedDark ? (is3d ? '#090d14' : '#0b0f17') : is3d ? '#edf1f7' : '#f4f6fa');
  }
}

export function buildAntdTheme(config: ThemeConfig, resolvedDark: boolean): AntdThemeConfig {
  const palette = getPaletteMeta(config.palette);
  const is3d = config.style === '3d';

  return {
    algorithm: resolvedDark ? theme.darkAlgorithm : theme.defaultAlgorithm,
    token: {
      colorPrimary: resolvedDark ? palette.darkPrimary : palette.lightPrimary,
      borderRadius: is3d ? 10 : 8,
      colorBgLayout: resolvedDark ? (is3d ? '#090d14' : '#0b0f17') : is3d ? '#edf1f7' : '#f4f6fa',
      colorBgContainer: resolvedDark ? '#111827' : '#ffffff',
      colorBgElevated: resolvedDark ? '#161f31' : '#ffffff',
      colorBorderSecondary: resolvedDark ? 'rgba(255,255,255,0.08)' : 'rgba(15,23,42,0.07)',
      fontFamily: "-apple-system, BlinkMacSystemFont, 'Inter', 'Segoe UI', 'PingFang SC', sans-serif",
    },
    components: {
      Card: {
        borderRadiusLG: is3d ? 14 : 12,
      },
      Table: {
        cellPaddingBlockSM: 10,
        cellPaddingInlineSM: 12,
      },
    },
  };
}
