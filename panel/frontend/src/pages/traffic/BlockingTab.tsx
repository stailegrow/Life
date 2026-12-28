import { useTranslation } from 'react-i18next';
import { Alert, Card, Col, Empty, Progress, Space, Table, Tag, Tooltip, Typography } from 'antd';
import type { TableColumnsType } from 'antd';
import dayjs from 'dayjs';

import type {
  TrafficPresenceStats,
  TrafficReachReport,
  TrafficReachServer,
  TrafficReachSpot,
} from '@/generated/types';

const STATUS_COLOR: Record<string, string> = {
  ok: 'green',
  partial: 'gold',
  blocked: 'red',
  down: 'volcano',
  unknown: 'default',
};

interface Props {
  report?: TrafficReachReport;
  presence?: TrafficPresenceStats;
  loading: boolean;
  serverName: (name: string) => string;
  duration: (seconds: number) => string;
}

interface EventRow {
  key: string;
  server: string;
  status: string;
  from: number;
  to: number;
}

// cellClass grades the share of Russian probes that connected in one interval.
function cellClass(reached: number, probes: number): string {
  if (probes === 0) return 'is-empty';
  if (reached === probes) return 'is-ok';
  if (reached === 0) return 'is-bad';
  return 'is-partial';
}

export default function BlockingTab({ report, presence, loading, serverName, duration }: Props) {
  const { t } = useTranslation();
  const servers = report?.servers ?? [];
  const bucket = report?.bucketSeconds ?? 3600;
  const statusTag = (s: string) => (
    <Tag color={STATUS_COLOR[s] ?? 'default'}>{t(`pages.traffic.reach.${s}`)}</Tag>
  );

  const onlineAt = (server: string, ts: number) => {
    const si = presence?.servers.findIndex((s) => s.server === server) ?? -1;
    const point = presence?.timeline.find((p) => p.t === ts);
    return si >= 0 && point ? (point.online[si] ?? 0) : 0;
  };

  const events: EventRow[] = servers
    .flatMap((s) =>
      s.events
        .filter((e) => e.status !== 'ok')
        .map((e) => ({
          key: `${s.server}-${e.from}`,
          server: s.name,
          status: e.status,
          from: e.from,
          to: e.to,
        })),
    )
    .sort((a, b) => b.from - a.from);

  const eventColumns: TableColumnsType<EventRow> = [
    { title: t('pages.traffic.server'), dataIndex: 'server', render: (n: string) => serverName(n) },
    { title: t('pages.traffic.reach.status'), dataIndex: 'status', render: statusTag },
    {
      title: t('pages.traffic.reach.when'),
      dataIndex: 'from',
      render: (_: number, e) =>
        e.from === e.to
          ? dayjs(e.from * 1000).format('DD.MM HH:mm')
          : `${dayjs(e.from * 1000).format('DD.MM HH:mm')} – ${dayjs(e.to * 1000).format('DD.MM HH:mm')}`,
    },
    {
      title: t('pages.traffic.duration'),
      dataIndex: 'to',
      align: 'right',
      render: (_: number, e) => (e.from === e.to ? '—' : duration(e.to - e.from)),
    },
  ];

  const spotColumns: TableColumnsType<TrafficReachSpot> = [
    {
      title: t('pages.traffic.reach.spot'),
      dataIndex: 'location',
      render: (loc: string, s) => (
        <Space size={4} wrap>
          <span>{loc || '—'}</span>
          {s.network && <Typography.Text type="secondary">{s.network}</Typography.Text>}
        </Space>
      ),
    },
    {
      title: t('pages.traffic.reach.source'),
      dataIndex: 'source',
      width: 110,
      render: (src: string) => (
        <Tag bordered={false}>{src === 'checkhost' ? 'check-host' : 'globalping'}</Tag>
      ),
    },
    {
      title: t('pages.traffic.reach.failures'),
      dataIndex: 'failures',
      width: 200,
      render: (n: number, s) => (
        <Space size={8} className="traffic-share">
          <Progress
            percent={Math.round((n / s.checks) * 100)}
            size="small"
            status="exception"
            showInfo={false}
          />
          <span className="traffic-nowrap">
            {n}/{s.checks}
          </span>
        </Space>
      ),
    },
  ];

  if (report && servers.length === 0) {
    return (
      <Col span={24}>
        <Card size="small">
          <Empty
            image={Empty.PRESENTED_IMAGE_SIMPLE}
            description={t('pages.traffic.reach.noData')}
          />
        </Card>
      </Col>
    );
  }

  return (
    <>
      {servers.map((s: TrafficReachServer) => (
        <Col key={`${s.server}-${s.port}`} xs={24} md={12} xl={8} xxl={6}>
          <Card
            size="small"
            title={serverName(s.name)}
            extra={statusTag(s.status)}
            loading={loading && !report}
          >
            <div className="srv-card-grid">
              <span>{t('pages.traffic.reach.port')}</span>
              <b>{s.port}</b>
              <span>{t('pages.traffic.reach.lastCheck')}</span>
              <b>{dayjs(s.lastCheck * 1000).format('DD.MM HH:mm')}</b>
              <span>{t('pages.traffic.reach.fromRussia')}</span>
              <b>{s.probes ? `${Math.round((s.reached / s.probes) * 100)}%` : '—'}</b>
            </div>
            <Progress
              percent={s.probes ? Math.round((s.reached / s.probes) * 100) : 0}
              showInfo={false}
              size="small"
              strokeColor={s.reached === s.probes ? '#52c41a' : '#faad14'}
            />
          </Card>
        </Col>
      ))}

      <Col span={24}>
        <Card size="small" title={t('pages.traffic.reach.strips')}>
          <div className="reach-strips">
            {servers.map((s) => (
              <div key={`${s.server}-${s.port}`} className="reach-strip-row">
                <span className="reach-strip-label traffic-nowrap">{serverName(s.name)}</span>
                <div className="reach-strip">
                  {s.points.map((p) => (
                    <Tooltip
                      key={p.t}
                      title={
                        <>
                          <b>
                            {dayjs(p.t * 1000).format('DD.MM HH:mm')} –{' '}
                            {dayjs((p.t + bucket) * 1000).format('HH:mm')}
                          </b>
                          <br />
                          {p.probes
                            ? t('pages.traffic.reach.cellProbes', {
                                reached: p.reached,
                                probes: p.probes,
                              })
                            : t('pages.traffic.reach.cellNoCheck')}
                          <br />
                          {t('pages.traffic.reach.cellOnline', { count: onlineAt(s.server, p.t) })}
                        </>
                      }
                    >
                      <i className={`reach-cell ${cellClass(p.reached, p.probes)}`} />
                    </Tooltip>
                  ))}
                </div>
              </div>
            ))}
          </div>
          <div className="reach-legend">
            <span>
              <i className="reach-cell is-ok" /> {t('pages.traffic.reach.ok')}
            </span>
            <span>
              <i className="reach-cell is-partial" /> {t('pages.traffic.reach.partial')}
            </span>
            <span>
              <i className="reach-cell is-bad" /> {t('pages.traffic.reach.unreachable')}
            </span>
            <span>
              <i className="reach-cell is-empty" /> {t('pages.traffic.reach.cellNoCheck')}
            </span>
          </div>
        </Card>
      </Col>

      <Col xs={24} xl={12}>
        <Card size="small" title={t('pages.traffic.reach.events')}>
          <Table
            size="small"
            rowKey="key"
            columns={eventColumns}
            dataSource={events}
            locale={{ emptyText: t('pages.traffic.reach.noEvents') }}
            pagination={{ pageSize: 10, hideOnSinglePage: true, showSizeChanger: false }}
          />
        </Card>
      </Col>
      <Col xs={24} xl={12}>
        <Card size="small" title={t('pages.traffic.reach.spots')}>
          <Table
            size="small"
            rowKey={(s) => `${s.source}-${s.location}-${s.network}`}
            columns={spotColumns}
            dataSource={report?.spots ?? []}
            locale={{ emptyText: t('pages.traffic.reach.noSpots') }}
            pagination={{ pageSize: 10, hideOnSinglePage: true, showSizeChanger: false }}
          />
        </Card>
      </Col>
      <Col span={24}>
        <Alert type="info" showIcon title={t('pages.traffic.reach.hint')} />
      </Col>
    </>
  );
}
