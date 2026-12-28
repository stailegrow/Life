import { lazy, Suspense } from 'react';
import { useTranslation } from 'react-i18next';
import { useQuery } from '@tanstack/react-query';
import {
  Button,
  Card,
  Col,
  Drawer,
  Empty,
  Progress,
  Row,
  Space,
  Statistic,
  Table,
  Tag,
  Typography,
} from 'antd';
import type { TableColumnsType } from 'antd';
import { FilterOutlined } from '@ant-design/icons';
import dayjs from 'dayjs';

import { keys } from '@/api/queryKeys';
import type { TrafficFilter, TrafficHostCount } from '@/generated/types';

import Heatmap from './Heatmap';
import { fetchPresenceStats, fetchSources, fetchSummary } from './trafficApi';

const ProvidersTab = lazy(() => import('./ProvidersTab'));

interface Props {
  email: string;
  filter: TrafficFilter;
  retentionDays: number;
  onClose: () => void;
  onFilter: (email: string) => void;
  colorOf: (server: string) => string;
  serverName: (name: string) => string;
  categoryName: (category: string) => string;
  duration: (seconds: number) => string;
  isMobile: boolean;
}

export default function ClientCard({
  email,
  filter,
  retentionDays,
  onClose,
  onFilter,
  colorOf,
  serverName,
  categoryName,
  duration,
  isMobile,
}: Props) {
  const { t } = useTranslation();
  const f: TrafficFilter = { ...filter, email };
  const open = email !== '';
  const summaryQuery = useQuery({
    queryKey: keys.traffic.card('summary', f),
    queryFn: () => fetchSummary(f),
    enabled: open,
  });
  const presenceQuery = useQuery({
    queryKey: keys.traffic.card('presence', f),
    queryFn: () => fetchPresenceStats(f),
    enabled: open,
  });
  const sourcesQuery = useQuery({
    queryKey: keys.traffic.card('sources', f),
    queryFn: () => fetchSources(f),
    enabled: open,
  });
  const sum = summaryQuery.data;
  const presence = presenceQuery.data;
  const lane = presence?.lanes.find((l) => l.email === email);
  const lastSeen = lane ? Math.max(...lane.spans.map((s) => s.end)) : 0;
  const online = lane?.spans.some((s) => s.active) ?? false;
  const totalSecs = Math.max(1, presence?.seconds ?? 0);

  const hostColumns: TableColumnsType<TrafficHostCount> = [
    {
      title: t('pages.traffic.site'),
      dataIndex: 'host',
      render: (host: string, row) => (
        <Space size={4} wrap>
          <span>{host}</span>
          {row.owner && <Typography.Text type="secondary">{row.owner}</Typography.Text>}
          {row.registry && <Tag color="volcano">{t('pages.traffic.registryTag')}</Tag>}
          {row.flagged && <Tag color="red">{t('pages.traffic.flaggedTag')}</Tag>}
          {row.category && <Tag bordered={false}>{categoryName(row.category)}</Tag>}
        </Space>
      ),
    },
    { title: t('pages.traffic.connections'), dataIndex: 'connections', align: 'right', width: 110 },
  ];

  return (
    <Drawer
      open={open}
      onClose={onClose}
      size={isMobile ? 'default' : 'large'}
      width={isMobile ? '100%' : 1100}
      className="traffic-page traffic-client-card"
      title={
        <Space wrap>
          <span>{email}</span>
          {online ? (
            <Tag color="green">{t('pages.traffic.onlineNow')}</Tag>
          ) : (
            lastSeen > 0 && (
              <Tag>
                {t('pages.traffic.lastSeenAt', {
                  time: dayjs(lastSeen * 1000).format('DD.MM HH:mm'),
                })}
              </Tag>
            )
          )}
        </Space>
      }
      extra={
        <Button icon={<FilterOutlined aria-hidden />} onClick={() => onFilter(email)}>
          {t('pages.traffic.filterByClient')}
        </Button>
      }
    >
      <Row gutter={[16, 12]} className="traffic-equal">
        <Col span={24}>
          <Card size="small" className="summary-card">
            <Row gutter={[16, 12]}>
              <Col xs={12} md={8} xl={4}>
                <Statistic title={t('pages.traffic.connections')} value={sum?.connections ?? 0} />
              </Col>
              <Col xs={12} md={8} xl={4}>
                <Statistic title={t('pages.traffic.sites')} value={sum?.hosts ?? 0} />
              </Col>
              <Col xs={12} md={8} xl={4}>
                <Statistic
                  title={t('pages.traffic.flagged')}
                  value={sum?.flagged ?? 0}
                  styles={{ content: sum?.flagged ? { color: '#ff4d4f' } : undefined }}
                />
              </Col>
              <Col xs={12} md={8} xl={4}>
                <Statistic
                  title={t('pages.traffic.statOnlineTime')}
                  value={duration(presence?.seconds ?? 0)}
                />
              </Col>
              <Col xs={12} md={8} xl={4}>
                <Statistic
                  title={t('pages.traffic.sessionsCount')}
                  value={presence?.sessions ?? 0}
                />
              </Col>
              <Col xs={12} md={8} xl={4}>
                <Statistic
                  title={t('pages.traffic.statLongest')}
                  value={duration(presence?.longestSeconds ?? 0)}
                />
              </Col>
            </Row>
          </Card>
        </Col>

        <Col xs={24} xl={14}>
          <Card size="small" title={t('pages.traffic.heatmap')}>
            {sum ? <Heatmap cells={sum.heatmap} /> : <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} />}
          </Card>
        </Col>
        <Col xs={24} xl={10}>
          <Card size="small" title={t('pages.traffic.serversTime')}>
            {(presence?.servers ?? []).length === 0 ? (
              <Empty
                image={Empty.PRESENTED_IMAGE_SIMPLE}
                description={t('pages.traffic.noSessions')}
              />
            ) : (
              <div className="traffic-client-servers">
                {presence?.servers.map((s) => (
                  <div key={s.server}>
                    <div className="traffic-client-server-head">
                      <i style={{ background: colorOf(s.server) }} />
                      <b>{serverName(s.name)}</b>
                      <Typography.Text type="secondary">
                        {t('pages.traffic.serverTimeMeta', {
                          time: duration(s.seconds),
                          sessions: s.sessions,
                        })}
                      </Typography.Text>
                    </div>
                    <Progress
                      percent={Math.round((s.seconds / totalSecs) * 100)}
                      showInfo={false}
                      size="small"
                      strokeColor={colorOf(s.server)}
                    />
                  </div>
                ))}
              </div>
            )}
          </Card>
        </Col>

        <Col xs={24} xl={10}>
          <Card size="small" title={t('pages.traffic.categories')}>
            {(sum?.categories ?? []).length === 0 ? (
              <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} />
            ) : (
              <div className="traffic-client-servers">
                {sum?.categories.slice(0, 10).map((c) => (
                  <div key={c.category}>
                    <div className="traffic-client-server-head">
                      <b>{categoryName(c.category)}</b>
                      <Typography.Text type="secondary">
                        {t('pages.traffic.catMetaClient', {
                          connections: c.connections.toLocaleString(),
                          sites: c.hosts,
                        })}
                      </Typography.Text>
                    </div>
                    <Progress
                      percent={Math.round((c.connections / Math.max(sum.connections, 1)) * 100)}
                      size="small"
                    />
                  </div>
                ))}
              </div>
            )}
          </Card>
        </Col>
        <Col xs={24} xl={14}>
          <Card size="small" title={t('pages.traffic.topSites')}>
            <Table
              size="small"
              rowKey="host"
              loading={summaryQuery.isFetching}
              columns={hostColumns}
              dataSource={sum?.topHosts ?? []}
              pagination={{ pageSize: 10, hideOnSinglePage: true, showSizeChanger: false }}
            />
          </Card>
        </Col>

        {(sum?.forbiddenHosts ?? []).length > 0 && (
          <Col span={24}>
            <Card size="small" title={t('pages.traffic.flaggedSites')}>
              <Table
                size="small"
                rowKey="host"
                columns={hostColumns}
                dataSource={sum?.forbiddenHosts ?? []}
                pagination={{ pageSize: 10, hideOnSinglePage: true, showSizeChanger: false }}
              />
            </Card>
          </Col>
        )}

        <Suspense fallback={null}>
          <ProvidersTab
            report={sourcesQuery.data ?? undefined}
            loading={sourcesQuery.isFetching}
            retentionDays={retentionDays}
            onClient={() => undefined}
            compact
          />
        </Suspense>
      </Row>
    </Drawer>
  );
}
