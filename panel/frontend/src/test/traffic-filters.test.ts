import { describe, expect, it } from 'vitest';

import {
  changePercent,
  exportQuery,
  presetRange,
  splitDuration,
  toRequestFilter,
} from '@/pages/traffic/trafficFilters';

describe('traffic analysis filters', () => {
  const now = 1_794_900_000_000;

  it('turns a preset into a unix-second range ending now', () => {
    expect(presetRange('24h', now)).toEqual({ from: 1_794_900_000 - 86_400, to: 1_794_900_000 });
    expect(presetRange('7d', now)).toEqual({ from: 1_794_900_000 - 7 * 86_400, to: 1_794_900_000 });
  });

  it('sends a custom range as given and trims text filters', () => {
    expect(
      toRequestFilter(
        {
          preset: 'custom',
          range: [100, 200],
          email: 'anna',
          host: '  vk  ',
          flaggedOnly: true,
          category: 'video',
          server: 'node:de',
        },
        now,
      ),
    ).toEqual({
      from: 100,
      to: 200,
      email: 'anna',
      host: 'vk',
      flaggedOnly: true,
      category: 'video',
      server: 'node:de',
    });
  });

  it('builds an export query with only the filters that are set', () => {
    expect(
      exportQuery({
        from: 1,
        to: 2,
        email: '',
        host: 'a&b',
        flaggedOnly: false,
        category: '',
        server: '',
      }),
    ).toBe('from=1&to=2&host=a%26b');
    expect(
      exportQuery({
        from: 1,
        to: 2,
        email: 'Иван',
        host: '',
        flaggedOnly: true,
        category: 'social',
        server: 'local',
      }),
    ).toBe(
      'from=1&to=2&email=%D0%98%D0%B2%D0%B0%D0%BD&flaggedOnly=true&category=social&server=local',
    );
  });
});

describe('traffic durations', () => {
  it('splits seconds into days, hours and minutes for display', () => {
    expect(splitDuration(59)).toEqual({ days: 0, hours: 0, minutes: 0 });
    expect(splitDuration(2 * 3600 + 15 * 60 + 40)).toEqual({ days: 0, hours: 2, minutes: 15 });
    expect(splitDuration(3 * 86_400 + 5 * 3600)).toEqual({ days: 3, hours: 5, minutes: 0 });
  });
});

describe('traffic period comparison', () => {
  it('reports the change against the previous period in whole percent', () => {
    expect(changePercent(150, 100)).toBe(50);
    expect(changePercent(2, 3)).toBe(-33);
    expect(changePercent(5, 0)).toBeNull();
  });
});
