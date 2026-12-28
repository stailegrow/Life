import { useQueries, useQuery } from '@tanstack/react-query';
import { HttpUtil } from '@/utils';

const COUNTRY_CODES: Record<string, string> = {
  germany: 'DE',
  deutschland: 'DE',
  finland: 'FI',
  suomi: 'FI',
  netherlands: 'NL',
  holland: 'NL',
  nederland: 'NL',
  canada: 'CA',
  usa: 'US',
  'united states': 'US',
  america: 'US',
  uk: 'GB',
  'united kingdom': 'GB',
  britain: 'GB',
  england: 'GB',
  france: 'FR',
  poland: 'PL',
  sweden: 'SE',
  norway: 'NO',
  denmark: 'DK',
  russia: 'RU',
  turkey: 'TR',
  japan: 'JP',
  singapore: 'SG',
  estonia: 'EE',
  latvia: 'LV',
  lithuania: 'LT',
  kazakhstan: 'KZ',
  austria: 'AT',
  switzerland: 'CH',
  spain: 'ES',
  italy: 'IT',
  czech: 'CZ',
  romania: 'RO',
  bulgaria: 'BG',
  hungary: 'HU',
  moldova: 'MD',
  serbia: 'RS',
  israel: 'IL',
  'hong kong': 'HK',
  korea: 'KR',
  india: 'IN',
  australia: 'AU',
  brazil: 'BR',
  uae: 'AE',
  armenia: 'AM',
  georgia: 'GE',
  ukraine: 'UA',
  belarus: 'BY',
  iceland: 'IS',
  ireland: 'IE',
  portugal: 'PT',
  belgium: 'BE',
  luxembourg: 'LU',
  slovakia: 'SK',
  slovenia: 'SI',
  croatia: 'HR',
  greece: 'GR',
  cyprus: 'CY',
  mexico: 'MX',
};

// Longest names first so "united kingdom" beats "uk" inside longer strings.
const COUNTRY_KEYS = Object.keys(COUNTRY_CODES).sort((a, b) => b.length - a.length);

export function countryCode(name: string, host = ''): string {
  const lower = ` ${name.toLowerCase()} `;
  for (const key of COUNTRY_KEYS) {
    if (lower.includes(` ${key} `) || lower.startsWith(` ${key}`)) return COUNTRY_CODES[key];
  }
  const label = host.split('.')[0] ?? '';
  if (/^[a-z]{2}$/i.test(label) && !/^\d/.test(host)) return label.toUpperCase();
  const letters = name.replace(/[^a-zA-Z]/g, '');
  return letters.slice(0, 2).toUpperCase() || '··';
}

interface SeriesPoint {
  t: number;
  v: number;
}

const HISTORY_BUCKET = 30;
const HISTORY_POINTS = 60;
const REFRESH_MS = 30_000;

async function fetchSeries(nodeId: number, metric: 'netUp' | 'netDown'): Promise<number[]> {
  const msg = (await HttpUtil.get(
    `/panel/api/nodes/history/${nodeId}/${metric}/${HISTORY_BUCKET}`,
    undefined,
    {
      silent: true,
    },
  )) as { success?: boolean; obj?: SeriesPoint[] } | undefined;
  if (!msg?.success || !Array.isArray(msg.obj)) return [];
  return msg.obj.slice(-HISTORY_POINTS).map((p) => Math.max(0, Number(p.v) || 0));
}

export interface NodeTraffic {
  up: number[];
  down: number[];
}

const EMPTY_TRAFFIC: NodeTraffic = { up: [], down: [] };

export function useFleetTraffic(nodeIds: number[]): Record<number, NodeTraffic> {
  const results = useQueries({
    queries: nodeIds.map((id) => ({
      queryKey: ['fleet', 'traffic', id],
      queryFn: async (): Promise<NodeTraffic> => {
        const [up, down] = await Promise.all([
          fetchSeries(id, 'netUp'),
          fetchSeries(id, 'netDown'),
        ]);
        return { up, down };
      },
      refetchInterval: REFRESH_MS,
      staleTime: REFRESH_MS / 2,
    })),
  });
  const out: Record<number, NodeTraffic> = {};
  nodeIds.forEach((id, i) => {
    out[id] = results[i]?.data ?? EMPTY_TRAFFIC;
  });
  return out;
}

export function useOnlinesByGuid(enabled: boolean): Record<string, string[]> {
  const query = useQuery({
    queryKey: ['fleet', 'onlinesByGuid'],
    queryFn: async () => {
      const msg = await HttpUtil.post('/panel/api/clients/onlinesByGuid', undefined, {
        silent: true,
      });
      const obj = (msg?.success ? msg.obj : null) as Record<string, string[] | null> | null;
      const out: Record<string, string[]> = {};
      if (obj && typeof obj === 'object') {
        for (const [k, v] of Object.entries(obj)) out[k] = Array.isArray(v) ? v : [];
      }
      return out;
    },
    enabled,
    refetchInterval: 15_000,
  });
  return query.data ?? {};
}

interface InboundLite {
  nodeId?: number | null;
  settings?: unknown;
}

function clientEmails(settings: unknown): string[] {
  let parsed = settings;
  if (typeof parsed === 'string') {
    try {
      parsed = JSON.parse(parsed);
    } catch {
      return [];
    }
  }
  const clients = (parsed as { clients?: { email?: string }[] } | null)?.clients;
  return Array.isArray(clients) ? clients.map((c) => c.email ?? '').filter(Boolean) : [];
}

// Unique clients on inbounds this panel hosts itself; node inbounds carry a nodeId.
export function countLocalClients(inbounds: InboundLite[]): number {
  const emails = new Set<string>();
  for (const inbound of inbounds) {
    if (inbound.nodeId) continue;
    for (const email of clientEmails(inbound.settings)) emails.add(email);
  }
  return emails.size;
}

export function useLocalClientTotal(): number | null {
  const query = useQuery({
    queryKey: ['fleet', 'localClientTotal'],
    queryFn: async () => {
      const msg = await HttpUtil.get('/panel/api/inbounds/list', undefined, { silent: true });
      const list = (msg?.success ? msg.obj : null) as InboundLite[] | null;
      return Array.isArray(list) ? countLocalClients(list) : null;
    },
    refetchInterval: 60_000,
  });
  return query.data ?? null;
}
