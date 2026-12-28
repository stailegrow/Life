import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Alert, Input, Modal, Spin } from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { HttpUtil } from '@/utils';
import { getMessage } from '@/utils/messageBus';
import { keys } from '@/api/queryKeys';

interface BlocklistModalProps {
  open: boolean;
  onClose: () => void;
  onSaved: () => void;
}

async function fetchBlocklist(): Promise<string[]> {
  const msg = await HttpUtil.get<string[]>('/panel/api/traffic/blocklist', undefined, {
    silent: true,
  });
  if (!msg?.success) throw new Error(msg?.msg || 'traffic/blocklist');
  return Array.isArray(msg.obj) ? msg.obj : [];
}

export default function BlocklistModal({ open, onClose, onSaved }: BlocklistModalProps) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const query = useQuery({ queryKey: keys.traffic.blocklist(), queryFn: fetchBlocklist });
  const [edited, setEdited] = useState<string | null>(null);
  const text = edited ?? (query.data ?? []).join('\n');

  const save = useMutation({
    mutationFn: async (patterns: string[]) => {
      const msg = await HttpUtil.post<string[]>(
        '/panel/api/traffic/blocklist',
        { patterns },
        { headers: { 'Content-Type': 'application/json' }, silent: true },
      );
      if (!msg?.success) throw new Error(msg?.msg || t('pages.traffic.blocklistSaveError'));
      return msg.obj ?? [];
    },
    onSuccess: () => {
      void getMessage().success(t('pages.traffic.blocklistSaved'));
      void queryClient.invalidateQueries({ queryKey: keys.traffic.root() });
      onSaved();
    },
    onError: (err: Error) => {
      void getMessage().error(err.message);
    },
  });

  return (
    <Modal
      open={open}
      title={t('pages.traffic.blocklist')}
      okText={t('save')}
      cancelText={t('cancel')}
      confirmLoading={save.isPending}
      onCancel={onClose}
      onOk={() => save.mutate(text.split('\n'))}
    >
      <Alert
        type="info"
        showIcon
        title={t('pages.traffic.blocklistHint')}
        className="traffic-blocklist-hint"
      />
      <Spin spinning={query.isLoading}>
        <Input.TextArea
          rows={12}
          aria-label={t('pages.traffic.blocklist')}
          value={text}
          placeholder={'casino.example\ntorrent.example'}
          onChange={(e) => setEdited(e.target.value)}
        />
      </Spin>
    </Modal>
  );
}
