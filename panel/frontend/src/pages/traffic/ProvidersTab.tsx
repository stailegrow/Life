import { useTranslation } from 'react-i18next';
import { Alert, Card, Col, Progress, Space, Table, Tag, Typography } from 'antd';
import type { TableColumnsType } from 'antd';
import dayjs from 'dayjs';

import type { TrafficProvider, TrafficSource, TrafficSourceReport } from '@/generated/types';

interface Props {
  report?: TrafficSourceReport;
  loading: boolean;
  retentionDays: number;
  onClient: (email: string) => void;
  compact?: boolean;
}

// flag turns an ISO country code into its regional-indicator emoji.
export function flag(country: string): string {
  if (!/^[A-Z]{2}$/.test(country)) return '';
  return String.fromCodePoint(...[...country].map((c) => 0x1f1e6 + c.charCodeAt(0) - 65));
}

export function useProviderName() {
  const { t } = useTranslation();
  return (p: { provider: string; private: boolean }) =>
    p.private
      ? t('pages.traffic.providerPrivate')
      : p.provider || t('pages.traffic.providerUnknown');
}

export default function ProvidersTab({ report, loading, retentionDays, onClient, compact }: Props) {
  const { t } = useTranslation();
  const providerName = useProviderName();
  const total = Math.max(
    1,
    (report?.providers ?? []).reduce((sum, p) => sum + p.connections, 0),
  );

  const providerColumns: TableColumnsType<TrafficProvider> = [
    {
      title: t('pages.traffic.provider'),
      dataIndex: 'provider',
      render: (_: string, p) => (
        <Space size={6} wrap>
          <span>{flag(p.country)}</span>
          <Typography.Text strong={!p.private} className="traffic-nowrap">
            {providerName(p)}
          </Typography.Text>
          {p.asns.map((asn) => (
            <Tag key={asn} bordered={false}>
              AS{asn}
            </Tag>
          ))}
        </Space>
      ),
    },
    { title: t('pages.traffic.clients'), dataIndex: 'clients', align: 'right', width: 90 },
    { title: t('pages.traffic.ips'), dataIndex: 'ips', align: 'right', width: 90 },
    {
      title: t('pages.traffic.connections'),
      dataIndex: 'connections',
      width: 220,
      render: (n: number) => (
        <Space size={8} className="traffic-share">
          <Progress percent={Math.round((n / total) * 100)} size="small" showInfo={false} />
          <span className="traffic-nowrap">{n.toLocaleString()}</span>
        </Space>
      ),
    },
  ];

  const sourceColumns: TableColumnsType<TrafficSource> = [
    {
      title: 'IP',
      dataIndex: 'ip',
      render: (ip: string) => (
        <Typography.Text copyable className="traffic-nowrap">
          {ip}
        </Typography.Text>
      ),
    },
    {
      title: t('pages.traffic.provider'),
      dataIndex: 'provider',
      render: (_: string, s) => <span className="traffic-nowrap">{providerName(s)}</span>,
    },
    {
      title: t('pages.traffic.location'),
      dataIndex: 'city',
      render: (city: string, s) => (
        <span className="traffic-nowrap">
          {flag(s.country)} {city || s.country}
        </span>
      ),
    },
    ...(compact
      ? []
      : [
          {
            title: t('pages.traffic.clients'),
            dataIndex: 'clients',
            render: (emails: string[]) => (
              <Space size={4} wrap>
                {emails.map((e) => (
                  <Tag key={e} className="traffic-cat-tag" onClick={() => onClient(e)}>
                    {e}
                  </Tag>
                ))}
              </Space>
            ),
          },
        ]),
    { title: t('pages.traffic.connections'), dataIndex: 'connections', align: 'right', width: 110 },
    {
      title: t('pages.traffic.lastSeen'),
      dataIndex: 'lastSeen',
      align: 'right',
      width: 120,
      render: (ts: number) => dayjs(ts * 1000).format('DD.MM HH:mm'),
    },
  ];

  return (
    <>
      {report && !report.available && (
        <Col span={24}>
          <Alert type="info" showIcon title={t('pages.traffic.providersMissing')} />
        </Col>
      )}
      <Col xs={24} xxl={compact ? 24 : 10}>
        <Card size="small" title={t('pages.traffic.providers')}>
          <Table
            size="small"
            rowKey={(p) => `${p.provider}-${p.private}-${p.asns.join(',')}`}
            loading={loading}
            columns={providerColumns}
            dataSource={report?.providers ?? []}
            scroll={{ x: 560 }}
            pagination={{ pageSize: 10, hideOnSinglePage: true, showSizeChanger: false }}
          />
        </Card>
      </Col>
      <Col xs={24} xxl={compact ? 24 : 14}>
        <Card size="small" title={t('pages.traffic.clientAddresses')}>
          <Table
            size="small"
            rowKey="ip"
            loading={loading}
            columns={sourceColumns}
            dataSource={report?.sources ?? []}
            scroll={{ x: 640 }}
            pagination={{ pageSize: 10, hideOnSinglePage: true, showSizeChanger: false }}
          />
        </Card>
      </Col>
      <Col span={24}>
        <Typography.Text type="secondary" className="srv-hint">
          {t('pages.traffic.providersHint', { days: retentionDays })}{' '}
          <Typography.Link href="https://db-ip.com" target="_blank" rel="noopener noreferrer">
            {t('pages.traffic.providersAttribution')}
          </Typography.Link>
        </Typography.Text>
      </Col>
    </>
  );
}
