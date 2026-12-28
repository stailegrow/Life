import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import {
  Alert,
  Button,
  Card,
  Checkbox,
  Input,
  Modal,
  Space,
  Select,
  Table,
  Tag,
  Typography,
  message,
} from 'antd';
import type { NodeRecord } from '@/api/queries/useNodesQuery';
import { HttpUtil } from '@/utils';

interface SharedNode {
  nodeId: number;
  selected: boolean;
  revision: number;
  appliedRevision: number;
  state: string;
  detail?: string;
}
interface Plan {
  revision: number;
  rules: Record<string, unknown>[];
  nodeIds: number[];
  nodes: SharedNode[];
  availableRules?: Record<string, unknown>[];
}

const endpoint = '/panel/api/nodes/sharedRouting';

export default function SharedRoutingCard({ nodes }: { nodes: NodeRecord[] }) {
  const { t } = useTranslation();
  const [msg, contextHolder] = message.useMessage();
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState('[]');
  const [selected, setSelected] = useState<number[]>([]);
  const [revision, setRevision] = useState(0);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const query = useQuery({
    queryKey: ['nodes', 'sharedRouting'],
    queryFn: async () => {
      const response = await HttpUtil.get<Plan>(endpoint, undefined, { silent: true });
      if (!response?.success || !response.obj) throw new Error(t('pages.nodes.sharedLoadFailed'));
      return response.obj;
    },
    refetchInterval: 10000,
    retry: false,
  });
  const plan = query.data;
  const direct = nodes.filter((node) => !node.transitive && node.id > 0);
  const start = () => {
    if (!plan) return;
    setRevision(plan.revision);
    setDraft(JSON.stringify(plan.rules, null, 2));
    setSelected(plan.nodeIds);
    setError('');
    setOpen(true);
  };
  const save = async () => {
    let rules: unknown;
    try {
      rules = JSON.parse(draft);
    } catch {
      setError(t('pages.nodes.sharedInvalid'));
      return;
    }
    if (
      !Array.isArray(rules) ||
      rules.some((rule) => !rule || typeof rule !== 'object' || Array.isArray(rule))
    ) {
      setError(t('pages.nodes.sharedInvalid'));
      return;
    }
    setSaving(true);
    setError('');
    try {
      const response = await HttpUtil.post(
        endpoint,
        { revision, rules, nodeIds: selected },
        { silent: true },
      );
      if (!response?.success) {
        setError(response?.msg || t('pages.nodes.sharedLoadFailed'));
        return;
      }
      msg.success(t('pages.nodes.sharedSaved'));
      setOpen(false);
      void query.refetch();
    } catch (e) {
      setError(e instanceof Error ? e.message : t('pages.nodes.sharedLoadFailed'));
    } finally {
      setSaving(false);
    }
  };
  const statusLabel = (record: SharedNode) => {
    const node = direct.find((n) => n.id === record.nodeId);
    if (node?.enable === false) return <Tag>{t('pages.nodes.sharedStatePaused')}</Tag>;
    if (node?.status !== 'online') return <Tag>{t('pages.nodes.sharedNotConfirmed')}</Tag>;
    if (record.state === 'applied' && record.appliedRevision === record.revision) {
      return (
        <Tag color="success">
          {t(record.selected ? 'pages.nodes.sharedStateApplied' : 'pages.nodes.sharedStateCleared')}
        </Tag>
      );
    }
    if (record.state === 'partial')
      return <Tag color="warning">{t('pages.nodes.sharedStatePartial')}</Tag>;
    if (record.state === 'error')
      return <Tag color="error">{t('pages.nodes.sharedStateError')}</Tag>;
    return <Tag color="processing">{t('pages.nodes.sharedStatePending')}</Tag>;
  };
  return (
    <Card
      size="small"
      title={t('pages.nodes.sharedRouting')}
      extra={
        <Button onClick={start} disabled={!plan}>
          {t('pages.nodes.sharedEdit')}
        </Button>
      }
    >
      {contextHolder}
      <Typography.Paragraph>{t('pages.nodes.sharedRoutingHint')}</Typography.Paragraph>
      {query.isError && <Alert type="warning" title={t('pages.nodes.sharedLoadFailed')} />}
      {plan && (
        <Table<SharedNode>
          rowKey="nodeId"
          size="small"
          pagination={false}
          scroll={{ x: 'max-content' }}
          dataSource={plan.nodes}
          locale={{ emptyText: t('pages.nodes.sharedNoTargets') }}
          columns={[
            {
              title: t('pages.nodes.name'),
              render: (_, r) => direct.find((n) => n.id === r.nodeId)?.name || `#${r.nodeId}`,
            },
            { title: t('pages.nodes.sharedDesired'), dataIndex: 'revision' },
            { title: t('pages.nodes.sharedApplied'), render: (_, r) => r.appliedRevision || '—' },
            {
              title: t('pages.nodes.sharedState'),
              render: (_, r) => (
                <Space direction="vertical" size={2}>
                  {statusLabel(r)}
                  {r.detail && <Typography.Text type="secondary">{r.detail}</Typography.Text>}
                </Space>
              ),
            },
          ]}
        />
      )}
      <Modal
        open={open}
        title={t('pages.nodes.sharedRouting')}
        onCancel={() => setOpen(false)}
        onOk={save}
        confirmLoading={saving}
        destroyOnHidden
      >
        <Typography.Paragraph>{t('pages.nodes.sharedRoutingHint')}</Typography.Paragraph>
        {error && <Alert type="error" title={error} style={{ marginBottom: 8 }} />}
        {!!plan?.availableRules?.length && (
          <Select<number>
            aria-label={t('pages.nodes.sharedCopyRule')}
            placeholder={t('pages.nodes.sharedCopyRule')}
            style={{ width: '100%', marginBottom: 12 }}
            value={undefined}
            options={plan.availableRules.map((rule, index) => ({
              value: index,
              label: `${index + 1}. ${String(rule.ruleTag || rule.outboundTag || rule.balancerTag)}${rule.domain ? ` — ${String(rule.domain).slice(0, 100)}` : ''}`,
            }))}
            onChange={(index) => {
              try {
                const current = JSON.parse(draft);
                if (!Array.isArray(current)) throw new Error();
                const rule = plan.availableRules![index];
                setDraft(JSON.stringify([...current, rule], null, 2));
                setError('');
              } catch {
                setError(t('pages.nodes.sharedInvalid'));
              }
            }}
          />
        )}
        <label htmlFor="node-shared-routing-json">{t('pages.nodes.sharedRulesJson')}</label>
        <Input.TextArea
          id="node-shared-routing-json"
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          autoSize={{ minRows: 6, maxRows: 15 }}
          style={{ fontFamily: 'monospace' }}
        />
        <Typography.Paragraph style={{ marginTop: 16 }}>
          {t('pages.nodes.sharedNodes')}
        </Typography.Paragraph>
        <Checkbox.Group
          value={selected}
          onChange={setSelected}
          options={direct.map((node) => ({ label: node.name || `#${node.id}`, value: node.id }))}
        />
      </Modal>
    </Card>
  );
}
