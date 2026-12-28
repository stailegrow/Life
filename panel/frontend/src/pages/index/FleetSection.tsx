import { useEffect, useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { Tooltip } from 'antd';
import { ArrowDownOutlined, ArrowUpOutlined } from '@ant-design/icons';

import { SizeFormatter, TimeFormatter } from '@/utils';
import { useNodesQuery } from '@/api/queries/useNodesQuery';
import type { NodeRecord } from '@/api/queries/useNodesQuery';
import { Sparkline } from '@/components/viz';
import type { Status } from '@/models/status';
import { countryCode, useFleetTraffic, useLocalClientTotal, useOnlinesByGuid } from './fleet';
import './FleetSection.css';

const ACCENT = '#ff7a1f';
const UP_COLOR = 'rgba(246, 241, 236, 0.5)';

interface FleetCard {
  key: string;
  isLocal: boolean;
  code: string;
  name: string;
  host: string;
  state: 'online' | 'offline' | 'xray-down' | 'disabled';
  latencyMs: number | null;
  cpu: number;
  mem: number;
  netUp: number;
  netDown: number;
  uptimeSecs: number;
  clientsOnline: number;
  clientsTotal: number | null;
  xrayVersion: string;
  error: string;
  upSeries: number[];
  downSeries: number[];
}

interface FleetSectionProps {
  status: Status;
  localUp: number[];
  localDown: number[];
  isMobile: boolean;
}

function nodeState(n: NodeRecord): FleetCard['state'] {
  if (!n.enable) return 'disabled';
  if (n.status !== 'online') return 'offline';
  if (n.xrayState && n.xrayState !== 'running') return 'xray-down';
  return 'online';
}

function Meter({ label, value }: { label: string; value: number }) {
  const pct = Math.max(0, Math.min(100, value));
  const level = pct >= 90 ? 'crit' : pct >= 75 ? 'warn' : 'ok';
  return (
    <div className="fleet-meter">
      <span className="fleet-meter-label">{label}</span>
      <span className="fleet-meter-track">
        <span className={`fleet-meter-fill is-${level}`} style={{ width: `${pct}%` }} />
      </span>
      <span className="fleet-meter-value">{pct.toFixed(0)}%</span>
    </div>
  );
}

export default function FleetSection({ status, localUp, localDown, isMobile }: FleetSectionProps) {
  const { t } = useTranslation();
  const { nodes, refetch } = useNodesQuery();
  const visibleNodes = useMemo(() => nodes.filter((n) => !n.transitive), [nodes]);

  useEffect(() => {
    const timer = window.setInterval(() => void refetch(), 20_000);
    return () => window.clearInterval(timer);
  }, [refetch]);

  const nodeIds = useMemo(() => visibleNodes.map((n) => n.id), [visibleNodes]);
  const traffic = useFleetTraffic(nodeIds);
  const onlines = useOnlinesByGuid(true);
  const localTotal = useLocalClientTotal();

  const nodeGuids = new Set(visibleNodes.map((n) => n.guid).filter(Boolean));
  const localOnline = new Set<string>();
  for (const [guid, emails] of Object.entries(onlines)) {
    if (!nodeGuids.has(guid)) emails.forEach((e) => localOnline.add(e));
  }
  const host = window.location.hostname;

  const cards: FleetCard[] = [
    {
      key: 'local',
      isLocal: true,
      code: countryCode('', host),
      name: t('pages.index.fleetThisServer'),
      host,
      state: status.xray.state === 'running' ? 'online' : 'xray-down',
      latencyMs: null,
      cpu: status.cpu.percent,
      mem: status.mem.percent,
      netUp: status.netIO.up,
      netDown: status.netIO.down,
      uptimeSecs: status.uptime,
      clientsOnline: localOnline.size,
      clientsTotal: localTotal,
      xrayVersion: status.xray.version,
      error: status.xray.errorMsg || '',
      upSeries: localUp,
      downSeries: localDown,
    },
    ...visibleNodes.map<FleetCard>((n) => {
      const name = n.name || n.address || `#${n.id}`;
      const guidOnline = n.guid ? onlines[n.guid]?.length : undefined;
      return {
        key: `node-${n.id}`,
        isLocal: false,
        code: countryCode(name, n.address ?? ''),
        name,
        host: n.remark || n.address || '',
        state: nodeState(n),
        latencyMs: n.latencyMs ?? null,
        cpu: n.cpuPct ?? 0,
        mem: n.memPct ?? 0,
        netUp: Number(n.netUp) || 0,
        netDown: Number(n.netDown) || 0,
        uptimeSecs: n.uptimeSecs ?? 0,
        clientsOnline: guidOnline ?? n.onlineCount ?? 0,
        clientsTotal: n.clientCount ?? null,
        xrayVersion: n.xrayVersion ?? '',
        error: n.lastError || n.xrayError || '',
        upSeries: traffic[n.id]?.up ?? [],
        downSeries: traffic[n.id]?.down ?? [],
      };
    }),
  ];

  const online = cards.filter((c) => c.state === 'online').length;
  const sumUp = cards.reduce((s, c) => s + (c.state === 'disabled' ? 0 : c.netUp), 0);
  const sumDown = cards.reduce((s, c) => s + (c.state === 'disabled' ? 0 : c.netDown), 0);
  const sumClients = cards.reduce((s, c) => s + c.clientsOnline, 0);

  return (
    <section className="fleet">
      <header className="fleet-head">
        <div className="fleet-title">
          <span className="ov-kicker">{t('pages.index.fleetTitle')}</span>
          <span className="fleet-count">
            <b>{online}</b>/{cards.length} {t('pages.nodes.onlineNodes').toLowerCase()}
          </span>
        </div>
        <div className="fleet-totals">
          <span>
            <ArrowDownOutlined /> {SizeFormatter.speedFormat(sumDown)}
          </span>
          <span>
            <ArrowUpOutlined /> {SizeFormatter.speedFormat(sumUp)}
          </span>
          <span>
            {t('pages.index.fleetClients')} <b>{sumClients}</b>
          </span>
        </div>
      </header>

      <div className="fleet-board" role="table">
        <div className="fleet-row fleet-row-head" role="row">
          <span className="fleet-c-name">{t('pages.nodes.name')}</span>
          <span className="fleet-c-state">{t('pages.nodes.latency')}</span>
          <span className="fleet-c-cpu">{t('pages.index.cpu')}</span>
          <span className="fleet-c-mem">{t('pages.index.memory')}</span>
          <span className="fleet-c-chart">{t('pages.index.historyTabBandwidth')}</span>
          <span className="fleet-c-down">
            <ArrowDownOutlined />
          </span>
          <span className="fleet-c-up">
            <ArrowUpOutlined />
          </span>
          <span className="fleet-c-clients">{t('pages.index.fleetClients')}</span>
          <span className="fleet-c-uptime">{t('pages.index.uptime')}</span>
        </div>

        {cards.map((c) => (
          <div
            key={c.key}
            role="row"
            className={`fleet-row is-${c.state}${c.isLocal ? ' is-local' : ''}`}
          >
            <div className="fleet-c-name">
              <span className="fleet-code">{c.code}</span>
              <div className="fleet-name-block">
                <div className="fleet-name">{c.name}</div>
                <div className="fleet-host">{c.host}</div>
              </div>
            </div>

            <Tooltip title={c.error || undefined}>
              <div className="fleet-c-state">
                <span className="fleet-dot" />
                <span className="fleet-state-text">
                  {c.state === 'offline'
                    ? t('pages.nodes.offlineNodes')
                    : c.state === 'disabled'
                      ? 'off'
                      : c.isLocal
                        ? '—'
                        : `${c.latencyMs ?? 0} ms`}
                </span>
                {c.state === 'xray-down' ? <span className="fleet-flag">xray</span> : null}
              </div>
            </Tooltip>

            <div className="fleet-c-cpu">
              <Meter label={t('pages.index.cpu')} value={c.cpu} />
            </div>
            <div className="fleet-c-mem">
              <Meter label={t('pages.index.memory')} value={c.mem} />
            </div>

            <div className="fleet-c-chart">
              {c.downSeries.length > 1 ? (
                <Sparkline
                  data={c.downSeries}
                  data2={c.upSeries}
                  stroke={ACCENT}
                  stroke2={UP_COLOR}
                  name1={t('pages.index.download')}
                  name2={t('pages.index.upload')}
                  height={isMobile ? 36 : 34}
                  strokeWidth={1.25}
                  fillOpacity={0.18}
                  showGrid={false}
                  showMarker={false}
                  showLegend={false}
                  valueMax={null}
                  yFormatter={(v) => SizeFormatter.speedFormat(v)}
                  tooltipFormatter={(v) => SizeFormatter.speedFormat(v)}
                />
              ) : (
                <div className="fleet-chart-empty" />
              )}
            </div>

            <div className="fleet-c-down fleet-num">
              <ArrowDownOutlined className="fleet-mobile-only" />{' '}
              {SizeFormatter.speedFormat(c.netDown)}
            </div>
            <div className="fleet-c-up fleet-num fleet-dim">
              <ArrowUpOutlined className="fleet-mobile-only" /> {SizeFormatter.speedFormat(c.netUp)}
            </div>
            <div className="fleet-c-clients fleet-num">
              <b>{c.clientsOnline}</b>
              {c.clientsTotal != null ? <span className="fleet-dim">/{c.clientsTotal}</span> : null}
              <span className="fleet-dim fleet-mobile-only">
                &nbsp;{t('pages.index.fleetClients').toLowerCase()}
              </span>
            </div>
            <div className="fleet-c-uptime fleet-num fleet-dim">
              {c.uptimeSecs > 0 ? TimeFormatter.formatSecond(c.uptimeSecs) : '—'}
            </div>
          </div>
        ))}
      </div>
    </section>
  );
}
