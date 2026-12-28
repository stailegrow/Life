import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button, Card, Col, Empty, Progress, Row, Statistic, Tag, Tooltip, Typography } from 'antd';
import {
  ClockCircleOutlined,
  FieldTimeOutlined,
  HistoryOutlined,
  TeamOutlined,
  ThunderboltOutlined,
  WifiOutlined,
} from '@ant-design/icons';
import dayjs from 'dayjs';

import type {
  TrafficHistoryLane,
  TrafficPresenceStats,
  TrafficServerCount,
  TrafficServerStat,
} from '@/generated/types';

const HISTORY_COLLAPSED = 12;
const AXIS_TICKS = 6;

interface Props {
  stats?: TrafficPresenceStats;
  topServers: TrafficServerCount[];
  from: number;
  to: number;
  now: number;
  colorOf: (server: string) => string;
  serverName: (name: string) => string;
  duration: (seconds: number) => string;
  onClient: (email: string) => void;
  onServer: (server: string) => void;
}

function tickTimes(from: number, to: number): number[] {
  const step = (to - from) / AXIS_TICKS;
  return Array.from({ length: AXIS_TICKS + 1 }, (_, i) => from + step * i);
}

function axisFormat(from: number, to: number): string {
  return to - from > 2 * 86_400 ? 'DD.MM' : 'DD.MM HH:mm';
}

function niceMax(n: number): number {
  if (n <= 4) return Math.max(n, 1);
  const pow = 10 ** Math.floor(Math.log10(n));
  return Math.ceil(n / pow) * pow;
}

export default function ServersAnalytics({
  stats,
  topServers,
  from,
  to,
  now,
  colorOf,
  serverName,
  duration,
  onClient,
  onServer,
}: Props) {
  const { t } = useTranslation();
  const [hover, setHover] = useState<number | null>(null);
  const [allLanes, setAllLanes] = useState(false);

  const servers = stats?.servers ?? [];
  const timeline = stats?.timeline ?? [];
  const totals = timeline.map((p) => p.online.reduce((a, b) => a + b, 0));
  const yMax = niceMax(Math.max(0, ...totals));
  const ticks = tickTimes(from, to);
  const fmt = axisFormat(from, to);
  const span = Math.max(to - from, 1);
  const nowPct = now > from && now < to ? ((now - from) / span) * 100 : null;

  const connections = useMemo(() => {
    const byKey = new Map<string, TrafficServerCount>();
    for (const s of topServers) byKey.set(s.server, s);
    return byKey;
  }, [topServers]);

  const maxSeconds = Math.max(1, ...servers.map((s) => s.seconds));
  const avg = stats && stats.sessions > 0 ? Math.round(stats.seconds / stats.sessions) : 0;
  const lanes: TrafficHistoryLane[] = allLanes
    ? (stats?.lanes ?? [])
    : (stats?.lanes ?? []).slice(0, HISTORY_COLLAPSED);
  const nameOf = (key: string) => serverName(servers.find((s) => s.server === key)?.name ?? '');

  const legend = (
    <div className="srv-legend">
      {servers.map((s) => (
        <span key={s.server} className="srv-legend-item">
          <i style={{ background: colorOf(s.server) }} />
          {serverName(s.name)}
        </span>
      ))}
    </div>
  );

  if (stats && stats.sessions === 0) {
    return (
      <Col span={24}>
        <Card size="small">
          <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={t('pages.traffic.noSessions')} />
        </Card>
      </Col>
    );
  }

  return (
    <>
      <Col span={24}>
        <Card size="small" className="summary-card">
          <Row gutter={[16, 12]}>
            <Col xs={12} md={8} xl={4}>
              <Statistic
                title={t('pages.traffic.statOnlineNow')}
                value={stats?.onlineNow ?? 0}
                prefix={<WifiOutlined aria-hidden />}
                styles={{ content: stats?.onlineNow ? { color: '#52c41a' } : undefined }}
              />
            </Col>
            <Col xs={12} md={8} xl={4}>
              <Statistic
                title={t('pages.traffic.clients')}
                value={stats?.clients ?? 0}
                prefix={<TeamOutlined aria-hidden />}
              />
            </Col>
            <Col xs={12} md={8} xl={4}>
              <Statistic
                title={t('pages.traffic.sessionsCount')}
                value={stats?.sessions ?? 0}
                prefix={<ThunderboltOutlined aria-hidden />}
              />
            </Col>
            <Col xs={12} md={8} xl={4}>
              <Statistic
                title={t('pages.traffic.statOnlineTime')}
                value={duration(stats?.seconds ?? 0)}
                prefix={<ClockCircleOutlined aria-hidden />}
              />
            </Col>
            <Col xs={12} md={8} xl={4}>
              <Statistic
                title={t('pages.traffic.statAvgSession')}
                value={duration(avg)}
                prefix={<FieldTimeOutlined aria-hidden />}
              />
            </Col>
            <Col xs={12} md={8} xl={4}>
              <Statistic
                title={t('pages.traffic.statLongest')}
                value={duration(stats?.longestSeconds ?? 0)}
                prefix={<HistoryOutlined aria-hidden />}
              />
            </Col>
          </Row>
        </Card>
      </Col>

      <Col span={24}>
        <Card size="small" title={t('pages.traffic.onlineChart')} extra={legend}>
          <div className="srv-chart" onMouseLeave={() => setHover(null)}>
            <div className="srv-chart-y" aria-hidden>
              <span>{yMax}</span>
              <span>{Math.round(yMax / 2)}</span>
              <span>0</span>
            </div>
            <div className="srv-chart-plot">
              <div className="srv-chart-grid" aria-hidden>
                <i />
                <i />
                <i />
              </div>
              <div className="srv-chart-bars">
                {timeline.map((p, i) => (
                  <div
                    key={p.t}
                    className={`srv-bar${hover === i ? ' is-hover' : ''}`}
                    onMouseEnter={() => setHover(i)}
                  >
                    <div
                      className="srv-bar-stack"
                      style={{ height: `${(totals[i] / yMax) * 100}%` }}
                    >
                      {p.online.map((n, si) =>
                        n > 0 ? (
                          <div
                            key={servers[si]?.server ?? si}
                            className="srv-bar-seg"
                            style={{ flexGrow: n, background: colorOf(servers[si]?.server ?? '') }}
                          />
                        ) : null,
                      )}
                    </div>
                  </div>
                ))}
              </div>
              {hover !== null && timeline[hover] && (
                <div
                  className="srv-tooltip"
                  style={{
                    left: `${((hover + 0.5) / timeline.length) * 100}%`,
                    transform: hover > timeline.length / 2 ? 'translateX(-105%)' : 'translateX(5%)',
                  }}
                >
                  <div className="srv-tooltip-title">
                    {dayjs(timeline[hover].t * 1000).format('DD.MM HH:mm')} –{' '}
                    {dayjs((timeline[hover].t + (stats?.bucketSeconds ?? 0)) * 1000).format(
                      'HH:mm',
                    )}
                  </div>
                  {servers.map((s, si) => (
                    <div key={s.server} className="srv-tooltip-row">
                      <i style={{ background: colorOf(s.server) }} />
                      <span>{serverName(s.name)}</span>
                      <b>{timeline[hover].online[si] ?? 0}</b>
                    </div>
                  ))}
                </div>
              )}
            </div>
            <div className="srv-chart-x" aria-hidden>
              {ticks.map((ts) => (
                <span key={ts}>{dayjs(ts * 1000).format(fmt)}</span>
              ))}
            </div>
          </div>
          <Typography.Text type="secondary" className="srv-hint">
            {t('pages.traffic.onlineChartHint')}
          </Typography.Text>
        </Card>
      </Col>

      {servers.map((s: TrafficServerStat) => {
        const conn = connections.get(s.server);
        return (
          <Col key={s.server} xs={24} md={12} xl={8} xxl={6}>
            <Card
              size="small"
              className="srv-card"
              style={{ borderTop: `3px solid ${colorOf(s.server)}` }}
              title={
                <Typography.Link onClick={() => onServer(s.server)}>
                  {serverName(s.name)}
                </Typography.Link>
              }
              extra={
                s.onlineNow > 0 ? (
                  <Tag color="green">
                    {t('pages.traffic.onlineNow')}: {s.onlineNow}
                  </Tag>
                ) : (
                  <Tag>{t('pages.traffic.offlineNow')}</Tag>
                )
              }
            >
              <div className="srv-card-grid">
                <span>{t('pages.traffic.clients')}</span>
                <b>{s.clients}</b>
                <span>{t('pages.traffic.sessionsCount')}</span>
                <b>{s.sessions}</b>
                <span>{t('pages.traffic.statOnlineTime')}</span>
                <b>{duration(s.seconds)}</b>
                <span>{t('pages.traffic.statAvgSession')}</span>
                <b>{duration(s.sessions ? Math.round(s.seconds / s.sessions) : 0)}</b>
                <span>{t('pages.traffic.connections')}</span>
                <b>{conn ? conn.connections.toLocaleString() : '—'}</b>
                <span>{t('pages.traffic.flagged')}</span>
                <b className={conn?.flagged ? 'srv-danger' : undefined}>
                  {conn ? conn.flagged.toLocaleString() : '—'}
                </b>
              </div>
              <Tooltip title={t('pages.traffic.serverShare')}>
                <Progress
                  percent={Math.round((s.seconds / maxSeconds) * 100)}
                  showInfo={false}
                  size="small"
                  strokeColor={colorOf(s.server)}
                />
              </Tooltip>
            </Card>
          </Col>
        );
      })}

      <Col span={24}>
        <Card
          size="small"
          title={t('pages.traffic.history')}
          extra={legend}
          className="srv-history-card"
        >
          <div className="srv-history">
            <div className="srv-history-row srv-history-axis" aria-hidden>
              <span />
              <div className="srv-history-track">
                {ticks.map((ts, i) => (
                  <span key={ts} style={{ left: `${(i / AXIS_TICKS) * 100}%` }}>
                    {dayjs(ts * 1000).format(fmt)}
                  </span>
                ))}
              </div>
            </div>
            {lanes.map((lane) => (
              <div key={lane.email} className="srv-history-row">
                <div className="srv-history-label">
                  <Typography.Link
                    className="traffic-nowrap"
                    title={lane.email}
                    onClick={() => onClient(lane.email)}
                  >
                    {lane.email}
                  </Typography.Link>
                  <Typography.Text type="secondary">{duration(lane.seconds)}</Typography.Text>
                </div>
                <div className="srv-history-track">
                  {nowPct !== null && <i className="srv-now" style={{ left: `${nowPct}%` }} />}
                  {lane.spans.map((sp) => (
                    <Tooltip
                      key={`${sp.server}-${sp.start}`}
                      title={
                        <>
                          <b>{nameOf(sp.server)}</b>
                          <br />
                          {dayjs(sp.start * 1000).format('DD.MM HH:mm')} –{' '}
                          {sp.active
                            ? t('pages.traffic.onlineNow')
                            : dayjs(sp.end * 1000).format('DD.MM HH:mm')}
                          <br />
                          {duration(sp.end - sp.start)}
                        </>
                      }
                    >
                      <span
                        className={`srv-span${sp.active ? ' is-active' : ''}`}
                        style={{
                          left: `${((sp.start - from) / span) * 100}%`,
                          width: `${((sp.end - sp.start) / span) * 100}%`,
                          background: colorOf(sp.server),
                        }}
                      />
                    </Tooltip>
                  ))}
                </div>
              </div>
            ))}
          </div>
          {(stats?.lanes.length ?? 0) > HISTORY_COLLAPSED && (
            <Button type="link" onClick={() => setAllLanes((v) => !v)}>
              {allLanes
                ? t('pages.traffic.historyLess')
                : t('pages.traffic.historyMore', { count: stats?.lanes.length ?? 0 })}
            </Button>
          )}
        </Card>
      </Col>
    </>
  );
}
