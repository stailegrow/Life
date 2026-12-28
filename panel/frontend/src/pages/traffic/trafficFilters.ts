import type { TrafficFilter } from '@/generated/types';

export type TrafficPreset = '1h' | '6h' | '24h' | '7d' | '30d' | '90d' | 'custom';

export const TRAFFIC_PRESETS: readonly Exclude<TrafficPreset, 'custom'>[] = [
  '1h',
  '6h',
  '24h',
  '7d',
  '30d',
  '90d',
];

const PRESET_SECONDS: Record<Exclude<TrafficPreset, 'custom'>, number> = {
  '1h': 3_600,
  '6h': 6 * 3_600,
  '24h': 86_400,
  '7d': 7 * 86_400,
  '30d': 30 * 86_400,
  '90d': 90 * 86_400,
};

export interface TrafficFilterState {
  preset: TrafficPreset;
  range: [number, number] | null;
  email: string;
  host: string;
  flaggedOnly: boolean;
  category: string;
  server: string;
}

export const DEFAULT_TRAFFIC_FILTER: TrafficFilterState = {
  preset: '24h',
  range: null,
  email: '',
  host: '',
  flaggedOnly: false,
  category: '',
  server: '',
};

export function presetRange(
  preset: Exclude<TrafficPreset, 'custom'>,
  nowMs: number,
): { from: number; to: number } {
  const to = Math.floor(nowMs / 1000);
  return { from: to - PRESET_SECONDS[preset], to };
}

export function toRequestFilter(state: TrafficFilterState, nowMs: number): TrafficFilter {
  const { from, to } =
    state.preset === 'custom' && state.range
      ? { from: state.range[0], to: state.range[1] }
      : presetRange(state.preset === 'custom' ? '24h' : state.preset, nowMs);
  return {
    from,
    to,
    email: state.email,
    host: state.host.trim(),
    flaggedOnly: state.flaggedOnly,
    category: state.category,
    server: state.server,
  };
}

export function exportQuery(f: TrafficFilter): string {
  const params = new URLSearchParams();
  if (f.from) params.set('from', String(f.from));
  if (f.to) params.set('to', String(f.to));
  if (f.email) params.set('email', f.email);
  if (f.host) params.set('host', f.host);
  if (f.flaggedOnly) params.set('flaggedOnly', 'true');
  if (f.category) params.set('category', f.category);
  if (f.server) params.set('server', f.server);
  return params.toString().replace(/\+/g, '%20');
}

export function splitDuration(seconds: number): { days: number; hours: number; minutes: number } {
  const total = Math.max(0, Math.floor(seconds / 60));
  return {
    days: Math.floor(total / 1440),
    hours: Math.floor((total % 1440) / 60),
    minutes: total % 60,
  };
}

// changePercent compares a figure with the previous period; null when there is
// nothing to compare with, so a new client does not read as "+∞%".
export function changePercent(current: number, previous: number): number | null {
  if (previous <= 0) return null;
  return Math.round(((current - previous) / previous) * 100);
}
