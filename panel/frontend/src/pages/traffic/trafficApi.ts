import { HttpUtil } from '@/utils';
import { parseMsg } from '@/utils/zodValidate';
import {
  TrafficPresenceStatsSchema,
  TrafficReachReportSchema,
  TrafficSourceReportSchema,
  TrafficSummarySchema,
} from '@/generated/zod';
import type { TrafficFilter } from '@/generated/types';

const JSON_HEADERS = { headers: { 'Content-Type': 'application/json' } } as const;

export async function fetchSummary(filter: TrafficFilter) {
  const msg = await HttpUtil.post('/panel/api/traffic/summary', filter, {
    ...JSON_HEADERS,
    silent: true,
  });
  if (!msg?.success) throw new Error(msg?.msg || 'traffic/summary');
  return parseMsg(msg, TrafficSummarySchema, 'traffic/summary').obj;
}

export async function fetchPresenceStats(filter: TrafficFilter) {
  const msg = await HttpUtil.post('/panel/api/traffic/presence-stats', filter, {
    ...JSON_HEADERS,
    silent: true,
  });
  if (!msg?.success) throw new Error(msg?.msg || 'traffic/presence-stats');
  return parseMsg(msg, TrafficPresenceStatsSchema, 'traffic/presence-stats').obj;
}

export async function fetchSources(filter: TrafficFilter) {
  const msg = await HttpUtil.post('/panel/api/traffic/sources', filter, {
    ...JSON_HEADERS,
    silent: true,
  });
  if (!msg?.success) throw new Error(msg?.msg || 'traffic/sources');
  return parseMsg(msg, TrafficSourceReportSchema, 'traffic/sources').obj;
}

export async function fetchReach(filter: TrafficFilter) {
  const msg = await HttpUtil.post('/panel/api/traffic/reach', filter, {
    ...JSON_HEADERS,
    silent: true,
  });
  if (!msg?.success) throw new Error(msg?.msg || 'traffic/reach');
  return parseMsg(msg, TrafficReachReportSchema, 'traffic/reach').obj;
}
