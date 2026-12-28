import { lazy, Suspense, useCallback, useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Alert,
  Button,
  Card,
  Col,
  ConfigProvider,
  DatePicker,
  Empty,
  Input,
  Progress,
  Layout,
  Row,
  Segmented,
  Select,
  Space,
  Statistic,
  Switch,
  Table,
  Tabs,
  Tag,
  Tooltip,
  Typography,
  message,
} from 'antd';
import type { TableColumnsType } from 'antd';
import {
  ApiOutlined,
  DownloadOutlined,
  GlobalOutlined,
  ReloadOutlined,
  StopOutlined,
  TeamOutlined,
} from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import dayjs from 'dayjs';

import { useTheme } from '@/hooks/useTheme';
import { useMediaQuery } from '@/hooks/useMediaQuery';
import { usePageTitle } from '@/hooks/usePageTitle';
import { HttpUtil, SizeFormatter } from '@/utils';
import { setMessageInstance } from '@/utils/messageBus';
import { parseMsg } from '@/utils/zodValidate';
import AppSidebar from '@/layouts/AppSidebar';
import { Sparkline } from '@/components/viz';
import { keys } from '@/api/queryKeys';
import {
  TrafficConnectionPageSchema,
  TrafficPresenceSchema,
  TrafficSessionPageSchema,
  TrafficLogStatusSchema,
} from '@/generated/zod';
import type {
  TrafficClientCount,
  TrafficServer,
  TrafficPresence,
  TrafficSession,
  TrafficConnection,
  TrafficFilter,
  TrafficHostCount,
} from '@/generated/types';
import {
  DEFAULT_TRAFFIC_FILTER,
  TRAFFIC_PRESETS,
  changePercent,
  exportQuery,
  splitDuration,
  toRequestFilter,
  type TrafficFilterState,
  type TrafficPreset,
} from './trafficFilters';
import { fetchPresenceStats, fetchReach, fetchSources, fetchSummary } from './trafficApi';
import './TrafficPage.css';

const BlocklistModal = lazy(() => import('./BlocklistModal'));
const ServersAnalytics = lazy(() => import('./ServersAnalytics'));
const ProvidersTab = lazy(() => import('./ProvidersTab'));
const ClientCard = lazy(() => import('./ClientCard'));
const BlockingTab = lazy(() => import('./BlockingTab'));
const Heatmap = lazy(() => import('./Heatmap'));

// Mirrors trafficCategoryLists in the service, plus bare IP addresses.
const SITE_CATEGORIES = [
  'messengers',
  'social',
  'dns',
  'video',
  'ai',
  'games',
  'shopping',
  'finance',
  'news',
  'work',
  'search',
  'gov',
  'education',
  'vpn',
  'adult',
  'ads',
  'system',
  'cdn',
  'ip',
];

const SERVER_COLORS_LIGHT = [
  '#2a78d6',
  '#eb6834',
  '#1baf7a',
  '#eda100',
  '#e87ba4',
  '#008300',
  '#6250d6',
  '#e34948',
];
const SERVER_COLORS_DARK = [
  '#3987e5',
  '#d95926',
  '#199e70',
  '#c98500',
  '#d55181',
  '#0ca30c',
  '#9085e9',
  '#e66767',
];

const JSON_HEADERS = { headers: { 'Content-Type': 'application/json' } } as const;
const LOG_PAGE_SIZES = [10, 50, 100];
const SESSION_PAGE_SIZE = 10;

async function fetchStatus() {
  const msg = await HttpUtil.get('/panel/api/traffic/status', undefined, { silent: true });
  if (!msg?.success) throw new Error(msg?.msg || 'traffic/status');
  return parseMsg(msg, TrafficLogStatusSchema, 'traffic/status').obj;
}

async function fetchServers(): Promise<TrafficServer[]> {
  const msg = await HttpUtil.get<TrafficServer[]>('/panel/api/traffic/servers', undefined, {
    silent: true,
  });
  return msg?.success && Array.isArray(msg.obj) ? msg.obj : [];
}

async function fetchClients(): Promise<string[]> {
  const msg = await HttpUtil.get<string[]>('/panel/api/traffic/clients', undefined, {
    silent: true,
  });
  return msg?.success && Array.isArray(msg.obj) ? msg.obj : [];
}

async function fetchPresence(filter: TrafficFilter): Promise<TrafficPresence[]> {
  const msg = await HttpUtil.post('/panel/api/traffic/presence', filter, {
    ...JSON_HEADERS,
    silent: true,
  });
  if (!msg?.success) throw new Error(msg?.msg || 'traffic/presence');
  return parseMsg(msg, TrafficPresenceSchema.array(), 'traffic/presence').obj ?? [];
}

async function fetchSessions(filter: TrafficFilter, page: number) {
  const msg = await HttpUtil.post(
    '/panel/api/traffic/sessions',
    { ...filter, page, pageSize: SESSION_PAGE_SIZE },
    { ...JSON_HEADERS, silent: true },
  );
  if (!msg?.success) throw new Error(msg?.msg || 'traffic/sessions');
  return parseMsg(msg, TrafficSessionPageSchema, 'traffic/sessions').obj;
}

async function fetchConnections(filter: TrafficFilter, page: number, pageSize: number) {
  const msg = await HttpUtil.post(
    '/panel/api/traffic/connections',
    { ...filter, page, pageSize },
    { ...JSON_HEADERS, silent: true },
  );
  if (!msg?.success) throw new Error(msg?.msg || 'traffic/connections');
  return parseMsg(msg, TrafficConnectionPageSchema, 'traffic/connections').obj;
}

function Delta({
  current,
  previous,
  worseUp,
}: {
  current: number;
  previous: number;
  worseUp?: boolean;
}) {
  const { t } = useTranslation();
  const pct = changePercent(current, previous);
  if (pct === null || pct === 0) return null;
  const bad = worseUp ? pct > 0 : false;
  return (
    <Tooltip title={t('pages.traffic.prevPeriod', { value: previous.toLocaleString() })}>
      <span className={`traffic-delta${bad ? ' is-bad' : ''}`}>
        {pct > 0 ? '▲' : '▼'} {Math.abs(pct)}%
      </span>
    </Tooltip>
  );
}

function bucketLabel(t: number, bucketSeconds: number): string {
  return dayjs(t * 1000).format(bucketSeconds >= 86_400 ? 'DD.MM' : 'DD.MM HH:mm');
}

export default function TrafficPage() {
  usePageTitle();
  const { t } = useTranslation();
  const { isDark, isUltra, antdThemeConfig } = useTheme();
  const { isMobile } = useMediaQuery();
  const [messageApi, messageContextHolder] = message.useMessage();
  useEffect(() => {
    setMessageInstance(messageApi);
  }, [messageApi]);

  const [state, setState] = useState<TrafficFilterState>(DEFAULT_TRAFFIC_FILTER);
  const [hostDraft, setHostDraft] = useState('');
  const [nowMs, setNowMs] = useState(() => Date.now());
  const [page, setPage] = useState(1);
  const [logPageSize, setLogPageSize] = useState(50);
  const [sessionPage, setSessionPage] = useState(1);
  const [blocklistOpen, setBlocklistOpen] = useState(false);
  const [tab, setTab] = useState('overview');
  const [cardEmail, setCardEmail] = useState('');

  const filter = useMemo(() => toRequestFilter(state, nowMs), [state, nowMs]);
  const update = useCallback((patch: Partial<TrafficFilterState>) => {
    setState((s) => ({ ...s, ...patch }));
    setNowMs(Date.now());
    setPage(1);
    setSessionPage(1);
  }, []);
  const refresh = useCallback(() => setNowMs(Date.now()), []);

  const statusQuery = useQuery({
    queryKey: keys.traffic.status(),
    queryFn: fetchStatus,
    refetchInterval: 30_000,
  });
  const clientsQuery = useQuery({ queryKey: keys.traffic.clients(), queryFn: fetchClients });
  const serversQuery = useQuery({ queryKey: keys.traffic.servers(), queryFn: fetchServers });
  const summaryQuery = useQuery({
    queryKey: keys.traffic.summary(filter),
    queryFn: () => fetchSummary(filter),
    placeholderData: (prev) => prev,
  });
  const connectionsQuery = useQuery({
    queryKey: keys.traffic.connections(filter, page, logPageSize),
    queryFn: () => fetchConnections(filter, page, logPageSize),
    placeholderData: (prev) => prev,
  });

  const presenceQuery = useQuery({
    queryKey: keys.traffic.presence(filter),
    queryFn: () => fetchPresence(filter),
    placeholderData: (prev) => prev,
  });
  const presenceStatsQuery = useQuery({
    queryKey: keys.traffic.presenceStats(filter),
    queryFn: () => fetchPresenceStats(filter),
    placeholderData: (prev) => prev,
  });
  const sourcesQuery = useQuery({
    queryKey: keys.traffic.sources(filter),
    queryFn: () => fetchSources(filter),
    placeholderData: (prev) => prev,
    enabled: tab === 'providers',
  });
  const reachQuery = useQuery({
    queryKey: keys.traffic.reach(filter),
    queryFn: () => fetchReach(filter),
    placeholderData: (prev) => prev,
    enabled: tab === 'blocking',
  });
  const sessionsQuery = useQuery({
    queryKey: keys.traffic.sessions(filter, sessionPage),
    queryFn: () => fetchSessions(filter, sessionPage),
    placeholderData: (prev) => prev,
  });

  const status = statusQuery.data;
  const summary = summaryQuery.data;
  const loadError = (summaryQuery.error || connectionsQuery.error) as Error | null;

  const pageClass = useMemo(() => {
    const classes = ['traffic-page'];
    if (isDark) classes.push('is-dark');
    if (isUltra) classes.push('is-ultra');
    return classes.join(' ');
  }, [isDark, isUltra]);

  const onExport = useCallback(() => {
    window.location.href = `${window.X_UI_BASE_PATH || ''}panel/api/traffic/export?${exportQuery(filter)}`;
  }, [filter]);

  const flagTag = <Tag color="red">{t('pages.traffic.flaggedTag')}</Tag>;
  const registryTag = <Tag color="volcano">{t('pages.traffic.registryTag')}</Tag>;
  const categoryName = (c: string) => t(`pages.traffic.cat.${c || 'none'}`);
  const categoryTag = (c: string) =>
    c ? (
      <Tag bordered={false} className="traffic-cat-tag" onClick={() => update({ category: c })}>
        {categoryName(c)}
      </Tag>
    ) : null;

  const hostColumns: TableColumnsType<TrafficHostCount> = [
    {
      title: t('pages.traffic.site'),
      dataIndex: 'host',
      render: (host: string, row) => (
        <Space size={4} wrap>
          <Typography.Link onClick={() => update({ host })}>{host}</Typography.Link>
          {row.owner && <Typography.Text type="secondary">{row.owner}</Typography.Text>}
          {row.flagged && flagTag}
          {row.registry && registryTag}
          {categoryTag(row.category)}
        </Space>
      ),
    },
    { title: t('pages.traffic.connections'), dataIndex: 'connections', align: 'right', width: 110 },
    { title: t('pages.traffic.clients'), dataIndex: 'clients', align: 'right', width: 90 },
  ];

  const serverName = (name: string) => name || t('pages.traffic.thisServer');
  // Colour follows the server, not its rank, so a filter never repaints one.
  const colorOf = useMemo(() => {
    const order = [
      'local',
      ...[...(serversQuery.data ?? [])]
        .sort((a, b) => a.name.localeCompare(b.name))
        .map((s) => s.key),
    ];
    const palette = isDark ? SERVER_COLORS_DARK : SERVER_COLORS_LIGHT;
    return (key: string) => palette[order.indexOf(key)] ?? '#8c8c8c';
  }, [serversQuery.data, isDark]);
  const serverOptions = [
    { value: 'local', label: t('pages.traffic.thisServer') },
    ...(serversQuery.data ?? []).map((sv) => ({ value: sv.key, label: sv.name })),
  ];

  const duration = (seconds: number) => {
    const d = splitDuration(seconds);
    if (d.days > 0) return t('pages.traffic.durDays', { d: d.days, h: d.hours });
    if (d.hours > 0) return t('pages.traffic.durHours', { h: d.hours, m: d.minutes });
    if (d.minutes > 0) return t('pages.traffic.durMinutes', { m: d.minutes });
    return t('pages.traffic.durUnderMinute');
  };
  const when = (ts: number) => dayjs(ts * 1000).format('DD.MM HH:mm');

  const presenceColumns: TableColumnsType<TrafficPresence> = [
    {
      title: t('pages.traffic.client'),
      dataIndex: 'email',
      render: (email: string) => (
        <Typography.Link className="traffic-nowrap" onClick={() => setCardEmail(email)}>
          {email}
        </Typography.Link>
      ),
    },
    {
      title: t('pages.traffic.server'),
      dataIndex: 'server',
      render: (server: string, row) => (
        <Typography.Link className="traffic-nowrap" onClick={() => update({ server })}>
          {serverName(row.name)}
        </Typography.Link>
      ),
    },
    {
      title: t('pages.traffic.onlineTime'),
      dataIndex: 'seconds',
      align: 'right',
      render: (s: number) => <span className="traffic-nowrap">{duration(s)}</span>,
    },
    { title: t('pages.traffic.sessionsCount'), dataIndex: 'sessions', align: 'right', width: 90 },
    {
      title: t('pages.traffic.lastSeen'),
      dataIndex: 'lastSeen',
      align: 'right',
      width: 130,
      render: (ts: number) => when(ts),
    },
  ];

  const sessionColumns: TableColumnsType<TrafficSession> = [
    {
      title: t('pages.traffic.client'),
      dataIndex: 'email',
      render: (email: string) => (
        <Typography.Link className="traffic-nowrap" onClick={() => setCardEmail(email)}>
          {email}
        </Typography.Link>
      ),
    },
    {
      title: t('pages.traffic.server'),
      dataIndex: 'server',
      render: (name: string) => <span className="traffic-nowrap">{serverName(name)}</span>,
    },
    {
      title: t('pages.traffic.sessionStart'),
      dataIndex: 'start',
      width: 130,
      render: (ts: number) => when(ts),
    },
    {
      title: t('pages.traffic.sessionEnd'),
      dataIndex: 'end',
      width: 130,
      render: (ts: number, row) =>
        row.active ? <Tag color="green">{t('pages.traffic.onlineNow')}</Tag> : when(ts),
    },
    {
      title: t('pages.traffic.onlineTime'),
      dataIndex: 'seconds',
      align: 'right',
      render: (s: number) => <span className="traffic-nowrap">{duration(s)}</span>,
    },
  ];

  const clientColumns: TableColumnsType<TrafficClientCount> = [
    {
      title: t('pages.traffic.client'),
      dataIndex: 'email',
      render: (email: string) => (
        <Typography.Link onClick={() => setCardEmail(email)}>{email}</Typography.Link>
      ),
    },
    { title: t('pages.traffic.connections'), dataIndex: 'connections', align: 'right', width: 110 },
    { title: t('pages.traffic.sites'), dataIndex: 'hosts', align: 'right', width: 80 },
    {
      title: t('pages.traffic.flagged'),
      dataIndex: 'flagged',
      align: 'right',
      width: 110,
      render: (n: number) => (n > 0 ? <Tag color="red">{n}</Tag> : 0),
    },
  ];

  const connectionColumns: TableColumnsType<TrafficConnection> = [
    {
      title: t('pages.traffic.time'),
      dataIndex: 'ts',
      width: 150,
      render: (ts: number) => dayjs(ts * 1000).format('DD.MM.YYYY HH:mm:ss'),
    },
    {
      title: t('pages.traffic.server'),
      dataIndex: 'server',
      width: 140,
      render: (name: string) => serverName(name),
    },
    {
      title: t('pages.traffic.client'),
      dataIndex: 'email',
      render: (email: string) => (
        <Typography.Link onClick={() => setCardEmail(email)}>{email}</Typography.Link>
      ),
    },
    {
      title: t('pages.traffic.site'),
      dataIndex: 'host',
      render: (host: string, row) => (
        <Space size={4} wrap>
          <Typography.Link onClick={() => update({ host })}>{host}</Typography.Link>
          <Typography.Text type="secondary">:{row.port}</Typography.Text>
          {row.owner && <Typography.Text type="secondary">· {row.owner}</Typography.Text>}
          {row.flagged && flagTag}
          {row.registry && registryTag}
          {categoryTag(row.category)}
        </Space>
      ),
    },
    {
      title: t('pages.traffic.network'),
      dataIndex: 'network',
      width: 80,
      render: (n: string) => n.toUpperCase(),
    },
    { title: t('pages.traffic.source'), dataIndex: 'source', width: 150 },
    {
      title: t('pages.traffic.route'),
      key: 'route',
      render: (_: unknown, row) => (
        <Typography.Text type="secondary">
          {row.inbound} → {row.outbound}
        </Typography.Text>
      ),
    },
  ];

  const presetOptions = [
    ...TRAFFIC_PRESETS.map((p) => ({ value: p, label: t(`pages.traffic.presets.${p}`) })),
    { value: 'custom', label: t('pages.traffic.presets.custom') },
  ];

  const timelineLabels = (summary?.timeline ?? []).map((p) =>
    bucketLabel(p.t, summary?.bucketSeconds ?? 3600),
  );

  return (
    <ConfigProvider theme={antdThemeConfig}>
      {messageContextHolder}
      <Layout className={pageClass}>
        <AppSidebar />
        <Layout className="content-shell">
          <Layout.Content id="content-layout" className="content-area">
            <Row gutter={[isMobile ? 8 : 16, isMobile ? 8 : 12]}>
              {status && !status.accessLogEnabled && (
                <Col span={24}>
                  <Alert
                    type="warning"
                    showIcon
                    title={t('pages.traffic.accessLogOff')}
                    description={t('pages.traffic.accessLogOffHint')}
                  />
                </Col>
              )}
              {loadError && (
                <Col span={24}>
                  <Alert
                    type="error"
                    showIcon
                    title={t('pages.traffic.loadError')}
                    description={loadError.message}
                  />
                </Col>
              )}

              <Col span={24}>
                <Card size="small" className="traffic-filters">
                  <Space wrap size={[12, 8]}>
                    <Segmented
                      value={state.preset}
                      options={presetOptions}
                      onChange={(v) => update({ preset: v as TrafficPreset })}
                    />
                    {state.preset === 'custom' && (
                      <DatePicker.RangePicker
                        aria-label={t('pages.traffic.presets.custom')}
                        showTime={{ format: 'HH:mm' }}
                        format="DD.MM.YYYY HH:mm"
                        value={
                          state.range
                            ? [dayjs(state.range[0] * 1000), dayjs(state.range[1] * 1000)]
                            : null
                        }
                        onChange={(v) =>
                          update({
                            range: v?.[0] && v?.[1] ? [v[0].unix(), v[1].unix()] : null,
                          })
                        }
                      />
                    )}
                    <Select
                      allowClear
                      className="traffic-server-select"
                      aria-label={t('pages.traffic.server')}
                      placeholder={t('pages.traffic.allServers')}
                      value={state.server || undefined}
                      options={serverOptions}
                      onChange={(v?: string) => update({ server: v ?? '' })}
                    />
                    <Select
                      showSearch
                      allowClear
                      className="traffic-client-select"
                      aria-label={t('pages.traffic.client')}
                      placeholder={t('pages.traffic.allClients')}
                      value={state.email || undefined}
                      options={(clientsQuery.data ?? []).map((e) => ({ value: e, label: e }))}
                      onChange={(v?: string) => update({ email: v ?? '' })}
                    />
                    <Select
                      allowClear
                      className="traffic-category-select"
                      aria-label={t('pages.traffic.category')}
                      placeholder={t('pages.traffic.allCategories')}
                      value={state.category || undefined}
                      options={SITE_CATEGORIES.map((c) => ({ value: c, label: categoryName(c) }))}
                      onChange={(v?: string) => update({ category: v ?? '' })}
                    />
                    <Input.Search
                      allowClear
                      className="traffic-host-search"
                      aria-label={t('pages.traffic.site')}
                      placeholder={t('pages.traffic.sitePlaceholder')}
                      value={hostDraft || state.host}
                      onChange={(e) => setHostDraft(e.target.value)}
                      onSearch={(v) => {
                        setHostDraft('');
                        update({ host: v });
                      }}
                    />
                    <Space size={6}>
                      <Switch
                        size="small"
                        checked={state.flaggedOnly}
                        aria-label={t('pages.traffic.flaggedOnly')}
                        onChange={(flaggedOnly) => update({ flaggedOnly })}
                      />
                      {t('pages.traffic.flaggedOnly')}
                    </Space>
                    <Button
                      icon={<ReloadOutlined aria-hidden />}
                      loading={summaryQuery.isFetching}
                      onClick={refresh}
                    >
                      {t('refresh')}
                    </Button>
                    <Button icon={<DownloadOutlined aria-hidden />} onClick={onExport}>
                      {t('pages.traffic.export')}
                    </Button>
                    <Button
                      icon={<StopOutlined aria-hidden />}
                      onClick={() => setBlocklistOpen(true)}
                    >
                      {t('pages.traffic.blocklist')}
                    </Button>
                  </Space>
                </Card>
              </Col>

              <Col span={24}>
                <Card size="small" className="summary-card">
                  <Row gutter={[16, 12]}>
                    <Col xs={12} md={6}>
                      <Statistic
                        title={t('pages.traffic.connections')}
                        value={summary?.connections ?? 0}
                        suffix={
                          summary?.previousComplete && (
                            <Delta
                              current={summary.connections}
                              previous={summary.previous.connections}
                            />
                          )
                        }
                        prefix={<ApiOutlined aria-hidden />}
                      />
                    </Col>
                    <Col xs={12} md={6}>
                      <Statistic
                        title={t('pages.traffic.clients')}
                        value={summary?.clients ?? 0}
                        suffix={
                          summary?.previousComplete && (
                            <Delta current={summary.clients} previous={summary.previous.clients} />
                          )
                        }
                        prefix={<TeamOutlined aria-hidden />}
                      />
                    </Col>
                    <Col xs={12} md={6}>
                      <Statistic
                        title={t('pages.traffic.sites')}
                        value={summary?.hosts ?? 0}
                        suffix={
                          summary?.previousComplete && (
                            <Delta current={summary.hosts} previous={summary.previous.hosts} />
                          )
                        }
                        prefix={<GlobalOutlined aria-hidden />}
                      />
                    </Col>
                    <Col xs={12} md={6}>
                      <Statistic
                        title={t('pages.traffic.flagged')}
                        value={summary?.flagged ?? 0}
                        suffix={
                          summary?.previousComplete && (
                            <Delta
                              current={summary.flagged}
                              previous={summary.previous.flagged}
                              worseUp
                            />
                          )
                        }
                        prefix={<StopOutlined aria-hidden />}
                        styles={{ content: summary?.flagged ? { color: '#ff4d4f' } : undefined }}
                      />
                    </Col>
                  </Row>
                  {status && (
                    <Typography.Text type="secondary" className="traffic-store-line">
                      {t('pages.traffic.storeLine', {
                        count: status.connections.toLocaleString(),
                        size: SizeFormatter.sizeFormat(status.sizeBytes),
                        days: status.retentionDays,
                        history: status.historyDays,
                      })}
                      <br />
                      {status.registryUpdated
                        ? t('pages.traffic.registryLine', {
                            domains: status.registryDomains.toLocaleString(),
                            ips: status.registryIps.toLocaleString(),
                            time: dayjs(status.registryUpdated * 1000).format('DD.MM.YYYY HH:mm'),
                          })
                        : t('pages.traffic.registryNever')}
                    </Typography.Text>
                  )}
                </Card>
              </Col>

              <Col span={24}>
                <Tabs
                  className="traffic-tabs"
                  activeKey={tab}
                  onChange={setTab}
                  items={[
                    {
                      key: 'overview',
                      label: t('pages.traffic.tabOverview'),
                      children: (
                        <Row
                          className="traffic-equal"
                          gutter={[isMobile ? 8 : 16, isMobile ? 8 : 12]}
                        >
                          <Col span={24}>
                            <Card size="small" title={t('pages.traffic.activity')}>
                              {summary && summary.connections > 0 ? (
                                <Sparkline
                                  data={summary.timeline.map((p) => p.connections)}
                                  data2={summary.timeline.map((p) => p.flagged)}
                                  stroke2="#ff4d4f"
                                  name1={t('pages.traffic.connections')}
                                  name2={t('pages.traffic.flagged')}
                                  labels={timelineLabels}
                                  height={180}
                                  showAxes
                                  showGrid
                                  showTooltip
                                  showLegend
                                  maxPoints={timelineLabels.length}
                                  valueMax={null}
                                  yFormatter={(v) => Math.round(v).toLocaleString()}
                                />
                              ) : (
                                <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} />
                              )}
                            </Card>
                          </Col>
                          <Col span={24}>
                            <Card
                              size="small"
                              title={
                                <Space>
                                  <StopOutlined aria-hidden />
                                  {t('pages.traffic.flaggedSites')}
                                </Space>
                              }
                            >
                              {summary && summary.forbiddenHosts.length > 0 ? (
                                <Table
                                  size="small"
                                  rowKey="host"
                                  pagination={false}
                                  columns={hostColumns}
                                  dataSource={summary.forbiddenHosts}
                                />
                              ) : (
                                <Typography.Text type="secondary">
                                  {t('pages.traffic.noFlagged')}
                                </Typography.Text>
                              )}
                            </Card>
                          </Col>
                          <Col span={24}>
                            <Card size="small" title={t('pages.traffic.categories')}>
                              {summary && summary.categories.length > 0 ? (
                                <div className="traffic-cats">
                                  {summary.categories.map((c) => (
                                    <button
                                      type="button"
                                      key={c.category}
                                      className={`traffic-cat${state.category && state.category === c.category ? ' is-active' : ''}`}
                                      onClick={() =>
                                        update({
                                          category: c.category === state.category ? '' : c.category,
                                        })
                                      }
                                      disabled={!c.category}
                                    >
                                      <span className="traffic-cat-name">
                                        {categoryName(c.category)}
                                      </span>
                                      <Progress
                                        percent={Math.round(
                                          (c.connections / Math.max(summary.connections, 1)) * 100,
                                        )}
                                        size="small"
                                        strokeColor="var(--ant-color-primary)"
                                      />
                                      <span className="traffic-cat-meta">
                                        {t('pages.traffic.catMeta', {
                                          connections: c.connections.toLocaleString(),
                                          clients: c.clients,
                                          sites: c.hosts,
                                        })}
                                      </span>
                                    </button>
                                  ))}
                                </div>
                              ) : (
                                <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} />
                              )}
                            </Card>
                          </Col>
                          <Col span={24}>
                            <Card size="small" title={t('pages.traffic.heatmapAll')}>
                              {summary && (
                                <Suspense fallback={null}>
                                  <Heatmap cells={summary.heatmap} />
                                </Suspense>
                              )}
                            </Card>
                          </Col>
                          <Col xs={24} lg={12}>
                            <Card size="small" title={t('pages.traffic.topSites')}>
                              <Table
                                size="small"
                                rowKey="host"
                                pagination={false}
                                columns={hostColumns}
                                dataSource={summary?.topHosts ?? []}
                              />
                            </Card>
                          </Col>
                          <Col xs={24} lg={12}>
                            <Card size="small" title={t('pages.traffic.topClients')}>
                              <Table
                                size="small"
                                rowKey="email"
                                pagination={false}
                                columns={clientColumns}
                                dataSource={summary?.topClients ?? []}
                              />
                            </Card>
                          </Col>
                        </Row>
                      ),
                    },
                    {
                      key: 'servers',
                      label: t('pages.traffic.tabServers'),
                      children: (
                        <Row
                          className="traffic-equal"
                          gutter={[isMobile ? 8 : 16, isMobile ? 8 : 12]}
                        >
                          <Suspense fallback={null}>
                            <ServersAnalytics
                              stats={presenceStatsQuery.data ?? undefined}
                              now={Math.floor(nowMs / 1000)}
                              topServers={summary?.topServers ?? []}
                              from={filter.from}
                              to={filter.to}
                              colorOf={colorOf}
                              serverName={serverName}
                              duration={duration}
                              onClient={setCardEmail}
                              onServer={(server) => update({ server })}
                            />
                          </Suspense>
                          <Col xs={24} xl={12}>
                            <Card size="small" title={t('pages.traffic.presence')}>
                              <Table
                                size="small"
                                rowKey={(r) => `${r.server}-${r.email}`}
                                loading={presenceQuery.isFetching}
                                columns={presenceColumns}
                                dataSource={presenceQuery.data ?? []}
                                pagination={{
                                  pageSize: 10,
                                  showSizeChanger: false,
                                  hideOnSinglePage: true,
                                }}
                                scroll={{ x: 560 }}
                              />
                            </Card>
                          </Col>
                          <Col xs={24} xl={12}>
                            <Card size="small" title={t('pages.traffic.sessions')}>
                              <Table
                                size="small"
                                rowKey={(r) => `${r.server}-${r.email}-${r.start}`}
                                loading={sessionsQuery.isFetching}
                                columns={sessionColumns}
                                dataSource={sessionsQuery.data?.items ?? []}
                                scroll={{ x: 560 }}
                                pagination={{
                                  current: sessionPage,
                                  pageSize: SESSION_PAGE_SIZE,
                                  total: sessionsQuery.data?.total ?? 0,
                                  showSizeChanger: false,
                                  hideOnSinglePage: true,
                                  onChange: setSessionPage,
                                }}
                              />
                            </Card>
                          </Col>
                        </Row>
                      ),
                    },
                    {
                      key: 'blocking',
                      label: t('pages.traffic.tabBlocking'),
                      children: (
                        <Row
                          className="traffic-equal"
                          gutter={[isMobile ? 8 : 16, isMobile ? 8 : 12]}
                        >
                          <Suspense fallback={null}>
                            <BlockingTab
                              report={reachQuery.data ?? undefined}
                              presence={presenceStatsQuery.data ?? undefined}
                              loading={reachQuery.isFetching}
                              serverName={serverName}
                              duration={duration}
                            />
                          </Suspense>
                        </Row>
                      ),
                    },
                    {
                      key: 'providers',
                      label: t('pages.traffic.tabProviders'),
                      children: (
                        <Row
                          className="traffic-equal"
                          gutter={[isMobile ? 8 : 16, isMobile ? 8 : 12]}
                        >
                          <Suspense fallback={null}>
                            <ProvidersTab
                              report={sourcesQuery.data ?? undefined}
                              loading={sourcesQuery.isFetching}
                              retentionDays={status?.retentionDays ?? 7}
                              onClient={setCardEmail}
                            />
                          </Suspense>
                        </Row>
                      ),
                    },
                    {
                      key: 'log',
                      label: t('pages.traffic.log'),
                      children: (
                        <Row
                          className="traffic-equal"
                          gutter={[isMobile ? 8 : 16, isMobile ? 8 : 12]}
                        >
                          {status && filter.from < filter.to - status.retentionDays * 86_400 && (
                            <Col span={24}>
                              <Alert
                                type="info"
                                showIcon
                                title={t('pages.traffic.logRetentionHint', {
                                  days: status.retentionDays,
                                  history: status.historyDays,
                                })}
                              />
                            </Col>
                          )}
                          <Col span={24}>
                            <Card
                              size="small"
                              title={t('pages.traffic.log')}
                              extra={
                                <Tooltip title={t('pages.traffic.ipOnlyHint')}>
                                  <Typography.Text type="secondary">?</Typography.Text>
                                </Tooltip>
                              }
                            >
                              <Table
                                size="small"
                                rowKey="id"
                                loading={connectionsQuery.isFetching}
                                columns={connectionColumns}
                                dataSource={connectionsQuery.data?.items ?? []}
                                scroll={{ x: 900 }}
                                pagination={{
                                  current: page,
                                  pageSize: logPageSize,
                                  pageSizeOptions: LOG_PAGE_SIZES,
                                  total: connectionsQuery.data?.total ?? 0,
                                  showSizeChanger: true,
                                  onChange: (next, size) => {
                                    setPage(size === logPageSize ? next : 1);
                                    setLogPageSize(size);
                                  },
                                }}
                              />
                            </Card>
                          </Col>
                        </Row>
                      ),
                    },
                  ]}
                />
              </Col>
            </Row>
          </Layout.Content>
        </Layout>
      </Layout>
      {cardEmail && (
        <Suspense fallback={null}>
          <ClientCard
            email={cardEmail}
            filter={{ ...filter, email: '' }}
            retentionDays={status?.retentionDays ?? 7}
            onClose={() => setCardEmail('')}
            onFilter={(email) => {
              setCardEmail('');
              update({ email });
            }}
            colorOf={colorOf}
            serverName={serverName}
            categoryName={categoryName}
            duration={duration}
            isMobile={isMobile}
          />
        </Suspense>
      )}
      {blocklistOpen && (
        <Suspense fallback={null}>
          <BlocklistModal
            open={blocklistOpen}
            onClose={() => setBlocklistOpen(false)}
            onSaved={() => {
              setBlocklistOpen(false);
              refresh();
            }}
          />
        </Suspense>
      )}
    </ConfigProvider>
  );
}
